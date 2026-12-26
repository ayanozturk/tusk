package helper

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/config"
)

func TestRunScanOrCommandAnalyzeAppliesPathMappings(t *testing.T) {
	root := t.TempDir()
	appFile := filepath.Join(root, "app", "app.php")
	testFile := filepath.Join(root, "tests", "DeprovisionConsumerTest.php")
	if err := os.MkdirAll(filepath.Dir(appFile), 0755); err != nil {
		t.Fatalf("mkdir app: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(testFile), 0755); err != nil {
		t.Fatalf("mkdir tests: %v", err)
	}
	if err := os.WriteFile(appFile, []byte("<?php\nreturn [];\n"), 0644); err != nil {
		t.Fatalf("write app.php: %v", err)
	}
	if err := os.WriteFile(testFile, []byte("<?php\n$a = require '/rg_core/app/app.php';\n"), 0644); err != nil {
		t.Fatalf("write test file: %v", err)
	}

	level := 0
	cfg := &config.Config{
		Path:          root,
		Extensions:    []string{"php"},
		AnalysisLevel: &level,
		PathMappings:  map[string]string{"/rg_core": root},
	}

	var out bytes.Buffer
	outcome := RunScanOrCommand(
		CliArgs{CommandName: "analyze", filePath: testFile, parallelism: 1},
		cfg,
		[]string{appFile, testFile},
		&out,
		&MemStats{},
	)
	if outcome.ExitCode != 0 || outcome.Diagnostics != 0 {
		t.Fatalf("expected clean analyze with path_mappings, got exit=%d diagnostics=%d output:\n%s",
			outcome.ExitCode, outcome.Diagnostics, out.String())
	}

	// Without mappings, the same file should flag the missing container path.
	cfg.PathMappings = nil
	out.Reset()
	outcome = RunScanOrCommand(
		CliArgs{CommandName: "analyze", filePath: testFile, parallelism: 1},
		cfg,
		[]string{appFile, testFile},
		&out,
		&MemStats{},
	)
	if outcome.ExitCode != 1 || !strings.Contains(out.String(), `Path in require() "/rg_core/app/app.php"`) {
		t.Fatalf("expected missing include diagnostic without path_mappings, got exit=%d output:\n%s",
			outcome.ExitCode, out.String())
	}
}
