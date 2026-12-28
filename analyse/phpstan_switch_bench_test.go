package analyse

import (
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/syntax"
)

func BenchmarkPHPStanCleanSwitchTraversal(b *testing.B) {
	source := []byte("<?php\n" + strings.Repeat("switch ($value) { case 1: $value = (int) $value; break; case 2: $value = (string) $value; break; default: break; }\n", 100))
	parsed := syntax.Parse(source)
	if len(parsed.Diagnostics) != 0 {
		b.Fatal(parsed.Diagnostics)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := collectFusedFlatCSTDiagnostics("switch.php", parsed, nil)
		if len(out.language) != 0 {
			b.Fatal(out.language)
		}
	}
}
