package analyse

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
)

var duplicateNamedCases = []declarationCase{
	{"duplicate-class-positive", []declarationFinding{
		{5, "Cannot redeclare constant DuplicateClassRules\\Bad::KEY."},
		{8, "Cannot redeclare property DuplicateClassRules\\Bad::$value."},
		{12, "Cannot redeclare method DuplicateClassRules\\Bad::RUN()."},
		{15, "Cannot redeclare property DuplicateClassRules\\Bad::$value."},
		{16, "Cannot redeclare property DuplicateClassRules\\Bad::$promoted."},
		{17, "Cannot redeclare property DuplicateClassRules\\Bad::$promoted."},
		{23, "Cannot redeclare constant DuplicateClassRules\\BadInterface::KEY."},
		{25, "Cannot redeclare method DuplicateClassRules\\BadInterface::READ()."},
		{27, "Cannot redeclare property DuplicateClassRules\\BadInterface::$same."},
		{31, "Cannot redeclare enum case DuplicateClassRules\\BadEnum::SAME."},
		{33, "Cannot redeclare constant DuplicateClassRules\\BadEnum::SAME."},
		{35, "Cannot redeclare enum case DuplicateClassRules\\BadEnum::UNIQUE."},
		{37, "Cannot redeclare method DuplicateClassRules\\BadEnum::WORK()."},
		{40, "Cannot redeclare method DuplicateClassRules\\Nested::ONCE()."},
		{44, "Cannot redeclare constant GlobalBad::X."},
	}},
	{"duplicate-class-clean", nil},
	{"duplicate-class-after-return", []declarationFinding{{4, "Cannot redeclare method DuplicateClassLater\\Later::RUN()."}}},
}
var duplicateNamedIdentifiers = []string{"class.duplicateConstant", "class.duplicateProperty", "class.duplicateMethod", "interface.duplicateConstant", "interface.duplicateProperty", "interface.duplicateMethod", "enum.duplicateConstant", "enum.duplicateProperty", "enum.duplicateMethod", "enum.duplicateEnumCase"}

func isDuplicateNamedFinding(i AnalysisIssue) bool {
	if i.Code != level0ClassModelCode {
		return false
	}
	return strings.HasPrefix(i.Message, "Cannot redeclare constant ") || strings.HasPrefix(i.Message, "Cannot redeclare property ") || strings.HasPrefix(i.Message, "Cannot redeclare method ") || strings.HasPrefix(i.Message, "Cannot redeclare enum case ")
}
func TestDuplicateNamedDeclarationRule(t *testing.T) {
	testDeclarationEngine(t, duplicateNamedCases, isDuplicateNamedFinding)
	testDeclarationEngine(t, []declarationCase{{"duplicate-class-anonymous", nil}}, isDuplicateNamedFinding)
}
func TestDuplicateNamedDeclarationReference(t *testing.T) {
	cases := append([]declarationCase(nil), duplicateNamedCases...)
	cases = append(cases, declarationCase{"duplicate-class-anonymous", []declarationFinding{{2, "Cannot redeclare method class@anonymous/duplicate-class-anonymous.php:2::WORK()."}}})
	binary := declarationReferenceBinary(t)
	config, paths := prepareDeclarationReference(t, cases)
	for level := 0; level <= 10; level++ {
		report := runDeclarationReference(t, binary, config, paths, level)
		for i, tc := range cases {
			var got []declarationFinding
			for _, id := range duplicateNamedIdentifiers {
				got = append(got, declarationReferenceFindings(t, report, paths[i], id, level, tc.name)...)
			}
			if tc.name == "duplicate-class-anonymous" {
				normalizeDuplicateAnonymousReference(got)
			}
			equalDeclarationFindings(t, level, got, tc.want)
		}
	}
}

// This deliberately unsupported finding has a runner-dependent file path.
// Preserve its identifier, physical line, basename and method exactly.
func normalizeDuplicateAnonymousReference(got []declarationFinding) {
	for i := range got {
		if strings.HasPrefix(got[i].Message, "Cannot redeclare method class@anonymous/") && strings.HasSuffix(got[i].Message, "duplicate-class-anonymous.php:2::WORK().") {
			got[i].Message = "Cannot redeclare method class@anonymous/duplicate-class-anonymous.php:2::WORK()."
		}
	}
}

func BenchmarkDuplicateNamedMemberScan(b *testing.B) {
	var src strings.Builder
	src.WriteString("<?php class Bench {\n")
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&src, "public function read%d(int|string $id, array $data): void {}\n", i)
	}
	src.WriteString("public function read0():void {} }")
	parsed := syntax.Parse([]byte(src.String()))
	decl := benchmarkDeclarationNode(b, parsed, syntax.KindClassDecl)
	b.Run("Lower", func(b *testing.B) {
		b.ReportAllocs()
		var issues []AnalysisIssue
		for b.Loop() {
			issues = issues[:0]
			appendLoweredDuplicateBenchmarkMethods(decl, parsed.File, &issues)
		}
		if len(issues) != 1 || issues[0].Message != "Cannot redeclare method Bench::read0()." {
			b.Fatal(issues)
		}
	})
	b.Run("CST", func(b *testing.B) {
		b.ReportAllocs()
		var issues []AnalysisIssue
		for b.Loop() {
			issues = issues[:0]
			appendDuplicateNamedMembers("bench.php", decl, "", &issues)
		}
		if len(issues) != 1 || issues[0].Message != "Cannot redeclare method Bench::read0()." {
			b.Fatal(issues)
		}
	})
}

func appendLoweredDuplicateBenchmarkMethods(decl *syntax.RedNode, file *syntax.File, issues *[]AnalysisIssue) {
	class := syntax.LowerClassLikeContextNode(decl, file)
	seen := map[string]bool{}
	for _, item := range class.Methods {
		method, ok := item.(*ast.FunctionNode)
		if !ok {
			continue
		}
		key := asciiFoldMethodName(method.Name)
		if seen[key] {
			*issues = append(*issues, issueSpan("bench.php", method, level0ClassModelCode, "Cannot redeclare method Bench::"+method.Name+"()."))
		}
		seen[key] = true
	}
}
