package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFixPreviews(t *testing.T) {
	c := connect(t, workspace{})
	var codes list[rule]
	call(t, c, "rules", map[string]any{"fixable": true}, &codes)
	if codes.Total != 5 {
		t.Fatalf("rules %+v", codes)
	}
	for _, tc := range []struct{ code, src, want string }{
		{semicolonCode, "<?php\necho 'é'  ; echo 2 ;\n", "<?php\necho 'é'; echo 2;\n"},
		{newlineCode, "<?php\r\necho 1;", "<?php\r\necho 1;\r\n"},
		{trailingCode, "<?php\necho 1;  \necho 2;\t\n", "<?php\necho 1;\necho 2;\n"},
		{argumentCode, "<?php\nfoo(1,2);\n", "<?php\nfoo(1, 2);\n"},
		{controlCode, "<?php\nif(true) {\n    echo 1;\n}\n", "<?php\nif (true) {\n    echo 1;\n}\n"},
	} {
		var result fixResult
		call(t, c, "fix", map[string]any{"source": tc.src, "code": tc.code}, &result)
		got := tc.src
		for i := len(result.Edits) - 1; i >= 0; i-- {
			e := result.Edits[i]
			if got[e.Start:e.End] != e.Expected {
				t.Fatal(e)
			}
			got = got[:e.Start] + e.Replacement + got[e.End:]
		}
		if got != tc.want || result.After >= result.Before {
			t.Errorf("%s %q %+v", tc.code, got, result)
		}
	}
	for _, src := range []string{"<?php echo 'x ;';\n", "<?php /* test ; */\n", "<?php echo 1; ?>html ;\n", "<?php // x ;\n", "<?php\n" + strings.Repeat("echo 1 ;\n", 101)} {
		var result fixResult
		call(t, c, "fix", map[string]any{"source": src, "code": semicolonCode}, &result)
		if len(result.Edits) != 0 {
			t.Fatal(src, result)
		}
	}
	call(t, c, "fix", map[string]any{"source": "<?php echo (", "code": newlineCode}, nil)
	call(t, c, "fix", map[string]any{"source": "<?php echo 1;", "code": "unknown"}, nil)
}
func TestFixProject(t *testing.T) {
	dir := t.TempDir()
	const src = "<?php echo 1 ;\n"
	projectFile(t, dir, "a.php", src)
	c := connect(t, rooted(t, dir))
	var result fixResult
	call(t, c, "fix", map[string]any{"path": "a.php", "code": semicolonCode}, &result)
	var batch batchResult
	call(t, c, "validate_edits", map[string]any{"edits": result.Edits}, &batch)
	if data, err := os.ReadFile(filepath.Join(dir, "a.php")); err != nil || string(data) != src {
		t.Fatal("file changed")
	}
}
