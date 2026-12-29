package syntax

import (
	"encoding/binary"
	"strconv"
	"sync"
	"unsafe"

	"github.com/ayanozturk/tusk/token"
)

// Kind identifies a green/red syntax node.
type Kind uint16

const (
	KindError Kind = iota
	KindToken
	KindMissing
	KindFile
	KindTokenList // flat list of tokens covering a span (tokens-only CST)

	// Names
	KindName
	KindUnqualifiedName
	KindQualifiedName
	KindFullyQualifiedName
	KindRelativeName
	KindNameList

	// Types
	KindNamedType
	KindNullableType
	KindUnionType
	KindIntersectionType
	KindParenthesizedType
	KindPrimitiveType
	KindCallableType

	// Attributes
	KindAttributeList
	KindAttributeGroup
	KindAttribute
	KindArgList
	KindArg
	KindNamedArg

	// Strings / heredoc
	KindStringLiteral
	KindHeredoc
	KindNowdoc
	KindStringPart
	KindVariablePart
	KindEncapsulatedExpr

	// Modifiers / declarations / members
	KindModifierList
	KindClassDecl
	KindInterfaceDecl
	KindTraitDecl
	KindEnumDecl
	KindFunctionDecl
	KindMethodDecl
	KindPropertyDecl
	KindClassConstDecl
	KindEnumCase
	KindParam
	KindParamList
	KindMemberList
	KindExtendsClause
	KindImplementsClause
	KindUseTraitClause
	KindNamespaceDecl
	KindUseDecl
	KindUseClause
	KindUseGroup
	KindCallableParam
	KindCallableParamList
	KindStatementList
	KindEmptyStmt
	KindConstDecl
	KindDeclareStmt
	KindGlobalStmt
	KindStaticVarStmt
	KindEchoStmt
	KindReturnStmt
	KindExpressionStmt
	KindIfStmt
	KindElseIfClause
	KindElseClause
	KindWhileStmt
	KindDoWhileStmt
	KindForStmt
	KindForeachStmt
	KindSwitchStmt
	KindCaseClause
	KindDefaultClause
	KindMatchExpr
	KindMatchArm
	KindTryStmt
	KindCatchClause
	KindFinallyClause
	KindBreakStmt
	KindContinueStmt
	KindThrowStmt
	KindUnsetStmt
	KindGotoStmt
	KindLabelStmt
	KindTraitAdaptationList
	KindTraitAdaptation

	// Expressions
	KindVariableExpr
	KindLiteralExpr
	KindBinaryExpr
	KindUnaryExpr
	KindAssignExpr
	KindTernaryExpr
	KindCallExpr
	KindMemberAccessExpr
	KindNullsafeMemberAccessExpr
	KindArrayAccessExpr
	KindStaticMemberAccessExpr
	KindNewExpr
	KindCloneExpr
	KindCastExpr
	KindParenExpr
	KindArrayExpr
	KindArrayElement
	KindListExpr
	KindPrintExpr
	KindIncludeExpr
	KindThrowExpr
	KindYieldExpr
	KindVariableVariableExpr
	KindFirstClassCallableExpr
	KindClosureExpr
	KindArrowFunctionExpr
	KindAnonymousClass
	KindClosureUseClause

	// Property hooks (PHP 8.4)
	KindPropertyHookList
	KindPropertyHook
)

var kindNames = [...]string{
	KindError:                    "Error",
	KindToken:                    "Token",
	KindMissing:                  "Missing",
	KindFile:                     "File",
	KindTokenList:                "TokenList",
	KindName:                     "Name",
	KindUnqualifiedName:          "UnqualifiedName",
	KindQualifiedName:            "QualifiedName",
	KindFullyQualifiedName:       "FullyQualifiedName",
	KindRelativeName:             "RelativeName",
	KindNameList:                 "NameList",
	KindNamedType:                "NamedType",
	KindNullableType:             "NullableType",
	KindUnionType:                "UnionType",
	KindIntersectionType:         "IntersectionType",
	KindParenthesizedType:        "ParenthesizedType",
	KindPrimitiveType:            "PrimitiveType",
	KindCallableType:             "CallableType",
	KindAttributeList:            "AttributeList",
	KindAttributeGroup:           "AttributeGroup",
	KindAttribute:                "Attribute",
	KindArgList:                  "ArgList",
	KindArg:                      "Arg",
	KindNamedArg:                 "NamedArg",
	KindStringLiteral:            "StringLiteral",
	KindHeredoc:                  "Heredoc",
	KindNowdoc:                   "Nowdoc",
	KindStringPart:               "StringPart",
	KindVariablePart:             "VariablePart",
	KindEncapsulatedExpr:         "EncapsulatedExpr",
	KindModifierList:             "ModifierList",
	KindClassDecl:                "ClassDecl",
	KindInterfaceDecl:            "InterfaceDecl",
	KindTraitDecl:                "TraitDecl",
	KindEnumDecl:                 "EnumDecl",
	KindFunctionDecl:             "FunctionDecl",
	KindMethodDecl:               "MethodDecl",
	KindPropertyDecl:             "PropertyDecl",
	KindClassConstDecl:           "ClassConstDecl",
	KindEnumCase:                 "EnumCase",
	KindParam:                    "Param",
	KindParamList:                "ParamList",
	KindMemberList:               "MemberList",
	KindExtendsClause:            "ExtendsClause",
	KindImplementsClause:         "ImplementsClause",
	KindUseTraitClause:           "UseTraitClause",
	KindNamespaceDecl:            "NamespaceDecl",
	KindUseDecl:                  "UseDecl",
	KindUseClause:                "UseClause",
	KindUseGroup:                 "UseGroup",
	KindCallableParam:            "CallableParam",
	KindCallableParamList:        "CallableParamList",
	KindStatementList:            "StatementList",
	KindEmptyStmt:                "EmptyStmt",
	KindConstDecl:                "ConstDecl",
	KindDeclareStmt:              "DeclareStmt",
	KindGlobalStmt:               "GlobalStmt",
	KindStaticVarStmt:            "StaticVarStmt",
	KindEchoStmt:                 "EchoStmt",
	KindReturnStmt:               "ReturnStmt",
	KindExpressionStmt:           "ExpressionStmt",
	KindIfStmt:                   "IfStmt",
	KindElseIfClause:             "ElseIfClause",
	KindElseClause:               "ElseClause",
	KindWhileStmt:                "WhileStmt",
	KindDoWhileStmt:              "DoWhileStmt",
	KindForStmt:                  "ForStmt",
	KindForeachStmt:              "ForeachStmt",
	KindSwitchStmt:               "SwitchStmt",
	KindCaseClause:               "CaseClause",
	KindDefaultClause:            "DefaultClause",
	KindMatchExpr:                "MatchExpr",
	KindMatchArm:                 "MatchArm",
	KindTryStmt:                  "TryStmt",
	KindCatchClause:              "CatchClause",
	KindFinallyClause:            "FinallyClause",
	KindBreakStmt:                "BreakStmt",
	KindContinueStmt:             "ContinueStmt",
	KindThrowStmt:                "ThrowStmt",
	KindUnsetStmt:                "UnsetStmt",
	KindGotoStmt:                 "GotoStmt",
	KindLabelStmt:                "LabelStmt",
	KindTraitAdaptationList:      "TraitAdaptationList",
	KindTraitAdaptation:          "TraitAdaptation",
	KindVariableExpr:             "VariableExpr",
	KindLiteralExpr:              "LiteralExpr",
	KindBinaryExpr:               "BinaryExpr",
	KindUnaryExpr:                "UnaryExpr",
	KindAssignExpr:               "AssignExpr",
	KindTernaryExpr:              "TernaryExpr",
	KindCallExpr:                 "CallExpr",
	KindMemberAccessExpr:         "MemberAccessExpr",
	KindNullsafeMemberAccessExpr: "NullsafeMemberAccessExpr",
	KindArrayAccessExpr:          "ArrayAccessExpr",
	KindStaticMemberAccessExpr:   "StaticMemberAccessExpr",
	KindNewExpr:                  "NewExpr",
	KindCloneExpr:                "CloneExpr",
	KindCastExpr:                 "CastExpr",
	KindParenExpr:                "ParenExpr",
	KindArrayExpr:                "ArrayExpr",
	KindArrayElement:             "ArrayElement",
	KindListExpr:                 "ListExpr",
	KindPrintExpr:                "PrintExpr",
	KindIncludeExpr:              "IncludeExpr",
	KindThrowExpr:                "ThrowExpr",
	KindYieldExpr:                "YieldExpr",
	KindVariableVariableExpr:     "VariableVariableExpr",
	KindFirstClassCallableExpr:   "FirstClassCallableExpr",
	KindClosureExpr:              "ClosureExpr",
	KindArrowFunctionExpr:        "ArrowFunctionExpr",
	KindAnonymousClass:           "AnonymousClass",
	KindClosureUseClause:         "ClosureUseClause",
	KindPropertyHookList:         "PropertyHookList",
	KindPropertyHook:             "PropertyHook",
}

func (k Kind) String() string {
	if int(k) < len(kindNames) && kindNames[k] != "" {
		return kindNames[k]
	}
	return "Kind(?)"
}

// Span is a half-open byte range into the source buffer.
type Span struct {
	Start int
	End   int
}

func (s Span) Len() int { return s.End - s.Start }

// GreenNode is an immutable, position-independent syntax node.
// Absolute source offsets live on red views only (R1).
// Fields are unexported; construct only via Interner.
type GreenNode struct {
	kind     Kind
	width    int
	token    *greenToken // KindToken / KindMissing; Pos/End cleared
	children []*GreenNode
	// Byte offsets relative to this green's start: content begins after leading
	// trivia on the first token descendant and ends before trailing trivia on
	// token greens; composites span the full width (endRel == width).
	contentStartRel int
	contentEndRel   int
}

// Kind returns the green node kind.
func (g *GreenNode) Kind() Kind {
	if g == nil {
		return KindError
	}
	return g.kind
}

// Width returns the byte width covered by this green (including trivia on tokens).
func (g *GreenNode) Width() int {
	if g == nil {
		return 0
	}
	return g.width
}

// Children returns the immutable child list (do not mutate the slice).
func (g *GreenNode) Children() []*GreenNode {
	if g == nil {
		return nil
	}
	return g.children
}

// TokenType returns the token type for token/missing greens.
func (g *GreenNode) TokenType() token.TokenType {
	if g == nil || g.token == nil {
		return token.T_EOF
	}
	return g.token.Type
}

// HasCommentTrivia reports whether a token has attached comment or doc
// comment trivia, without materializing the public token or trivia slices.
func (g *GreenNode) HasCommentTrivia() bool {
	if g == nil || g.token == nil {
		return false
	}
	for _, trivia := range g.token.trivia {
		if trivia.Type == token.T_COMMENT || trivia.Type == token.T_DOC_COMMENT {
			return true
		}
	}
	return false
}

// Token returns a copy of the position-independent token, if any.
func (g *GreenNode) Token() (token.Token, bool) {
	if g == nil || g.token == nil {
		return token.Token{}, false
	}
	t := g.token
	return token.Token{
		Type: t.Type, Literal: t.Literal,
		LeadingTrivia:  expandTrivia(t.trivia[:t.leading]),
		TrailingTrivia: expandTrivia(t.trivia[t.leading:]),
	}, true
}

func (g *GreenNode) IsToken() bool {
	return g != nil && (g.kind == KindToken || g.kind == KindMissing) && g.token != nil
}

// Interner deduplicates identical position-independent green subtrees.
// src is the owned file buffer used to fingerprint token text when Literal is empty.
// When skipIntern is true, one-shot parses bypass hash-consing maps and allocate
// directly from contiguous slabs for lower CPU and allocation overhead.
type Interner struct {
	src            []byte
	skipIntern     bool
	slabSize       int
	nodes          map[string]*GreenNode
	composites     map[uint64]*GreenNode
	collisions     map[uint64][]*GreenNode
	compositeCount int
	// Allocate immutable nodes and child lists in per-parse blocks.
	tokens []greenToken
	trivia []greenTrivia
	greens []GreenNode
	edges  []*GreenNode
	arena  *fastArena // optional reusable slab arena for one-shot parses
	keyBuf []byte     // reused for Token/OpaqueSpan keys; lookup via string(buf) avoids hit alloc
}

const (
	arenaGreenSlabSize  = 256 // 256 * 64B = 16 KB (fits in lock-free mcache)
	arenaTokenSlabSize  = 256 // 256 * 48B = 12 KB
	arenaTriviaSlabSize = 512 // 512 * 24B = 12 KB
	arenaEdgeSlabSize   = 512 // 512 * 8B  = 4 KB
	arenaMaxPooledSlabs = 64  // cap retained slabs per worker arena
)

type fastArena struct {
	greenSlabs  [][]GreenNode
	tokenSlabs  [][]greenToken
	triviaSlabs [][]greenTrivia
	edgeSlabs   [][]*GreenNode
	gIdx        int
	tIdx        int
	trIdx       int
	eIdx        int
}

var fastArenaPool = sync.Pool{
	New: func() any {
		return &fastArena{}
	},
}

func acquireFastArena() *fastArena {
	return fastArenaPool.Get().(*fastArena)
}

func (a *fastArena) nextGreens() []GreenNode {
	if a.gIdx < len(a.greenSlabs) {
		s := a.greenSlabs[a.gIdx]
		a.gIdx++
		return s
	}
	s := make([]GreenNode, arenaGreenSlabSize)
	a.greenSlabs = append(a.greenSlabs, s)
	a.gIdx++
	return s
}

func (a *fastArena) nextTokens() []greenToken {
	if a.tIdx < len(a.tokenSlabs) {
		s := a.tokenSlabs[a.tIdx]
		a.tIdx++
		return s
	}
	s := make([]greenToken, arenaTokenSlabSize)
	a.tokenSlabs = append(a.tokenSlabs, s)
	a.tIdx++
	return s
}

func (a *fastArena) nextTrivia(minSize int) []greenTrivia {
	if minSize <= arenaTriviaSlabSize && a.trIdx < len(a.triviaSlabs) {
		s := a.triviaSlabs[a.trIdx]
		a.trIdx++
		return s
	}
	if minSize > arenaTriviaSlabSize {
		return make([]greenTrivia, minSize)
	}
	s := make([]greenTrivia, arenaTriviaSlabSize)
	a.triviaSlabs = append(a.triviaSlabs, s)
	a.trIdx++
	return s
}

func (a *fastArena) nextEdges(minSize int) []*GreenNode {
	if minSize <= arenaEdgeSlabSize && a.eIdx < len(a.edgeSlabs) {
		s := a.edgeSlabs[a.eIdx]
		a.eIdx++
		return s
	}
	if minSize > arenaEdgeSlabSize {
		return make([]*GreenNode, minSize)
	}
	s := make([]*GreenNode, arenaEdgeSlabSize)
	a.edgeSlabs = append(a.edgeSlabs, s)
	a.eIdx++
	return s
}

func (a *fastArena) release() {
	if a == nil {
		return
	}
	if len(a.greenSlabs) > arenaMaxPooledSlabs {
		clear(a.greenSlabs[arenaMaxPooledSlabs:])
		a.greenSlabs = a.greenSlabs[:arenaMaxPooledSlabs]
	}
	for i := 0; i < min(a.gIdx, len(a.greenSlabs)); i++ {
		clear(a.greenSlabs[i])
	}
	a.gIdx = 0

	if len(a.tokenSlabs) > arenaMaxPooledSlabs {
		clear(a.tokenSlabs[arenaMaxPooledSlabs:])
		a.tokenSlabs = a.tokenSlabs[:arenaMaxPooledSlabs]
	}
	for i := 0; i < min(a.tIdx, len(a.tokenSlabs)); i++ {
		clear(a.tokenSlabs[i])
	}
	a.tIdx = 0

	if len(a.triviaSlabs) > arenaMaxPooledSlabs {
		clear(a.triviaSlabs[arenaMaxPooledSlabs:])
		a.triviaSlabs = a.triviaSlabs[:arenaMaxPooledSlabs]
	}
	for i := 0; i < min(a.trIdx, len(a.triviaSlabs)); i++ {
		clear(a.triviaSlabs[i])
	}
	a.trIdx = 0

	if len(a.edgeSlabs) > arenaMaxPooledSlabs {
		clear(a.edgeSlabs[arenaMaxPooledSlabs:])
		a.edgeSlabs = a.edgeSlabs[:arenaMaxPooledSlabs]
	}
	for i := 0; i < min(a.eIdx, len(a.edgeSlabs)); i++ {
		clear(a.edgeSlabs[i])
	}
	a.eIdx = 0

	fastArenaPool.Put(a)
}

func initialSlabSize(srcLen int) int {
	s := srcLen / 32
	if s < 16 {
		return 16
	}
	if s > 256 {
		return 256
	}
	return s
}

func (in *Interner) nextSlabSize(minSize int) int {
	s := in.slabSize
	if s < 16 {
		s = 32
	}
	if s < 256 {
		in.slabSize = min(256, s*2)
	}
	if s < minSize {
		return minSize
	}
	return s
}

func NewInterner(src []byte) *Interner {
	return newInterner(src, 0)
}

func newInterner(src []byte, count int) *Interner {
	// Bound speculative map capacity for highly repetitive generated files.
	count = min(count, 16384)
	return &Interner{
		src:        src,
		slabSize:   initialSlabSize(len(src)),
		nodes:      make(map[string]*GreenNode, count/4),
		composites: make(map[uint64]*GreenNode, count/3),
	}
}

func newFastInterner(src []byte) *Interner {
	return &Interner{
		src:        src,
		skipIntern: true,
		slabSize:   initialSlabSize(len(src)),
		arena:      acquireFastArena(),
	}
}

// opaqueSpanSentinel makes IsToken() true for width-only body blobs so Print
// slices source by green width without a real Zend token payload.
var opaqueSpanSentinel = greenToken{Type: token.T_INLINE_HTML}

// OpaqueSpanToken returns a KindToken green covering width source bytes.
// Used by SkipFunctionBodies TokenList blobs to avoid interning every body token.
func (in *Interner) OpaqueSpanToken(width int) *GreenNode {
	if width < 0 {
		width = 0
	}
	if in.skipIntern {
		n := in.newGreen()
		*n = GreenNode{
			kind:            KindToken,
			width:           width,
			token:           &opaqueSpanSentinel,
			contentStartRel: 0,
			contentEndRel:   width,
		}
		return n
	}
	b := in.keyBuf[:0]
	need := 2 + 20
	if cap(b) < need {
		b = make([]byte, 0, need)
	}
	b = append(b, 'o', ':')
	b = strconv.AppendInt(b, int64(width), 10)
	in.keyBuf = b
	if n, ok := in.nodes[string(b)]; ok {
		return n
	}
	key := string(b)
	n := &GreenNode{
		kind:            KindToken,
		width:           width,
		token:           &opaqueSpanSentinel,
		contentStartRel: 0,
		contentEndRel:   width,
	}
	in.nodes[key] = n
	return n
}

func (in *Interner) newGreen() *GreenNode {
	if len(in.greens) == 0 {
		if in.arena != nil {
			in.greens = in.arena.nextGreens()
		} else {
			in.greens = make([]GreenNode, in.nextSlabSize(16))
		}
	}
	n := &in.greens[0]
	in.greens = in.greens[1:]
	return n
}

func (in *Interner) Token(tok token.Token) *GreenNode {
	tok = in.materializeLiterals(tok)
	return in.internToken(&tok)
}

// Lexer tokens already contain trivia text. Keep the buffered token in place
// while looking it up and only copy fields for a new leaf.
func (in *Interner) internToken(tok *token.Token) *GreenNode {
	w := tok.Width() + triviaWidth(tok.LeadingTrivia) + triviaWidth(tok.TrailingTrivia)
	if in.skipIntern {
		t := in.storeToken(tok)
		startRel, endRel := greenTokenContentBounds(w, t)
		n := in.newGreen()
		*n = GreenNode{kind: KindToken, width: w, token: t, contentStartRel: startRel, contentEndRel: endRel}
		return n
	}
	in.buildTokenKey(tok, w)
	if n, ok := in.nodes[string(in.keyBuf)]; ok {
		return n
	}
	key := string(in.keyBuf)
	t := in.storeToken(tok)
	startRel, endRel := greenTokenContentBounds(w, t)
	n := in.newGreen()
	*n = GreenNode{kind: KindToken, width: w, token: t, contentStartRel: startRel, contentEndRel: endRel}
	in.nodes[key] = n
	return n
}

func (in *Interner) Missing(tok token.Token) *GreenNode {
	tok = in.materializeLiterals(tok)
	t := in.storeToken(&tok)
	// Missing tokens are not shared — each recovery site is distinct.
	startRel, endRel := greenTokenContentBounds(0, t)
	return &GreenNode{kind: KindMissing, width: 0, token: t, contentStartRel: startRel, contentEndRel: endRel}
}

func (in *Interner) Node(kind Kind, children ...*GreenNode) *GreenNode {
	if in.skipIntern {
		w := 0
		contentStartRel := 0
		hasContentStart := false
		for _, c := range children {
			if c != nil {
				w += c.width
				if !hasContentStart {
					contentStartRel = c.contentStartRel
					hasContentStart = true
				}
			}
		}
		var ch []*GreenNode
		if size := len(children); size > 0 {
			if len(in.edges) < size {
				if in.arena != nil {
					in.edges = in.arena.nextEdges(size)
				} else {
					in.edges = make([]*GreenNode, in.nextSlabSize(size)*2)
				}
			}
			ch = in.edges[:size:size]
			copy(ch, children)
			in.edges = in.edges[size:]
		}
		n := in.newGreen()
		*n = GreenNode{kind: kind, width: w, children: ch, contentStartRel: contentStartRel, contentEndRel: w}
		return n
	}
	w := 0
	h := uint64(14695981039346656037)
	h ^= uint64(kind)
	h *= 1099511628211
	contentStartRel := 0
	hasContentStart := false
	for _, c := range children {
		var ptr uint64
		if c != nil {
			w += c.width
			ptr = uint64(uintptr(unsafe.Pointer(c)))
			if !hasContentStart {
				contentStartRel = c.contentStartRel
				hasContentStart = true
			}
		}
		h ^= ptr
		h *= 1099511628211
	}
	h ^= uint64(len(children))
	h *= 1099511628211
	hash := h
	existing := in.composites[hash]
	if n := existing; n != nil {
		if greenNodeMatches(n, kind, children) {
			return n
		}
		for _, candidate := range in.collisions[hash] {
			if greenNodeMatches(candidate, kind, children) {
				return candidate
			}
		}
		if len(in.collisions[hash]) == 0 {
			if in.collisions == nil {
				in.collisions = make(map[uint64][]*GreenNode)
			}
			in.collisions[hash] = []*GreenNode{n}
		}
	}

	var ch []*GreenNode
	if size := len(children); size > 0 {
		if len(in.edges) < size {
			in.edges = make([]*GreenNode, max(512, size))
		}
		ch = in.edges[:size:size]
		copy(ch, children)
		in.edges = in.edges[size:]
	}
	n := in.newGreen()
	*n = GreenNode{kind: kind, width: w, children: ch, contentStartRel: contentStartRel, contentEndRel: w}
	if existing == nil {
		in.composites[hash] = n
	} else {
		in.collisions[hash] = append(in.collisions[hash], n)
	}
	in.compositeCount++
	return n
}

func greenNodeMatches(node *GreenNode, kind Kind, children []*GreenNode) bool {
	if node.kind != kind || len(node.children) != len(children) {
		return false
	}
	for i, child := range children {
		if node.children[i] != child {
			return false
		}
	}
	return true
}

// Green leaves have no positions. Store only the text and kind of each
// trivia item, and expand to public tokens only when explicitly requested.
type greenTrivia struct {
	Type    token.TokenType
	Literal string
}

type greenToken struct {
	Literal string
	trivia  []greenTrivia
	leading int32
	Type    token.TokenType
}

func expandTrivia(items []greenTrivia) []token.Token {
	if len(items) == 0 {
		return nil
	}
	out := make([]token.Token, len(items))
	for i, t := range items {
		out[i].Type = t.Type
		out[i].Literal = t.Literal
	}
	return out
}

func (in *Interner) storeToken(tok *token.Token) *greenToken {
	if len(in.tokens) == 0 {
		if in.arena != nil {
			in.tokens = in.arena.nextTokens()
		} else {
			in.tokens = make([]greenToken, in.nextSlabSize(16))
		}
	}
	t := &in.tokens[0]
	in.tokens = in.tokens[1:]
	t.Type, t.Literal = tok.Type, tok.Literal
	leading := len(tok.LeadingTrivia)
	t.leading = int32(leading)
	size := leading + len(tok.TrailingTrivia)
	if size > 0 {
		if len(in.trivia) < size {
			if in.arena != nil {
				in.trivia = in.arena.nextTrivia(size)
			} else {
				in.trivia = make([]greenTrivia, in.nextSlabSize(size))
			}
		}
		t.trivia = in.trivia[:size:size]
		in.trivia = in.trivia[size:]
		for i := range tok.LeadingTrivia {
			tr := &tok.LeadingTrivia[i]
			t.trivia[i] = greenTrivia{tr.Type, tr.Literal}
		}
		for i := range tok.TrailingTrivia {
			tr := &tok.TrailingTrivia[i]
			t.trivia[leading+i] = greenTrivia{tr.Type, tr.Literal}
		}
	}
	return t
}

func greenTokenContentBounds(width int, t *greenToken) (startRel, endRel int) {
	endRel = width
	for _, tr := range t.trivia[:t.leading] {
		startRel += len(tr.Literal)
	}
	for _, tr := range t.trivia[t.leading:] {
		endRel -= len(tr.Literal)
	}
	return
}

// Len reports how many distinct greens are currently interned (tests/metrics).
func (in *Interner) Len() int {
	if in == nil {
		return 0
	}
	return len(in.nodes) + in.compositeCount
}

func (in *Interner) materializeLiterals(tok token.Token) token.Token {
	if in == nil || len(in.src) == 0 {
		return tok
	}
	if tok.Literal == "" && tok.End.Offset > tok.Pos.Offset &&
		tok.Pos.Offset >= 0 && tok.End.Offset <= len(in.src) {
		tok.Literal = string(in.src[tok.Pos.Offset:tok.End.Offset])
	}
	if len(tok.LeadingTrivia) > 0 {
		tok.LeadingTrivia = materializeTriviaLiterals(in.src, tok.LeadingTrivia)
	}
	if len(tok.TrailingTrivia) > 0 {
		tok.TrailingTrivia = materializeTriviaLiterals(in.src, tok.TrailingTrivia)
	}
	return tok
}

func materializeTriviaLiterals(src []byte, triv []token.Token) []token.Token {
	// Lexer paths already fill trivia Literal. Skip the slice copy when there
	// is nothing to materialize — hot Interner.Token paid ~8% WP alloc here.
	needCopy := false
	for i := range triv {
		if triv[i].Literal == "" && triv[i].End.Offset > triv[i].Pos.Offset &&
			triv[i].Pos.Offset >= 0 && triv[i].End.Offset <= len(src) {
			needCopy = true
			break
		}
	}
	if !needCopy {
		return triv
	}
	out := make([]token.Token, len(triv))
	copy(out, triv)
	for i := range out {
		if out[i].Literal == "" && out[i].End.Offset > out[i].Pos.Offset &&
			out[i].Pos.Offset >= 0 && out[i].End.Offset <= len(src) {
			out[i].Literal = string(src[out[i].Pos.Offset:out[i].End.Offset])
		}
	}
	return out
}

func (in *Interner) buildTokenKey(tok *token.Token, w int) {
	// Length prefixes keep arbitrary PHP text distinct from key metadata.
	b := append(in.keyBuf[:0], 't')
	b = binary.LittleEndian.AppendUint16(b, uint16(tok.Type))
	b = binary.AppendUvarint(b, uint64(w))
	b = appendTriviaKeyBytes(b, tok.LeadingTrivia)
	b = appendTriviaKeyBytes(b, tok.TrailingTrivia)
	in.keyBuf = append(b, tok.Literal...)
}

func appendTriviaKeyBytes(b []byte, triv []token.Token) []byte {
	b = binary.AppendUvarint(b, uint64(len(triv)))
	for i := range triv {
		tr := &triv[i]
		b = binary.LittleEndian.AppendUint16(b, uint16(tr.Type))
		b = binary.AppendUvarint(b, uint64(tokenWidth(*tr)))
		b = binary.AppendUvarint(b, uint64(len(tr.Literal)))
		b = append(b, tr.Literal...)
	}
	return b
}

func tokenWidth(tok token.Token) int {
	return leadingTriviaWidth(tok) + tok.Width() + trailingTriviaWidth(tok)
}
