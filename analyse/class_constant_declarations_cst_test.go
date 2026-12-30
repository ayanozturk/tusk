package analyse

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
)

func reservedClassConstantCase(name string, lines ...int) declarationCase {
	out := declarationCase{name: name}
	for _, line := range lines {
		out.want = append(out.want, declarationFinding{Line: line, Message: reservedClassConstantMessage})
	}
	return out
}

func TestReservedClassConstantNameRule(t *testing.T) {
	testDeclarationEngine(t, []declarationCase{
		reservedClassConstantCase("class-constant-reserved-name", 4, 5, 7, 10, 11, 12),
		reservedClassConstantCase("class-constant-reserved-name-clean"),
		// Consumer-scoped trait diagnostics must not be faked as one
		// standalone finding from this file's const declarations.
		reservedClassConstantCase("class-constant-reserved-name-used-trait"),
	}, func(i AnalysisIssue) bool {
		return i.Code == level0ClassModelCode && i.Message == reservedClassConstantMessage
	})
}

func TestReservedClassConstantNameReference(t *testing.T) {
	testDeclarationReference(t, "classConstant.class", []declarationCase{
		reservedClassConstantCase("class-constant-reserved-name", 4, 5, 7, 10, 11, 12),
		reservedClassConstantCase("class-constant-reserved-name-clean"),
		reservedClassConstantCase("class-constant-reserved-name-used-trait", 3, 3),
	})
}

func BenchmarkReservedClassConstantNameClean(b *testing.B) {
	src := []byte("<?php class Holder { const First = 0, " + strings.Repeat("Other = ['word' => self::class], ", 64) + "Last = 1; }")
	parsed := syntax.Parse(src)
	decl := benchmarkDeclarationNode(b, parsed, syntax.KindClassConstDecl)
	b.Run("Lower", func(b *testing.B) {
		b.ReportAllocs()
		var issues []AnalysisIssue
		for b.Loop() {
			appendLoweredReservedConstantIssues(decl, parsed.File, &issues)
		}
		if len(issues) != 0 {
			b.Fatal(issues)
		}
	})
	b.Run("CST", func(b *testing.B) {
		b.ReportAllocs()
		var issues []AnalysisIssue
		for b.Loop() {
			appendClassConstantNames("bench.php", decl, syntaxChildRef{}, false, "", &issues)
		}
		if len(issues) != 0 {
			b.Fatal(issues)
		}
	})
}

func benchmarkDeclarationNode(b *testing.B, parsed *syntax.ParseResult, kind syntax.Kind) *syntax.RedNode {
	b.Helper()
	var decl *syntax.RedNode
	syntax.Walk(parsed.File.Root, func(n *syntax.RedNode) bool {
		if n.Kind() == kind {
			decl = &syntax.RedNode{File: n.File, Green: n.Green, Offset: n.Offset}
			return false
		}
		return true
	})
	if decl == nil || len(parsed.Diagnostics) != 0 {
		b.Fatalf("bad fixture: %v", parsed.Diagnostics)
	}
	return decl
}

func appendLoweredReservedConstantIssues(decl *syntax.RedNode, file *syntax.File, issues *[]AnalysisIssue) {
	for _, c := range syntax.LowerClassConstDeclNode(decl, file) {
		constant, ok := c.(*ast.ConstantNode)
		if ok && strings.EqualFold(constant.Name, "class") {
			*issues = append(*issues, issueSpan("bench.php", constant, level0ClassModelCode, reservedClassConstantMessage))
		}
	}
}

var finalPrivateDeclarationCases = []declarationCase{
	{"class-constant-final-private", []declarationFinding{
		{4, finalPrivateConstantMessage("Visibility\\Box", "A")},
		{4, finalPrivateConstantMessage("Visibility\\Box", "B")},
		{9, finalPrivateConstantMessage("Visibility\\Box", "Another")},
		{12, finalPrivateConstantMessage("Visibility\\Header", "D")},
		{13, finalPrivateConstantMessage("Visibility\\State", "E1")},
	}},
	{"class-constant-final-private-clean", nil},
}

func TestFinalPrivateClassConstantRule(t *testing.T) {
	cases := append(append([]declarationCase(nil), finalPrivateDeclarationCases...), declarationCase{name: "class-constant-final-private-used-trait"})
	testDeclarationEngine(t, cases, func(i AnalysisIssue) bool {
		return i.Code == level0ClassModelCode && strings.HasSuffix(i.Message, finalPrivateConstantSuffix)
	})
}

func TestFinalPrivateClassConstantReference(t *testing.T) {
	cases := append(append([]declarationCase(nil), finalPrivateDeclarationCases...), declarationCase{"class-constant-final-private-used-trait", []declarationFinding{
		{3, finalPrivateConstantMessage("TraitCases\\Alpha", "T")},
		{3, finalPrivateConstantMessage("TraitCases\\Beta", "T")},
	}})
	testDeclarationReference(t, "classConstant.finalPrivate", cases)
}

func BenchmarkFinalPrivateClassConstantClean(b *testing.B) {
	decl, class, groups, ctx := benchmarkFinalPrivateConstantFixture(b)
	b.Run("Before", func(b *testing.B) {
		b.ReportAllocs()
		var issues []AnalysisIssue
		for b.Loop() {
			for i := range groups {
				appendClassConstantNames("bench.php", &groups[i], syntaxChildRef{}, false, "", &issues)
			}
			appendBaselineFinalPrivateConstantIssues(b, class, ctx, &issues)
		}
		if len(issues) != 0 {
			b.Fatal(issues)
		}
	})
	b.Run("After", func(b *testing.B) {
		b.ReportAllocs()
		var issues []AnalysisIssue
		for b.Loop() {
			appendClassConstantDeclarationIssues("bench.php", decl, FileTypeContext{}, &issues)
			checkClassConstantLegality("bench.php", "Bench", class, ctx, true, &issues)
		}
		if len(issues) != 0 {
			b.Fatal(issues)
		}
	})
}

func benchmarkFinalPrivateConstantFixture(b *testing.B) (*syntax.RedNode, *ast.ClassNode, []syntax.RedNode, *AnalysisContext) {
	b.Helper()
	var source strings.Builder
	source.WriteString("<?php class Bench {\n")
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&source, "final protected const int C%d = 1 + 2; private const int D%d = 3;\n", i, i)
	}
	source.WriteString("}")
	parsed := syntax.Parse([]byte(source.String()))
	decl := benchmarkDeclarationNode(b, parsed, syntax.KindClassDecl)
	class := syntax.LowerClassLikeContextNode(decl, parsed.File)
	ctx := &AnalysisContext{Resolver: BuildProjectIndex(map[string][]ast.Node{"bench.php": {class}})}
	groups := make([]syntax.RedNode, 0, len(class.Constants))
	syntax.Walk(decl, func(n *syntax.RedNode) bool {
		if n.Kind() == syntax.KindClassConstDecl {
			groups = append(groups, syntax.RedNode{File: n.File, Green: n.Green, Offset: n.Offset})
			return false
		}
		return true
	})
	return decl, class, groups, ctx
}

// Lowering/group discovery is deliberately not timed: they were already
// available in the analysis pipeline before the root-class optimisation.
func appendBaselineFinalPrivateConstantIssues(b *testing.B, class *ast.ClassNode, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	for _, c := range class.Constants {
		item, ok := c.(*ast.ConstantNode)
		if !ok {
			continue
		}
		if hasModifier(item.Modifiers, "final") && item.Modifiers.Visibility() == "private" {
			*issues = append(*issues, issueSpan("bench.php", item, level0ClassModelCode, finalPrivateConstantMessage("Bench", item.Name)))
		}
		if _, ok := finalConstantInAncestors(ctx.Resolver, "Bench", item.Name); ok {
			b.Fatal("unexpected ancestor")
		}
	}
}
