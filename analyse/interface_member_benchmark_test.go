package analyse

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/syntax"
)

func BenchmarkInterfaceNamedMemberChecks(b *testing.B) {
	var source strings.Builder
	source.WriteString("<?php interface Contract {\n")
	for i := range 80 {
		fmt.Fprintf(&source, "public function method%d(int $value): void;\n", i)
	}
	source.WriteString("}")
	parsed := syntax.Parse([]byte(source.String()))
	owner := benchmarkDeclarationNode(b, parsed, syntax.KindInterfaceDecl)
	ctx := &AnalysisContext{Resolver: BuildProjectIndex(nil)}
	b.ReportAllocs()
	for b.Loop() {
		var issues []AnalysisIssue
		appendInterfaceClassModelFromCST("bench.php", owner, FileTypeContext{}, ctx, &issues, false)
		appendDuplicateNamedMembers("bench.php", owner, "", &issues)
		if len(issues) != 0 {
			b.Fatal(issues)
		}
	}
}
