package syntax

import (
	"strings"
	"testing"
	"time"

	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/token"
)

func TestKeywordMemberNamesAfterArrow(t *testing.T) {
	// WordPress-style contextual keywords used as property names after ->.
	// Lexer still emits keyword kinds; parser must accept them as members.
	keywords := []string{
		"extends", "implements", "trait", "insteadof", "type",
		"match", "list", "class", "function", "namespace",
	}
	var b strings.Builder
	b.WriteString("<?php\n")
	for _, kw := range keywords {
		b.WriteString("$o->")
		b.WriteString(kw)
		b.WriteString(";\n")
	}
	src := b.String()
	res := Parse([]byte(src))
	got := Print(res.File.Root)
	if got != src {
		t.Fatalf("identity\nwant %q\ngot  %q", src, got)
	}
	counts := countKinds(res.File.Root, KindMemberAccessExpr, KindTraitDecl)
	if counts[KindMemberAccessExpr] != len(keywords) {
		t.Fatalf("expected %d MemberAccessExpr, got %d", len(keywords), counts[KindMemberAccessExpr])
	}
	if counts[KindTraitDecl] != 0 {
		t.Fatal("trait keyword after -> must not start a TraitDecl")
	}
	for _, d := range res.Diagnostics {
		if strings.Contains(d.Message, "expected T_LPAREN") ||
			strings.Contains(d.Message, "expected T_LBRACE") ||
			strings.Contains(d.Message, "expected T_RBRACE") {
			t.Fatalf("unexpected recovery diagnostic: %s", d.Message)
		}
	}
}

func TestNamedArgMatchKeyword(t *testing.T) {
	src := "<?php f(match: false);\n"
	done := make(chan struct{})
	var res *ParseResult
	go func() {
		res = Parse([]byte(src))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Parse hung on named arg match: false (match recovery loop)")
	}
	got := Print(res.File.Root)
	if got != src {
		t.Fatalf("identity\nwant %q\ngot  %q", src, got)
	}
	counts := countKinds(res.File.Root, KindNamedArg, KindMatchExpr)
	if counts[KindNamedArg] != 1 {
		t.Fatalf("expected KindNamedArg for match: false, tree kinds NamedArg=%d MatchExpr=%d",
			counts[KindNamedArg], counts[KindMatchExpr])
	}
	if counts[KindMatchExpr] != 0 {
		t.Fatal("match: as named arg must not parse as MatchExpr")
	}
}

func TestMultilineAttributeGroupTrailingComma(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "trailing comma",
			src:  "<?php\n#[\n    Route('/x'),\n    IsGranted('ROLE_USER'),\n]\nclass Example {}\n",
		},
		{
			name: "without trailing comma",
			src:  "<?php\n#[\n    Route('/x'),\n    IsGranted('ROLE_USER')\n]\nclass Example {}\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := Parse([]byte(tc.src))
			if got := Print(res.File.Root); got != tc.src {
				t.Fatalf("identity\nwant %q\ngot  %q", tc.src, got)
			}
			if len(res.Diagnostics) != 0 {
				t.Fatalf("unexpected parse diagnostics: %#v", res.Diagnostics)
			}
		})
	}
}

func TestNamedArgOtherContextualKeywords(t *testing.T) {
	src := "<?php f(class: 1, list: 2, fn: 3, in: 4);\n"
	res := Parse([]byte(src))
	got := Print(res.File.Root)
	if got != src {
		t.Fatalf("identity\nwant %q\ngot  %q", src, got)
	}
	counts := countKinds(res.File.Root, KindNamedArg)
	if counts[KindNamedArg] != 4 {
		t.Fatalf("expected 4 NamedArg, got %d", counts[KindNamedArg])
	}
	nodes := LowerFile(res.File.Root, res.File)
	stmt, ok := nodes[0].(*ast.ExpressionStmt)
	if !ok || stmt.Expr == nil {
		t.Fatalf("expected expression statement, got %#v", nodes[0])
	}
	call, ok := stmt.Expr.(*ast.FunctionCallNode)
	if !ok || len(call.Args) != 4 {
		t.Fatalf("expected four call arguments, got %#v", stmt.Expr)
	}
	for i, want := range []string{"class", "list", "fn", "in"} {
		arg, ok := call.Args[i].(*ast.NamedArgumentNode)
		if !ok || arg.Name != want {
			t.Fatalf("argument %d: want named %q, got %#v", i, want, call.Args[i])
		}
	}
}

func TestEmptyKeywordMethodDeclarationAndCall(t *testing.T) {
	src := "<?php class Result { public static function empty(): self {} } Result::empty();\n"
	res := Parse([]byte(src))
	if got := Print(res.File.Root); got != src {
		t.Fatalf("identity\nwant %q\ngot  %q", src, got)
	}
	if len(res.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %#v", res.Diagnostics)
	}
	nodes := LowerFile(res.File.Root, res.File)
	if len(nodes) != 2 {
		t.Fatalf("expected class and call statement, got %d nodes", len(nodes))
	}
	class, ok := nodes[0].(*ast.ClassNode)
	if !ok || len(class.Methods) != 1 {
		t.Fatalf("expected one class method, got %#v", nodes[0])
	}
	method, ok := class.Methods[0].(*ast.FunctionNode)
	if !ok || method.Name != "empty" {
		t.Fatalf("expected method name empty, got %#v", class.Methods[0])
	}
}

func TestSwitchCaseNestedBraceBody(t *testing.T) {
	// ManifestSerializer-style: case body opens a block; its } must not close switch.
	src := "<?php\nswitch ($x) {\ncase 1: { echo 1; }\ncase 2: echo 2;\ndefault: echo 0;\n}\n"
	res := Parse([]byte(src))
	got := Print(res.File.Root)
	if got != src {
		t.Fatalf("identity\nwant %q\ngot  %q", src, got)
	}
	counts := countKinds(res.File.Root, KindSwitchStmt, KindCaseClause, KindDefaultClause)
	if counts[KindSwitchStmt] != 1 {
		t.Fatalf("expected 1 SwitchStmt, got %d", counts[KindSwitchStmt])
	}
	if counts[KindCaseClause] != 2 {
		t.Fatalf("expected 2 CaseClause inside switch, got %d", counts[KindCaseClause])
	}
	if counts[KindDefaultClause] != 1 {
		t.Fatalf("expected 1 DefaultClause inside switch, got %d", counts[KindDefaultClause])
	}
}

func TestMatchExprRecoveryProgress(t *testing.T) {
	// Malformed match must terminate; progress guard bumps stuck arms.
	src := "<?php match $x { : };"
	done := make(chan struct{})
	var res *ParseResult
	go func() {
		res = Parse([]byte(src))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Parse hung on malformed match (no progress guard)")
	}
	if res == nil || res.File == nil {
		t.Fatal("Parse returned no result for malformed match")
	}
	if got := Print(res.File.Root); got != src {
		t.Fatalf("malformed match recovery lost source identity\nwant %q\ngot  %q", src, got)
	}
	if len(res.Diagnostics) == 0 {
		t.Fatal("expected diagnostics for malformed match")
	}
}

func TestInterfaceNamespaceSegmentRoundTrip(t *testing.T) {
	cases := []string{
		"<?php\nuse App\\Module\\Interface\\Foo;\n",
		"<?php\nnamespace App\\Module\\Interface;\n",
		"<?php\nnew \\Vendor\\Pkg\\Class\\Trait\\Interface\\Service();\n",
	}
	for _, src := range cases {
		res := Parse([]byte(src))
		got := Print(res.File.Root)
		if got != src {
			t.Fatalf("identity for %q\nwant %q\ngot  %q", src, src, got)
		}
		for _, d := range res.Diagnostics {
			if strings.Contains(d.Message, "expected name part after") || strings.Contains(d.Message, "Parser.ExpectedToken") {
				t.Fatalf("unexpected diagnostic for %q: %s", src, d.Message)
			}
		}
	}
}

func TestIsContextualIdent(t *testing.T) {
	cases := []struct {
		tt   token.TokenType
		lit  string
		want bool
	}{
		{token.T_STRING, "foo", true},
		{token.T_EXTENDS, "extends", true},
		{token.T_IMPLEMENTS, "implements", true},
		{token.T_TRAIT, "trait", true},
		{token.T_INSTEADOF, "insteadof", true},
		{token.T_MATCH, "match", true},
		{token.T_EMPTY, "empty", true},
		{token.T_CLASS, "class", true},
		{token.T_INTERFACE, "Interface", true},
		{token.T_LPAREN, "(", false},
		{token.T_COLON, ":", false},
		{token.T_VARIABLE, "$x", false},
		{token.T_EXTENDS, "", false},
	}
	for _, tc := range cases {
		if got := isContextualIdent(tc.tt, tc.lit); got != tc.want {
			t.Fatalf("isContextualIdent(%v, %q)=%v want %v", tc.tt, tc.lit, got, tc.want)
		}
	}
}

func TestContextualKeywordTypeAnnotations(t *testing.T) {
	src := `<?php
namespace RG\Account\Balance;

enum Status {
    case Active;
}

class ReadService {
    private Enum\Type $balanceType;
    private \GlobalDep $globalDep;
    public readonly \GlobalDep $readonlyGlobal;
    private null|string $nullable;

    public function getBalanceByAccountsAndType(
        MemberEntityInterface $memberEntity,
        RG_Generic_I18N $locale,
        array $accounts,
        Enum\Type $balanceType
    ): ?RG_Generic_Currency {
        Enum\Type::init();
        Enum::init();
        try {
            return null;
        } catch (Enum\MyException $e) {
            return null;
        }
    }

    public function otherTypes(
        Enum $e,
        namespace\Type $rel,
        Array\Collection $arr,
        String\Helper $str,
        Readonly\Value $ro,
        public Enum\Type $promoted
    ): void {}
}
`
	res := Parse([]byte(src))
	if got := Print(res.File.Root); got != src {
		t.Fatalf("identity mismatch\nwant:\n%s\ngot:\n%s", src, got)
	}
	if len(res.Diagnostics) != 0 {
		t.Fatalf("unexpected parse diagnostics: %#v", res.Diagnostics)
	}
	counts := countKinds(res.File.Root, KindEnumDecl)
	if counts[KindEnumDecl] != 1 {
		t.Fatalf("expected 1 EnumDecl, got %d", counts[KindEnumDecl])
	}

	nodes := LowerFile(res.File.Root, res.File)
	var class *ast.ClassNode
	for _, stmt := range nodes {
		if c, ok := stmt.(*ast.ClassNode); ok && c.Name == "ReadService" {
			class = c
			break
		}
		if ns, ok := stmt.(*ast.NamespaceNode); ok {
			for _, inner := range ns.Body {
				if c, ok := inner.(*ast.ClassNode); ok && c.Name == "ReadService" {
					class = c
					break
				}
			}
		}
	}
	if class == nil {
		t.Fatal("ReadService class not found")
	}

	if len(class.Properties) != 4 {
		t.Fatalf("expected 4 properties, got %d", len(class.Properties))
	}
	wantProps := []struct {
		name string
		typ  string
	}{
		{"balanceType", `Enum\Type`},
		{"globalDep", `\GlobalDep`},
		{"readonlyGlobal", `\GlobalDep`},
		{"nullable", "null|string"},
	}
	for i, want := range wantProps {
		prop, ok := class.Properties[i].(*ast.PropertyNode)
		if !ok {
			t.Fatalf("property %d: got %T", i, class.Properties[i])
		}
		if prop.Name != want.name {
			t.Fatalf("property %d name = %q, want %q", i, prop.Name, want.name)
		}
		if got := ast.TypeText(prop.TypeHint); got != want.typ {
			t.Fatalf("property %s type = %q, want %q", want.name, got, want.typ)
		}
	}

	if len(class.Methods) != 2 {
		t.Fatalf("expected 2 methods, got %d", len(class.Methods))
	}
	m0 := class.Methods[0].(*ast.FunctionNode)
	if len(m0.Params) != 4 {
		t.Fatalf("getBalanceByAccountsAndType params = %d, want 4", len(m0.Params))
	}
	p3 := m0.Params[3].(*ast.ParamNode)
	if p3.Name != "balanceType" || ast.TypeText(p3.TypeHint) != `Enum\Type` {
		t.Fatalf("param 3 = ($%s, %q), want ($balanceType, Enum\\Type)", p3.Name, ast.TypeText(p3.TypeHint))
	}

	m1 := class.Methods[1].(*ast.FunctionNode)
	if len(m1.Params) != 6 {
		t.Fatalf("otherTypes params = %d, want 6", len(m1.Params))
	}
	wantParams := []struct {
		name string
		typ  string
	}{
		{"e", "Enum"},
		{"rel", `namespace\Type`},
		{"arr", `Array\Collection`},
		{"str", `String\Helper`},
		{"ro", `Readonly\Value`},
		{"promoted", `Enum\Type`},
	}
	for i, want := range wantParams {
		param := m1.Params[i].(*ast.ParamNode)
		if param.Name != want.name || ast.TypeText(param.TypeHint) != want.typ {
			t.Fatalf("otherTypes param %d = ($%s, %q), want ($%s, %q)", i, param.Name, ast.TypeText(param.TypeHint), want.name, want.typ)
		}
	}
}

