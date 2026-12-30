package syntax

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/ayanozturk/tusk/lexer"
	"github.com/ayanozturk/tusk/token"
)

var compactTokenBufPool = sync.Pool{
	New: func() any {
		buf := make([]token.Token, 0, 256)
		return &buf
	},
}

func getCompactTokenBuf() *[]token.Token {
	bp := compactTokenBufPool.Get().(*[]token.Token)
	*bp = (*bp)[:0]
	return bp
}

func putCompactTokenBuf(bp *[]token.Token) {
	if bp == nil || cap(*bp) > 1024 {
		return
	}
	clear((*bp)[:cap(*bp)])
	*bp = (*bp)[:0]
	compactTokenBufPool.Put(bp)
}

// Parser builds green trees from a Zend-faithful token stream.
type Parser struct {
	src                []byte
	tokens             []token.Token
	base               int // absolute token index at the start of the compact window
	compact            bool
	i                  int
	intern             *Interner
	diags              []Diagnostic
	ctx                context.Context
	cancelled          bool
	SkipFunctionBodies bool // when true, function/method bodies stay KindTokenList blobs
	skipReturnArrays   bool // when true (ParseASTForIndex), top-level return [...] / return array(...) stay KindTokenList blobs
	// Streaming parses pull tokens on demand. In index mode,
	// SkipFunctionBodies spans advance the lexer without retaining
	// body-interior tokens (no LexAll of function/method bodies).
	lex *lexer.Lexer
}

func NewParser(src []byte) *Parser {
	return &Parser{
		src:    src,
		tokens: lexFragment(src),
		intern: NewInterner(src),
	}
}

// ParseOptions configures tiered parse cost (indexer vs open-file).
type ParseOptions struct {
	SkipFunctionBodies bool
}

// lexFragment tokenizes a code snippet in PHP mode (not HTML-at-start),
// used for name/type/attribute unit parses. Full files use LexAll via Parse.
func lexFragment(src []byte) []token.Token {
	l := lexer.NewBytes(src)
	var toks []token.Token
	for {
		tok := l.NextToken()
		toks = append(toks, tok)
		if tok.Type == token.T_EOF {
			return toks
		}
	}
}

// Parse produces a structured File with fully parsed function/method bodies.
func Parse(src []byte) *ParseResult {
	return ParseWith(src, ParseOptions{})
}

// ParseForIndex produces a structured File with function/method bodies as
// round-trip-safe KindTokenList blobs (declaration-tier for workspace indexing).
func ParseForIndex(src []byte) *ParseResult {
	return ParseWith(src, ParseOptions{SkipFunctionBodies: true})
}

// ParseWith produces a structured File using the given options.
func ParseWith(src []byte, opts ParseOptions) *ParseResult {
	return ParseWithContext(nil, src, opts)
}

// ParseWithContext parses with cooperative cancellation during lexing and
// parsing. A nil context disables cancellation checks.
//
// SkipFunctionBodies uses a streaming lexer: declaration tokens are pulled on
// demand, and function/method/closure/anonymous-class bodies are advanced via
// lexer.SkipBalancedCurlyBlock (opaque TokenList) so body-interior tokens are
// never retained. Full-body parse still uses LexAllContext.
func ParseWithContext(ctx context.Context, src []byte, opts ParseOptions) *ParseResult {
	noteParseInvocation()
	p := &Parser{
		src:                src,
		ctx:                ctx,
		SkipFunctionBodies: opts.SkipFunctionBodies,
	}
	if opts.SkipFunctionBodies {
		l := lexer.NewFileStream(src)
		l.SetCancelContext(ctx)
		// Decl-tier token density is far below full LexAll; avoid over-alloc.
		p.tokens = make([]token.Token, 0, min(256, len(src)/32+16))
		p.lex = l
	} else {
		tokens, lexErr := lexer.LexAllContext(ctx, src)
		p.tokens = tokens
		if lexErr != nil {
			p.recordCancellation(lexErr)
		}
	}
	p.intern = newInterner(src, len(p.tokens))
	return p.parseFile()
}

func parseCompact(src []byte) *ParseResult {
	noteParseInvocation()
	bp := getCompactTokenBuf()
	p := &Parser{
		src:     src,
		lex:     lexer.NewFileStream(src),
		compact: true,
		tokens:  *bp,
		intern:  newInterner(src, len(src)/6+16),
	}
	res := p.parseFile()
	*bp = p.tokens
	putCompactTokenBuf(bp)
	p.lex.Release()
	return res
}

func parseCompactFast(src []byte) *ParseResult {
	noteParseInvocation()
	bp := getCompactTokenBuf()
	p := &Parser{
		src:     src,
		lex:     lexer.NewFileStream(src),
		compact: true,
		tokens:  *bp,
		intern:  newFastInterner(src),
	}
	res := p.parseFile()
	*bp = p.tokens
	putCompactTokenBuf(bp)
	p.lex.Release()
	return res
}

func parseCompactForIndex(src []byte) *ParseResult {
	return ParseCompactForIndexWithContext(nil, src)
}

// ParseCompactForIndexWithContext parses with declaration-tier optimizations
// (SkipFunctionBodies, skipped top-level return arrays, compact streaming
// token window, and pooled fast interner) plus cooperative context
// cancellation. Callers should defer res.Release() once finished with the CST.
func ParseCompactForIndexWithContext(ctx context.Context, src []byte) *ParseResult {
	noteParseInvocation()
	bp := getCompactTokenBuf()
	l := lexer.NewFileStream(src)
	l.SetExactStrings(true)
	if ctx != nil {
		l.SetCancelContext(ctx)
	}
	p := &Parser{
		src:                src,
		ctx:                ctx,
		lex:                l,
		compact:            true,
		SkipFunctionBodies: true,
		skipReturnArrays:   true,
		tokens:             *bp,
		intern:             newFastInterner(src),
	}
	res := p.parseFile()
	*bp = p.tokens
	putCompactTokenBuf(bp)
	p.lex.Release()
	return res
}

func (p *Parser) parseFile() *ParseResult {
	src := p.src
	var items []*GreenNode

	for !p.at(token.T_EOF) {
		p.discardConsumed()
		if g := p.tryParseStructured(); g != nil {
			items = append(items, g)
			continue
		}
		items = append(items, p.bump())
	}
	// Preserve EOF trailing trivia (final newline, comments).
	items = append(items, p.bump())

	green := p.intern.Node(KindFile, items...)
	var retainedTokens []token.Token
	if !p.compact {
		retainedTokens = p.tokens
	}
	f := &File{
		Source:    src,
		asciiOnly: sourceIsASCII(src),
		Lines:     token.NewLineTable(src),
		Green:     green,
		Tokens:    retainedTokens,
	}
	BindRed(f)
	return &ParseResult{File: f, Diagnostics: p.diags, PHPVersion: "8.3", arena: p.intern.arena}
}

// Only release tokens at a committed statement or declaration boundary.
// Keep lookahead and absolute cursor values intact for enclosing productions.
func (p *Parser) discardConsumed() {
	if !p.compact || p.i-p.base < 128 {
		return
	}
	n := copy(p.tokens, p.tokens[p.i-p.base:])
	clear(p.tokens[n:])
	p.tokens = p.tokens[:n]
	p.base = p.i
}

// Avoid copying the entire token for lookahead on a buffered file.
func (p *Parser) currentType() token.TokenType {
	if p.ctx == nil && p.i-p.base < len(p.tokens) {
		return p.tokens[p.i-p.base].Type
	}
	return p.tok().Type
}

func (p *Parser) at(tt token.TokenType) bool {
	return p.currentType() == tt
}

func (p *Parser) pullToken() {
	if p.lex == nil || p.i-p.base < len(p.tokens) {
		return
	}
	p.pullThrough(p.i)
}

// pullThrough ensures tokens[base..=idx] are available when streaming.
func (p *Parser) pullThrough(idx int) {
	if p.lex == nil {
		return
	}
	for len(p.tokens) <= idx-p.base {
		if len(p.tokens) > 0 && p.tokens[len(p.tokens)-1].Type == token.T_EOF {
			return
		}
		if err := p.lex.Cancelled(); err != nil {
			p.recordCancellation(err)
			pos := p.currentPosition()
			p.tokens = append(p.tokens, token.Token{Type: token.T_EOF, Pos: pos, End: pos})
			return
		}
		if p.ctx != nil {
			if err := p.ctx.Err(); err != nil {
				p.recordCancellation(err)
				pos := p.currentPosition()
				p.tokens = append(p.tokens, token.Token{Type: token.T_EOF, Pos: pos, End: pos})
				return
			}
		}
		tok := p.lex.NextToken()
		if err := p.lex.Cancelled(); err != nil {
			p.recordCancellation(err)
			pos := p.currentPosition()
			p.tokens = append(p.tokens, token.Token{Type: token.T_EOF, Pos: pos, End: pos})
			return
		}
		p.tokens = append(p.tokens, tok)
		if tok.Type == token.T_EOF {
			return
		}
	}
}

func (p *Parser) currentLiteral() string {
	if p.ctx == nil && p.i-p.base < len(p.tokens) {
		return p.tokens[p.i-p.base].Literal
	}
	return p.tok().Literal
}

func (p *Parser) literalAt(i int) string {
	if i >= p.base && i-p.base < len(p.tokens) {
		return p.tokens[i-p.base].Literal
	}
	return p.tokenAt(i).Literal
}

func (p *Parser) typeAt(i int) token.TokenType {
	if i >= p.base && i-p.base < len(p.tokens) {
		return p.tokens[i-p.base].Type
	}
	return p.tokenAt(i).Type
}

// tokenAt returns tokens[i], pulling from the streaming lexer as needed.
func (p *Parser) tokenAt(i int) token.Token {
	if i < p.base {
		return token.Token{Type: token.T_EOF}
	}
	p.pullThrough(i)
	if i-p.base >= len(p.tokens) {
		pos := p.currentPosition()
		return token.Token{Type: token.T_EOF, Pos: pos, End: pos}
	}
	return p.tokens[i-p.base]
}

func (p *Parser) tok() token.Token {
	if p.ctx != nil {
		if err := p.ctx.Err(); err != nil {
			p.recordCancellation(err)
			return token.Token{Type: token.T_EOF, Pos: p.currentPosition(), End: p.currentPosition()}
		}
	}
	p.pullToken()
	if p.i-p.base >= len(p.tokens) {
		pos := p.currentPosition()
		return token.Token{Type: token.T_EOF, Pos: pos, End: pos}
	}
	return p.tokens[p.i-p.base]
}

func (p *Parser) currentPosition() token.Position {
	if p.i-p.base < len(p.tokens) {
		return p.tokens[p.i-p.base].Pos
	}
	if len(p.tokens) > 0 {
		return p.tokens[len(p.tokens)-1].End
	}
	return token.Position{}
}

func (p *Parser) recordCancellation(err error) {
	if p.cancelled || err == nil {
		return
	}
	p.cancelled = true
	pos := p.currentPosition().Offset
	p.diags = append(p.diags, Diagnostic{
		Message: fmt.Sprintf("parser context cancelled: %v", err),
		Span:    Span{Start: pos, End: pos},
	})
}

func (p *Parser) bump() *GreenNode {
	if p.ctx == nil && p.i-p.base < len(p.tokens) {
		t := &p.tokens[p.i-p.base]
		p.i++
		if t.Literal == "" {
			return p.intern.Token(*t)
		}
		return p.intern.internToken(t)
	}
	tok := p.tok()
	p.i++
	return p.intern.Token(tok)
}

func (p *Parser) expect(tt token.TokenType) *GreenNode {
	if p.at(tt) {
		return p.bump()
	}
	pos := p.tok().Pos.Offset
	p.diags = append(p.diags, Diagnostic{
		Message: "expected " + tt.String() + ", got " + p.currentType().String(),
		Span:    Span{Start: pos, End: pos},
	})
	miss := token.Token{Type: tt, Pos: p.tok().Pos, End: p.tok().Pos}
	return p.intern.Missing(miss)
}

func (p *Parser) errorf(msg string) {
	pos := p.tok().Pos.Offset
	p.diags = append(p.diags, Diagnostic{Message: msg, Span: Span{Start: pos, End: pos}})
}

func (p *Parser) tryParseStructured() *GreenNode {
	tt := p.currentType()
	switch {
	case tt == token.T_ATTRIBUTE:
		return p.parseAttributeList()
	case tt == token.T_NAMESPACE:
		return p.parseNamespaceDecl()
	case tt == token.T_USE:
		return p.parseUseDecl()
	case p.isClassLikeStart():
		return p.parseClassLikeDecl()
	case p.isFunctionStart():
		return p.parseFunctionDecl()
	case tt == token.T_CONST:
		return p.parseConstDecl()
	case tt == token.T_DECLARE:
		return p.parseDeclareStmt()
	case tt == token.T_GLOBAL:
		return p.parseGlobalStmt()
	case tt == token.T_STATIC && p.typeAt(p.i+1) == token.T_VARIABLE:
		return p.parseStaticVarStmt()
	case tt == token.T_ECHO:
		return p.parseEchoStmt()
	case tt == token.T_OPEN_TAG_WITH_ECHO:
		return p.parseShortEchoStmt()
	case tt == token.T_RETURN:
		return p.parseReturnStmt()
	case tt == token.T_IF:
		return p.parseIfStmt()
	case tt == token.T_WHILE:
		return p.parseWhileStmt()
	case tt == token.T_DO:
		return p.parseDoWhileStmt()
	case tt == token.T_FOR:
		return p.parseForStmt()
	case tt == token.T_FOREACH:
		return p.parseForeachStmt()
	case tt == token.T_SWITCH:
		return p.parseSwitchStmt()
	case tt == token.T_MATCH:
		return p.parseMatchExprStmt()
	case tt == token.T_TRY:
		return p.parseTryStmt()
	case tt == token.T_BREAK:
		return p.parseBreakStmt()
	case tt == token.T_CONTINUE:
		return p.parseContinueStmt()
	case tt == token.T_THROW:
		return p.parseThrowStmt()
	case tt == token.T_GOTO:
		return p.parseGotoStmt()
	case tt == token.T_UNSET:
		return p.parseUnsetStmt()
	case tt == token.T_VARIABLE, tt == token.T_INC, tt == token.T_DEC,
		tt == token.T_NEW, tt == token.T_CLONE, tt == token.T_PRINT,
		tt == token.T_LIST, tt == token.T_ARRAY, tt == token.T_LBRACKET,
		tt == token.T_LPAREN, tt == token.T_LNUMBER, tt == token.T_DNUMBER,
		tt == token.T_PLUS, tt == token.T_MINUS, tt == token.T_NOT, tt == token.T_TILDE,
		tt == token.T_AT, tt == token.T_AMPERSAND, tt == token.T_YIELD, tt == token.T_YIELD_FROM,
		tt == token.T_INCLUDE, tt == token.T_INCLUDE_ONCE, tt == token.T_REQUIRE, tt == token.T_REQUIRE_ONCE,
		tt == token.T_ISSET, tt == token.T_EMPTY, tt == token.T_EXIT, tt == token.T_DIE,
		tt == token.T_TRUE, tt == token.T_FALSE, tt == token.T_NULL,
		tt == token.T_FUNCTION, tt == token.T_FN:
		return p.parseExpressionStmt()
	case tt == token.T_DOLLAR_OPEN_CURLY_BRACES, tt == token.T_ILLEGAL && p.tok().Literal == "$":
		return p.parseExpressionStmt()
	case tt == token.T_STRING && p.typeAt(p.i+1) == token.T_COLON:
		return p.parseLabelStmt()
	case p.isNameStart():
		// Function/const calls and bare names as expression statements.
		return p.parseExpressionStmt()
	case tt == token.T_CONSTANT_ENCAPSED_STRING:
		return p.parseExpressionStmt()
	case tt == token.T_CONSTANT_STRING && (p.tok().Literal == "\"" || p.tok().Literal == "`"):
		return p.parseExpressionStmt()
	case tt == token.T_START_HEREDOC || tt == token.T_START_NOWDOC:
		return p.parseExpressionStmt()
	case tt == token.T_SEMICOLON:
		return p.intern.Node(KindEmptyStmt, p.bump())
	default:
		return nil
	}
}

func (p *Parser) isModifierToken(tt token.TokenType) bool {
	switch tt {
	case token.T_PUBLIC, token.T_PROTECTED, token.T_PRIVATE,
		token.T_STATIC, token.T_ABSTRACT, token.T_FINAL, token.T_READONLY, token.T_VAR:
		return true
	default:
		return false
	}
}

func (p *Parser) nextIsAdjacentNS(i int) bool {
	if p.typeAt(i+1) != token.T_NS_SEPARATOR {
		return false
	}
	return p.tokenAt(i+1).Pos.Offset == p.tokenAt(i).End.Offset
}

func (p *Parser) skipModifierTokens(i int) int {
	for {
		tt := p.typeAt(i)
		if tt == token.T_EOF || !p.isModifierToken(tt) {
			return i
		}
		if p.nextIsAdjacentNS(i) {
			return i
		}
		if (tt == token.T_PUBLIC || tt == token.T_PROTECTED || tt == token.T_PRIVATE) &&
			p.typeAt(i+1) == token.T_LPAREN &&
			p.typeAt(i+2) == token.T_STRING && p.literalAt(i+2) == "set" &&
			p.typeAt(i+3) == token.T_RPAREN {
			i += 4
			continue
		}
		i++
	}
}

func (p *Parser) isClassLikeStart() bool {
	i := p.skipModifierTokens(p.i)
	switch p.typeAt(i) {
	case token.T_CLASS, token.T_INTERFACE, token.T_TRAIT:
		return !p.nextIsAdjacentNS(i)
	case token.T_ENUM:
		next := p.typeAt(i + 1)
		return !p.nextIsAdjacentNS(i) && next != token.T_DOUBLE_COLON && next != token.T_LPAREN
	default:
		return false
	}
}

func (p *Parser) isFunctionStart() bool {
	i := p.skipModifierTokens(p.i)
	return p.typeAt(i) == token.T_FUNCTION
}

func (p *Parser) parseModifierList() *GreenNode {
	var buf [4]*GreenNode
	parts := buf[:0]
	for p.isModifierToken(p.currentType()) {
		if p.nextIsAdjacentNS(p.i) {
			break
		}
		tt := p.currentType()
		if (tt == token.T_PUBLIC || tt == token.T_PROTECTED || tt == token.T_PRIVATE) &&
			p.typeAt(p.i+1) == token.T_LPAREN &&
			p.typeAt(p.i+2) == token.T_STRING && p.literalAt(p.i+2) == "set" &&
			p.typeAt(p.i+3) == token.T_RPAREN {
			parts = append(parts, p.bump())
			parts = append(parts, p.bump())
			parts = append(parts, p.bump())
			parts = append(parts, p.bump())
			continue
		}
		parts = append(parts, p.bump())
	}
	if len(parts) == 0 {
		return nil
	}
	return p.intern.Node(KindModifierList, parts...)
}

// isNameStart reports whether the current token can start a name reference
// in expression position (a class/constant/function name, not a
// declaration). Must accept every token isContextualIdent does - PHP allows
// most reserved words as identifiers outside declaration position, e.g. a
// real class literally named Enum (doctrine/annotations' own
// Annotation\Enum) referenced as `Enum::class` inside an array literal.
// A narrower hardcoded allowlist here previously meant such a reference
// failed to parse at all ("expected T_RBRACKET, got T_ENUM").
func (p *Parser) isNameStart() bool {
	tt := p.currentType()
	if tt == token.T_NS_SEPARATOR || tt == token.T_NAMESPACE {
		return true
	}
	lit := p.currentLiteral()
	if lit == "" {
		lit = "x"
	}
	return isContextualIdent(tt, lit)
}

// ParseName parses Unqualified / Qualified / FullyQualified / Relative names.
func (p *Parser) ParseName() *GreenNode {
	return p.parseName()
}

func (p *Parser) parseName() *GreenNode {
	var buf [8]*GreenNode
	parts := buf[:0]
	kind := KindUnqualifiedName

	if p.at(token.T_NAMESPACE) {
		parts = append(parts, p.bump())
		if p.at(token.T_NS_SEPARATOR) {
			parts = append(parts, p.bump())
			kind = KindRelativeName
		} else {
			return p.intern.Node(KindUnqualifiedName, parts...)
		}
	} else if p.at(token.T_NS_SEPARATOR) {
		parts = append(parts, p.bump())
		kind = KindFullyQualifiedName
	}

	if !p.atIdentName() {
		p.errorf("expected name")
		return p.intern.Node(kind, parts...)
	}
	parts = append(parts, p.bump())

	for p.at(token.T_NS_SEPARATOR) {
		parts = append(parts, p.bump())
		if !p.atIdentName() {
			p.errorf("expected name part after \\")
			break
		}
		parts = append(parts, p.bump())
		if kind == KindUnqualifiedName {
			kind = KindQualifiedName
		}
	}
	return p.intern.Node(kind, parts...)
}

func isPrimitiveTypeKeyword(s string) bool {
	n := len(s)
	if n < 3 || n > 8 {
		return false
	}
	var buf [8]byte
	for i := range n {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		buf[i] = c
	}
	switch string(buf[:n]) {
	case "int", "float", "string", "bool", "array", "object", "iterable",
		"void", "mixed", "never", "null", "false", "true", "callable":
		return true
	default:
		return false
	}
}

func lowercase(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			b := make([]byte, len(s))
			copy(b, s[:i])
			for ; i < len(s); i++ {
				c := s[i]
				if c >= 'A' && c <= 'Z' {
					c += 'a' - 'A'
				}
				b[i] = c
			}
			return string(b)
		}
	}
	return s
}

// ParseType parses a PHP type including nullable, union, intersection, DNF.
func (p *Parser) ParseType() *GreenNode {
	return p.parseType()
}

func (p *Parser) parseType() *GreenNode {
	if p.at(token.T_QUESTION) {
		q := p.bump()
		inner := p.parseTypeAtom()
		return p.intern.Node(KindNullableType, q, inner)
	}
	first := p.parseTypeAtom()
	if p.at(token.T_PIPE) {
		var buf [8]*GreenNode
		parts := append(buf[:0], first)
		for p.at(token.T_PIPE) {
			parts = append(parts, p.bump())
			parts = append(parts, p.parseTypeAtom())
		}
		return p.intern.Node(KindUnionType, parts...)
	}
	if p.nextIsIntersectionType() {
		var buf [8]*GreenNode
		parts := append(buf[:0], first)
		for p.nextIsIntersectionType() {
			amp := p.bump()
			next := p.parseTypeAtom()
			parts = append(parts, amp, next)
		}
		return p.intern.Node(KindIntersectionType, parts...)
	}
	return first
}

func (p *Parser) parseTypeAtom() *GreenNode {
	if p.at(token.T_LPAREN) {
		open := p.bump()
		inner := p.parseType()
		close := p.expect(token.T_RPAREN)
		return p.intern.Node(KindParenthesizedType, open, inner, close)
	}
	if p.at(token.T_CALLABLE) && p.typeAt(p.i+1) == token.T_LPAREN {
		return p.parseCallableType()
	}
	if p.typeAt(p.i+1) != token.T_NS_SEPARATOR {
		// Primitives as PrimitiveType; self/parent/static and qualified names (e.g. Array\Foo) as NamedType.
		switch p.currentType() {
		case token.T_ARRAY, token.T_CALLABLE, token.T_MIXED, token.T_NEVER,
			token.T_TRUE, token.T_FALSE, token.T_NULL:
			return p.intern.Node(KindPrimitiveType, p.bump())
		case token.T_STRING:
			if isPrimitiveTypeKeyword(p.currentLiteral()) {
				return p.intern.Node(KindPrimitiveType, p.bump())
			}
		}
	}
	if p.isNameStart() {
		return p.intern.Node(KindNamedType, p.parseName())
	}
	p.errorf("expected type")
	return p.intern.Node(KindError, p.bump())
}

func (p *Parser) parseCallableType() *GreenNode {
	callable := p.bump()
	open := p.expect(token.T_LPAREN)
	paramList := p.parseCallableParamList()
	close := p.expect(token.T_RPAREN)
	parts := []*GreenNode{callable, open, paramList, close}
	if p.at(token.T_COLON) {
		parts = append(parts, p.bump(), p.parseType())
	}
	return p.intern.Node(KindCallableType, parts...)
}

func (p *Parser) parseCallableParamList() *GreenNode {
	var parts []*GreenNode
	for !p.at(token.T_RPAREN) && !p.at(token.T_EOF) {
		if p.at(token.T_COMMA) {
			parts = append(parts, p.bump())
			continue
		}
		parts = append(parts, p.parseCallableParam())
	}
	return p.intern.Node(KindCallableParamList, parts...)
}

func (p *Parser) parseCallableParam() *GreenNode {
	var parts []*GreenNode
	if p.isTypeStart() && !p.at(token.T_VARIABLE) {
		parts = append(parts, p.parseType())
	}
	if p.at(token.T_VARIABLE) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindCallableParam, parts...)
}

func (p *Parser) parseNamespaceDecl() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_NAMESPACE))
	if p.at(token.T_STRING) || p.at(token.T_NS_SEPARATOR) {
		parts = append(parts, p.parseName())
	}
	if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	} else if p.at(token.T_LBRACE) {
		parts = append(parts, p.parseStatementList())
	}
	return p.intern.Node(KindNamespaceDecl, parts...)
}

func (p *Parser) parseUseDecl() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_USE))
	if p.at(token.T_FUNCTION) || p.at(token.T_CONST) {
		parts = append(parts, p.bump())
	}
	for {
		parts = append(parts, p.parseUseClause())
		if p.at(token.T_COMMA) {
			parts = append(parts, p.bump())
			continue
		}
		break
	}
	parts = append(parts, p.expect(token.T_SEMICOLON))
	return p.intern.Node(KindUseDecl, parts...)
}

// parseUseClause parses either a plain `Name [as Alias]` clause or a group-use
// `Prefix\{ Item, Item as Alias, ... }`.
func (p *Parser) parseUseClause() *GreenNode {
	clauseParts := []*GreenNode{p.parseName()}
	// Group-use prefix ends with `\`; the lexer emits T_BACKSLASH (not
	// T_NS_SEPARATOR) immediately before `{`.
	if p.at(token.T_BACKSLASH) || p.at(token.T_NS_SEPARATOR) {
		if p.typeAt(p.i+1) == token.T_LBRACE {
			clauseParts = append(clauseParts, p.bump())
			clauseParts = append(clauseParts, p.parseUseGroup())
			return p.intern.Node(KindUseClause, clauseParts...)
		}
	}
	if p.at(token.T_LBRACE) {
		clauseParts = append(clauseParts, p.parseUseGroup())
		return p.intern.Node(KindUseClause, clauseParts...)
	}
	if p.at(token.T_AS) {
		clauseParts = append(clauseParts, p.bump())
		if p.at(token.T_STRING) {
			clauseParts = append(clauseParts, p.intern.Node(KindUnqualifiedName, p.bump()))
		}
	}
	return p.intern.Node(KindUseClause, clauseParts...)
}

func (p *Parser) parseUseGroup() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_LBRACE))
	for {
		if p.at(token.T_RBRACE) {
			break
		}
		// Group items may be function/const-typed: use Foo\{ function bar, const BAZ }
		itemParts := []*GreenNode{}
		if p.at(token.T_FUNCTION) || p.at(token.T_CONST) {
			itemParts = append(itemParts, p.bump())
		}
		itemParts = append(itemParts, p.parseName())
		if p.at(token.T_AS) {
			itemParts = append(itemParts, p.bump())
			if p.at(token.T_STRING) {
				itemParts = append(itemParts, p.intern.Node(KindUnqualifiedName, p.bump()))
			}
		}
		parts = append(parts, p.intern.Node(KindUseClause, itemParts...))
		if p.at(token.T_COMMA) {
			parts = append(parts, p.bump())
			continue
		}
		break
	}
	parts = append(parts, p.expect(token.T_RBRACE))
	return p.intern.Node(KindUseGroup, parts...)
}

func (p *Parser) parseAttributeList() *GreenNode {
	var groups []*GreenNode
	for p.at(token.T_ATTRIBUTE) {
		groups = append(groups, p.parseAttributeGroup())
	}
	return p.intern.Node(KindAttributeList, groups...)
}

func (p *Parser) parseAttributeGroup() *GreenNode {
	hash := p.expect(token.T_ATTRIBUTE) // #[
	var parts []*GreenNode
	parts = append(parts, hash)
	for {
		parts = append(parts, p.parseAttribute())
		if p.at(token.T_COMMA) {
			parts = append(parts, p.bump())
			if p.at(token.T_RBRACKET) {
				break
			}
			continue
		}
		break
	}
	parts = append(parts, p.expect(token.T_RBRACKET))
	return p.intern.Node(KindAttributeGroup, parts...)
}

func (p *Parser) parseAttribute() *GreenNode {
	name := p.parseName()
	children := []*GreenNode{name}
	if p.at(token.T_LPAREN) {
		children = append(children, p.parseArgList())
	}
	return p.intern.Node(KindAttribute, children...)
}

func (p *Parser) parseArgList() *GreenNode {
	open := p.expect(token.T_LPAREN)
	parts := []*GreenNode{open}
	for !p.at(token.T_RPAREN) && !p.at(token.T_EOF) {
		parts = append(parts, p.parseArg())
		if p.at(token.T_COMMA) {
			parts = append(parts, p.bump())
			continue
		}
		break
	}
	parts = append(parts, p.expect(token.T_RPAREN))
	return p.intern.Node(KindArgList, parts...)
}

func (p *Parser) parseArg() *GreenNode {
	return p.parseCallArg()
}

func (p *Parser) parseStringLiteral() *GreenNode {
	return p.intern.Node(KindStringLiteral, p.bump())
}

func (p *Parser) parseInterpolatedString() *GreenNode {
	var parts []*GreenNode
	openDelim := p.tok().Literal
	parts = append(parts, p.bump()) // opening " or `
	for !p.at(token.T_EOF) {
		if p.at(token.T_CONSTANT_STRING) && p.tok().Literal == openDelim {
			parts = append(parts, p.bump())
			break
		}
		switch p.currentType() {
		case token.T_ENCAPSED_AND_WHITESPACE:
			parts = append(parts, p.intern.Node(KindStringPart, p.bump()))
		case token.T_VARIABLE:
			parts = append(parts, p.intern.Node(KindVariablePart, p.bump()))
		case token.T_CURLY_OPEN, token.T_DOLLAR_OPEN_CURLY_BRACES:
			parts = append(parts, p.parseEncapsulatedExpr())
		default:
			parts = append(parts, p.bump())
		}
	}
	return p.intern.Node(KindStringLiteral, parts...)
}

func (p *Parser) parseEncapsulatedExpr() *GreenNode {
	open := p.bump()
	// ${name} — Zend emits T_STRING_VARNAME for the simple identifier form.
	if open.TokenType() == token.T_DOLLAR_OPEN_CURLY_BRACES && p.at(token.T_STRING_VARNAME) {
		name := p.bump()
		close := p.expect(token.T_RBRACE)
		// Represent as VariableExpr so lower can treat it like $name.
		inner := p.intern.Node(KindVariableExpr, name)
		return p.intern.Node(KindEncapsulatedExpr, open, inner, close)
	}
	inner := p.parseExpression()
	close := p.expect(token.T_RBRACE)
	if inner == nil {
		return p.intern.Node(KindEncapsulatedExpr, open, close)
	}
	return p.intern.Node(KindEncapsulatedExpr, open, inner, close)
}

func (p *Parser) parseHeredoc() *GreenNode {
	start := p.bump()
	kind := KindHeredoc
	if start.token != nil && start.token.Type == token.T_START_NOWDOC {
		kind = KindNowdoc
	}
	var parts []*GreenNode
	parts = append(parts, start)
	for !p.at(token.T_EOF) && !p.at(token.T_END_HEREDOC) && !p.at(token.T_END_NOWDOC) {
		switch p.currentType() {
		case token.T_ENCAPSED_AND_WHITESPACE:
			parts = append(parts, p.intern.Node(KindStringPart, p.bump()))
		case token.T_VARIABLE:
			parts = append(parts, p.intern.Node(KindVariablePart, p.bump()))
		case token.T_CURLY_OPEN, token.T_DOLLAR_OPEN_CURLY_BRACES:
			parts = append(parts, p.parseEncapsulatedExpr())
		default:
			parts = append(parts, p.bump())
		}
	}
	if p.at(token.T_END_HEREDOC) || p.at(token.T_END_NOWDOC) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(kind, parts...)
}

// parseFunctionDecl emits a green FunctionDecl/MethodDecl covering signature + body.
// With SkipFunctionBodies, the body is a round-trip-safe KindTokenList blob;
// otherwise the body is a structured KindStatementList.
func (p *Parser) parseFunctionDecl() *GreenNode {
	var parts []*GreenNode
	if mods := p.parseModifierList(); mods != nil {
		parts = append(parts, mods)
	}
	parts = append(parts, p.expect(token.T_FUNCTION))
	if p.at(token.T_AMPERSAND) {
		parts = append(parts, p.bump())
	}
	// Zend keeps keyword tokens (T_LIST, T_DEFAULT, …) after `function`; accept them as names.
	if name := p.parseIdentName(); name != nil {
		parts = append(parts, name)
	}
	parts = append(parts, p.expect(token.T_LPAREN))
	parts = append(parts, p.parseParamList())
	parts = append(parts, p.expect(token.T_RPAREN))
	if p.at(token.T_COLON) {
		parts = append(parts, p.bump())
		parts = append(parts, p.parseType())
	}
	kind := KindFunctionDecl
	if p.at(token.T_LBRACE) {
		if p.SkipFunctionBodies {
			parts = append(parts, p.parseBalancedBlock())
		} else {
			parts = append(parts, p.parseStatementList())
		}
	} else if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
		kind = KindMethodDecl // interface/abstract style
	}
	return p.intern.Node(kind, parts...)
}

// parseIdentName consumes a T_STRING or keyword-identifier (e.g. T_LIST) as an UnqualifiedName.
// PHP allows most keywords as method/function/const names while token_get_all still emits the keyword kind.
func (p *Parser) parseIdentName() *GreenNode {
	if !p.atIdentName() {
		return nil
	}
	return p.intern.Node(KindUnqualifiedName, p.bump())
}

func (p *Parser) atIdentName() bool {
	return isContextualIdent(p.currentType(), p.tok().Literal)
}

// isContextualIdent reports whether a token is usable as a PHP identifier in
// contextual positions (decl names, member names after ->/::, named arguments).
// token_get_all still emits keyword kinds for most of these; Zend accepts them
// as identifiers in those positions.
func isContextualIdent(tt token.TokenType, lit string) bool {
	if tt == token.T_STRING {
		return true
	}
	if lit == "" {
		return false
	}
	switch tt {
	case token.T_LPAREN, token.T_RPAREN, token.T_LBRACE, token.T_RBRACE,
		token.T_LBRACKET, token.T_RBRACKET, token.T_SEMICOLON, token.T_COMMA,
		token.T_AMPERSAND, token.T_ELLIPSIS, token.T_COLON, token.T_DOUBLE_ARROW,
		token.T_ASSIGN, token.T_EOF, token.T_VARIABLE, token.T_NS_SEPARATOR,
		token.T_OBJECT_OPERATOR, token.T_NULLSAFE_OBJECT_OPERATOR, token.T_DOUBLE_COLON,
		token.T_ATTRIBUTE, token.T_OPEN_TAG, token.T_OPEN_TAG_WITH_ECHO, token.T_CLOSE_TAG, token.T_INLINE_HTML,
		token.T_CONSTANT_STRING, token.T_CONSTANT_ENCAPSED_STRING, token.T_LNUMBER, token.T_DNUMBER,
		token.T_START_HEREDOC, token.T_START_NOWDOC, token.T_END_HEREDOC, token.T_END_NOWDOC,
		token.T_ENCAPSED_AND_WHITESPACE, token.T_CURLY_OPEN, token.T_DOLLAR_OPEN_CURLY_BRACES,
		token.T_ILLEGAL:
		return false
	default:
		r := lit[0]
		return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_'
	}
}

func (p *Parser) parseClassLikeDecl() *GreenNode {
	var parts []*GreenNode
	if mods := p.parseModifierList(); mods != nil {
		parts = append(parts, mods)
	}
	var kind Kind
	switch p.currentType() {
	case token.T_CLASS:
		kind = KindClassDecl
	case token.T_INTERFACE:
		kind = KindInterfaceDecl
	case token.T_TRAIT:
		kind = KindTraitDecl
	case token.T_ENUM:
		kind = KindEnumDecl
	default:
		p.errorf("expected class-like declaration")
		return p.intern.Node(KindError, p.bump())
	}
	parts = append(parts, p.bump()) // class|interface|trait|enum
	if p.at(token.T_STRING) {
		parts = append(parts, p.intern.Node(KindUnqualifiedName, p.bump()))
	}
	// enum backing type: enum Suit: string
	if kind == KindEnumDecl && p.at(token.T_COLON) {
		parts = append(parts, p.bump())
		parts = append(parts, p.parseType())
	}
	if p.at(token.T_EXTENDS) {
		parts = append(parts, p.parseExtendsClause())
	}
	if p.at(token.T_IMPLEMENTS) {
		parts = append(parts, p.parseImplementsClause())
	}
	if p.at(token.T_LBRACE) {
		parts = append(parts, p.parseMemberList())
	} else if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(kind, parts...)
}

func (p *Parser) parseExtendsClause() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_EXTENDS))
	parts = append(parts, p.parseName())
	for p.at(token.T_COMMA) {
		parts = append(parts, p.bump())
		parts = append(parts, p.parseName())
	}
	return p.intern.Node(KindExtendsClause, parts...)
}

func (p *Parser) parseImplementsClause() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_IMPLEMENTS))
	parts = append(parts, p.parseName())
	for p.at(token.T_COMMA) {
		parts = append(parts, p.bump())
		parts = append(parts, p.parseName())
	}
	return p.intern.Node(KindImplementsClause, parts...)
}

func (p *Parser) parseMemberList() *GreenNode {
	return p.parseBraceDelimitedList(KindMemberList, func() *GreenNode {
		if p.at(token.T_ATTRIBUTE) {
			return p.parseAttributeList()
		}
		if member := p.tryParseMember(); member != nil {
			return member
		}
		return nil
	})
}

func (p *Parser) parseStatementList() *GreenNode {
	return p.parseBraceDelimitedList(KindStatementList, func() *GreenNode {
		if p.at(token.T_ATTRIBUTE) {
			return p.parseAttributeList()
		}
		if stmt := p.tryParseStructured(); stmt != nil {
			return stmt
		}
		return nil
	})
}

// parseBraceDelimitedList covers `{` items… `}` with bump-fallback for identity.
func (p *Parser) parseBraceDelimitedList(kind Kind, tryItem func() *GreenNode) *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_LBRACE))
	for !p.at(token.T_RBRACE) && !p.at(token.T_EOF) {
		p.discardConsumed()
		if item := tryItem(); item != nil {
			parts = append(parts, item)
			continue
		}
		// Fallback: consume one token so progress continues (identity still holds).
		parts = append(parts, p.bump())
	}
	if p.at(token.T_RBRACE) {
		parts = append(parts, p.bump())
	} else if p.at(token.T_EOF) {
		// Emit a diagnostic + KindMissing close so unclosed class/function
		// bodies surface like classic "expected }" at EOF.
		parts = append(parts, p.expect(token.T_RBRACE))
	}
	return p.intern.Node(kind, parts...)
}

func (p *Parser) tryParseMember() *GreenNode {
	if p.at(token.T_USE) {
		return p.parseUseTraitClause()
	}
	if p.at(token.T_CASE) {
		return p.parseEnumCase()
	}
	// Look past modifiers for member kind.
	i := p.skipModifierTokens(p.i)
	switch p.typeAt(i) {
	case token.T_FUNCTION:
		return p.parseFunctionDecl()
	case token.T_CONST:
		return p.parseClassConstDecl()
	case token.T_VARIABLE:
		return p.parsePropertyDecl()
	default:
		if p.isTypeStartAt(i) {
			// Typed property: [modifiers] type $var
			return p.parsePropertyDecl()
		}
		return nil
	}
}

func (p *Parser) parseUseTraitClause() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_USE))
	parts = append(parts, p.parseName())
	for p.at(token.T_COMMA) {
		parts = append(parts, p.bump())
		parts = append(parts, p.parseName())
	}
	if p.at(token.T_LBRACE) {
		parts = append(parts, p.parseTraitAdaptationList())
	} else if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindUseTraitClause, parts...)
}

func (p *Parser) parseTraitAdaptationList() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_LBRACE))
	for !p.at(token.T_RBRACE) && !p.at(token.T_EOF) {
		if p.at(token.T_SEMICOLON) {
			parts = append(parts, p.intern.Node(KindEmptyStmt, p.bump()))
			continue
		}
		if adapt := p.tryParseTraitAdaptation(); adapt != nil {
			parts = append(parts, adapt)
			continue
		}
		// Keep identity if adaptation shape is unexpected.
		parts = append(parts, p.bump())
	}
	if p.at(token.T_RBRACE) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindTraitAdaptationList, parts...)
}

func (p *Parser) tryParseTraitAdaptation() *GreenNode {
	if !(p.at(token.T_STRING) || p.at(token.T_NS_SEPARATOR) || p.isNameStart()) {
		return nil
	}
	start := p.i
	var parts []*GreenNode
	// Method reference: [Trait::]method
	name := p.parseName()
	if p.at(token.T_DOUBLE_COLON) {
		parts = append(parts, name, p.bump())
		if p.at(token.T_STRING) {
			parts = append(parts, p.intern.Node(KindUnqualifiedName, p.bump()))
		}
	} else {
		parts = append(parts, name)
	}
	switch {
	case p.at(token.T_AS):
		parts = append(parts, p.bump())
		if mods := p.parseVisibilityOnlyModifiers(); mods != nil {
			parts = append(parts, mods)
		}
		if p.at(token.T_STRING) {
			parts = append(parts, p.intern.Node(KindUnqualifiedName, p.bump()))
		}
	case p.at(token.T_INSTEADOF):
		parts = append(parts, p.bump())
		for {
			parts = append(parts, p.parseName())
			if p.at(token.T_COMMA) {
				parts = append(parts, p.bump())
				continue
			}
			break
		}
	default:
		p.i = start
		return nil
	}
	if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindTraitAdaptation, parts...)
}

func (p *Parser) parseVisibilityOnlyModifiers() *GreenNode {
	if p.at(token.T_PUBLIC) || p.at(token.T_PROTECTED) || p.at(token.T_PRIVATE) {
		return p.intern.Node(KindModifierList, p.bump())
	}
	// After T_AS, visibility keywords are lexed as T_STRING (semi-reserved).
	if p.at(token.T_STRING) {
		switch lowercase(p.tok().Literal) {
		case "public", "protected", "private":
			return p.intern.Node(KindModifierList, p.bump())
		}
	}
	return nil
}

func (p *Parser) parseConstDecl() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_CONST))
	for {
		if p.at(token.T_STRING) {
			parts = append(parts, p.intern.Node(KindUnqualifiedName, p.bump()))
		}
		if p.at(token.T_ASSIGN) {
			parts = append(parts, p.bump())
			if expr := p.parseExpression(); expr != nil {
				parts = append(parts, expr)
			} else {
				parts = append(parts, p.parseUntilCommaOrSemi())
			}
		}
		if p.at(token.T_COMMA) {
			parts = append(parts, p.bump())
			continue
		}
		break
	}
	if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindConstDecl, parts...)
}

func (p *Parser) parseDeclareStmt() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_DECLARE))
	parts = append(parts, p.expect(token.T_LPAREN))
	// Directive list as tokens until ')' — keeps identity without a full expr grammar.
	depth := 1
	var dirParts []*GreenNode
	for !p.at(token.T_EOF) && depth > 0 {
		switch p.currentType() {
		case token.T_LPAREN:
			depth++
		case token.T_RPAREN:
			depth--
			if depth == 0 {
				break
			}
		}
		if depth > 0 {
			dirParts = append(dirParts, p.bump())
		}
	}
	if len(dirParts) > 0 {
		parts = append(parts, p.intern.Node(KindTokenList, dirParts...))
	}
	parts = append(parts, p.expect(token.T_RPAREN))
	if p.at(token.T_LBRACE) {
		parts = append(parts, p.parseStatementList())
	} else if p.at(token.T_COLON) {
		parts = append(parts, p.bump())
		parts = append(parts, p.parseColonStatementList(token.T_ENDDECLARE))
		parts = append(parts, p.expect(token.T_ENDDECLARE))
		if p.at(token.T_SEMICOLON) {
			parts = append(parts, p.bump())
		}
	} else if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindDeclareStmt, parts...)
}

func (p *Parser) parseGlobalStmt() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_GLOBAL))
	for {
		if p.at(token.T_VARIABLE) {
			parts = append(parts, p.bump())
		}
		if p.at(token.T_COMMA) {
			parts = append(parts, p.bump())
			continue
		}
		break
	}
	if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindGlobalStmt, parts...)
}

func (p *Parser) parseStaticVarStmt() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_STATIC))
	for {
		if p.at(token.T_VARIABLE) {
			parts = append(parts, p.bump())
		}
		if p.at(token.T_ASSIGN) {
			parts = append(parts, p.bump())
			if expr := p.parseExpression(); expr != nil {
				parts = append(parts, expr)
			} else {
				parts = append(parts, p.parseUntilCommaOrSemi())
			}
		}
		if p.at(token.T_COMMA) {
			parts = append(parts, p.bump())
			continue
		}
		break
	}
	if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindStaticVarStmt, parts...)
}

func (p *Parser) parseEchoStmt() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_ECHO))
	parts = append(parts, p.parseExprListComma()...)
	if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindEchoStmt, parts...)
}

// parseShortEchoStmt parses <?= expr [, expr...] [;] as KindEchoStmt.
func (p *Parser) parseShortEchoStmt() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_OPEN_TAG_WITH_ECHO))
	parts = append(parts, p.parseExprListComma()...)
	if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindEchoStmt, parts...)
}

func (p *Parser) parseReturnStmt() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_RETURN))
	if !p.at(token.T_SEMICOLON) && !p.at(token.T_EOF) {
		if p.skipReturnArrays && p.lex != nil && p.at(token.T_LBRACKET) {
			parts = append(parts, p.parseBalancedBlockSpanLexFor('[', ']'))
		} else if p.skipReturnArrays && p.lex != nil && p.at(token.T_ARRAY) && p.typeAt(p.i+1) == token.T_LPAREN {
			parts = append(parts, p.bump()) // array
			parts = append(parts, p.parseBalancedBlockSpanLexFor('(', ')'))
		} else if expr := p.parseExpression(); expr != nil {
			parts = append(parts, expr)
		}
	}
	if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindReturnStmt, parts...)
}

func (p *Parser) parseExpressionStmt() *GreenNode {
	var parts []*GreenNode
	if expr := p.parseExpression(); expr != nil {
		parts = append(parts, expr)
	} else {
		parts = append(parts, p.parseUntilStmtEnd())
	}
	if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindExpressionStmt, parts...)
}

func (p *Parser) parseBreakStmt() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_BREAK))
	if !p.at(token.T_SEMICOLON) && !p.at(token.T_EOF) {
		if expr := p.parseExpression(); expr != nil {
			parts = append(parts, expr)
		}
	}
	if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindBreakStmt, parts...)
}

func (p *Parser) parseContinueStmt() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_CONTINUE))
	if !p.at(token.T_SEMICOLON) && !p.at(token.T_EOF) {
		if expr := p.parseExpression(); expr != nil {
			parts = append(parts, expr)
		}
	}
	if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindContinueStmt, parts...)
}

func (p *Parser) parseThrowStmt() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_THROW))
	if !p.at(token.T_SEMICOLON) && !p.at(token.T_EOF) {
		if expr := p.parseExpression(); expr != nil {
			parts = append(parts, expr)
		}
	}
	if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindThrowStmt, parts...)
}

func (p *Parser) parseGotoStmt() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_GOTO))
	if p.at(token.T_STRING) {
		parts = append(parts, p.bump())
	}
	if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindGotoStmt, parts...)
}

func (p *Parser) parseLabelStmt() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_STRING))
	parts = append(parts, p.expect(token.T_COLON))
	return p.intern.Node(KindLabelStmt, parts...)
}

func (p *Parser) parseUnsetStmt() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_UNSET))
	parts = p.appendUnsetParenArgs(parts)
	if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindUnsetStmt, parts...)
}

// appendControlBody parses a braced block, alternate colon body until stop, or a single statement.
func (p *Parser) appendControlBody(parts []*GreenNode, stop ...token.TokenType) []*GreenNode {
	if p.at(token.T_LBRACE) {
		return append(parts, p.parseStatementList())
	}
	if p.at(token.T_COLON) {
		parts = append(parts, p.bump())
		return append(parts, p.parseColonStatementList(stop...))
	}
	if stmt := p.tryParseStructured(); stmt != nil {
		return append(parts, stmt)
	}
	// Fallback: consume one statement-ish span as tokens until ';' or block enders.
	var fb [2]*GreenNode
	fbParts := append(fb[:0], p.parseUntilStmtEnd())
	if p.at(token.T_SEMICOLON) {
		fbParts = append(fbParts, p.bump())
	}
	return append(parts, p.intern.Node(KindExpressionStmt, fbParts...))
}

func (p *Parser) atAny(types ...token.TokenType) bool {
	return slices.ContainsFunc(types, p.at)
}

func (p *Parser) parseColonStatementList(stop ...token.TokenType) *GreenNode {
	var parts []*GreenNode
	for !p.at(token.T_EOF) && !p.atAny(stop...) {
		if stmt := p.tryParseStructured(); stmt != nil {
			parts = append(parts, stmt)
			continue
		}
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindStatementList, parts...)
}

func (p *Parser) parseIfStmt() *GreenNode {
	var buf [8]*GreenNode
	parts := append(buf[:0], p.expect(token.T_IF))
	parts = p.appendSimpleParenExpr(parts)
	alt := p.at(token.T_COLON)
	parts = p.appendControlBody(parts, token.T_ELSEIF, token.T_ELSE, token.T_ENDIF)
	for p.at(token.T_ELSEIF) {
		parts = append(parts, p.parseElseIfClause(alt))
	}
	if p.at(token.T_ELSE) {
		parts = append(parts, p.parseElseClause(alt))
	}
	if alt {
		if p.at(token.T_ENDIF) {
			parts = append(parts, p.bump())
		}
		if p.at(token.T_SEMICOLON) {
			parts = append(parts, p.bump())
		}
	}
	return p.intern.Node(KindIfStmt, parts...)
}

func (p *Parser) parseElseIfClause(alt bool) *GreenNode {
	var buf [8]*GreenNode
	parts := append(buf[:0], p.expect(token.T_ELSEIF))
	parts = p.appendSimpleParenExpr(parts)
	if alt {
		parts = p.appendControlBody(parts, token.T_ELSEIF, token.T_ELSE, token.T_ENDIF)
	} else {
		parts = p.appendControlBody(parts)
	}
	return p.intern.Node(KindElseIfClause, parts...)
}

func (p *Parser) parseElseClause(alt bool) *GreenNode {
	var buf [4]*GreenNode
	parts := append(buf[:0], p.expect(token.T_ELSE))
	if alt {
		parts = p.appendControlBody(parts, token.T_ENDIF)
	} else {
		parts = p.appendControlBody(parts)
	}
	return p.intern.Node(KindElseClause, parts...)
}

func (p *Parser) parseWhileStmt() *GreenNode {
	var buf [8]*GreenNode
	parts := append(buf[:0], p.expect(token.T_WHILE))
	parts = p.appendSimpleParenExpr(parts)
	alt := p.at(token.T_COLON)
	parts = p.appendControlBody(parts, token.T_ENDWHILE)
	if alt {
		if p.at(token.T_ENDWHILE) {
			parts = append(parts, p.bump())
		}
		if p.at(token.T_SEMICOLON) {
			parts = append(parts, p.bump())
		}
	}
	return p.intern.Node(KindWhileStmt, parts...)
}

func (p *Parser) parseDoWhileStmt() *GreenNode {
	var buf [8]*GreenNode
	parts := append(buf[:0], p.expect(token.T_DO))
	parts = p.appendControlBody(parts)
	parts = append(parts, p.expect(token.T_WHILE))
	parts = p.appendSimpleParenExpr(parts)
	if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindDoWhileStmt, parts...)
}

func (p *Parser) parseForStmt() *GreenNode {
	var buf [12]*GreenNode
	parts := append(buf[:0], p.expect(token.T_FOR))
	parts = p.appendForParenHeader(parts)
	alt := p.at(token.T_COLON)
	parts = p.appendControlBody(parts, token.T_ENDFOR)
	if alt {
		if p.at(token.T_ENDFOR) {
			parts = append(parts, p.bump())
		}
		if p.at(token.T_SEMICOLON) {
			parts = append(parts, p.bump())
		}
	}
	return p.intern.Node(KindForStmt, parts...)
}

func (p *Parser) parseForeachStmt() *GreenNode {
	var buf [12]*GreenNode
	parts := append(buf[:0], p.expect(token.T_FOREACH))
	parts = p.appendForeachParenHeader(parts)
	alt := p.at(token.T_COLON)
	parts = p.appendControlBody(parts, token.T_ENDFOREACH)
	if alt {
		if p.at(token.T_ENDFOREACH) {
			parts = append(parts, p.bump())
		}
		if p.at(token.T_SEMICOLON) {
			parts = append(parts, p.bump())
		}
	}
	return p.intern.Node(KindForeachStmt, parts...)
}

func (p *Parser) parseSwitchStmt() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_SWITCH))
	parts = p.appendSimpleParenExpr(parts)
	if p.at(token.T_LBRACE) {
		parts = append(parts, p.parseSwitchBlock(false))
	} else if p.at(token.T_COLON) {
		parts = append(parts, p.bump())
		parts = append(parts, p.parseSwitchBlock(true))
		if p.at(token.T_ENDSWITCH) {
			parts = append(parts, p.bump())
		}
		if p.at(token.T_SEMICOLON) {
			parts = append(parts, p.bump())
		}
	}
	return p.intern.Node(KindSwitchStmt, parts...)
}

func (p *Parser) parseSwitchBlock(alt bool) *GreenNode {
	var parts []*GreenNode
	if !alt {
		parts = append(parts, p.expect(token.T_LBRACE))
	}
	for !p.at(token.T_EOF) {
		if !alt && p.at(token.T_RBRACE) {
			break
		}
		if alt && p.at(token.T_ENDSWITCH) {
			break
		}
		if p.at(token.T_CASE) {
			parts = append(parts, p.parseCaseClause(alt))
			continue
		}
		if p.at(token.T_DEFAULT) {
			parts = append(parts, p.parseDefaultClause(alt))
			continue
		}
		if stmt := p.tryParseStructured(); stmt != nil {
			parts = append(parts, stmt)
			continue
		}
		parts = append(parts, p.bump())
	}
	if !alt && p.at(token.T_RBRACE) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindStatementList, parts...)
}

func (p *Parser) parseCaseClause(alt bool) *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_CASE))
	if expr := p.parseExpression(); expr != nil {
		parts = append(parts, expr)
	} else {
		parts = append(parts, p.parseUntilCaseSep())
	}
	if p.at(token.T_COLON) || p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	parts = append(parts, p.parseCaseBody(alt)...)
	return p.intern.Node(KindCaseClause, parts...)
}

func (p *Parser) parseDefaultClause(alt bool) *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_DEFAULT))
	if p.at(token.T_COLON) || p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	parts = append(parts, p.parseCaseBody(alt)...)
	return p.intern.Node(KindDefaultClause, parts...)
}

func (p *Parser) parseUntilCaseSep() *GreenNode {
	var parts []*GreenNode
	depth := 0
	for !p.at(token.T_EOF) {
		if depth == 0 && (p.at(token.T_COLON) || p.at(token.T_SEMICOLON)) {
			break
		}
		switch p.currentType() {
		case token.T_LPAREN, token.T_LBRACKET, token.T_LBRACE:
			depth++
		case token.T_RPAREN, token.T_RBRACKET, token.T_RBRACE:
			if depth > 0 {
				depth--
			}
		}
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindTokenList, parts...)
}

func (p *Parser) parseCaseBody(alt bool) []*GreenNode {
	var parts []*GreenNode
	depth := 0
	for !p.at(token.T_EOF) {
		if depth == 0 && (p.at(token.T_CASE) || p.at(token.T_DEFAULT)) {
			break
		}
		if depth == 0 && !alt && p.at(token.T_RBRACE) {
			break
		}
		if depth == 0 && alt && p.at(token.T_ENDSWITCH) {
			break
		}
		if stmt := p.tryParseStructured(); stmt != nil {
			parts = append(parts, stmt)
			continue
		}
		// Track nested braces so `case 1: { ... }` does not close the switch.
		switch p.currentType() {
		case token.T_LBRACE:
			depth++
		case token.T_RBRACE:
			if depth > 0 {
				depth--
			}
		}
		parts = append(parts, p.bump())
	}
	if len(parts) == 0 {
		return nil
	}
	return []*GreenNode{p.intern.Node(KindStatementList, parts...)}
}

func (p *Parser) parseMatchExprStmt() *GreenNode {
	match := p.parseMatchExpr()
	if p.at(token.T_SEMICOLON) {
		return p.intern.Node(KindExpressionStmt, match, p.bump())
	}
	return p.intern.Node(KindExpressionStmt, match)
}

func (p *Parser) parseMatchExpr() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_MATCH))
	parts = p.appendSimpleParenExpr(parts)
	parts = append(parts, p.expect(token.T_LBRACE))
	for !p.at(token.T_RBRACE) && !p.at(token.T_EOF) {
		if p.at(token.T_COMMA) {
			parts = append(parts, p.bump())
			continue
		}
		start := p.i
		parts = append(parts, p.parseMatchArm())
		if p.i == start {
			// No progress (e.g. bare `:` after mistaken match entry) — bump to
			// avoid unbounded MatchArm allocation.
			parts = append(parts, p.bump())
		}
	}
	if p.at(token.T_RBRACE) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindMatchExpr, parts...)
}

func (p *Parser) parseMatchArm() *GreenNode {
	var parts []*GreenNode
	if p.at(token.T_DEFAULT) {
		parts = append(parts, p.bump())
	} else {
		parts = append(parts, p.parseExprListComma()...)
	}
	if p.at(token.T_DOUBLE_ARROW) {
		parts = append(parts, p.bump())
		if expr := p.parseExpression(); expr != nil {
			parts = append(parts, expr)
		} else {
			parts = append(parts, p.parseUntilMatchArmEnd())
		}
	}
	return p.intern.Node(KindMatchArm, parts...)
}

func (p *Parser) parseUntilMatchArmEnd() *GreenNode {
	var parts []*GreenNode
	depth := 0
	for !p.at(token.T_EOF) {
		if depth == 0 && (p.at(token.T_COMMA) || p.at(token.T_RBRACE)) {
			break
		}
		switch p.currentType() {
		case token.T_LPAREN, token.T_LBRACKET, token.T_LBRACE:
			depth++
		case token.T_RPAREN, token.T_RBRACKET, token.T_RBRACE:
			if depth > 0 {
				depth--
			} else if p.at(token.T_RBRACE) {
				break
			}
		}
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindTokenList, parts...)
}

func (p *Parser) parseTryStmt() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_TRY))
	if p.at(token.T_LBRACE) {
		parts = append(parts, p.parseStatementList())
	}
	for p.at(token.T_CATCH) {
		parts = append(parts, p.parseCatchClause())
	}
	if p.at(token.T_FINALLY) {
		parts = append(parts, p.parseFinallyClause())
	}
	return p.intern.Node(KindTryStmt, parts...)
}

func (p *Parser) parseCatchClause() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_CATCH))
	parts = append(parts, p.expect(token.T_LPAREN))
	if p.isTypeStart() {
		parts = append(parts, p.parseType())
	} else {
		// Fallback token coverage for unusual catch types.
		var inner []*GreenNode
		for !p.at(token.T_EOF) && !p.at(token.T_VARIABLE) && !p.at(token.T_RPAREN) {
			inner = append(inner, p.bump())
		}
		if len(inner) > 0 {
			parts = append(parts, p.intern.Node(KindTokenList, inner...))
		}
	}
	if p.at(token.T_VARIABLE) {
		parts = append(parts, p.bump())
	}
	parts = append(parts, p.expect(token.T_RPAREN))
	if p.at(token.T_LBRACE) {
		parts = append(parts, p.parseStatementList())
	}
	return p.intern.Node(KindCatchClause, parts...)
}

func (p *Parser) parseFinallyClause() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_FINALLY))
	if p.at(token.T_LBRACE) {
		parts = append(parts, p.parseStatementList())
	}
	return p.intern.Node(KindFinallyClause, parts...)
}

func (p *Parser) parseEnumCase() *GreenNode {
	var parts []*GreenNode
	parts = append(parts, p.expect(token.T_CASE))
	if p.at(token.T_STRING) {
		parts = append(parts, p.intern.Node(KindUnqualifiedName, p.bump()))
	}
	if p.at(token.T_ASSIGN) {
		parts = append(parts, p.bump())
		if expr := p.parseExpression(); expr != nil {
			parts = append(parts, expr)
		} else {
			parts = append(parts, p.parseUntilStmtEnd())
		}
	}
	if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindEnumCase, parts...)
}

// The reserved class keyword can occur in a class constant declaration
// syntactically. Preserve its name and original token so semantic analysis
// can report the declaration rather than recovering away the initializer.
func (p *Parser) atClassConstantName() bool {
	return p.at(token.T_STRING) || p.at(token.T_CLASS)
}

func (p *Parser) parseClassConstDecl() *GreenNode {
	var parts []*GreenNode
	if mods := p.parseModifierList(); mods != nil {
		parts = append(parts, mods)
	}
	parts = append(parts, p.expect(token.T_CONST))
	if p.isTypeStart() && !(p.atClassConstantName() && p.typeAt(p.i+1) == token.T_ASSIGN) {
		// Speculative typed const: const Type NAME = ...
		save := p.i
		typ := p.parseType()
		if p.atClassConstantName() {
			parts = append(parts, typ)
		} else {
			p.i = save
		}
	}
	for {
		if p.atClassConstantName() {
			parts = append(parts, p.intern.Node(KindUnqualifiedName, p.bump()))
		}
		if p.at(token.T_ASSIGN) {
			parts = append(parts, p.bump())
			if expr := p.parseExpression(); expr != nil {
				parts = append(parts, expr)
			} else {
				parts = append(parts, p.parseUntilCommaOrSemi())
			}
		}
		if p.at(token.T_COMMA) {
			parts = append(parts, p.bump())
			continue
		}
		break
	}
	if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindClassConstDecl, parts...)
}

func (p *Parser) parsePropertyDecl() *GreenNode {
	var parts []*GreenNode
	if mods := p.parseModifierList(); mods != nil {
		parts = append(parts, mods)
	}
	if p.isTypeStart() && !p.at(token.T_VARIABLE) {
		parts = append(parts, p.parseType())
	}
	for {
		if p.at(token.T_VARIABLE) {
			parts = append(parts, p.bump())
		}
		if p.at(token.T_ASSIGN) {
			parts = append(parts, p.bump())
			if expr := p.parseExpression(); expr != nil {
				parts = append(parts, expr)
			} else {
				parts = append(parts, p.parseUntilCommaOrSemi())
			}
		}
		// PHP 8.4 property hooks: `$prop { get => …; set { … } }` terminates the
		// property (no trailing `;`, and no further comma-separated names).
		if p.at(token.T_LBRACE) {
			parts = append(parts, p.parsePropertyHookList())
			return p.intern.Node(KindPropertyDecl, parts...)
		}
		if p.at(token.T_COMMA) {
			parts = append(parts, p.bump())
			continue
		}
		break
	}
	if p.at(token.T_SEMICOLON) {
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindPropertyDecl, parts...)
}

// parsePropertyHookList covers `{` hook… `}` attached to a property.
func (p *Parser) parsePropertyHookList() *GreenNode {
	return p.parseBraceDelimitedList(KindPropertyHookList, p.parsePropertyHook)
}

// parsePropertyHook covers one get/set hook:
//
//	[attributes] [modifiers] [&] name [( params )] ( ; | => expr ; | { stmts } )
func (p *Parser) parsePropertyHook() *GreenNode {
	var parts []*GreenNode
	if p.at(token.T_ATTRIBUTE) {
		parts = append(parts, p.parseAttributeList())
	}
	i := p.skipModifierTokens(p.i)
	if p.typeAt(i) == token.T_AMPERSAND {
		i++
	}
	if p.typeAt(i) != token.T_STRING {
		if len(parts) != 0 {
			return p.intern.Node(KindError, parts...)
		}
		return nil
	}
	if mods := p.parseModifierList(); mods != nil {
		parts = append(parts, mods)
	}
	if p.at(token.T_AMPERSAND) {
		parts = append(parts, p.bump())
	}
	parts = append(parts, p.bump()) // get / set
	if p.at(token.T_LPAREN) {
		parts = append(parts, p.expect(token.T_LPAREN))
		parts = append(parts, p.parseParamList())
		parts = append(parts, p.expect(token.T_RPAREN))
	}
	switch {
	case p.at(token.T_SEMICOLON):
		parts = append(parts, p.bump())
	case p.at(token.T_DOUBLE_ARROW):
		parts = append(parts, p.bump())
		if expr := p.parseExpression(); expr != nil {
			parts = append(parts, expr)
		}
		if p.at(token.T_SEMICOLON) {
			parts = append(parts, p.bump())
		}
	case p.at(token.T_LBRACE):
		parts = append(parts, p.parseStatementList())
	default:
		// Leave remaining tokens to the hook-list fallback bump so identity holds.
	}
	return p.intern.Node(KindPropertyHook, parts...)
}

func (p *Parser) parseUntilCommaOrSemi() *GreenNode {
	var parts []*GreenNode
	depth := 0
	for !p.at(token.T_EOF) {
		if depth == 0 && (p.at(token.T_COMMA) || p.at(token.T_SEMICOLON)) {
			break
		}
		switch p.currentType() {
		case token.T_LPAREN, token.T_LBRACKET, token.T_LBRACE:
			depth++
		case token.T_RPAREN, token.T_RBRACKET, token.T_RBRACE:
			if depth > 0 {
				depth--
			}
		}
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindTokenList, parts...)
}

func (p *Parser) parseUntilStmtEnd() *GreenNode {
	return p.parseUntilCommaOrSemi()
}

func (p *Parser) parseParamList() *GreenNode {
	var buf [16]*GreenNode
	parts := buf[:0]
	for !p.at(token.T_RPAREN) && !p.at(token.T_EOF) {
		start := p.i
		if p.at(token.T_COMMA) {
			parts = append(parts, p.bump())
			continue
		}
		parts = append(parts, p.parseParam())
		if p.i == start {
			// No progress (e.g. unexpected keyword) — bump to avoid infinite loops.
			parts = append(parts, p.bump())
		}
	}
	return p.intern.Node(KindParamList, parts...)
}

func (p *Parser) parseParam() *GreenNode {
	var buf [8]*GreenNode
	parts := buf[:0]
	if p.at(token.T_ATTRIBUTE) {
		parts = append(parts, p.parseAttributeList())
	}
	mods := p.parseModifierList()
	if mods != nil {
		parts = append(parts, mods)
	}
	if p.isTypeStart() {
		parts = append(parts, p.parseType())
	}
	if p.at(token.T_AMPERSAND) {
		parts = append(parts, p.bump())
	}
	if p.at(token.T_ELLIPSIS) {
		parts = append(parts, p.bump())
	}
	hasVariable := p.at(token.T_VARIABLE)
	if hasVariable {
		parts = append(parts, p.bump())
	}
	if p.at(token.T_ASSIGN) {
		parts = append(parts, p.bump())
		if expr := p.parseExpression(); expr != nil {
			parts = append(parts, expr)
		} else {
			parts = append(parts, p.parseUntilParamEnd())
		}
	}
	if mods != nil && hasVariable && p.at(token.T_LBRACE) {
		parts = append(parts, p.parsePropertyHookList())
	}
	return p.intern.Node(KindParam, parts...)
}

func (p *Parser) isTypeStart() bool {
	return p.isTypeStartAt(p.i)
}

func (p *Parser) isTypeStartAt(i int) bool {
	tt := p.typeAt(i)
	switch tt {
	case token.T_QUESTION, token.T_LPAREN, token.T_NS_SEPARATOR,
		token.T_STRING, token.T_ARRAY, token.T_CALLABLE, token.T_MIXED,
		token.T_NEVER, token.T_TRUE, token.T_FALSE, token.T_NULL,
		token.T_STATIC, token.T_SELF, token.T_PARENT:
		return true
	case token.T_NAMESPACE:
		return p.typeAt(i+1) == token.T_NS_SEPARATOR
	default:
		lit := p.literalAt(i)
		if lit == "" {
			return false
		}
		return isContextualIdent(tt, lit)
	}
}

// nextIsIntersectionType reports whether & at the current position continues an
// intersection type (Foo&Bar), not a by-ref param (&$x) or variadic (&...$x).
func (p *Parser) nextIsIntersectionType() bool {
	if !p.at(token.T_AMPERSAND) {
		return false
	}
	next := p.typeAt(p.i + 1)
	if next == token.T_EOF || next == token.T_VARIABLE || next == token.T_ELLIPSIS {
		return false
	}
	saved := p.i
	p.i++
	ok := p.isTypeStart()
	p.i = saved
	return ok
}

func (p *Parser) parseUntilParamEnd() *GreenNode {
	var parts []*GreenNode
	depth := 0
	for !p.at(token.T_EOF) {
		if depth == 0 && (p.at(token.T_COMMA) || p.at(token.T_RPAREN)) {
			break
		}
		if p.at(token.T_LPAREN) {
			depth++
		} else if p.at(token.T_RPAREN) {
			depth--
		}
		parts = append(parts, p.bump())
	}
	return p.intern.Node(KindTokenList, parts...)
}

func (p *Parser) parseBalancedBlock() *GreenNode {
	// SkipFunctionBodies: cover the brace-balanced span with one opaque token
	// green so we do not Interner.Token/Node every interior body token.
	// Print still identity-slices via green width; lower keeps bodies empty.
	if !p.at(token.T_LBRACE) {
		return p.intern.Node(KindTokenList, p.expect(token.T_LBRACE))
	}
	if p.lex != nil {
		return p.parseBalancedBlockSpanLex()
	}
	start := p.i
	depth := 0
	for !p.at(token.T_EOF) {
		// Encapsed "{$var}" / "${var}" / heredoc {$var} open with
		// T_CURLY_OPEN or T_DOLLAR_OPEN_CURLY_BRACES and close with T_RBRACE.
		// Count those opens so SkipFunctionBodies does not treat the
		// interpolation closer as the end of the method/function body
		// (which would eject later members as top-level functions).
		switch p.currentType() {
		case token.T_LBRACE, token.T_CURLY_OPEN, token.T_DOLLAR_OPEN_CURLY_BRACES:
			depth++
		case token.T_RBRACE:
			depth--
		}
		p.i++
		if depth == 0 {
			break
		}
	}
	w := 0
	for i := start; i < p.i && i < len(p.tokens); i++ {
		w += tokenWidth(p.tokens[i])
	}
	return p.intern.Node(KindTokenList, p.intern.OpaqueSpanToken(w))
}

// parseBalancedBlockSpanLex advances the streaming lexer through a brace-
// balanced body without retaining interior tokens (index-tier LexAll cut).
func (p *Parser) parseBalancedBlockSpanLex() *GreenNode {
	return p.parseBalancedBlockSpanLexFor('{', '}')
}

func (p *Parser) parseBalancedBlockSpanLexFor(openDelim, closeDelim rune) *GreenNode {
	open := p.tok()
	start := tokenCoverStart(open)
	// Drop the already-pulled opener from the retained decl-tier token slice;
	// the opaque green covers its full width including leading trivia.
	p.tokens = p.tokens[:p.i-p.base]
	end, ok := p.lex.SkipBalancedBlockWithEnd(openDelim, closeDelim)
	if err := p.lex.Cancelled(); err != nil {
		p.recordCancellation(err)
	}
	if !ok && !p.cancelled {
		pos := end.Offset
		p.diags = append(p.diags, Diagnostic{
			Message: "unclosed balanced block in skip-bodies span lex",
			Span:    Span{Start: pos, End: pos},
		})
	}
	w := max(end.Offset-start, 0)
	return p.intern.Node(KindTokenList, p.intern.OpaqueSpanToken(w))
}

// tokenCoverStart is the absolute byte offset where tok's leading trivia begins.
func tokenCoverStart(tok token.Token) int {
	start := tok.Pos.Offset
	for _, tr := range tok.LeadingTrivia {
		w := tr.Width()
		if w == 0 {
			w = len(tr.Literal)
		}
		start -= w
	}
	return start
}
