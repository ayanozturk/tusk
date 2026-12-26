package lexer

import (
	"github.com/ayanozturk/tusk/token"
	"testing"
)

const expectedStringTokenMsg = "expected string token, got %v"

func TestLexerNextTokenBasic(t *testing.T) {
	input := `<?php $var = 123 + 456.78; // comment\n /* block */ '\\' "str" ?>`
	lex := New(input)
	// Print first few tokens for debugging
	tokens := []token.Token{}
	for i := 0; i < 5; i++ {
		tokens = append(tokens, lex.NextToken())
	}
	for i, tok := range tokens {
		t.Logf("token %d: type=%v, literal=%q", i, tok.Type, tok.Literal)
	}
	// Adjust test to match actual output after running
}

func TestLexerObjectOperator(t *testing.T) {
	lex := New("->")
	tok := lex.NextToken()
	if tok.Type != token.T_OBJECT_OPERATOR {
		t.Errorf("expected T_OBJECT_OPERATOR, got %v", tok.Type)
	}
}

func TestLookupKeywordCaseInsensitiveZeroAlloc(t *testing.T) {
	cases := []struct {
		ident string
		want  token.TokenType
	}{
		{"if", token.T_IF},
		{"IF", token.T_IF},
		{"Function", token.T_FUNCTION},
		{"REQUIRE_ONCE", token.T_REQUIRE_ONCE},
		{"a", token.T_STRING},
		{"SomeVeryLongClassName", token.T_STRING},
		{"UserService", token.T_STRING},
		{"café", token.T_STRING},
	}
	for _, tc := range cases {
		tok := LookupKeyword(tc.ident, token.Position{})
		if tok.Type != tc.want || tok.Literal != tc.ident {
			t.Fatalf("LookupKeyword(%q) = (%v, %q), want (%v, %q)", tc.ident, tok.Type, tok.Literal, tc.want, tc.ident)
		}
	}
	allocs := testing.AllocsPerRun(100, func() {
		if LookupKeyword("Function", token.Position{}).Type != token.T_FUNCTION {
			t.Fatal("expected T_FUNCTION")
		}
		if LookupKeyword("UserService", token.Position{}).Type != token.T_STRING {
			t.Fatal("expected T_STRING")
		}
	})
	if allocs != 0 {
		t.Fatalf("expected 0 allocs for LookupKeyword, got %v", allocs)
	}
}

func TestLexerDocComment(t *testing.T) {
	lex := New("/** doc */$x")
	tok := lex.NextToken()
	if tok.Type != token.T_VARIABLE {
		t.Fatalf("expected T_VARIABLE after trivia, got %v", tok.Type)
	}
	if len(tok.LeadingTrivia) != 1 || tok.LeadingTrivia[0].Type != token.T_DOC_COMMENT {
		t.Fatalf("expected leading T_DOC_COMMENT trivia, got %+v", tok.LeadingTrivia)
	}
}

func TestLexerBooleanOr(t *testing.T) {
	lex := New("||")
	tok := lex.NextToken()
	if tok.Type != token.T_BOOLEAN_OR {
		t.Errorf("expected T_BOOLEAN_OR, got %v", tok.Type)
	}
}

func TestLexerBooleanAnd(t *testing.T) {
	lex := New("&&")
	tok := lex.NextToken()
	if tok.Type != token.T_BOOLEAN_AND {
		t.Errorf("expected T_BOOLEAN_AND, got %v", tok.Type)
	}
}

func TestLexerNotEqualOperators(t *testing.T) {
	lex := New("!= !== !")

	tok := lex.NextToken()
	if tok.Type != token.T_IS_NOT_EQUAL || tok.Literal != "!=" {
		t.Errorf("expected T_IS_NOT_EQUAL, got %v %q", tok.Type, tok.Literal)
	}

	tok = lex.NextToken()
	if tok.Type != token.T_IS_NOT_IDENTICAL || tok.Literal != "!==" {
		t.Errorf("expected T_IS_NOT_IDENTICAL, got %v %q", tok.Type, tok.Literal)
	}

	tok = lex.NextToken()
	if tok.Type != token.T_NOT || tok.Literal != "!" {
		t.Errorf("expected T_NOT, got %v %q", tok.Type, tok.Literal)
	}
}

func TestLexerSpaceship(t *testing.T) {
	lex := New("<=>")
	tok := lex.NextToken()
	if tok.Type != token.T_SPACESHIP || tok.Literal != "<=>" {
		t.Errorf("expected T_SPACESHIP, got %v %q", tok.Type, tok.Literal)
	}
}

func TestLexerShiftOperators(t *testing.T) {
	lex := New("<< >>")
	tok := lex.NextToken()
	if tok.Type != token.T_SL || tok.Literal != "<<" {
		t.Errorf("expected T_SL, got %v %q", tok.Type, tok.Literal)
	}
	tok = lex.NextToken()
	if tok.Type != token.T_SR || tok.Literal != ">>" {
		t.Errorf("expected T_SR, got %v %q", tok.Type, tok.Literal)
	}
}

func TestLexerOrEqual(t *testing.T) {
	lex := New("|=")
	tok := lex.NextToken()
	if tok.Type != token.T_OR_EQUAL || tok.Literal != "|=" {
		t.Errorf("expected T_OR_EQUAL, got %v %q", tok.Type, tok.Literal)
	}
}

func TestLexerCoalesce(t *testing.T) {
	lex := New("??")
	tok := lex.NextToken()
	if tok.Type != token.T_COALESCE {
		t.Errorf("expected T_COALESCE, got %v", tok.Type)
	}
}

func TestLexerCoalesceEqual(t *testing.T) {
	lex := New("??=")
	tok := lex.NextToken()
	if tok.Type != token.T_COALESCE_EQUAL {
		t.Errorf("expected T_COALESCE_EQUAL, got %v", tok.Type)
	}
}

func TestLexerPipe(t *testing.T) {
	lex := New("|")
	tok := lex.NextToken()
	if tok.Type != token.T_PIPE {
		t.Errorf("expected T_PIPE, got %v", tok.Type)
	}
}

func TestLexerQuestion(t *testing.T) {
	lex := New("?")
	tok := lex.NextToken()
	if tok.Type != token.T_QUESTION {
		t.Errorf("expected T_QUESTION, got %v", tok.Type)
	}
}

func TestLexerAtOperator(t *testing.T) {
	lex := New("@")
	tok := lex.NextToken()
	if tok.Type != token.T_AT || tok.Literal != "@" {
		t.Errorf("expected T_AT, got %v %q", tok.Type, tok.Literal)
	}
}

func TestLexerYieldKeyword(t *testing.T) {
	lex := New("yield")
	tok := lex.NextToken()
	if tok.Type != token.T_YIELD || tok.Literal != "yield" {
		t.Errorf("expected T_YIELD, got %v %q", tok.Type, tok.Literal)
	}
}

func TestLexerTildeOperator(t *testing.T) {
	lex := New("~")
	tok := lex.NextToken()
	if tok.Type != token.T_TILDE || tok.Literal != "~" {
		t.Errorf("expected T_TILDE, got %v %q", tok.Type, tok.Literal)
	}
}

func TestLexerModuloOperators(t *testing.T) {
	lex := New("% %=")

	tok := lex.NextToken()
	if tok.Type != token.T_MODULO || tok.Literal != "%" {
		t.Errorf("expected T_MODULO, got %v %q", tok.Type, tok.Literal)
	}

	tok = lex.NextToken()
	if tok.Type != token.T_MOD_EQUAL || tok.Literal != "%=" {
		t.Errorf("expected T_MOD_EQUAL, got %v %q", tok.Type, tok.Literal)
	}
}

func TestLexerDivisionOperators(t *testing.T) {
	lex := New("/ /=")

	tok := lex.NextToken()
	if tok.Type != token.T_DIVIDE || tok.Literal != "/" {
		t.Errorf("expected T_DIVIDE, got %v %q", tok.Type, tok.Literal)
	}

	tok = lex.NextToken()
	if tok.Type != token.T_DIV_EQUAL || tok.Literal != "/=" {
		t.Errorf("expected T_DIV_EQUAL, got %v %q", tok.Type, tok.Literal)
	}
}

func TestLexerExponentiationOperators(t *testing.T) {
	lex := New("** **= *=")

	tok := lex.NextToken()
	if tok.Type != token.T_POW || tok.Literal != "**" {
		t.Errorf("expected T_POW, got %v %q", tok.Type, tok.Literal)
	}

	tok = lex.NextToken()
	if tok.Type != token.T_POW_EQUAL || tok.Literal != "**=" {
		t.Errorf("expected T_POW_EQUAL, got %v %q", tok.Type, tok.Literal)
	}

	tok = lex.NextToken()
	if tok.Type != token.T_MUL_EQUAL || tok.Literal != "*=" {
		t.Errorf("expected T_MUL_EQUAL, got %v %q", tok.Type, tok.Literal)
	}
}

func TestLexerMinusEqual(t *testing.T) {
	lex := New("-=")
	tok := lex.NextToken()
	if tok.Type != token.T_MINUS_EQUAL || tok.Literal != "-=" {
		t.Errorf("expected T_MINUS_EQUAL, got %v %q", tok.Type, tok.Literal)
	}
}

func TestLexerIllegalToken(t *testing.T) {
	lex := New("\x01") // Non-printable, non-PHP token
	tok := lex.NextToken()
	if tok.Type != token.T_ILLEGAL {
		t.Errorf("expected T_ILLEGAL, got %v", tok.Type)
	}
}

func TestLexerOpenTagCaseInsensitive(t *testing.T) {
	for _, input := range []string{"<?php $x;", "<?PHP $x;", "<?Php $x;", "<?pHp $x;"} {
		lex := New(input)
		tok := lex.NextToken()
		if tok.Type != token.T_OPEN_TAG {
			t.Errorf("input %q: expected T_OPEN_TAG, got %v", input, tok.Type)
		}
	}
}

func TestHelperIsIdentifierStart(t *testing.T) {
	if !isIdentifierStart('a') || !isIdentifierStart('_') {
		t.Error("isIdentifierStart failed for valid identifier start")
	}
	if isIdentifierStart('1') {
		t.Error("isIdentifierStart incorrectly accepted digit")
	}
}

func TestHelperIsDigit(t *testing.T) {
	if !isDigit('0') || !isDigit('9') {
		t.Error("isDigit failed for digit")
	}
	if isDigit('a') {
		t.Error("isDigit incorrectly accepted letter")
	}
}

func TestLexerStringEscapes(t *testing.T) {
	// Lossless: Literal is exact source text including quotes and escapes.
	cases := []struct {
		input string
	}{
		{"'foo\\nbar'"},
		{"'foo\\tbar'"},
		{"'foo\\rbar'"},
		{"'foo\\'bar'"},
		{"'foo\\\\bar'"},
		{"'foo\\xbar'"},
	}
	for _, c := range cases {
		lex := New(c.input)
		tok := lex.NextToken()
		if tok.Type != token.T_CONSTANT_STRING && tok.Type != token.T_CONSTANT_ENCAPSED_STRING {
			t.Errorf(expectedStringTokenMsg, tok.Type)
		}
		if tok.Literal != c.input {
			t.Errorf("expected %q, got %q", c.input, tok.Literal)
		}
	}
}

func TestLexerFloatAndDot(t *testing.T) {
	lex := New("1.23 . ...")
	tok := lex.NextToken()
	if tok.Type != token.T_DNUMBER || tok.Literal != "1.23" {
		t.Errorf("expected float token, got %v %q", tok.Type, tok.Literal)
	}
	tok = lex.NextToken()
	if tok.Type != token.T_DOT {
		t.Errorf("expected dot token, got %v", tok.Type)
	}
	tok = lex.NextToken()
	if tok.Type != token.T_ELLIPSIS {
		t.Errorf("expected ellipsis token, got %v", tok.Type)
	}
}

func TestLexerKeywords(t *testing.T) {
	keywords := map[string]token.TokenType{
		"echo":       token.T_ECHO,
		"new":        token.T_NEW,
		"private":    token.T_PRIVATE,
		"enum":       token.T_ENUM,
		"case":       token.T_CASE,
		"trait":      token.T_TRAIT,
		"callable":   token.T_CALLABLE,
		"true":       token.T_TRUE,
		"false":      token.T_FALSE,
		"null":       token.T_NULL,
		"instanceof": token.T_INSTANCEOF,
		"implements": token.T_IMPLEMENTS,
		"never":      token.T_NEVER,
		"default":    token.T_DEFAULT,
		"clone":      token.T_CLONE,
	}
	for kw, typ := range keywords {
		lex := New(kw)
		tok := lex.NextToken()
		if tok.Type != typ {
			t.Errorf("expected %v for %q, got %v", typ, kw, tok.Type)
		}
	}
}

func TestLexerMixedCaseKeywords(t *testing.T) {
	tests := map[string]token.TokenType{
		"forEach": token.T_FOREACH,
		"FOREACH": token.T_FOREACH,
		"FoReAcH": token.T_FOREACH,
		"As":      token.T_AS,
		"CONST":   token.T_CONST,
	}
	for literal, expectedType := range tests {
		lex := New(literal)
		tok := lex.NextToken()
		if tok.Type != expectedType || tok.Literal != literal {
			t.Errorf("expected %v for mixed-case keyword %q, got %v %q", expectedType, literal, tok.Type, tok.Literal)
		}
	}
}

func TestLexerPunctuation(t *testing.T) {
	lex := New("]\\")
	tok := lex.NextToken()
	if tok.Type != token.T_RBRACKET {
		t.Errorf("expected T_RBRACKET, got %v", tok.Type)
	}
	tok = lex.NextToken()
	if tok.Type != token.T_BACKSLASH {
		t.Errorf("expected T_BACKSLASH, got %v", tok.Type)
	}
}

func TestLexerIdentifiersAndKeywords(t *testing.T) {
	cases := []struct {
		input    string
		typeWant token.TokenType
		litWant  string
	}{
		{"$变量", token.T_VARIABLE, "$变量"},
		{"π", token.T_STRING, "π"},
		{"Café", token.T_STRING, "Café"},
		{"function π() {}", token.T_FUNCTION, "function"}, // first token
	}
	for _, c := range cases {
		lex := New(c.input)
		tok := lex.NextToken()
		if tok.Type != c.typeWant {
			t.Errorf("input %q: expected %v, got %v", c.input, c.typeWant, tok.Type)
		}
		if tok.Literal != c.litWant {
			t.Errorf("input %q: expected literal %q, got %q", c.input, c.litWant, tok.Literal)
		}
	}

	input := `function myFunc() { return 42; }`
	lex := New(input)
	var foundFunc, foundReturn bool
	for i := 0; i < 10; i++ {
		tok := lex.NextToken()
		if tok.Type == token.T_FUNCTION {
			foundFunc = true
		}
		if tok.Type == token.T_RETURN {
			foundReturn = true
		}
	}
	if !foundFunc || !foundReturn {
		t.Errorf("expected to find T_FUNCTION and T_RETURN tokens")
	}
}

func TestLexerStringLiteral(t *testing.T) {
	input := `'foo\'bar' "baz\"qux"`
	lex := New(input)
	tok1 := lex.NextToken()
	tok2 := lex.NextToken()
	// Accept both T_CONSTANT_ENCAPSED_STRING and T_CONSTANT_STRING for compatibility
	if tok1.Type != token.T_CONSTANT_ENCAPSED_STRING && tok1.Type != token.T_CONSTANT_STRING {
		t.Errorf(expectedStringTokenMsg, tok1.Type)
	}
	if tok2.Type != token.T_CONSTANT_ENCAPSED_STRING && tok2.Type != token.T_CONSTANT_STRING {
		t.Errorf(expectedStringTokenMsg, tok2.Type)
	}
}

func TestLexerNumberLiteral(t *testing.T) {
	cases := []struct {
		input    string
		typeWant token.TokenType
		litWant  string
	}{
		{"123", token.T_LNUMBER, "123"},
		{"45.67", token.T_DNUMBER, "45.67"},
		{"0o123", token.T_LNUMBER, "0o123"},
		{"0O777", token.T_LNUMBER, "0O777"},
		{"0o1_2_3", token.T_LNUMBER, "0o1_2_3"},
		{"0o", token.T_LNUMBER, "0o"},
		{"0o_123", token.T_LNUMBER, "0o_123"},
		{"0o89", token.T_LNUMBER, "0o"}, // 8 and 9 not valid, should stop at prefix
	}
	for _, c := range cases {
		lex := New(c.input)
		tok := lex.NextToken()
		if tok.Type != c.typeWant {
			t.Errorf("input %q: expected %v, got %v", c.input, c.typeWant, tok.Type)
		}
		if tok.Literal != c.litWant {
			t.Errorf("input %q: expected literal %q, got %q", c.input, c.litWant, tok.Literal)
		}
	}
}

func TestLexerCommentModes(t *testing.T) {
	lex := New("// line\n/* block */\n# hash\n$x")
	tok := lex.NextToken()
	if tok.Type != token.T_VARIABLE {
		t.Fatalf("expected T_VARIABLE, got %v", tok.Type)
	}
	if len(tok.LeadingTrivia) < 3 {
		t.Fatalf("expected >=3 leading trivia comments/ws, got %d %+v", len(tok.LeadingTrivia), tok.LeadingTrivia)
	}
	var comments int
	for _, tr := range tok.LeadingTrivia {
		if tr.Type == token.T_COMMENT {
			comments++
		}
	}
	if comments != 3 {
		t.Fatalf("expected 3 T_COMMENT trivia, got %d", comments)
	}
}

func TestLexerOperators(t *testing.T) {
	lex := New("+ - * /")
	types := []token.TokenType{token.T_PLUS, token.T_MINUS, token.T_MULTIPLY, token.T_DIVIDE}
	for _, want := range types {
		tok := lex.NextToken()
		if tok.Type != want {
			t.Errorf("expected %v, got %v", want, tok.Type)
		}
	}
}

func TestLexerAssignmentOperators(t *testing.T) {
	lex := New("&=")
	tok := lex.NextToken()
	if tok.Type != token.T_AND_EQUAL || tok.Literal != "&=" {
		t.Errorf("expected T_AND_EQUAL, got %v %q", tok.Type, tok.Literal)
	}
}

func TestLexerInStringMode(t *testing.T) {
	lex := New("'foo'")
	if lex.inStringMode() {
		t.Error("expected inStringMode to be false at start")
	}
}

func TestLexerPeekToken(t *testing.T) {
	lex := New("a")
	tok1 := lex.PeekToken()
	tok2 := lex.NextToken()
	if tok1.Type != tok2.Type || tok1.Literal != tok2.Literal {
		t.Errorf("PeekToken and NextToken should return the same token")
	}
}

func TestLexerPeekTokenPreservesState(t *testing.T) {
	lex := New("foo\nbar")
	first := lex.NextToken()
	if first.Literal != "foo" {
		t.Fatalf("expected first token foo, got %q", first.Literal)
	}
	peek := lex.PeekToken()
	next := lex.NextToken()
	if peek.Type != next.Type || peek.Literal != next.Literal || peek.Pos.Line != next.Pos.Line || peek.Pos.Column != next.Pos.Column {
		t.Fatalf("peek token %#v did not match next token %#v", peek, next)
	}
	if next.Pos.Line != 2 {
		t.Fatalf("expected second token on line 2, got line %d", next.Pos.Line)
	}
}

func TestLexerReportsOneBasedRunePositionsAndByteOffsets(t *testing.T) {
	tests := []struct {
		name       string
		input      string
		tokenIndex int
		literal    string
		line       int
		column     int
		offset     int
	}{
		{name: "first token", input: "foo", literal: "foo", line: 1, column: 1, offset: 0},
		{name: "first token after newline", input: "\nfoo", literal: "foo", line: 2, column: 1, offset: 1},
		{name: "indented token", input: "\n  foo", literal: "foo", line: 2, column: 3, offset: 3},
		{name: "unicode string uses rune columns and byte offsets", input: `"😀" foo`, tokenIndex: 1, literal: "foo", line: 1, column: 5, offset: 7},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lex := New(tt.input)
			var tok token.Token
			for i := 0; i <= tt.tokenIndex; i++ {
				tok = lex.NextToken()
			}
			if tok.Literal != tt.literal {
				t.Fatalf("expected literal %q, got %q", tt.literal, tok.Literal)
			}
			if tok.Pos.Line != tt.line || tok.Pos.Column != tt.column || tok.Pos.Offset != tt.offset {
				t.Fatalf("expected position %d:%d offset %d, got %d:%d offset %d", tt.line, tt.column, tt.offset, tok.Pos.Line, tok.Pos.Column, tok.Pos.Offset)
			}
		})
	}
}

func TestLexerTruncatedOperatorsDoNotPanic(t *testing.T) {
	inputs := []string{"..", "<<", "=="}
	for _, input := range inputs {
		lex := New(input)
		_ = lex.NextToken()
	}
}

func TestLexerConcatEqual(t *testing.T) {
	l := New("<?php\n$buffer .= sprintf('x');")
	var sawConcatEqual bool
	for {
		tok := l.NextToken()
		if tok.Type == token.T_CONCAT_EQUAL {
			sawConcatEqual = true
			break
		}
		if tok.Type == token.T_EOF {
			break
		}
	}
	if !sawConcatEqual {
		t.Fatal("expected lexer to emit T_CONCAT_EQUAL for .=")
	}
}

func TestLexerIncrementDecrement(t *testing.T) {
	l := New("<?php\n$i++;\n--$j;")
	var sawInc, sawDec bool
	for {
		tok := l.NextToken()
		if tok.Type == token.T_INC {
			sawInc = true
		}
		if tok.Type == token.T_DEC {
			sawDec = true
		}
		if tok.Type == token.T_EOF {
			break
		}
	}
	if !sawInc || !sawDec {
		t.Fatalf("expected lexer to emit increment and decrement tokens, got inc=%v dec=%v", sawInc, sawDec)
	}
}

func TestLexerEOF(t *testing.T) {
	lex := New("")
	tok := lex.NextToken()
	if tok.Type != token.T_EOF {
		t.Errorf("expected T_EOF, got %v", tok.Type)
	}
}

func TestLexerHeredocQueueAndNext(t *testing.T) {
	lex := New("<<<EOD\nhello\nEOD\n")
	lex.queueHeredocTokens(token.Position{Line: 1, Column: 1, Offset: 0})
	t1 := lex.nextHeredocToken()
	if t1.Type != token.T_START_HEREDOC {
		t.Errorf("expected T_START_HEREDOC, got %v", t1.Type)
	}
	if n := len(lex.heredocTokens); n != 0 {
		t.Fatalf("start should not eagerly queue body; pending=%d", n)
	}
	if lex.encapsed != encapsedHeredoc {
		t.Fatalf("expected encapsedHeredoc after start, got %v", lex.encapsed)
	}
	lex.queueEncapsedStep(false)
	t2 := lex.nextHeredocToken()
	lex.queueEncapsedStep(false)
	t3 := lex.nextHeredocToken()
	if t2.Type != token.T_ENCAPSED_AND_WHITESPACE {
		t.Errorf("expected T_ENCAPSED_AND_WHITESPACE, got %v", t2.Type)
	}
	if t3.Type != token.T_END_HEREDOC {
		t.Errorf("expected T_END_HEREDOC, got %v", t3.Type)
	}
}

// Covers NextToken's heredocTokens path
func TestLexerNextTokenHeredocQueue(t *testing.T) {
	lex := New("")
	lex.heredocTokens = []token.Token{
		{Type: token.T_START_HEREDOC, Literal: "EOD", Pos: token.Position{Line: 1, Column: 1, Offset: 0}},
		{Type: token.T_ENCAPSED_AND_WHITESPACE, Literal: "body", Pos: token.Position{Line: 2, Column: 1, Offset: 5}},
	}
	tok1 := lex.NextToken()
	if tok1.Type != token.T_START_HEREDOC {
		t.Errorf("expected T_START_HEREDOC, got %v", tok1.Type)
	}
	tok2 := lex.NextToken()
	if tok2.Type != token.T_ENCAPSED_AND_WHITESPACE {
		t.Errorf("expected T_ENCAPSED_AND_WHITESPACE, got %v", tok2.Type)
	}
}

func TestLexerNextHeredocTokenEmptyQueue(t *testing.T) {
	lex := New("")
	tok := lex.nextHeredocToken()
	if tok.Type != token.T_ILLEGAL {
		t.Errorf("expected T_ILLEGAL for empty heredoc queue, got %v", tok.Type)
	}
}

func TestLexerDoesNotTreatClassPrefixedPropertyAsClassConst(t *testing.T) {
	lex := New("<?php\nself::$classCounter;\n")

	var tokens []token.TokenType
	for {
		tok := lex.NextToken()
		tokens = append(tokens, tok.Type)
		if tok.Type == token.T_EOF {
			break
		}
	}

	for i := 0; i < len(tokens); i++ {
		if tokens[i] == token.T_CLASS_CONST {
			t.Fatalf("did not expect T_CLASS_CONST in token stream: %v", tokens)
		}
	}

	foundPair := false
	for i := 0; i+1 < len(tokens); i++ {
		if tokens[i] == token.T_DOUBLE_COLON && tokens[i+1] == token.T_VARIABLE {
			foundPair = true
			break
		}
	}

	if !foundPair {
		t.Fatalf("expected T_DOUBLE_COLON followed by T_VARIABLE, got %v", tokens)
	}
}

func TestLexerShortOpenTagAndXMLControl(t *testing.T) {
	t.Run("short open tag with whitespace", func(t *testing.T) {
		lex := NewFile("<div><? if ($ok) { ?>hi<? } ?></div>")
		var openTags []string
		for {
			tok := lex.NextToken()
			if tok.Type == token.T_OPEN_TAG {
				openTags = append(openTags, tok.Literal)
			}
			if tok.Type == token.T_EOF {
				break
			}
		}
		if len(openTags) != 2 || openTags[0] != "<?" || openTags[1] != "<?" {
			t.Fatalf("expected two short T_OPEN_TAG tokens, got %v", openTags)
		}
	})

	t.Run("xml processing instruction stays inline html", func(t *testing.T) {
		src := `<?xml version="1.0" encoding="UTF-8"?><root/>`
		lex := NewFile(src)
		tok := lex.NextToken()
		if tok.Type != token.T_INLINE_HTML || tok.Literal != src {
			t.Fatalf("expected T_INLINE_HTML %q, got %v %q", src, tok.Type, tok.Literal)
		}
	})
}

func TestLexerBacktickExecutionOperator(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []token.TokenType
	}{
		{
			name: "plain command with single quotes and $1",
			src:  "<?php `ps -e | awk '{print $1}'`;",
			want: []token.TokenType{
				token.T_OPEN_TAG,
				token.T_CONSTANT_STRING,
				token.T_ENCAPSED_AND_WHITESPACE,
				token.T_CONSTANT_STRING,
				token.T_SEMICOLON,
				token.T_EOF,
			},
		},
		{
			name: "empty backticks",
			src:  "<?php ``;",
			want: []token.TokenType{
				token.T_OPEN_TAG,
				token.T_CONSTANT_STRING,
				token.T_CONSTANT_STRING,
				token.T_SEMICOLON,
				token.T_EOF,
			},
		},
		{
			name: "interpolated curly expr resumes backtick mode",
			src:  "<?php `echo {$a['k']} done`;",
			want: []token.TokenType{
				token.T_OPEN_TAG,
				token.T_CONSTANT_STRING,
				token.T_ENCAPSED_AND_WHITESPACE,
				token.T_CURLY_OPEN,
				token.T_VARIABLE,
				token.T_LBRACKET,
				token.T_CONSTANT_ENCAPSED_STRING,
				token.T_RBRACKET,
				token.T_RBRACE,
				token.T_ENCAPSED_AND_WHITESPACE,
				token.T_CONSTANT_STRING,
				token.T_SEMICOLON,
				token.T_EOF,
			},
		},
		{
			name: "escaped backtick stays inside command",
			src:  "<?php `echo \\`hi\\``;",
			want: []token.TokenType{
				token.T_OPEN_TAG,
				token.T_CONSTANT_STRING,
				token.T_ENCAPSED_AND_WHITESPACE,
				token.T_CONSTANT_STRING,
				token.T_SEMICOLON,
				token.T_EOF,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lex := New(tc.src)
			var got []token.TokenType
			for {
				tok := lex.NextToken()
				got = append(got, tok.Type)
				if tok.Type == token.T_EOF {
					break
				}
			}
			if len(got) != len(tc.want) {
				t.Fatalf("tokens mismatch:\ngot  %v\nwant %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("token[%d] = %v, want %v (all=%v)", i, got[i], tc.want[i], got)
				}
			}
		})
	}
}

