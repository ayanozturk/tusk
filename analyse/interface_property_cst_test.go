package analyse

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/syntax"
)

var interfacePropertyCases = []declarationCase{
	{"interface-property-positive", []declarationFinding{
		{4, interfaceNonHookedProperty}, {6, interfaceNonHookedProperty}, {7, interfaceNonPublicProperty}, {8, interfaceReadonlyProperty}, {9, interfaceStaticProperty}, {10, interfaceFinalProperty}, {11, interfaceAbstractProperty}, {12, interfaceFinalHook}, {13, interfaceHookBody}, {14, interfaceHookBody}, {16, interfaceNonHookedProperty}, {17, interfaceNonHookedProperty}, {18, interfaceNonPublicProperty}, {20, interfaceHookBody}, {24, interfaceNonHookedProperty},
	}},
	{"interface-property-clean", nil},
	{"interface-property-after-return", []declarationFinding{{4, interfaceNonHookedProperty}}},
}

var interfacePropertyIdentifiers = []string{"property.nonHookedInInterface", "property.nonPublicInInterface", "property.readOnlyInInterface", "property.hookedStatic", "property.abstractInInterface", "property.finalInInterface", "property.abstractFinalHook", "property.hookBodyInInterface"}

func isInterfacePropertyFinding(i AnalysisIssue) bool {
	if i.Code != level0ClassModelCode {
		return false
	}
	switch i.Message {
	case interfaceNonHookedProperty, interfaceNonPublicProperty, interfaceReadonlyProperty, interfaceStaticProperty, interfaceAbstractProperty, interfaceFinalProperty, interfaceFinalHook, interfaceHookBody:
		return true
	}
	return false
}
func TestInterfacePropertyRule(t *testing.T) {
	testDeclarationEngine(t, interfacePropertyCases, isInterfacePropertyFinding)
}
func TestInterfacePropertyReference(t *testing.T) {
	binary := declarationReferenceBinary(t)
	config, paths := prepareDeclarationReference(t, interfacePropertyCases)
	for level := 0; level <= 10; level++ {
		report := runDeclarationReference(t, binary, config, paths, level)
		for i, tc := range interfacePropertyCases {
			var got []declarationFinding
			for _, id := range interfacePropertyIdentifiers {
				got = append(got, declarationReferenceFindings(t, report, paths[i], id, level, tc.name)...)
			}
			equalDeclarationFindings(t, level, got, tc.want)
		}
	}
}

// Compare identical direct-member findings to a generic recursive member
// traversal; property declarations are never inside interface methods.
func BenchmarkInterfacePropertyMemberScan(b *testing.B) {
	var source strings.Builder
	source.WriteString("<?php interface Contract {\n")
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&source, "public function method%d(array $data,int|string $value): bool;\n", i)
	}
	source.WriteString("public int $plain; public int $good { get; } }")
	parsed := syntax.Parse([]byte(source.String()))
	decl := benchmarkDeclarationNode(b, parsed, syntax.KindInterfaceDecl)
	b.Run("Recursive", func(b *testing.B) {
		b.ReportAllocs()
		var issues []AnalysisIssue
		for b.Loop() {
			issues = issues[:0]
			appendRecursiveInterfacePropertyBenchmarkIssues(decl, parsed.File, &issues)
		}
		if len(issues) != 1 || issues[0].Message != interfaceNonHookedProperty {
			b.Fatal(issues)
		}
	})
	b.Run("Members", func(b *testing.B) {
		b.ReportAllocs()
		var issues []AnalysisIssue
		for b.Loop() {
			issues = issues[:0]
			appendInterfacePropertyIssues("bench.php", decl, &issues)
		}
		if len(issues) != 1 || issues[0].Message != interfaceNonHookedProperty {
			b.Fatal(issues)
		}
	})
}

func appendRecursiveInterfacePropertyBenchmarkIssues(decl *syntax.RedNode, file *syntax.File, issues *[]AnalysisIssue) {
	syntax.Walk(decl, func(n *syntax.RedNode) bool {
		if n.Kind() == syntax.KindPropertyDecl {
			if message := interfacePropertyViolation(n.Green); message != "" {
				appendInterfacePropertyItems("bench.php", file, n.Green, n.Offset, message, issues)
			}
		}
		return true
	})
}
