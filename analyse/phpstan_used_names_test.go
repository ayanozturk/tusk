package analyse

import (
	"strings"
	"testing"
)

var usedNameCases = []declarationCase{
	{"used-names-declarations", []declarationFinding{
		{4, "Cannot declare class One\\hELD because the name is already in use."},
		{5, "Cannot declare interface One\\HELD because the name is already in use."},
		{6, "Cannot declare trait One\\Held because the name is already in use."},
		{7, "Cannot declare enum One\\heLd because the name is already in use."},
		{11, "Cannot declare class One\\oRIGINAL because the name is already in use."},
		{15, "Cannot declare trait One\\SHAPE because the name is already in use."},
		{16, "Cannot declare enum One\\Shape because the name is already in use."},
		{25, "Cannot declare interface oNe\\original because the name is already in use."},
		{28, "Cannot declare class oNe\\SHAPE because the name is already in use."},
	}},
	{"used-names-imports", []declarationFinding{
		{9, "Cannot use Vendor\\B as tAKEN because the name is already in use."},
		{15, "Cannot use Vendor\\More as More because the name is already in use."},
		{16, "Cannot use Vendor\\Next as EXTRATHING because the name is already in use."},
		{21, "Cannot use Vendor\\Thing as Thing because the name is already in use."},
		{24, "Cannot use Vendor\\Same as Same because the name is already in use."},
	}},
	{"used-names-file-scope", []declarationFinding{
		{6, "Cannot declare class FILESCOPE because the name is already in use."},
		{12, "Cannot declare class MODIFIER because the name is already in use."},
	}},
	{"used-names-clean", nil},
}

func TestUsedNamesRule(t *testing.T) {
	testDeclarationEngine(t, usedNameCases, func(issue AnalysisIssue) bool {
		return issue.Code == level0SymbolsCode && strings.HasSuffix(issue.Message, " because the name is already in use.")
	})
}

func TestUsedNamesRuleReference(t *testing.T) {
	binary := declarationReferenceBinary(t)
	config, paths := prepareDeclarationReference(t, usedNameCases)
	identifiers := []string{"class.nameInUse", "enum.nameInUse", "interface.nameInUse", "trait.nameInUse", "use.nameInUse"}
	for level := 0; level <= 10; level++ {
		report := runDeclarationReference(t, binary, config, paths, level)
		for i, tc := range usedNameCases {
			var got []declarationFinding
			for _, identifier := range identifiers {
				got = append(got, declarationReferenceFindings(t, report, paths[i], identifier, level, tc.name)...)
			}
			equalDeclarationFindings(t, level, got, tc.want)
		}
	}
}
