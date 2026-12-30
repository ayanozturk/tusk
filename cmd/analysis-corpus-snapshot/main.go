// analysis-corpus-snapshot is the issue-multiset parity guardrail for the
// production analysis registry and its CST-direct migrations (see AGENTS.md).
//
// It runs the full analysis-rule registry (via analyse.RunAnalysisRulesWithContext,
// exactly as command/analyze.go does for real projects) over every PHP file
// under --root and records the resulting issue multiset per physical source file.
// The harness indexes the corpus once, then parses and analyzes one target file at a time;
// each registry run receives the same lowered AST and caller-owned ParseResult
// so CST rules reuse that file's parse. Compare with --baseline after an
// analysis refactor to prove the exact same issues are produced, file for
// file, code/line/column/message.
//
// Capture a baseline:
//
//	go run ./cmd/analysis-corpus-snapshot --root test_projects/wordpress-develop --output /tmp/baseline.json
//
// Compare after a change:
//
//	go run ./cmd/analysis-corpus-snapshot --root test_projects/wordpress-develop --baseline /tmp/baseline.json
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ayanozturk/tusk/analyse"
	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
)

const reportSchemaVersion = 1

type snapshot struct {
	SchemaVersion int                 `json:"schemaVersion"`
	GeneratedAt   string              `json:"generatedAt"`
	Root          string              `json:"root"`
	Level         int                 `json:"level,omitempty"`
	TotalFiles    int                 `json:"totalFiles"`
	ParseErrors   []string            `json:"parseErrors,omitempty"`
	Issues        map[string][]string `json:"issues"`
}

func main() {
	root := flag.String("root", "", "root directory to scan (required)")
	workers := flag.Int("workers", runtime.NumCPU(), "number of worker goroutines")
	limit := flag.Int("limit", 0, "max files to scan (0 = all)")
	analysisOffset := flag.Int("analysis-offset", 0, "number of indexed files to skip before analysis (0 = first file)")
	analysisLimit := flag.Int("analysis-limit", 0, "max indexed files to analyze (0 = all)")
	level := flag.Int("level", -1, "analysis level to run (-1 = every registered rule, matching a nil AnalysisLevel)")
	output := flag.String("output", "", "file to write the JSON snapshot to (required unless --baseline is set)")
	baseline := flag.String("baseline", "", "previously captured snapshot JSON to diff the current run against")
	memProfile := flag.String("memprofile", "", "optional Go heap profile to write after building the project index")
	memProfileDuringAnalysis := flag.String("memprofile-during-analysis", "", "optional Go heap profile path for a delayed capture during target analysis")
	memProfileAnalysisDelay := flag.Duration("memprofile-analysis-delay", 0, "delay before --memprofile-during-analysis is captured (for example 15s)")
	memProfileAfter := flag.String("memprofile-after", "", "optional Go heap profile to write after corpus analysis")
	maxDiffExamples := flag.Int("max-diff-examples", 20, "max per-file diff examples to print")
	flag.Parse()

	if strings.TrimSpace(*root) == "" {
		fmt.Fprintln(os.Stderr, "analysis-corpus-snapshot: --root is required (e.g. --root test_projects/wordpress-develop)")
		os.Exit(2)
	}
	if *output == "" && *baseline == "" {
		fmt.Fprintln(os.Stderr, "analysis-corpus-snapshot: one of --output or --baseline is required")
		os.Exit(2)
	}
	if *workers < 1 {
		*workers = 1
	}

	files, err := collectPHPFiles(*root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "analysis-corpus-snapshot: %v\n", err)
		os.Exit(1)
	}
	if *limit > 0 && len(files) > *limit {
		files = files[:*limit]
	}

	current, err := buildSnapshot(*root, files, *workers, *level, *analysisOffset, *analysisLimit, *memProfile, *memProfileDuringAnalysis, *memProfileAnalysisDelay, *memProfileAfter)
	if err != nil {
		fmt.Fprintf(os.Stderr, "analysis-corpus-snapshot: %v\n", err)
		os.Exit(1)
	}

	if *output != "" {
		if err := writeSnapshot(*output, current); err != nil {
			fmt.Fprintf(os.Stderr, "analysis-corpus-snapshot: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("wrote snapshot for %d files (%d parse errors) to %s\n", current.TotalFiles, len(current.ParseErrors), *output)
	}

	if *baseline == "" {
		return
	}
	base, err := readSnapshot(*baseline)
	if err != nil {
		fmt.Fprintf(os.Stderr, "analysis-corpus-snapshot: %v\n", err)
		os.Exit(1)
	}
	mismatches := diffSnapshots(base, current, *maxDiffExamples)
	if mismatches > 0 {
		fmt.Printf("%d file(s) differ from baseline %s\n", mismatches, *baseline)
		os.Exit(1)
	}
	fmt.Printf("matches baseline %s (%d files)\n", *baseline, current.TotalFiles)
}

func collectPHPFiles(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if strings.EqualFold(filepath.Ext(path), ".php") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

func buildSnapshot(root string, files []string, workers, level, analysisOffset, analysisLimit int, memProfile, memProfileDuringAnalysis string, memProfileAnalysisDelay time.Duration, memProfileAfter string) (*snapshot, error) {
	var parseErrors []string
	var mu sync.Mutex
	projectFiles := make([]string, 0, len(files))
	project, err := analyse.BuildProjectIndexFromFiles(files, func(path string) ([]ast.Node, error) {
		content, err := os.ReadFile(path)
		if err != nil {
			mu.Lock()
			parseErrors = append(parseErrors, fmt.Sprintf("%s: read: %v", path, err))
			mu.Unlock()
			return nil, nil
		}
		nodes, res := syntax.ParseAndLower(content)
		if res == nil || len(res.Diagnostics) > 0 {
			diagCount := 0
			if res != nil {
				diagCount = len(res.Diagnostics)
			}
			mu.Lock()
			parseErrors = append(parseErrors, fmt.Sprintf("%s: %d parse diagnostic(s)", path, diagCount))
			mu.Unlock()
			return nil, nil
		}
		projectFiles = append(projectFiles, path)
		return nodes, nil
	})
	if err != nil {
		return nil, fmt.Errorf("build project index: %w", err)
	}
	runtime.GC()
	if memProfile != "" {
		if err := writeHeapProfile(memProfile); err != nil {
			return nil, err
		}
	}
	if analysisOffset < 0 {
		analysisOffset = 0
	}
	if analysisOffset > len(projectFiles) {
		analysisOffset = len(projectFiles)
	}
	targetFiles := projectFiles[analysisOffset:]
	if analysisLimit > 0 && len(targetFiles) > analysisLimit {
		targetFiles = targetFiles[:analysisLimit]
	}
	snap, err := analyse.NewSemanticSnapshotWithIndexOnly(project, targetFiles, nil)
	if err != nil {
		return nil, fmt.Errorf("build semantic snapshot: %w", err)
	}
	targets := snap.Files()
	var analysisProfileTimer *time.Timer
	var analysisProfileDone chan struct{}
	if memProfileDuringAnalysis != "" && memProfileAnalysisDelay > 0 {
		analysisProfileDone = make(chan struct{})
		analysisProfileTimer = time.AfterFunc(memProfileAnalysisDelay, func() {
			defer close(analysisProfileDone)
			if err := writeHeapProfile(memProfileDuringAnalysis); err != nil {
				fmt.Fprintf(os.Stderr, "analysis-corpus-snapshot: writing delayed heap profile: %v\n", err)
				return
			}
			fmt.Fprintf(os.Stderr, "analysis-corpus-snapshot: wrote delayed heap profile to %s\n", memProfileDuringAnalysis)
		})
	}
	results := make(map[string][]string, len(targets))
	selected := make(map[string]struct{}, len(targets))
	for _, target := range targets {
		selected[target] = struct{}{}
	}
	// A source may be selected during indexing but disappear or become
	// unparseable on the analysis pass. Drop its routed diagnostics.
	var failedTargets map[string]struct{}
	var resultsMu sync.Mutex
	markFailed := func(path string) {
		resultsMu.Lock()
		defer resultsMu.Unlock()
		if failedTargets == nil {
			failedTargets = make(map[string]struct{})
		}
		failedTargets[path] = struct{}{}
	}
	targetJobs := make(chan string)
	var runWg sync.WaitGroup
	runWg.Add(workers)
	for range workers {
		go func() {
			defer runWg.Done()
			for path := range targetJobs {
				content, err := os.ReadFile(path)
				if err != nil {
					mu.Lock()
					parseErrors = append(parseErrors, fmt.Sprintf("%s: read on analysis pass: %v", path, err))
					mu.Unlock()
					markFailed(path)
					continue
				}
				nodes, res := syntax.ParseAndLower(content)
				if res == nil || len(res.Diagnostics) > 0 {
					diagCount := 0
					if res != nil {
						diagCount = len(res.Diagnostics)
					}
					mu.Lock()
					parseErrors = append(parseErrors, fmt.Sprintf("%s: %d parse diagnostic(s) on analysis pass", path, diagCount))
					mu.Unlock()
					markFailed(path)
					continue
				}
				ctx := snap.AnalysisContextForFile(path, nodes)
				if level >= 0 {
					l := level
					ctx.AnalysisLevel = &l
				}
				ctx.Content = content
				ctx.Parsed = res
				issues := analyse.RunAnalysisRulesWithContext(path, nodes, ctx)
				own, foreign := routeCorpusIssueRows(path, issues, selected)
				resultsMu.Lock()
				appendCorpusIssueRows(results, path, own, foreign)
				resultsMu.Unlock()
			}
		}()
	}
	for _, path := range targets {
		targetJobs <- path
	}
	close(targetJobs)
	runWg.Wait()
	finalizeCorpusIssueRows(results, failedTargets)
	if analysisProfileTimer != nil && !analysisProfileTimer.Stop() {
		<-analysisProfileDone
	}
	sort.Strings(parseErrors)
	if memProfileAfter != "" {
		if err := writeHeapProfile(memProfileAfter); err != nil {
			return nil, err
		}
	}

	return &snapshot{
		SchemaVersion: reportSchemaVersion,
		GeneratedAt:   time.Now().UTC().Format(time.RFC3339),
		Root:          root,
		Level:         level,
		TotalFiles:    len(targets),
		ParseErrors:   parseErrors,
		Issues:        results,
	}, nil
}

// A consumer can report an issue at a different selected source file.
// Retain every occurrence, even when two separate routes have identical
// physical coordinates. Ignore index-only/unselected sources.
type routedCorpusIssue struct {
	filename string
	row      string
}

func routeCorpusIssueRows(path string, issues []analyse.AnalysisIssue, selected map[string]struct{}) ([]string, []routedCorpusIssue) {
	own := make([]string, 0, len(issues))
	var foreign []routedCorpusIssue
	for _, issue := range issues {
		if issue.Filename == path {
			own = append(own, formatCorpusIssue(issue))
			continue
		}
		if _, ok := selected[issue.Filename]; ok {
			foreign = append(foreign, routedCorpusIssue{filename: issue.Filename, row: formatCorpusIssue(issue)})
		}
	}
	return own, foreign
}

// Caller serializes writes. Rows from another consumer must survive this
// source's own analysis regardless of which worker finishes first.
func appendCorpusIssueRows(results map[string][]string, path string, own []string, foreign []routedCorpusIssue) {
	if existing, ok := results[path]; ok {
		results[path] = append(existing, own...)
	} else {
		results[path] = own
	}
	for _, issue := range foreign {
		results[issue.filename] = append(results[issue.filename], issue.row)
	}
}

// A failed physical source must not retain contributions from other
// workers. Sort only after all worker contributions have arrived.
func finalizeCorpusIssueRows(results map[string][]string, failedTargets map[string]struct{}) {
	for path := range failedTargets {
		delete(results, path)
	}
	for _, rows := range results {
		sort.Strings(rows)
	}
}

// Keep the snapshot wire format unchanged without fmt's per-field boxing
// and reflection. A Builder owns the result, and a fixed scratch buffer
// supplies the decimal coordinates without intermediate strings.
func formatCorpusIssue(issue analyse.AnalysisIssue) string {
	var b strings.Builder
	b.Grow(len(issue.Code) + len(issue.Message) + 25)
	b.WriteString(issue.Code)
	var scratch [24]byte
	for _, coordinate := range [...]int{issue.Line, issue.Column, issue.EndLine, issue.EndColumn} {
		b.WriteByte('|')
		b.Write(strconv.AppendInt(scratch[:0], int64(coordinate), 10))
	}
	b.WriteByte('|')
	b.WriteString(issue.Message)
	return b.String()
}

func writeHeapProfile(path string) error {
	runtime.GC()
	profile, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create heap profile %s: %w", path, err)
	}
	if err := pprof.WriteHeapProfile(profile); err != nil {
		_ = profile.Close()
		return fmt.Errorf("write heap profile %s: %w", path, err)
	}
	if err := profile.Close(); err != nil {
		return fmt.Errorf("close heap profile %s: %w", path, err)
	}
	return nil
}

func writeSnapshot(path string, snap *snapshot) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	return enc.Encode(snap)
}

func readSnapshot(path string) (*snapshot, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var snap snapshot
	if err := json.Unmarshal(content, &snap); err != nil {
		return nil, fmt.Errorf("decode snapshot %s: %w", path, err)
	}
	if snap.SchemaVersion != reportSchemaVersion {
		return nil, fmt.Errorf("snapshot %s has unsupported schema version %d", path, snap.SchemaVersion)
	}
	return &snap, nil
}

func diffSnapshots(base, current *snapshot, maxExamples int) int {
	mismatches := 0
	examples := 0
	seen := make(map[string]bool, len(base.Issues)+len(current.Issues))
	paths := make([]string, 0, len(base.Issues)+len(current.Issues))
	for p := range base.Issues {
		if !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	for p := range current.Issues {
		if !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)

	for _, path := range paths {
		baseIssues := base.Issues[path]
		curIssues := current.Issues[path]
		if equalStrings(baseIssues, curIssues) {
			continue
		}
		mismatches++
		if examples >= maxExamples {
			continue
		}
		examples++
		fmt.Printf("--- %s\n", path)
		for _, removed := range multisetDiff(baseIssues, curIssues) {
			fmt.Printf("  -%s\n", removed)
		}
		for _, added := range multisetDiff(curIssues, baseIssues) {
			fmt.Printf("  +%s\n", added)
		}
	}
	return mismatches
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// multisetDiff returns the sorted surplus occurrences in a compared with b.
// Snapshot rows are already sorted, so a linear merge is sufficient. It must
// not collapse equal messages from distinct consuming routes.
func multisetDiff(a, b []string) []string {
	var out []string
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] < b[j]:
			out = append(out, a[i])
			i++
		case a[i] > b[j]:
			j++
		default:
			i++
			j++
		}
	}
	return append(out, a[i:]...)
}
