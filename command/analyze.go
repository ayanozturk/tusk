package command

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/ayanozturk/tusk/analyse"
	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/diag"
	"github.com/ayanozturk/tusk/overrides"
	"github.com/ayanozturk/tusk/sharedcache"
	"github.com/ayanozturk/tusk/syntax"
	"github.com/ayanozturk/tusk/token"
)

// AnalyzeResult accounts for every file selected by the standalone analyzer.
// FilesAnalyzed excludes files that could not be read or parsed.
type AnalyzeResult struct {
	Issues          []analyse.AnalysisIssue
	ParseErrors     []ParseErrorDetail
	ReadErrors      []FileReadError
	FilesDiscovered int
	FilesAnalyzed   int
	TotalLines      int
}

// Diagnostics adapts compatibility issue values into the shared diagnostic
// representation. sourceByFile supplies source text for legacy rune-based
// issue coordinates; parser diagnostics already carry byte spans.
func (r AnalyzeResult) Diagnostics(sourceByFile map[string][]byte) []diag.Diagnostic {
	var values []diag.Diagnostic
	for _, issue := range r.Issues {
		values = append(values, issue.AsDiagnostic(sourceByFile[issue.Filename], "tusk"))
	}
	for _, detail := range r.ParseErrors {
		values = append(values, detail.Diagnostics...)
	}
	diag.Sort(values)
	return values
}

type FileReadError struct {
	File    string
	Message string
}

type parsedAnalysisFile struct {
	path        string
	content     []byte
	nodes       []ast.Node
	lines       int
	parseErrors []string
	diagnostics []diag.Diagnostic
	readError   string
}

// AnalyzeFilesIncremental is like AnalyzeFiles but supports warm caching.
// cacheDir: directory for project index cache (empty to disable incremental)
// If cache is valid and checksums match, re-analyzes only changed files + dependents.
func AnalyzeFilesIncremental(files []string, level *int, matcher *overrides.Compiled, parallelism int, cacheDir string) AnalyzeResult {
	return AnalyzeFilesIncrementalScoped(files, nil, level, matcher, parallelism, cacheDir)
}

// AnalyzeFilesIncrementalScoped is like AnalyzeFilesIncremental, but when
// targets is non-empty only those files get the expensive per-file semantic
// treatment (control-flow graphs, type inference, narrowing) and analysis
// rule execution; files is still fully parsed and indexed so targets can
// resolve cross-file symbols against the rest of the project. This matters
// for `analyze <file>`, which indexes the whole configured project (and any
// config.Includes) purely for symbol resolution but only wants diagnostics
// for the one file requested — previously it ran every analysis rule and
// generated CFGs/facts for every indexed file just to discard the results.
// Paths under a `vendor` directory are indexed and never type-checked.
func AnalyzeFilesIncrementalScoped(files []string, targets []string, level *int, matcher *overrides.Compiled, parallelism int, cacheDir string) AnalyzeResult {
	files = sortedUniquePaths(files)
	result := AnalyzeResult{FilesDiscovered: len(files)}
	if len(files) == 0 {
		return result
	}
	if parallelism < 1 {
		parallelism = 1
	}

	// Compute file checksums for incremental detection
	fileContents := make(map[string][]byte)
	for _, path := range files {
		content, err := os.ReadFile(path)
		if err == nil {
			fileContents[path] = content
		}
	}
	checksums := analyse.FileChecksums(fileContents)

	// Try to load cached index
	var cachedIdx *analyse.ProjectIndex

	if cacheDir != "" {
		cm := analyse.NewCacheManager(cacheDir)
		if idx, valid := cm.Load(checksums); valid {
			// A disk-backed index is reused only when its complete file manifest
			// matches. Source ownership is intentionally not serialized, so any
			// addition, removal, or edit takes the deterministic full-build path.
			return analyzeWithCachedIndex(files, targets, level, matcher, parallelism, idx)
		}
	}

	// Parse all files (cold run or some files changed)
	return analyzeFilesWithCache(files, targets, level, matcher, parallelism, cacheDir, cachedIdx, checksums)
}

// AnalyzeFiles parses each file once, builds one immutable project snapshot,
// and runs the registered analysis rules against that shared snapshot.
func AnalyzeFiles(files []string, level *int, matcher *overrides.Compiled, parallelism int) AnalyzeResult {
	return AnalyzeFilesIncremental(files, level, matcher, parallelism, "")
}

// analyzeWithCachedIndex runs analysis using cached index when no files changed.
// Only targets (or all of files, when targets is empty) get parsed and get
// CFG/fact generation and rule execution; the rest of the project's symbols
// come straight from cachedIdx, so a single-file `analyze` against a huge
// project doesn't have to reparse and reindex everything on every run.
func analyzeWithCachedIndex(files []string, targets []string, level *int, matcher *overrides.Compiled, parallelism int, cachedIdx *analyse.ProjectIndex) AnalyzeResult {
	parseSet := analyse.HostFiles(targets)
	if len(parseSet) == 0 {
		parseSet = analyse.HostFiles(files)
	}
	result := AnalyzeResult{FilesDiscovered: len(files), FilesAnalyzed: len(parseSet)}

	jobs := make(chan string)
	parsedFiles := make(chan parsedAnalysisFile, parallelism)
	var parseWorkers sync.WaitGroup
	for i := 0; i < parallelism; i++ {
		parseWorkers.Add(1)
		go func() {
			defer parseWorkers.Done()
			for path := range jobs {
				parsedFiles <- parseAnalysisFile(path)
			}
		}()
	}
	go func() {
		for _, path := range parseSet {
			jobs <- path
		}
		close(jobs)
		parseWorkers.Wait()
		close(parsedFiles)
	}()

	parsed := make(map[string][]ast.Node, len(parseSet))
	contents := make(map[string][]byte, len(parseSet))
	for file := range parsedFiles {
		result.TotalLines += CountLines(file.content)
		if file.readError != "" {
			result.ReadErrors = append(result.ReadErrors, FileReadError{File: file.path, Message: file.readError})
			continue
		}
		contents[file.path] = file.content
		sharedcache.StoreCachedFileContent(file.path, file.content)
		if len(file.parseErrors) > 0 {
			result.ParseErrors = append(result.ParseErrors, ParseErrorDetail{File: file.path, Errors: file.parseErrors, Diagnostics: file.diagnostics})
			continue
		}
		parsed[file.path] = file.nodes
	}
	defer func() {
		for path, content := range contents {
			sharedcache.DeleteCachedFileContent(path)
			sharedcache.DeleteCachedLines(content)
		}
	}()

	// Reuse the cached project index; declaration-tier target ASTs are only
	// for indexing accounting — full bodies come from one ParseAndLower per
	// successfully parsed host file.
	cachedIdx.DropSourceFiles()
	cachedIdx.DropFileTypeASTRefs()
	hostFiles := make([]string, 0, len(parsed))
	for path := range parsed {
		hostFiles = append(hostFiles, path)
	}
	for path := range parsed {
		parsed[path] = nil
	}
	snapshot, err := analyse.NewSemanticSnapshotWithIndexOnly(cachedIdx, hostFiles, nil)
	if err != nil {
		result.ReadErrors = append(result.ReadErrors, FileReadError{File: "<project>", Message: err.Error()})
		return sortedAnalyzeResult(result)
	}

	result.Issues = append(result.Issues, runHybridHostAnalysis(snapshot, contents, level, matcher, parallelism)...)
	result.FilesAnalyzed = len(snapshot.Files())
	return sortedAnalyzeResult(result)
}

func analyzeFilesWithCache(files []string, targets []string, level *int, matcher *overrides.Compiled, parallelism int, cacheDir string, cachedIdx *analyse.ProjectIndex, checksums map[string]string) AnalyzeResult {
	files = sortedUniquePaths(files)
	result := AnalyzeResult{FilesDiscovered: len(files)}
	if len(files) == 0 {
		return result
	}
	if parallelism < 1 {
		parallelism = 1
	}

	// Parse all files with AST caching
	astCacheMgr := analyse.NewASTCacheManager(cacheDir)
	jobs := make(chan string)
	parsedFiles := make(chan parsedAnalysisFile, parallelism)
	var parseWorkers sync.WaitGroup
	for i := 0; i < parallelism; i++ {
		parseWorkers.Add(1)
		go func() {
			defer parseWorkers.Done()
			for path := range jobs {
				// Try AST cache first
				checksum := checksums[path]
				if astNodes, ok := astCacheMgr.LoadAST(path, checksum); ok {
					// Cache hit: reuse AST
					content, _ := os.ReadFile(path)
					parsedFiles <- parsedAnalysisFile{
						path:        path,
						content:     content,
						nodes:       astNodes,
						lines:       CountLines(content),
						parseErrors: []string{},
					}
					continue
				}
				// Cache miss: parse normally
				paf := parseAnalysisFile(path)
				// Store AST for next run
				if paf.readError == "" && len(paf.parseErrors) == 0 {
					_ = astCacheMgr.StoreAST(paf.path, paf.nodes, checksum)
				}
				parsedFiles <- paf
			}
		}()
	}
	go func() {
		for _, path := range files {
			jobs <- path
		}
		close(jobs)
		parseWorkers.Wait()
		close(parsedFiles)
	}()

	parsed := make(map[string][]ast.Node, len(files))
	contents := make(map[string][]byte, len(files))
	for file := range parsedFiles {
		result.TotalLines += file.lines
		if file.readError != "" {
			result.ReadErrors = append(result.ReadErrors, FileReadError{File: file.path, Message: file.readError})
			continue
		}
		contents[file.path] = file.content
		sharedcache.StoreCachedFileContent(file.path, file.content)
		if len(file.parseErrors) > 0 {
			result.ParseErrors = append(result.ParseErrors, ParseErrorDetail{File: file.path, Errors: file.parseErrors, Diagnostics: file.diagnostics})
			continue
		}
		parsed[file.path] = file.nodes
	}
	defer func() {
		for path, content := range contents {
			sharedcache.DeleteCachedFileContent(path)
			sharedcache.DeleteCachedLines(content)
		}
	}()

	// Use cache if available: merge new parsed into cachedIdx instead of building from scratch
	var idx *analyse.ProjectIndex
	if cachedIdx != nil && len(parsed) > 0 {
		// Build file type contexts for parsed files
		fileContexts := make(map[string]analyse.FileTypeContext)
		for path, nodes := range parsed {
			fileContexts[path] = analyse.CollectFileTypeContext(nodes)
		}
		// Merge changed files into cached index
		cachedIdx.MergeIncremental(parsed, fileContexts)
		idx = cachedIdx
	} else {
		// No cache or cold run: build fresh index
		idx = analyse.BuildProjectIndex(parsed)
	}

	// Cache the index for next run
	if cacheDir != "" && len(parsed) > 0 {
		cm := analyse.NewCacheManager(cacheDir)
		_ = cm.Store(idx, checksums) // Best-effort; ignore errors
	}

	idx.DropSourceFiles()
	idx.DropFileTypeASTRefs()
	// Snapshot host list must match successfully parsed files (same as
	// hostSnapshotTargets), not every path that still has source bytes —
	// parse failures keep content for accounting but must not get rules.
	hostTargets := make([]string, 0, len(parsed))
	if len(targets) > 0 {
		want := make(map[string]struct{}, len(targets))
		for _, path := range analyse.HostFiles(targets) {
			want[path] = struct{}{}
		}
		for path := range parsed {
			if _, ok := want[path]; ok {
				hostTargets = append(hostTargets, path)
			}
		}
	} else {
		for path := range parsed {
			if !analyse.IsVendoredPath(path) {
				hostTargets = append(hostTargets, path)
			}
		}
	}
	for path := range contents {
		if analyse.IsVendoredPath(path) {
			sharedcache.DeleteCachedFileContent(path)
			sharedcache.DeleteCachedLines(contents[path])
			contents[path] = nil
		}
	}
	for path := range parsed {
		parsed[path] = nil
	}
	snapshot, err := analyse.NewSemanticSnapshotWithIndexOnly(idx, hostTargets, nil)
	if err != nil {
		result.ReadErrors = append(result.ReadErrors, FileReadError{File: "<project>", Message: err.Error()})
		return sortedAnalyzeResult(result)
	}

	result.Issues = append(result.Issues, runHybridHostAnalysis(snapshot, contents, level, matcher, parallelism)...)
	result.FilesAnalyzed = len(snapshot.Files())
	return sortedAnalyzeResult(result)
}

// runHybridHostAnalysis runs one full ParseAndLower per host file that owns
// both file semantics and analysis rules (hybrid A/B). Index-tier ingest trees
// must already have been dropped.
func runHybridHostAnalysis(snapshot *analyse.SemanticSnapshot, contents map[string][]byte, level *int, matcher *overrides.Compiled, parallelism int) []analyse.AnalysisIssue {
	analysisJobs := make(chan string)
	issueResults := make(chan []analyse.AnalysisIssue, parallelism)
	var contentsMu sync.Mutex
	var analysisWorkers sync.WaitGroup
	for i := 0; i < parallelism; i++ {
		analysisWorkers.Add(1)
		go func() {
			defer analysisWorkers.Done()
			for path := range analysisJobs {
				contentsMu.Lock()
				content := contents[path]
				contentsMu.Unlock()
				nodes, res := syntax.ParseCompactForAnalysis(content)
				ctx := snapshot.AnalysisContextForFile(path, nodes)
				ctx.AnalysisLevel = level
				ctx.Content = content
				ctx.Parsed = res
				issues := analyse.FilterIssues(analyse.RunAnalysisRulesWithContext(path, nodes, ctx), matcher)
				res.Release()
				contentsMu.Lock()
				sharedcache.DeleteCachedFileContent(path)
				sharedcache.DeleteCachedLines(content)
				contents[path] = nil
				contentsMu.Unlock()
				issueResults <- issues
			}
		}()
	}
	go func() {
		for _, path := range snapshot.Files() {
			analysisJobs <- path
		}
		close(analysisJobs)
		analysisWorkers.Wait()
		close(issueResults)
	}()
	var all []analyse.AnalysisIssue
	for issues := range issueResults {
		all = append(all, issues...)
	}
	return all
}

// parseAnalysisFile reads and parses one PHP file for project indexing via
// syntax.ParseASTForIndex (declaration-tier). Full bodies for semantics/rules
// come from a later ParseAndLower in runHybridHostAnalysis.
func parseAnalysisFile(path string) parsedAnalysisFile {
	content, err := os.ReadFile(path)
	if err != nil {
		return parsedAnalysisFile{path: path, readError: err.Error()}
	}
	nodes, diags := syntax.ParseASTForIndex(content)
	return parsedAnalysisFile{
		path:        path,
		content:     content,
		nodes:       nodes,
		lines:       CountLines(content),
		parseErrors: syntaxDiagnosticStrings(content, diags),
		diagnostics: syntaxDiagnostics(path, content, diags),
	}
}

func syntaxDiagnostics(filename string, src []byte, values []syntax.Diagnostic) []diag.Diagnostic {
	if len(values) == 0 {
		return nil
	}
	lines := token.NewLineTable(src)
	out := make([]diag.Diagnostic, 0, len(values))
	for _, value := range values {
		parseError := diag.ParseErrorFromOffsetsWithLines(src, lines, value.Span.Start, value.Span.End, value.Message)
		out = append(out, parseError.AsDiagnostic(filename, "parser"))
	}
	diag.Sort(out)
	return out
}

func syntaxDiagnosticStrings(src []byte, diags []syntax.Diagnostic) []string {
	if len(diags) == 0 {
		return nil
	}
	out := make([]string, len(diags))
	lines := token.NewLineTable(src)
	for i, d := range diags {
		pe := diag.ParseErrorFromOffsetsWithLines(src, lines, d.Span.Start, d.Span.End, d.Message)
		out[i] = pe.Error()
	}
	return out
}

// ParseNodesForIndex is the declaration-tier AST path for project indexing.
// Prefer this over classic parser.Parse with SkipFunctionBodies when only
// signatures and members are required (bodies stay empty).
func ParseNodesForIndex(src []byte) []ast.Node {
	nodes, _ := syntax.ParseASTForIndex(src)
	return nodes
}

func sortedUniquePaths(files []string) []string {
	seen := make(map[string]struct{}, len(files))
	paths := make([]string, 0, len(files))
	for _, path := range files {
		if _, exists := seen[path]; exists {
			continue
		}
		seen[path] = struct{}{}
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

func sortedAnalyzeResult(result AnalyzeResult) AnalyzeResult {
	sort.Slice(result.Issues, func(i, j int) bool {
		left, right := result.Issues[i], result.Issues[j]
		if left.Filename != right.Filename {
			return left.Filename < right.Filename
		}
		if left.Line != right.Line {
			return left.Line < right.Line
		}
		if left.Column != right.Column {
			return left.Column < right.Column
		}
		if left.EndLine != right.EndLine {
			return left.EndLine < right.EndLine
		}
		if left.EndColumn != right.EndColumn {
			return left.EndColumn < right.EndColumn
		}
		if left.Code != right.Code {
			return left.Code < right.Code
		}
		return left.Message < right.Message
	})
	sort.Slice(result.ParseErrors, func(i, j int) bool { return result.ParseErrors[i].File < result.ParseErrors[j].File })
	sort.Slice(result.ReadErrors, func(i, j int) bool { return result.ReadErrors[i].File < result.ReadErrors[j].File })
	return result
}

const (
	ansiReset  = "\033[0m"
	ansiRed    = "\033[31;1m"
	ansiGreen  = "\033[32;1m"
	ansiYellow = "\033[33;1m"
	ansiDim    = "\033[2m"
	ansiBold   = "\033[1m"
)

func PrintAnalyzeResult(w io.Writer, result AnalyzeResult) {
	fmt.Fprintf(w, "%sANALYSIS RESULTS%s\n", ansiBold, ansiReset)

	hasProblems := len(result.Issues) > 0 || len(result.ParseErrors) > 0 || len(result.ReadErrors) > 0

	for _, readError := range result.ReadErrors {
		fmt.Fprintf(w, "%s[READ ERROR]%s %s: read error: %s\n", ansiRed, ansiReset, readError.File, readError.Message)
	}
	for _, parseError := range result.ParseErrors {
		fmt.Fprintf(w, "%s[PARSE ERROR]%s %s: parser errors (%d)\n", ansiRed, ansiReset, parseError.File, len(parseError.Errors))
		for _, message := range parseError.Errors {
			fmt.Fprintf(w, "  %s%s%s\n", ansiDim, message, ansiReset)
		}
	}

	warnings := 0
	errors := 0
	sourceCache := make(map[string]fileLineSource)
	for _, issue := range result.Issues {
		if issue.Severity == "warning" {
			warnings++
		} else {
			errors++
		}
		printIssueSnippet(w, issue, sourceCache)
	}

	if hasProblems {
		fmt.Fprintf(w, "%s[ERROR]%s Analysis found issues\n", ansiRed, ansiReset)
	} else {
		fmt.Fprintf(w, "%s[OK]%s No errors\n", ansiGreen, ansiReset)
	}

	summaryColor := ansiGreen
	if hasProblems {
		summaryColor = ansiRed
	}
	fmt.Fprintf(
		w,
		"%sAnalysis summary: files=%d analyzed=%d diagnostics=%d parser_errors=%d read_errors=%d%s\n",
		summaryColor,
		result.FilesDiscovered,
		result.FilesAnalyzed,
		len(result.Issues),
		countParseErrors(result.ParseErrors),
		len(result.ReadErrors),
		ansiReset,
	)
	if len(result.Issues) > 0 {
		fmt.Fprintf(w, "found %d issue(s): %d error(s), %d warning(s)\n", len(result.Issues), errors, warnings)
	}
}

// printIssueSnippet renders a single diagnostic mago-style: a colored
// severity/code header, a source line with a caret underline spanning the
// offending node, and the message repeated as a trailing note.
func printIssueSnippet(w io.Writer, issue analyse.AnalysisIssue, sourceCache map[string]fileLineSource) {
	severity := "error"
	color := ansiRed
	if issue.Severity == "warning" {
		severity = "warning"
		color = ansiYellow
	}

	code := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(issue.Code), ".", "-"))
	if code != "" {
		fmt.Fprintf(w, "%s%s[%s]%s: %s\n", color, severity, code, ansiReset, issue.Message)
	} else {
		fmt.Fprintf(w, "%s%s%s: %s\n", color, severity, ansiReset, issue.Message)
	}
	fmt.Fprintf(w, "   %s┌%s %s:%d:%d\n", ansiDim, ansiReset, issue.Filename, issue.Line, issue.Column)
	fmt.Fprintf(w, "   %s│%s\n", ansiDim, ansiReset)

	if line, ok := sourceLineFor(issue.Filename, issue.Line, sourceCache); ok {
		gutter := fmt.Sprintf("%d", issue.Line)
		fmt.Fprintf(w, "%s %s│%s %s\n", gutter, ansiDim, ansiReset, line)

		underlineWidth := 1
		if issue.EndLine == issue.Line && issue.EndColumn > issue.Column {
			underlineWidth = issue.EndColumn - issue.Column
		}
		col := issue.Column - 1
		if col < 0 {
			col = 0
		}
		padding := strings.Repeat(" ", len(gutter)) + " " + ansiDim + "│" + ansiReset + " " + strings.Repeat(" ", col)
		fmt.Fprintf(w, "%s%s%s%s\n", padding, color, strings.Repeat("^", underlineWidth), ansiReset)
		fmt.Fprintf(w, "   %s│%s\n", ansiDim, ansiReset)
	}
	fmt.Fprintln(w)
}

type fileLineSource struct {
	src   []byte
	lines token.LineTable
}

// sourceLineFor returns the 1-indexed line's text from file, caching the
// file's line-offset table across calls so repeated diagnostics in the same
// file only read it once.
func sourceLineFor(file string, line int, cache map[string]fileLineSource) (string, bool) {
	entry, ok := cache[file]
	if !ok {
		content, err := os.ReadFile(file)
		if err != nil {
			cache[file] = fileLineSource{}
			return "", false
		}
		entry = fileLineSource{src: content, lines: token.NewLineTable(content)}
		cache[file] = entry
	}
	if entry.src == nil && entry.lines == nil {
		return "", false
	}
	text := entry.lines.LineBytes(entry.src, line)
	if text == nil {
		return "", false
	}
	return string(text), true
}

// FilterAnalyzeResultToFile narrows a project-wide AnalyzeResult down to a
// single target file, e.g. for `analyze <file>`. The full project is still
// indexed for cross-file symbol resolution; only the reported diagnostics
// are scoped to the target.
func FilterAnalyzeResultToFile(result AnalyzeResult, target string) AnalyzeResult {
	return FilterAnalyzeResultToFiles(result, map[string]struct{}{target: {}})
}

// FilterAnalyzeResultToFiles narrows a project-wide AnalyzeResult down to the
// given set of reportable files. Used when config.Includes adds extra files
// to the index purely for cross-file symbol resolution: those files must not
// show up in the reported diagnostics or summary counts.
func FilterAnalyzeResultToFiles(result AnalyzeResult, keep map[string]struct{}) AnalyzeResult {
	filtered := AnalyzeResult{FilesDiscovered: len(keep)}

	issues := result.Issues[:0:0]
	for _, issue := range result.Issues {
		if _, ok := keep[issue.Filename]; ok {
			issues = append(issues, issue)
		}
	}
	filtered.Issues = issues

	parseErrors := result.ParseErrors[:0:0]
	failed := make(map[string]struct{}, len(result.ParseErrors)+len(result.ReadErrors))
	for _, pe := range result.ParseErrors {
		if _, ok := keep[pe.File]; ok {
			parseErrors = append(parseErrors, pe)
			failed[pe.File] = struct{}{}
		}
	}
	filtered.ParseErrors = parseErrors

	readErrors := result.ReadErrors[:0:0]
	for _, re := range result.ReadErrors {
		// "<project>" marks a whole-analysis failure (e.g. snapshot
		// construction error) rather than a single file's problem; it must
		// survive filtering or the real cause of an empty result vanishes.
		if re.File == "<project>" {
			readErrors = append(readErrors, re)
			continue
		}
		if _, ok := keep[re.File]; ok {
			readErrors = append(readErrors, re)
			failed[re.File] = struct{}{}
		}
	}
	filtered.ReadErrors = readErrors

	analyzed := 0
	totalLines := 0
	for f := range keep {
		if _, bad := failed[f]; bad {
			continue
		}
		analyzed++
		if content, err := os.ReadFile(f); err == nil {
			totalLines += CountLines(content)
		}
	}
	filtered.FilesAnalyzed = analyzed
	filtered.TotalLines = totalLines

	return filtered
}

func countParseErrors(details []ParseErrorDetail) int {
	total := 0
	for _, detail := range details {
		total += len(detail.Errors)
	}
	return total
}
