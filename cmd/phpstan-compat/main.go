// Command phpstan-compat measures diagnostic compatibility with PHPStan on a
// shared source corpus. The headline compatibility percentage is the F1 score:
// the harmonic mean of exact-location diagnostic precision and recall.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ayanozturk/tusk/command"
	"github.com/ayanozturk/tusk/internal/differentialfixture"
)

const schemaVersion = 1

var phpstanVersionPattern = regexp.MustCompile(`(^|[^0-9])v?([0-9]+)\.[0-9]+\.[0-9]+([^0-9]|$)`)

type diagnostic struct {
	Path       string `json:"path"`
	Line       int    `json:"line"`
	Code       string `json:"code,omitempty"`
	Identifier string `json:"identifier,omitempty"`
}

type levelMetrics struct {
	Level                      int          `json:"level"`
	CompatibilityPct           float64      `json:"compatibilityPct"`
	PrecisionPct               float64      `json:"precisionPct"`
	RecallPct                  float64      `json:"recallPct"`
	ReviewedCompatibilityPct   float64      `json:"reviewedCompatibilityPct"`
	ReviewedPrecisionPct       float64      `json:"reviewedPrecisionPct"`
	ReviewedRecallPct          float64      `json:"reviewedRecallPct"`
	ExactMatches               int          `json:"exactMatches"`
	EngineDiagnostics          int          `json:"engineDiagnostics"`
	PHPStanDiagnostics         int          `json:"phpstanDiagnostics"`
	ReviewedEngineDiagnostics  int          `json:"reviewedEngineDiagnostics"`
	ReviewedPHPStanDiagnostics int          `json:"reviewedPHPStanDiagnostics"`
	EngineOnly                 int          `json:"engineOnly"`
	EngineOnlyReviewed         int          `json:"engineOnlyReviewed"`
	PHPStanOnly                int          `json:"phpstanOnly"`
	PHPStanOnlyReviewed        int          `json:"phpstanOnlyReviewed"`
	PHPStanOnlyUnreviewed      int          `json:"phpstanOnlyUnreviewed"`
	UnmappedEngine             int          `json:"unmappedEngineDiagnostics"`
	FilesDiscovered            int          `json:"filesDiscovered"`
	FilesAnalyzed              int          `json:"filesAnalyzed"`
	PHPStanFilesAnalyzed       int          `json:"phpstanFilesAnalyzed"`
	EngineOnlyDetails          []diagnostic `json:"engineOnlyDetails,omitempty"`
	PHPStanOnlyDetails         []diagnostic `json:"phpstanOnlyDetails,omitempty"`
}

type report struct {
	SchemaVersion        int               `json:"schemaVersion"`
	GeneratedAt          string            `json:"generatedAt"`
	Root                 string            `json:"root"`
	Paths                []string          `json:"paths"`
	PHPStanVersion       string            `json:"phpstanVersion"`
	PHPStanConfig        string            `json:"phpstanConfig,omitempty"`
	PHPStanConfigSHA256  string            `json:"phpstanConfigSHA256,omitempty"`
	PHPVersion           string            `json:"phpVersion,omitempty"`
	ReportManifestSHA256 string            `json:"reportManifestSHA256"`
	IndexManifestSHA256  string            `json:"indexManifestSHA256"`
	Matching             string            `json:"matching"`
	HeadlineMetric       string            `json:"headlineMetric"`
	CrosswalkSource      []crosswalkSource `json:"crosswalkSources"`
	Levels               []levelMetrics    `json:"levels"`
}

type crosswalkSource struct {
	Path    string `json:"path"`
	SHA256  string `json:"sha256"`
	Version string `json:"version"`
}

type fixtureManifest struct {
	SchemaVersion int `json:"schemaVersion"`
	Reference     struct {
		Tool          string `json:"tool"`
		Version       string `json:"version"`
		Level         int    `json:"level"`
		Configuration string `json:"configuration"`
	} `json:"reference"`
	Cases []struct {
		ID                 string                              `json:"id"`
		Capability         string                              `json:"capability"`
		File               string                              `json:"file"`
		EngineSupport      string                              `json:"engineSupport,omitempty"`
		EngineCodes        []string                            `json:"engineCodes"`
		PHPStanIdentifiers []string                            `json:"phpstanIdentifiers"`
		CrosswalkPairs     []differentialfixture.CrosswalkPair `json:"crosswalkPairs,omitempty"`
	} `json:"cases"`
}

type phpstanOutput struct {
	Files map[string]struct {
		Messages []struct {
			Line       int    `json:"line"`
			Identifier string `json:"identifier"`
		} `json:"messages"`
	} `json:"files"`
	Errors []string `json:"errors"`
}

func main() {
	root := flag.String("root", ".", "project root used to normalize diagnostic paths")
	pathsFlag := flag.String("paths", "", "comma-separated first-party files/directories to report (default: root)")
	indexPathsFlag := flag.String("index-paths", "", "comma-separated extra files/directories indexed only for symbol resolution")
	levelsFlag := flag.String("levels", "0,1,2,3,4,5,6,7,8", "comma-separated PHPStan levels")
	phpstanBin := flag.String("phpstan-bin", "phpstan", "PHPStan executable")
	phpstanConfig := flag.String("phpstan-config", "", "PHPStan configuration file")
	crosswalkGlob := flag.String("crosswalk", "testdata/diagnostic-differential*/manifest.json", "glob of differential manifests used as the identifier crosswalk")
	workers := flag.Int("workers", runtime.NumCPU(), "engine analysis workers")
	jsonOutput := flag.Bool("json", false, "emit JSON")
	output := flag.String("output", "", "optional report output file")
	flag.Parse()

	result, err := run(*root, splitList(*pathsFlag), splitList(*indexPathsFlag), *levelsFlag, *phpstanBin, *phpstanConfig, *crosswalkGlob, *workers)
	if err != nil {
		fmt.Fprintln(os.Stderr, "phpstan-compat:", err)
		os.Exit(2)
	}

	var out io.Writer = os.Stdout
	if *output != "" {
		file, err := os.Create(*output)
		if err != nil {
			fmt.Fprintln(os.Stderr, "phpstan-compat:", err)
			os.Exit(2)
		}
		defer file.Close()
		out = file
	}
	if *jsonOutput {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(result); err != nil {
			fmt.Fprintln(os.Stderr, "phpstan-compat:", err)
			os.Exit(2)
		}
		return
	}
	printReport(out, result)
}

func run(root string, reportPaths, indexPaths []string, levelsText, phpstanBin, phpstanConfig, crosswalkGlob string, workers int) (report, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return report{}, err
	}
	if len(reportPaths) == 0 {
		reportPaths = []string{"."}
	}
	levels, err := parseLevels(levelsText)
	if err != nil {
		return report{}, err
	}
	if workers < 1 {
		workers = 1
	}
	reportable, err := collectPHPFiles(absPaths(absRoot, reportPaths))
	if err != nil {
		return report{}, err
	}
	if len(reportable) == 0 {
		return report{}, errors.New("no PHP files selected")
	}
	indexed, err := collectPHPFiles(append(append([]string{}, reportable...), absPaths(absRoot, indexPaths)...))
	if err != nil {
		return report{}, err
	}
	crosswalk, sources, err := loadCrosswalk(crosswalkGlob)
	if err != nil {
		return report{}, err
	}
	phpstanBin = resolveExecutable(absRoot, phpstanBin)
	version, err := phpstanVersion(absRoot, phpstanBin)
	if err != nil {
		return report{}, err
	}
	major, ok := phpstanMajorVersion(version)
	if len(sources) == 0 || !ok || major < 2 {
		return report{}, fmt.Errorf("PHPStan v2 or newer is required, executable reports %s", version)
	}
	reportManifestHash, err := fileManifestSHA256(absRoot, reportable)
	if err != nil {
		return report{}, fmt.Errorf("hash report manifest: %w", err)
	}
	indexManifestHash, err := fileManifestSHA256(absRoot, indexed)
	if err != nil {
		return report{}, fmt.Errorf("hash index manifest: %w", err)
	}
	configHash := ""
	if phpstanConfig != "" {
		configPath := phpstanConfig
		if !filepath.IsAbs(configPath) {
			configPath = filepath.Join(absRoot, configPath)
		}
		configContent, err := os.ReadFile(configPath)
		if err != nil {
			return report{}, fmt.Errorf("read PHPStan configuration: %w", err)
		}
		configHash = fmt.Sprintf("%x", sha256.Sum256(configContent))
	}

	result := report{
		SchemaVersion: schemaVersion,
		GeneratedAt:   time.Now().UTC().Format(time.RFC3339),
		Root:          filepath.ToSlash(absRoot), Paths: reportPaths,
		PHPStanVersion: version, PHPStanConfig: phpstanConfig, PHPStanConfigSHA256: configHash,
		PHPVersion: phpVersion(absRoot), ReportManifestSHA256: reportManifestHash, IndexManifestSHA256: indexManifestHash,
		Matching:       "exact normalized path + start line + compatible identifier",
		HeadlineMetric: "F1 (harmonic mean of diagnostic precision and recall)", CrosswalkSource: sources,
	}
	for _, level := range levels {
		engine, engineResult, err := runEngine(absRoot, indexed, reportable, level, workers)
		if err != nil {
			return report{}, fmt.Errorf("level %d engine: %w", level, err)
		}
		reference, referenceFiles, err := runPHPStan(absRoot, phpstanBin, phpstanConfig, reportPaths, reportable, level)
		if err != nil {
			return report{}, fmt.Errorf("level %d PHPStan: %w", level, err)
		}
		metrics := score(level, engine, reference, crosswalk)
		// The compatibility denominator is the first-party report manifest.
		// Extra index-only dependency files must not inflate its accounting.
		metrics.FilesDiscovered = len(reportable)
		metrics.FilesAnalyzed = engineResult.FilesAnalyzed
		metrics.PHPStanFilesAnalyzed = referenceFiles
		result.Levels = append(result.Levels, metrics)
	}
	return result, nil
}

func runEngine(root string, indexed, reportable []string, level, workers int) ([]diagnostic, command.AnalyzeResult, error) {
	cacheDir, err := os.MkdirTemp("", "tusk-compat-cache-")
	if err != nil {
		return nil, command.AnalyzeResult{}, fmt.Errorf("create temporary cache: %w", err)
	}
	defer os.RemoveAll(cacheDir)

	result := command.AnalyzeFilesIncrementalScoped(indexed, reportable, &level, nil, workers, cacheDir)
	if len(result.ReadErrors) > 0 || len(result.ParseErrors) > 0 {
		return nil, result, fmt.Errorf("incomplete accounting: %d read errors, %d parse-error files", len(result.ReadErrors), len(result.ParseErrors))
	}
	reportSet := make(map[string]struct{}, len(reportable))
	for _, path := range reportable {
		reportSet[filepath.Clean(path)] = struct{}{}
	}
	diagnostics := make([]diagnostic, 0, len(result.Issues))
	for _, issue := range result.Issues {
		if _, ok := reportSet[filepath.Clean(issue.Filename)]; !ok {
			continue
		}
		diagnostics = append(diagnostics, diagnostic{Path: normalizePath(root, issue.Filename), Line: issue.Line, Code: issue.Code})
	}
	sortDiagnostics(diagnostics)
	return diagnostics, result, nil
}

func runPHPStan(root, binary, configuration string, reportPaths, reportable []string, level int) ([]diagnostic, int, error) {
	args := []string{"analyse", "--debug", "--no-progress", "--error-format=json", "--level=" + strconv.Itoa(level)}
	if configuration != "" {
		args = append(args, "--configuration="+configuration)
	}
	args = append(args, reportPaths...)
	command := exec.Command(binary, args...)
	command.Dir = root
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	if err != nil {
		var exitError *exec.ExitError
		if !errors.As(err, &exitError) || stdout.Len() == 0 {
			return nil, 0, fmt.Errorf("run: %w", err)
		}
	}
	jsonStart := phpstanJSONStart(stdout.Bytes())
	if jsonStart < 0 {
		return nil, 0, errors.New("PHPStan output did not contain a JSON report")
	}
	var decoded phpstanOutput
	if err := json.Unmarshal(stdout.Bytes()[jsonStart:], &decoded); err != nil {
		return nil, 0, fmt.Errorf("decode JSON: %w", err)
	}
	if len(decoded.Errors) > 0 {
		return nil, 0, fmt.Errorf("analysis errors: %s", strings.Join(decoded.Errors, "; "))
	}
	analyzedFiles := phpstanAnalyzedFiles(root, stdout.String()[:jsonStart]+"\n"+stderr.String())
	expectedFiles := normalizedPathSet(root, reportable)
	if missing, extra := setDifference(expectedFiles, analyzedFiles), setDifference(analyzedFiles, expectedFiles); len(missing) > 0 || len(extra) > 0 {
		return nil, 0, fmt.Errorf("file accounting mismatch: PHPStan omitted %d selected files and analyzed %d extra files (omitted sample: %s; extra sample: %s)", len(missing), len(extra), firstValue(missing), firstValue(extra))
	}

	diagnostics := make([]diagnostic, 0)
	for path, file := range decoded.Files {
		normalized := normalizePHPStanDiagnosticPath(root, path)
		if !expectedFiles[normalized] {
			return nil, 0, fmt.Errorf("diagnostic outside selected manifest: %s", normalized)
		}
		for _, message := range file.Messages {
			if message.Identifier == "" {
				return nil, 0, fmt.Errorf("diagnostic at %s:%d has no identifier", path, message.Line)
			}
			diagnostics = append(diagnostics, diagnostic{Path: normalized, Line: message.Line, Identifier: message.Identifier})
		}
	}
	sortDiagnostics(diagnostics)
	return diagnostics, len(analyzedFiles), nil
}

func score(level int, engine, reference []diagnostic, crosswalk map[int]map[string]map[string]bool) levelMetrics {
	metrics := levelMetrics{Level: level, EngineDiagnostics: len(engine), PHPStanDiagnostics: len(reference)}
	reviewedIdentifiers := reviewedIdentifiersAtLevel(crosswalk, level)
	adjacency := make([][]int, len(engine))
	for candidateIndex, candidate := range engine {
		allowed := identifiersAtLevel(crosswalk, level, candidate.Code)
		if len(allowed) == 0 {
			metrics.UnmappedEngine++
			continue
		}
		for i, expected := range reference {
			if candidate.Path == expected.Path && candidate.Line == expected.Line && allowed[expected.Identifier] {
				adjacency[candidateIndex] = append(adjacency[candidateIndex], i)
			}
		}
	}
	matches, matchedEngine, matchedReference := maximumMatches(adjacency, len(reference))
	metrics.ExactMatches = matches
	metrics.EngineOnly = len(engine) - metrics.ExactMatches
	metrics.EngineOnlyReviewed = metrics.EngineOnly - metrics.UnmappedEngine
	metrics.PHPStanOnly = len(reference) - metrics.ExactMatches
	for i, issue := range engine {
		if !matchedEngine[i] {
			metrics.EngineOnlyDetails = append(metrics.EngineOnlyDetails, issue)
		}
	}
	for i, expected := range reference {
		if matchedReference[i] {
			continue
		}
		metrics.PHPStanOnlyDetails = append(metrics.PHPStanOnlyDetails, expected)
		if reviewedIdentifiers[expected.Identifier] {
			metrics.PHPStanOnlyReviewed++
		} else {
			metrics.PHPStanOnlyUnreviewed++
		}
	}
	metrics.ReviewedEngineDiagnostics = len(engine) - metrics.UnmappedEngine
	metrics.ReviewedPHPStanDiagnostics = len(reference) - metrics.PHPStanOnlyUnreviewed
	metrics.PrecisionPct = percentage(metrics.ExactMatches, len(engine))
	metrics.RecallPct = percentage(metrics.ExactMatches, len(reference))
	metrics.CompatibilityPct = f1(metrics.ExactMatches, len(engine), len(reference))
	metrics.ReviewedPrecisionPct = percentage(metrics.ExactMatches, metrics.ReviewedEngineDiagnostics)
	metrics.ReviewedRecallPct = percentage(metrics.ExactMatches, metrics.ReviewedPHPStanDiagnostics)
	metrics.ReviewedCompatibilityPct = f1(metrics.ExactMatches, metrics.ReviewedEngineDiagnostics, metrics.ReviewedPHPStanDiagnostics)
	return metrics
}

func fileManifestSHA256(root string, paths []string) (string, error) {
	ordered := append([]string(nil), paths...)
	sort.Strings(ordered)
	h := sha256.New()
	for _, path := range ordered {
		content, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		relative := normalizePath(root, path)
		fileHash := sha256.Sum256(content)
		_, _ = h.Write([]byte(relative))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(fmt.Sprintf("%x", fileHash)))
		_, _ = h.Write([]byte{'\n'})
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func loadCrosswalk(pattern string) (map[int]map[string]map[string]bool, []crosswalkSource, error) {
	paths, err := expandCrosswalkGlob(pattern)
	if err != nil {
		return nil, nil, err
	}
	if len(paths) == 0 {
		return nil, nil, fmt.Errorf("crosswalk glob %q matched no manifests", pattern)
	}
	sort.Strings(paths)
	result := make(map[int]map[string]map[string]bool)
	sources := make([]crosswalkSource, 0, len(paths))
	for _, path := range paths {
		content, err := os.ReadFile(path)
		if err != nil {
			return nil, nil, err
		}
		var manifest fixtureManifest
		decoder := json.NewDecoder(bytes.NewReader(content))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&manifest); err != nil {
			return nil, nil, fmt.Errorf("decode %s: %w", path, err)
		}
		if manifest.SchemaVersion != schemaVersion || manifest.Reference.Tool != "PHPStan" || manifest.Reference.Version == "" || manifest.Reference.Configuration == "" {
			return nil, nil, fmt.Errorf("unsupported crosswalk manifest %s", path)
		}
		level := manifest.Reference.Level
		if level < 0 || level > 10 {
			return nil, nil, fmt.Errorf("crosswalk manifest %s has invalid PHPStan level %d", path, level)
		}
		if result[level] == nil {
			result[level] = make(map[string]map[string]bool)
		}
		for _, fixture := range manifest.Cases {
			if fixture.CrosswalkPairs != nil {
				if err := differentialfixture.ValidateCrosswalkPairs(fixture.CrosswalkPairs, fixture.EngineCodes, fixture.PHPStanIdentifiers); err != nil {
					return nil, nil, fmt.Errorf("crosswalk manifest %s case %q: %w", path, fixture.ID, err)
				}
				for _, pair := range fixture.CrosswalkPairs {
					addCrosswalkPair(result[level], pair.EngineCode, pair.PHPStanIdentifier)
				}
				continue
			}
			for _, code := range fixture.EngineCodes {
				if code == "" {
					continue
				}
				for _, identifier := range fixture.PHPStanIdentifiers {
					if identifier == "" {
						continue
					}
					addCrosswalkPair(result[level], code, identifier)
				}
			}
		}
		sources = append(sources, crosswalkSource{Path: filepath.ToSlash(path), SHA256: fmt.Sprintf("%x", sha256.Sum256(content)), Version: manifest.Reference.Version})
	}
	return result, sources, nil
}

func addCrosswalkPair(pairs map[string]map[string]bool, code, identifier string) {
	if pairs[code] == nil {
		pairs[code] = make(map[string]bool)
	}
	pairs[code][identifier] = true
}

func collectPHPFiles(paths []string) ([]string, error) {
	seen := make(map[string]struct{})
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			if strings.EqualFold(filepath.Ext(path), ".php") {
				seen[filepath.Clean(path)] = struct{}{}
			}
			continue
		}
		if err := filepath.WalkDir(path, func(candidate string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() && candidate != path && (entry.Name() == ".git" || entry.Name() == ".cache") {
				return filepath.SkipDir
			}
			if !entry.IsDir() && strings.EqualFold(filepath.Ext(candidate), ".php") {
				seen[filepath.Clean(candidate)] = struct{}{}
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	files := make([]string, 0, len(seen))
	for path := range seen {
		files = append(files, path)
	}
	sort.Strings(files)
	return files, nil
}

func parseLevels(value string) ([]int, error) {
	seen := make(map[int]bool)
	var levels []int
	for _, part := range splitList(value) {
		level, err := strconv.Atoi(part)
		if err != nil || level < 0 || level > 10 {
			return nil, fmt.Errorf("invalid level %q", part)
		}
		if !seen[level] {
			seen[level] = true
			levels = append(levels, level)
		}
	}
	if len(levels) == 0 {
		return nil, errors.New("at least one level is required")
	}
	sort.Ints(levels)
	return levels, nil
}

func phpstanVersion(root, binary string) (string, error) {
	command := exec.Command(binary, "--version")
	command.Dir = root
	output, err := command.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s --version: %w: %s", binary, err, strings.TrimSpace(string(output)))
	}
	return strings.TrimSpace(string(output)), nil
}

func phpstanMajorVersion(version string) (int, bool) {
	matches := phpstanVersionPattern.FindStringSubmatch(version)
	if len(matches) != 4 {
		return 0, false
	}
	major, err := strconv.Atoi(matches[2])
	if err != nil {
		return 0, false
	}
	return major, true
}

func resolveExecutable(root, binary string) string {
	if filepath.IsAbs(binary) || !strings.ContainsRune(binary, filepath.Separator) {
		return binary
	}
	return filepath.Join(root, binary)
}

func expandCrosswalkGlob(pattern string) ([]string, error) {
	paths, err := filepath.Glob(pattern)
	if err != nil {
		return nil, err
	}
	if len(paths) > 0 || filepath.IsAbs(pattern) {
		return paths, nil
	}
	if root := moduleRoot("."); root != "" {
		rooted, rootErr := filepath.Glob(filepath.Join(root, pattern))
		if rootErr != nil {
			return nil, rootErr
		}
		if len(rooted) > 0 {
			return rooted, nil
		}
	}
	return paths, nil
}

func moduleRoot(start string) string {
	dir, err := filepath.Abs(start)
	if err != nil {
		return ""
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func phpVersion(root string) string {
	command := exec.Command("php", "-v")
	command.Dir = root
	output, err := command.Output()
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(output)), "\n")
	return strings.TrimSpace(line)
}

func reviewedIdentifiersAtLevel(crosswalk map[int]map[string]map[string]bool, level int) map[string]bool {
	result := make(map[string]bool)
	for reviewedLevel, codes := range crosswalk {
		if reviewedLevel > level {
			continue
		}
		for _, identifiers := range codes {
			for identifier := range identifiers {
				if identifier != "" {
					result[identifier] = true
				}
			}
		}
	}
	return result
}

func identifiersAtLevel(crosswalk map[int]map[string]map[string]bool, level int, code string) map[string]bool {
	result := make(map[string]bool)
	for reviewedLevel, codes := range crosswalk {
		if reviewedLevel > level {
			continue
		}
		for identifier := range codes[code] {
			result[identifier] = true
		}
	}
	return result
}

func maximumMatches(adjacency [][]int, referenceCount int) (int, []bool, []bool) {
	matchedEngine := make([]int, referenceCount)
	for i := range matchedEngine {
		matchedEngine[i] = -1
	}
	matches := 0
	for engineIndex := range adjacency {
		seen := make([]bool, referenceCount)
		var augment func(int) bool
		augment = func(candidate int) bool {
			for _, referenceIndex := range adjacency[candidate] {
				if seen[referenceIndex] {
					continue
				}
				seen[referenceIndex] = true
				if matchedEngine[referenceIndex] == -1 || augment(matchedEngine[referenceIndex]) {
					matchedEngine[referenceIndex] = candidate
					return true
				}
			}
			return false
		}
		if augment(engineIndex) {
			matches++
		}
	}
	matchedReference := make([]bool, referenceCount)
	matchedEngineCandidates := make([]bool, len(adjacency))
	for i, engineIndex := range matchedEngine {
		matchedReference[i] = engineIndex != -1
		if engineIndex != -1 {
			matchedEngineCandidates[engineIndex] = true
		}
	}
	return matches, matchedEngineCandidates, matchedReference
}

func phpstanAnalyzedFiles(root, debugOutput string) map[string]bool {
	result := make(map[string]bool)
	for line := range strings.SplitSeq(debugOutput, "\n") {
		path := strings.TrimSpace(line)
		if !strings.EqualFold(filepath.Ext(path), ".php") {
			continue
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			result[normalizePath(root, path)] = true
		}
	}
	return result
}

func phpstanJSONStart(output []byte) int {
	const marker = "{\"totals\":"
	if bytes.HasPrefix(output, []byte(marker)) {
		return 0
	}
	index := bytes.LastIndex(output, []byte("\n"+marker))
	if index < 0 {
		return -1
	}
	return index + 1
}

func normalizedPathSet(root string, paths []string) map[string]bool {
	result := make(map[string]bool, len(paths))
	for _, path := range paths {
		result[normalizePath(root, path)] = true
	}
	return result
}

func setDifference(left, right map[string]bool) []string {
	var result []string
	for value := range left {
		if !right[value] {
			result = append(result, value)
		}
	}
	sort.Strings(result)
	return result
}

func firstValue(values []string) string {
	if len(values) == 0 {
		return "none"
	}
	return values[0]
}

func printReport(out io.Writer, result report) {
	fmt.Fprintf(out, "PHPStan compatibility (%s)\n", result.PHPStanVersion)
	if result.PHPVersion != "" {
		fmt.Fprintf(out, "PHP: %s\n", result.PHPVersion)
	}
	fmt.Fprintln(out, "Compatibility is F1 over exact path + line + identifier matches.")
	for _, level := range result.Levels {
		fmt.Fprintf(out, "Level %d: %.2f%% PHPStan compatible (precision %.2f%%, recall %.2f%%, exact %d, engine-only %d, PHPStan-only %d, unmapped %d, PHPStan-unreviewed %d; reviewed F1 %.2f%%)\n", level.Level, level.CompatibilityPct, level.PrecisionPct, level.RecallPct, level.ExactMatches, level.EngineOnly, level.PHPStanOnly, level.UnmappedEngine, level.PHPStanOnlyUnreviewed, level.ReviewedCompatibilityPct)
	}
}

func f1(matches, engineCount, referenceCount int) float64 {
	if engineCount+referenceCount == 0 {
		return 100
	}
	return round(float64(2*matches) * 100 / float64(engineCount+referenceCount))
}

func splitList(value string) []string {
	var result []string
	for part := range strings.SplitSeq(value, ",") {
		if part = strings.TrimSpace(part); part != "" {
			result = append(result, part)
		}
	}
	return result
}

func absPaths(root string, paths []string) []string {
	result := make([]string, 0, len(paths))
	for _, path := range paths {
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		result = append(result, filepath.Clean(path))
	}
	return result
}

func normalizePath(root, path string) string {
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	rel, err := filepath.Rel(root, filepath.Clean(path))
	if err != nil {
		return filepath.ToSlash(filepath.Clean(path))
	}
	return filepath.ToSlash(rel)
}

func normalizePHPStanDiagnosticPath(root, path string) string {
	// PHPStan appends trait context to the diagnostic's source filename, for
	// example "Trait.php (in context of class Example)". The diagnostic still
	// belongs to the selected trait file for corpus accounting and matching.
	if contextStart := strings.LastIndex(path, " (in context of class "); contextStart > 0 && strings.HasSuffix(path, ")") {
		path = path[:contextStart]
	}
	return normalizePath(root, path)
}

func sortDiagnostics(values []diagnostic) {
	sort.Slice(values, func(i, j int) bool {
		if values[i].Path != values[j].Path {
			return values[i].Path < values[j].Path
		}
		if values[i].Line != values[j].Line {
			return values[i].Line < values[j].Line
		}
		if values[i].Code != values[j].Code {
			return values[i].Code < values[j].Code
		}
		return values[i].Identifier < values[j].Identifier
	})
}

func percentage(numerator, denominator int) float64 {
	if denominator == 0 {
		if numerator == 0 {
			return 100
		}
		return 0
	}
	return round(float64(numerator) * 100 / float64(denominator))
}

func round(value float64) float64 {
	parsed, _ := strconv.ParseFloat(fmt.Sprintf("%.2f", value), 64)
	return parsed
}
