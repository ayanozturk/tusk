package analyse

import (
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/ayanozturk/tusk/syntax"
	"github.com/ayanozturk/tusk/token"
)

// BindMode selects declaration-tier vs complete reference binding (R3).
// Do not conflate: declaration indexing is for symbol discovery only;
// project-wide rename/refs require BindModeReferences (full parse+bind).
type BindMode int

const (
	// BindModeDeclarations parses with SkipFunctionBodies — symbol discovery only.
	BindModeDeclarations BindMode = iota
	// BindModeReferences fully parses and binds — required before project rename/refs.
	BindModeReferences
)

// NameUse records a bound name occurrence for references/rename.
type NameUse struct {
	NodeID      int
	URI         string
	Span        syntax.Span // exact leaf-identifier byte span (no trivia)
	StartLine   int         // 0-based LSP line
	StartChar   int         // 0-based UTF-16 code units
	EndLine     int
	EndChar     int
	Written     string
	Resolved    string // FQN when known (no leading \)
	Kind        string // class|interface|trait|enum|function|method|property|const|attr|type|name
	Owner       string // owning type FQN for members (no leading \)
	Declaration bool   // true when this occurrence declares the matched symbol
}

// UsageGraph maps name-node ids to resolved symbols for one file (or merge unit).
type UsageGraph struct {
	Uses []NameUse
}

// ProjectUsageGraph is a project-scoped binder index: URI → uses, with
// reverse lookup by resolved FQN (+ kind/owner). Unqualified spelling maps are
// not used for project rename/refs (avoids A\Foo vs B\Foo collisions — R2).
type ProjectUsageGraph struct {
	mu    sync.RWMutex
	byURI map[string][]NameUse
	// byResolve maps lower(resolved) -> set of URIs that contain at least one
	// use of that symbol. Storing URIs instead of duplicating []NameUse slices
	// per (symbol, uri) avoids ~1 GiB of redundant maps and slices on large
	// workspaces while keeping RemoveFile O(1) for popular symbols via set
	// promotion.
	byResolve map[string]uriBucket
}

const uriBucketMapThreshold = 8

type uriBucket struct {
	single string
	many   []string
	set    map[string]struct{}
}

func (b *uriBucket) add(uri string) {
	if b.set != nil {
		b.set[uri] = struct{}{}
		return
	}
	if b.single == "" && len(b.many) == 0 {
		b.single = uri
		return
	}
	if b.single != "" {
		if b.single == uri {
			return
		}
		b.many = []string{b.single, uri}
		b.single = ""
		return
	}
	for _, existing := range b.many {
		if existing == uri {
			return
		}
	}
	if len(b.many) >= uriBucketMapThreshold {
		b.set = make(map[string]struct{}, len(b.many)+1)
		for _, existing := range b.many {
			b.set[existing] = struct{}{}
		}
		b.set[uri] = struct{}{}
		b.many = nil
		return
	}
	b.many = append(b.many, uri)
}

func (b *uriBucket) remove(uri string) bool {
	if b.set != nil {
		delete(b.set, uri)
		return len(b.set) == 0
	}
	if b.single != "" {
		if b.single == uri {
			b.single = ""
			return true
		}
		return false
	}
	for i, existing := range b.many {
		if existing == uri {
			last := len(b.many) - 1
			b.many[i] = b.many[last]
			b.many[last] = ""
			b.many = b.many[:last]
			if len(b.many) == 1 {
				b.single = b.many[0]
				b.many = nil
			}
			return len(b.many) == 0 && b.single == ""
		}
	}
	return len(b.many) == 0
}

func (b *uriBucket) forEach(fn func(uri string)) {
	if b.single != "" {
		fn(b.single)
		return
	}
	if b.set != nil {
		for uri := range b.set {
			fn(uri)
		}
		return
	}
	for _, uri := range b.many {
		fn(uri)
	}
}

func NewProjectUsageGraph() *ProjectUsageGraph {
	return &ProjectUsageGraph{
		byURI:     make(map[string][]NameUse),
		byResolve: make(map[string]uriBucket),
	}
}

// PutFile replaces all uses for uri.
func (g *ProjectUsageGraph) PutFile(uri string, uses []NameUse) {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.removeFileLocked(uri)
	if len(uses) == 0 {
		return
	}
	copied := append([]NameUse(nil), uses...)
	for i := range copied {
		copied[i].URI = uri
	}
	g.byURI[uri] = copied
	seen := make(map[string]struct{}, min(len(copied), 16))
	for _, u := range copied {
		r := strings.ToLower(strings.TrimPrefix(u.Resolved, `\`))
		if r == "" {
			continue
		}
		if _, dup := seen[r]; dup {
			continue
		}
		seen[r] = struct{}{}
		bucket := g.byResolve[r]
		bucket.add(uri)
		g.byResolve[r] = bucket
	}
}

// RemoveFile drops uses for uri.
func (g *ProjectUsageGraph) RemoveFile(uri string) {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.removeFileLocked(uri)
}

func (g *ProjectUsageGraph) removeFileLocked(uri string) {
	old := g.byURI[uri]
	if len(old) == 0 {
		delete(g.byURI, uri)
		return
	}
	delete(g.byURI, uri)
	seen := make(map[string]struct{}, min(len(old), 16))
	for _, u := range old {
		r := strings.ToLower(strings.TrimPrefix(u.Resolved, `\`))
		if r == "" {
			continue
		}
		if _, ok := seen[r]; ok {
			continue
		}
		seen[r] = struct{}{}
		bucket, ok := g.byResolve[r]
		if !ok {
			continue
		}
		if bucket.remove(uri) {
			delete(g.byResolve, r)
		} else {
			g.byResolve[r] = bucket
		}
	}
}

// UsesForURI returns a copy of uses currently stored for uri.
func (g *ProjectUsageGraph) UsesForURI(uri string) []NameUse {
	if g == nil || uri == "" {
		return nil
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	return append([]NameUse(nil), g.byURI[uri]...)
}

// FindByResolved returns uses whose Resolved FQN equals name (no unqualified fallback).
func (g *ProjectUsageGraph) FindByResolved(name string) []NameUse {
	if g == nil || name == "" {
		return nil
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	key := strings.ToLower(strings.TrimPrefix(name, `\`))
	bucket, ok := g.byResolve[key]
	if !ok {
		return nil
	}
	var out []NameUse
	bucket.forEach(func(uri string) {
		for _, u := range g.byURI[uri] {
			if strings.EqualFold(strings.TrimPrefix(u.Resolved, `\`), key) {
				out = append(out, u)
			}
		}
	})
	return out
}

// FindMatching returns project uses matching the bound symbol identity at the cursor:
// same Resolved FQN and Kind. Owner must match for members (method/property/const);
// class-like names (class/type/…) allow an empty Owner on either side so a top-level
// type decl still matches uses recorded inside methods (Owner=enclosing class).
// Never matches via unqualified spelling alone.
func (g *ProjectUsageGraph) FindMatching(needle NameUse) []NameUse {
	if g == nil {
		return nil
	}
	resolved := strings.ToLower(strings.TrimPrefix(needle.Resolved, `\`))
	if resolved == "" {
		return nil
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	bucket, ok := g.byResolve[resolved]
	if !ok {
		return nil
	}
	var out []NameUse
	bucket.forEach(func(uri string) {
		for _, u := range g.byURI[uri] {
			if !strings.EqualFold(strings.TrimPrefix(u.Resolved, `\`), resolved) {
				continue
			}
			if needle.Kind != "" && u.Kind != "" && !kindsCompatible(needle.Kind, u.Kind) {
				continue
			}
			if !ownersCompatible(needle, u) {
				continue
			}
			out = append(out, u)
		}
	})
	return out
}

// FindByName returns project uses with the given resolved FQN.
// Unqualified names only match globally-resolved uses (Resolved == name), never
// every Foo spelling across namespaces (R2 gate).
func (g *ProjectUsageGraph) FindByName(name string) []NameUse {
	return g.FindByResolved(name)
}

func kindsCompatible(a, b string) bool {
	if a == b {
		return true
	}
	return isClassLikeBindKind(a) && isClassLikeBindKind(b)
}

func isClassLikeBindKind(k string) bool {
	switch k {
	case "class", "interface", "trait", "enum", "type", "name", "attr":
		return true
	default:
		return false
	}
}

// ownersCompatible enforces Owner for members; class-like symbols tolerate a
// blank Owner on either side (type decls are bound before Owner is set).
func ownersCompatible(needle, u NameUse) bool {
	nOwner := strings.ToLower(strings.TrimPrefix(needle.Owner, `\`))
	uOwner := strings.ToLower(strings.TrimPrefix(u.Owner, `\`))
	if nOwner == uOwner {
		return true
	}
	classLike := (needle.Kind == "" || isClassLikeBindKind(needle.Kind)) &&
		(u.Kind == "" || isClassLikeBindKind(u.Kind))
	if classLike && (nOwner == "" || uOwner == "") {
		return true
	}
	return false
}

// Binder resolves syntax.Name nodes using the current namespace + import aliases.
type Binder struct {
	Namespace       string
	Aliases         map[string]string
	FunctionAliases map[string]string
	ConstAliases    map[string]string
	URI             string
	Owner           string // current class-like FQN for member ownership
	NextID          int
	Graph           UsageGraph
	src             []byte
	lines           token.LineTable
}

func NewBinder(namespace string, aliases map[string]string) *Binder {
	if aliases == nil {
		aliases = map[string]string{}
	}
	return &Binder{
		Namespace:       namespace,
		Aliases:         aliases,
		FunctionAliases: map[string]string{},
		ConstAliases:    map[string]string{},
	}
}

// BindName resolves a syntax name node and records a usage with exact leaf span.
func (b *Binder) BindName(n *syntax.RedNode, kind string) string {
	if n == nil || b == nil {
		return ""
	}
	written := syntax.NameText(n)
	resolved := b.resolve(written)
	if kind == "name" && !strings.Contains(written, `\`) {
		if target, ok := b.ConstAliases[strings.ToLower(written)]; ok {
			kind = "const"
			resolved = target
		}
	}
	switch kind {
	case "function":
		resolved = b.resolveFunction(written)
	case "const":
		resolved = b.resolveConst(written)
	}
	return b.recordNameUse(n, nameLeafSpan(n), written, resolved, kind, false)
}

func (b *Binder) BindDeclarationName(n *syntax.RedNode, kind string) string {
	if n == nil || b == nil {
		return ""
	}
	written := syntax.NameText(n)
	resolved := b.resolve(written)
	if kind == "function" {
		resolved = b.resolveFunction(written)
	}
	return b.recordNameUse(n, nameLeafSpan(n), written, resolved, kind, true)
}

// BindPropertyDecl records a property declaration from a T_VARIABLE token node
// (e.g. `$prop` under KindPropertyDecl). Written keeps the `$`; Resolved uses
// the bare name so FindMatching can join decls with `->prop` / `::$prop` uses.
func (b *Binder) BindPropertyDecl(n *syntax.RedNode) string {
	if n == nil || b == nil {
		return ""
	}
	written := tokenSignificantText(n)
	if written == "" || !strings.HasPrefix(written, "$") {
		return ""
	}
	return b.bindMemberUse(n, written, "property", b.Owner, true)
}

// BindMemberUse records a member-access use site (property, method, or const).
// written is the identifier leaf as in source (`prop`, `$stat`, `bar`).
func (b *Binder) BindMemberUse(n *syntax.RedNode, written, kind string) string {
	return b.bindMemberUse(n, written, kind, b.Owner, false)
}

func (b *Binder) bindMemberDeclarationName(n *syntax.RedNode, kind string) string {
	if n == nil || b == nil {
		return ""
	}
	written := syntax.NameText(n)
	resolved := memberResolved(b.Owner, written)
	return b.recordNameUse(n, nameLeafSpan(n), written, resolved, kind, true)
}

func (b *Binder) bindMemberUse(n *syntax.RedNode, written, kind, owner string, declaration bool) string {
	if n == nil || b == nil || written == "" || kind == "" {
		return ""
	}
	resolveAs := strings.TrimPrefix(written, "$")
	resolved := b.resolve(resolveAs)
	if owner != "" {
		resolved = memberResolved(owner, resolveAs)
	}
	previousOwner := b.Owner
	b.Owner = owner
	result := b.recordNameUse(n, significantTokenSpan(n), written, resolved, kind, declaration)
	b.Owner = previousOwner
	return result
}

// recordNameUse appends a NameUse with UTF-16 LSP positions filled from binder
// source or the red node's file.
func (b *Binder) recordNameUse(n *syntax.RedNode, span syntax.Span, written, resolved, kind string, declaration bool) string {
	b.NextID++
	use := NameUse{
		NodeID:      b.NextID,
		URI:         b.URI,
		Span:        span,
		Written:     written,
		Resolved:    resolved,
		Kind:        kind,
		Owner:       b.Owner,
		Declaration: declaration,
	}
	src, lines := b.src, b.lines
	if len(src) == 0 || len(lines) == 0 {
		if n != nil && n.File != nil && len(n.File.Lines) > 0 {
			src, lines = n.File.Source, n.File.Lines
		}
	}
	if len(src) > 0 && len(lines) > 0 {
		sl, sc := offsetToUTF16(src, lines, span.Start)
		el, ec := offsetToUTF16(src, lines, span.End)
		use.StartLine, use.StartChar = sl, sc
		use.EndLine, use.EndChar = el, ec
	}
	b.Graph.Uses = append(b.Graph.Uses, use)
	return resolved
}

// tokenSignificantText returns the significant (non-trivia) text of a token node.
func tokenSignificantText(n *syntax.RedNode) string {
	if n == nil || n.Green == nil || !n.Green.IsToken() {
		return ""
	}
	tok, ok := n.Green.Token()
	if !ok {
		return ""
	}
	if tok.Literal != "" {
		return tok.Literal
	}
	span := significantTokenSpan(n)
	if n.File != nil && span.Start >= 0 && span.End <= len(n.File.Source) && span.Start <= span.End {
		return string(n.File.Source[span.Start:span.End])
	}
	return ""
}

// nameLeafSpan returns the byte span of the last identifier token in a name
// (exact rename/edit range — no leading trivia / namespace prefixes).
func nameLeafSpan(n *syntax.RedNode) syntax.Span {
	if n == nil || n.Green == nil {
		return syntax.Span{}
	}
	if span, ok := lastStringTokenSpan(n.Green, n.Offset); ok {
		return span
	}
	return n.Span()
}

func lastStringTokenSpan(green *syntax.GreenNode, offset int) (syntax.Span, bool) {
	if green == nil {
		return syntax.Span{}, false
	}
	if green.IsToken() {
		return stringTokenSpan(green, offset)
	}
	kids := green.Children()
	childEnd := offset + green.Width()
	for i := len(kids) - 1; i >= 0; i-- {
		g := kids[i]
		if g == nil {
			continue
		}
		childStart := childEnd - g.Width()
		if span, ok := lastStringTokenSpan(g, childStart); ok {
			return span, true
		}
		childEnd = childStart
	}
	return syntax.Span{}, false
}

func stringTokenSpan(green *syntax.GreenNode, offset int) (syntax.Span, bool) {
	if green.TokenType() != token.T_STRING {
		return syntax.Span{}, false
	}
	tok, ok := green.Token()
	if !ok {
		return syntax.Span{Start: offset, End: offset + green.Width()}, true
	}
	lead := 0
	for _, tr := range tok.LeadingTrivia {
		w := tr.Width()
		if w == 0 {
			w = len(tr.Literal)
		}
		lead += w
	}
	sig := tok.Width()
	if sig == 0 && tok.Type != token.T_EOF {
		sig = len(tok.Literal)
	}
	return syntax.Span{Start: offset + lead, End: offset + lead + sig}, true
}

func significantTokenSpan(n *syntax.RedNode) syntax.Span {
	if n == nil || n.Green == nil || !n.Green.IsToken() {
		if n == nil {
			return syntax.Span{}
		}
		return n.Span()
	}
	tok, ok := n.Green.Token()
	if !ok {
		return n.Span()
	}
	lead := 0
	for _, tr := range tok.LeadingTrivia {
		w := tr.Width()
		if w == 0 {
			w = len(tr.Literal)
		}
		lead += w
	}
	sig := tok.Width()
	if sig == 0 {
		sig = len(tok.Literal)
	}
	start := n.Offset + lead
	return syntax.Span{Start: start, End: start + sig}
}

// offsetToUTF16 returns 0-based line and UTF-16 code-unit column for a byte offset.
func offsetToUTF16(src []byte, lines token.LineTable, offset int) (line, col int) {
	if offset < 0 {
		offset = 0
	}
	if offset > len(src) {
		offset = len(src)
	}
	line, _ = offsetLineCol(lines, offset)
	lineStart := 0
	if line >= 0 && line < len(lines) {
		lineStart = lines[line]
	}
	if lineStart > offset {
		lineStart = 0
	}
	col = utf16CodeUnits(src[lineStart:offset])
	return line, col
}

func utf16CodeUnits(b []byte) int {
	units := 0
	for len(b) > 0 {
		r, size := decodeRune(b)
		units += utf16.RuneLen(r)
		if size <= 0 {
			break
		}
		b = b[size:]
	}
	return units
}

func decodeRune(b []byte) (r rune, size int) {
	if len(b) == 0 {
		return 0, 0
	}
	if b[0] < 0x80 {
		return rune(b[0]), 1
	}
	switch {
	case b[0]&0xE0 == 0xC0 && len(b) >= 2:
		return rune(b[0]&0x1F)<<6 | rune(b[1]&0x3F), 2
	case b[0]&0xF0 == 0xE0 && len(b) >= 3:
		return rune(b[0]&0x0F)<<12 | rune(b[1]&0x3F)<<6 | rune(b[2]&0x3F), 3
	case b[0]&0xF8 == 0xF0 && len(b) >= 4:
		return rune(b[0]&0x07)<<18 | rune(b[1]&0x3F)<<12 | rune(b[2]&0x3F)<<6 | rune(b[3]&0x3F), 4
	default:
		return rune(b[0]), 1
	}
}

// offsetLineCol returns 0-based line and byte column for a byte offset.
func offsetLineCol(lines token.LineTable, offset int) (line, col int) {
	if len(lines) == 0 {
		return 0, offset
	}
	lo, hi := 0, len(lines)-1
	for lo <= hi {
		mid := (lo + hi) / 2
		if lines[mid] <= offset {
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	idx := hi
	if idx < 0 {
		idx = 0
	}
	return idx, offset - lines[idx]
}

// UseAtOffset returns the innermost NameUse whose Span covers offset.
// Spans are treated as inclusive on End so a caret after the last char still hits.
func UseAtOffset(uses []NameUse, offset int) (NameUse, bool) {
	var best NameUse
	found := false
	bestLen := int(^uint(0) >> 1)
	for _, u := range uses {
		if u.Span.End <= u.Span.Start {
			continue
		}
		if offset < u.Span.Start || offset > u.Span.End {
			continue
		}
		spanLen := u.Span.End - u.Span.Start
		if !found || spanLen < bestLen || (spanLen == bestLen && u.Span.Start >= best.Span.Start) {
			best = u
			bestLen = spanLen
			found = true
		}
	}
	return best, found
}

// BindModeName documents the two index modes (R3).
func BindModeName(m BindMode) string {
	switch m {
	case BindModeDeclarations:
		return "declarations"
	case BindModeReferences:
		return "references"
	default:
		return "unknown"
	}
}

// BindFile binds names under the given mode (R3 separation).
func BindFile(uri string, src []byte, mode BindMode) UsageGraph {
	switch mode {
	case BindModeDeclarations:
		return bindSyntaxFile(uri, src, true)
	default:
		return bindSyntaxFile(uri, src, false)
	}
}

// BindSyntaxFile fully parses src and records every name use (reference-complete).
// Namespace scopes and import aliases are taken per-namespace from the syntax tree.
func BindSyntaxFile(uri string, src []byte, namespace string, aliases map[string]string) UsageGraph {
	_ = namespace
	_ = aliases
	return bindSyntaxFile(uri, src, false)
}

// BindSyntaxFileForIndex parses src skipping function/method bodies (declaration index).
// Not sufficient alone for project-wide rename/refs (R3).
func BindSyntaxFileForIndex(uri string, src []byte, namespace string, aliases map[string]string) UsageGraph {
	_ = namespace
	_ = aliases
	return bindSyntaxFile(uri, src, true)
}

// BindSyntaxResult binds names from an already-parsed syntax tree (no re-lex/re-parse).
// Callers that already hold a ParseResult should use this instead of BindSyntaxFile*
// so index/rename paths share one parse (Strom dual-lex cutover vertical slice).
func BindSyntaxResult(uri string, res *syntax.ParseResult) UsageGraph {
	if res == nil || res.File == nil || res.File.Root == nil {
		return UsageGraph{}
	}
	b := NewBinder("", map[string]string{})
	b.URI = uri
	b.src = res.File.Source
	b.lines = res.File.Lines
	w := &binderWalk{b: b}
	w.walkFile(res.File.Root)
	return b.Graph
}

func bindSyntaxFile(uri string, src []byte, skipBodies bool) UsageGraph {
	var res *syntax.ParseResult
	if skipBodies {
		res = syntax.ParseForIndex(src)
	} else {
		res = syntax.Parse(src)
	}
	return BindSyntaxResult(uri, res)
}

type binderWalk struct {
	b        *Binder
	varTypes map[string]string
}

type scopeSnap struct {
	ns              string
	aliases         map[string]string
	functionAliases map[string]string
	constAliases    map[string]string
	owner           string
	varTypes        map[string]string
}

func (w *binderWalk) saveScope() scopeSnap {
	aliases := make(map[string]string, len(w.b.Aliases))
	for k, v := range w.b.Aliases {
		aliases[k] = v
	}
	functionAliases := cloneStringMap(w.b.FunctionAliases)
	constAliases := cloneStringMap(w.b.ConstAliases)
	return scopeSnap{ns: w.b.Namespace, aliases: aliases, functionAliases: functionAliases, constAliases: constAliases, owner: w.b.Owner, varTypes: cloneStringMap(w.varTypes)}
}

func (w *binderWalk) restoreScope(s scopeSnap) {
	w.b.Namespace = s.ns
	w.b.Aliases = s.aliases
	w.b.FunctionAliases = s.functionAliases
	w.b.ConstAliases = s.constAliases
	w.b.Owner = s.owner
	w.varTypes = s.varTypes
}

func cloneStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (w *binderWalk) walkFile(n *syntax.RedNode) {
	if n == nil {
		return
	}
	if n.Kind() == syntax.KindStatementList {
		w.walkStatementList(n)
		return
	}
	n.ForEachChildDesc(func(green *syntax.GreenNode, offset int) bool {
		child := syntax.RedNode{File: n.File, Parent: n, Green: green, Offset: offset}
		if green.Kind() == syntax.KindStatementList {
			w.walkStatementList(&child)
			return true
		}
		w.walk(&child)
		return true
	})
}

func (w *binderWalk) walkStatementList(n *syntax.RedNode) {
	n.ForEachChildDesc(func(green *syntax.GreenNode, offset int) bool {
		child := syntax.RedNode{File: n.File, Parent: n, Green: green, Offset: offset}
		switch green.Kind() {
		case syntax.KindNamespaceDecl:
			w.walkNamespace(&child)
		case syntax.KindUseDecl:
			syntax.AppendTypedUseAliases(&child, w.b.Aliases, w.b.FunctionAliases, w.b.ConstAliases)
			w.walkUseNames(&child)
		default:
			w.walk(&child)
		}
		return true
	})
}

func (w *binderWalk) walkNamespace(n *syntax.RedNode) {
	nsName := ""
	var body *syntax.RedNode
	for _, c := range n.Children() {
		switch c.Kind() {
		case syntax.KindUnqualifiedName, syntax.KindQualifiedName,
			syntax.KindFullyQualifiedName, syntax.KindRelativeName:
			nsName = strings.TrimPrefix(syntax.NameText(c), `\`)
			w.b.BindName(c, "name")
		case syntax.KindStatementList:
			body = c
		}
	}
	if body != nil {
		prev := w.saveScope()
		w.b.Namespace = nsName
		w.b.Aliases = map[string]string{}
		w.b.FunctionAliases = map[string]string{}
		w.b.ConstAliases = map[string]string{}
		w.b.Owner = ""
		w.walkStatementList(body)
		w.restoreScope(prev)
		return
	}
	w.b.Namespace = nsName
	w.b.Aliases = map[string]string{}
	w.b.FunctionAliases = map[string]string{}
	w.b.ConstAliases = map[string]string{}
	w.b.Owner = ""
}

func (w *binderWalk) walkUseNames(useDecl *syntax.RedNode) {
	var walk func(*syntax.RedNode)
	walk = func(n *syntax.RedNode) {
		if n == nil {
			return
		}
		switch n.Kind() {
		case syntax.KindUnqualifiedName, syntax.KindQualifiedName,
			syntax.KindFullyQualifiedName, syntax.KindRelativeName:
			w.b.BindName(n, "name")
		}
		n.ForEachChildDesc(func(green *syntax.GreenNode, offset int) bool {
			child := syntax.RedNode{File: n.File, Parent: n, Green: green, Offset: offset}
			walk(&child)
			return true
		})
	}
	walk(useDecl)
}

func (w *binderWalk) walk(n *syntax.RedNode) {
	if n == nil {
		return
	}
	switch n.Kind() {
	case syntax.KindNamespaceDecl:
		w.walkNamespace(n)
		return
	case syntax.KindUseDecl:
		syntax.AppendTypedUseAliases(n, w.b.Aliases, w.b.FunctionAliases, w.b.ConstAliases)
		w.walkUseNames(n)
		return
	case syntax.KindStatementList:
		w.walkStatementList(n)
		return
	case syntax.KindClassDecl, syntax.KindInterfaceDecl, syntax.KindTraitDecl, syntax.KindEnumDecl:
		w.walkClassLike(n)
		return
	case syntax.KindFunctionDecl, syntax.KindMethodDecl:
		w.walkFunctionLike(n)
		return
	case syntax.KindUnqualifiedName, syntax.KindQualifiedName,
		syntax.KindFullyQualifiedName, syntax.KindRelativeName:
		w.b.BindName(n, nameKind(n))
		return
	case syntax.KindMemberAccessExpr, syntax.KindNullsafeMemberAccessExpr:
		w.walkMemberAccess(n, instanceMemberUseKind)
		return
	case syntax.KindStaticMemberAccessExpr:
		w.walkMemberAccess(n, staticMemberUseKind)
		return
	}
	n.ForEachChildDesc(func(green *syntax.GreenNode, offset int) bool {
		child := syntax.RedNode{File: n.File, Parent: n, Green: green, Offset: offset}
		w.walk(&child)
		return true
	})
}

func (w *binderWalk) walkClassLike(n *syntax.RedNode) {
	kind := "class"
	switch n.Kind() {
	case syntax.KindInterfaceDecl:
		kind = "interface"
	case syntax.KindTraitDecl:
		kind = "trait"
	case syntax.KindEnumDecl:
		kind = "enum"
	}
	var nameNode *syntax.RedNode
	n.ForEachChildDesc(func(green *syntax.GreenNode, offset int) bool {
		switch green.Kind() {
		case syntax.KindUnqualifiedName, syntax.KindQualifiedName,
			syntax.KindFullyQualifiedName, syntax.KindRelativeName:
			nameNode = &syntax.RedNode{File: n.File, Parent: n, Green: green, Offset: offset}
			return false
		}
		return true
	})
	prevOwner := w.b.Owner
	if nameNode != nil {
		fqn := w.b.BindDeclarationName(nameNode, kind)
		w.b.Owner = fqn
	}
	n.ForEachChildDesc(func(green *syntax.GreenNode, offset int) bool {
		if nameNode != nil && green == nameNode.Green && offset == nameNode.Offset {
			return true
		}
		switch green.Kind() {
		case syntax.KindUnqualifiedName, syntax.KindQualifiedName,
			syntax.KindFullyQualifiedName, syntax.KindRelativeName:
			return true
		case syntax.KindMemberList, syntax.KindStatementList:
			listNode := syntax.RedNode{File: n.File, Parent: n, Green: green, Offset: offset}
			listNode.ForEachChildDesc(func(mGreen *syntax.GreenNode, mOffset int) bool {
				m := syntax.RedNode{File: n.File, Parent: &listNode, Green: mGreen, Offset: mOffset}
				w.walkMember(&m)
				return true
			})
		default:
			child := syntax.RedNode{File: n.File, Parent: n, Green: green, Offset: offset}
			w.walk(&child)
		}
		return true
	})
	w.b.Owner = prevOwner
}

func (w *binderWalk) walkMember(n *syntax.RedNode) {
	if n == nil {
		return
	}
	switch n.Kind() {
	case syntax.KindFunctionDecl, syntax.KindMethodDecl:
		w.walkFunctionLike(n)
	case syntax.KindClassConstDecl:
		w.walkClassConst(n)
	case syntax.KindPropertyDecl:
		w.walkPropertyDecl(n)
	default:
		w.walk(n)
	}
}

func (w *binderWalk) walkPropertyDecl(n *syntax.RedNode) {
	n.ForEachChildDesc(func(green *syntax.GreenNode, offset int) bool {
		child := syntax.RedNode{File: n.File, Parent: n, Green: green, Offset: offset}
		// Only direct T_VARIABLE children are property names (`public $a, $b`).
		// Hook params / `$this` live under PropertyHook and must not be decls.
		if green.Kind() == syntax.KindToken && green.TokenType() == token.T_VARIABLE {
			w.b.BindPropertyDecl(&child)
			return true
		}
		if green.Kind() == syntax.KindPropertyHookList {
			w.walkPropertyHookList(&child)
			return true
		}
		w.walk(&child)
		return true
	})
}

// walkPropertyHookList walks a property's `{ get => ...; set => ... }` hooks
// with $this bound to the enclosing class, mirroring walkFunctionLike:
// hook bodies are not KindFunctionDecl/KindMethodDecl nodes, so without this
// $this->x inside get/set never resolves an owner (member uses on $this
// bind with Owner="").
func (w *binderWalk) walkPropertyHookList(n *syntax.RedNode) {
	previousTypes := w.varTypes
	w.varTypes = map[string]string{}
	if w.b.Owner != "" {
		w.varTypes["$this"] = w.b.Owner
	}
	n.ForEachChildDesc(func(green *syntax.GreenNode, offset int) bool {
		child := syntax.RedNode{File: n.File, Parent: n, Green: green, Offset: offset}
		w.walk(&child)
		return true
	})
	w.varTypes = previousTypes
}

func (w *binderWalk) walkMemberAccess(n *syntax.RedNode, kindFor func(mem, access *syntax.RedNode) string) {
	children := n.Children()
	if len(children) > 0 {
		w.walk(children[0]) // receiver / class name
	}
	if mem := memberNameToken(n); mem != nil {
		if kind := kindFor(mem, n); kind != "" {
			owner := w.memberReceiverOwner(children[0])
			w.b.bindMemberUse(mem, tokenSignificantText(mem), kind, owner, false)
		}
	} else if len(children) >= 3 && children[2] != nil {
		// Dynamic braced / encapsed member ({$expr} / ${…}): no BindMemberUse on
		// the slot itself (runtime name), but walk the inner expression so nested
		// refs like Foo::{$m->p} still bind p.
		w.walk(children[2])
	}
	// Skip operator/member tokens (already handled); walk any trailing children.
	for i := 3; i < len(children); i++ {
		w.walk(children[i])
	}
}

func (w *binderWalk) memberReceiverOwner(receiver *syntax.RedNode) string {
	if receiver == nil {
		return ""
	}
	if receiver.Kind() == syntax.KindUnqualifiedName || receiver.Kind() == syntax.KindQualifiedName ||
		receiver.Kind() == syntax.KindFullyQualifiedName || receiver.Kind() == syntax.KindRelativeName {
		name := syntax.NameText(receiver)
		switch strings.ToLower(strings.TrimPrefix(name, `\`)) {
		case "self", "static":
			return w.b.Owner
		}
		return w.b.resolve(name)
	}
	if variable := firstTokenOfType(receiver, token.T_VARIABLE); variable != nil {
		if owner := w.varTypes[strings.ToLower(tokenSignificantText(variable))]; owner != "" {
			return owner
		}
	}
	if receiver.Kind() == syntax.KindNewExpr {
		if name := firstNameNode(receiver); name != nil {
			return w.b.resolve(syntax.NameText(name))
		}
	}
	return ""
}

func firstTokenOfType(n *syntax.RedNode, typ token.TokenType) *syntax.RedNode {
	if n == nil {
		return nil
	}
	if n.Kind() == syntax.KindToken && n.Green != nil && n.Green.TokenType() == typ {
		return n
	}
	var found *syntax.RedNode
	n.ForEachChildDesc(func(green *syntax.GreenNode, offset int) bool {
		child := syntax.RedNode{File: n.File, Parent: n, Green: green, Offset: offset}
		if res := firstTokenOfType(&child, typ); res != nil {
			cp := *res
			found = &cp
			return false
		}
		return true
	})
	return found
}

func firstNameNode(n *syntax.RedNode) *syntax.RedNode {
	if n == nil {
		return nil
	}
	switch n.Kind() {
	case syntax.KindUnqualifiedName, syntax.KindQualifiedName,
		syntax.KindFullyQualifiedName, syntax.KindRelativeName:
		return n
	}
	var found *syntax.RedNode
	n.ForEachChildDesc(func(green *syntax.GreenNode, offset int) bool {
		child := syntax.RedNode{File: n.File, Parent: n, Green: green, Offset: offset}
		if res := firstNameNode(&child); res != nil {
			cp := *res
			found = &cp
			return false
		}
		return true
	})
	return found
}

// memberNameToken returns the third child when it is a bindable identifier token.
func memberNameToken(n *syntax.RedNode) *syntax.RedNode {
	m := n.Child(2)
	if m == nil || m.Kind() != syntax.KindToken || m.Green == nil {
		return nil
	}
	tt := m.Green.TokenType()
	switch tt {
	case token.T_VARIABLE:
		return m
	case token.T_CLASS:
		return nil // Foo::class
	}
	// PHP allows most reserved words as method/property names after ->/::
	// (e.g. `$obj->declare()`, `$obj->list`) - token_get_all still emits the
	// keyword's own token kind, not T_STRING, so this must accept the same
	// tokens the parser's own parseIdentName does or a reserved-word member
	// name silently fails to bind.
	tok, ok := m.Green.Token()
	if !ok {
		return nil
	}
	// IsContextualIdent only needs a non-empty literal to sanity-check the
	// first byte is alphabetic; a shared/interned green node can have an
	// empty Literal even for a real keyword token (see NameText's identical
	// handling), so a placeholder stands in for classification purposes.
	classifyLit := tok.Literal
	if classifyLit == "" {
		classifyLit = "x"
	}
	if syntax.IsContextualIdent(tt, classifyLit) {
		return m
	}
	return nil
}

func isCalleeExpr(access *syntax.RedNode) bool {
	if access == nil || access.Parent == nil {
		return false
	}
	p := access.Parent
	switch p.Kind() {
	case syntax.KindCallExpr, syntax.KindFirstClassCallableExpr:
		first := p.Child(0)
		return first != nil && sameRed(first, access)
	}
	return false
}

// sameRed compares red identity by green pointer + absolute offset.
// RedNode.Children() allocates fresh wrappers, so pointer equality is unsafe.
func sameRed(a, b *syntax.RedNode) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Green == b.Green && a.Offset == b.Offset
}

func instanceMemberUseKind(_ *syntax.RedNode, access *syntax.RedNode) string {
	if isCalleeExpr(access) {
		return "method"
	}
	return "property"
}

func staticMemberUseKind(mem, access *syntax.RedNode) string {
	if mem == nil || mem.Green == nil {
		return ""
	}
	switch mem.Green.TokenType() {
	case token.T_VARIABLE:
		return "property"
	case token.T_STRING:
		if isCalleeExpr(access) {
			return "method"
		}
		return "const"
	default:
		return ""
	}
}

func (w *binderWalk) walkFunctionLike(n *syntax.RedNode) {
	kind := "function"
	if w.b.Owner != "" || n.Kind() == syntax.KindMethodDecl {
		kind = "method"
	}
	var nameNode *syntax.RedNode
	n.ForEachChildDesc(func(green *syntax.GreenNode, offset int) bool {
		if green.Kind() == syntax.KindUnqualifiedName {
			nameNode = &syntax.RedNode{File: n.File, Parent: n, Green: green, Offset: offset}
			return false
		}
		return true
	})
	if nameNode != nil {
		if kind == "method" {
			w.b.bindMemberDeclarationName(nameNode, kind)
		} else {
			w.b.BindDeclarationName(nameNode, kind)
		}
	}
	previousTypes := w.varTypes
	w.varTypes = map[string]string{}
	if w.b.Owner != "" {
		w.varTypes["$this"] = w.b.Owner
	}
	w.collectParamTypes(n)
	n.ForEachChildDesc(func(green *syntax.GreenNode, offset int) bool {
		if nameNode != nil && green == nameNode.Green && offset == nameNode.Offset {
			return true
		}
		child := syntax.RedNode{File: n.File, Parent: n, Green: green, Offset: offset}
		w.walk(&child)
		return true
	})
	w.varTypes = previousTypes
}

func (w *binderWalk) collectParamTypes(n *syntax.RedNode) {
	params := n.FirstChildOfKind(syntax.KindParamList)
	if params == nil {
		return
	}
	for _, param := range params.ChildrenOfKind(syntax.KindParam) {
		variable := firstTokenOfType(param, token.T_VARIABLE)
		if variable == nil {
			continue
		}
		var owner string
		for _, c := range param.Children() {
			if isSyntaxTypeKind(c.Kind()) {
				owner = w.classOwnerFromType(c)
				break
			}
		}
		if owner != "" {
			w.varTypes[strings.ToLower(tokenSignificantText(variable))] = owner
		}
	}
}

func isSyntaxTypeKind(kind syntax.Kind) bool {
	switch kind {
	case syntax.KindNamedType, syntax.KindNullableType, syntax.KindUnionType,
		syntax.KindIntersectionType, syntax.KindParenthesizedType:
		return true
	default:
		return false
	}
}

func (w *binderWalk) classOwnerFromType(n *syntax.RedNode) string {
	if n == nil {
		return ""
	}
	if n.Kind() == syntax.KindNamedType {
		if name := firstNameNode(n); name != nil {
			return w.b.resolve(syntax.NameText(name))
		}
		return ""
	}
	var owner string
	for _, c := range n.Children() {
		if !isSyntaxTypeKind(c.Kind()) {
			continue
		}
		candidate := w.classOwnerFromType(c)
		if candidate == "" {
			continue
		}
		if owner != "" && !strings.EqualFold(owner, candidate) {
			return ""
		}
		owner = candidate
	}
	return owner
}

func (w *binderWalk) walkClassConst(n *syntax.RedNode) {
	seenNameish := false
	for _, c := range n.Children() {
		switch c.Kind() {
		case syntax.KindNamedType, syntax.KindNullableType, syntax.KindUnionType,
			syntax.KindIntersectionType, syntax.KindParenthesizedType, syntax.KindPrimitiveType,
			syntax.KindCallableType:
			seenNameish = true
			w.walk(c)
		case syntax.KindUnqualifiedName:
			written := syntax.NameText(c)
			w.b.bindMemberUse(c, written, "const", w.b.Owner, true)
			seenNameish = true
			_ = seenNameish
		default:
			w.walk(c)
		}
	}
}

func nameKind(n *syntax.RedNode) string {
	if n == nil {
		return "name"
	}
	if p := n.Parent; p != nil {
		switch p.Kind() {
		case syntax.KindCallExpr:
			kids := p.Children()
			if len(kids) > 0 && sameRed(kids[0], n) {
				return "function"
			}
		case syntax.KindLiteralExpr:
			return "const"
		case syntax.KindNamedType:
			return "type"
		case syntax.KindAttribute:
			return "attr"
		case syntax.KindClassDecl:
			return "class"
		case syntax.KindInterfaceDecl:
			return "interface"
		case syntax.KindTraitDecl:
			return "trait"
		case syntax.KindEnumDecl:
			return "enum"
		case syntax.KindFunctionDecl:
			return "function"
		case syntax.KindMethodDecl:
			return "method"
		case syntax.KindClassConstDecl:
			return "const"
		case syntax.KindExtendsClause, syntax.KindImplementsClause, syntax.KindUseTraitClause:
			return "class"
		}
	}
	return "name"
}

// TypeFromSyntax builds analyse.Type from a syntax type node + binder.
// Native types never go through ParseType(raw string) at this boundary.
func (b *Binder) TypeFromSyntax(n *syntax.RedNode) Type {
	if n == nil {
		return Type{}
	}
	switch n.Kind() {
	case syntax.KindNullableType:
		inner := b.TypeFromSyntax(n.Child(1))
		return nullableType(inner)
	case syntax.KindUnionType:
		var parts []Type
		for _, c := range n.Children() {
			if c.Kind() == syntax.KindToken {
				continue
			}
			parts = append(parts, b.TypeFromSyntax(c))
		}
		return unionTypes(parts...)
	case syntax.KindIntersectionType:
		var parts []Type
		for _, c := range n.Children() {
			if c.Kind() == syntax.KindToken {
				continue
			}
			parts = append(parts, b.TypeFromSyntax(c))
		}
		return intersectionTypes(parts...)
	case syntax.KindParenthesizedType:
		for _, c := range n.Children() {
			if c.Kind() != syntax.KindToken {
				return b.TypeFromSyntax(c)
			}
		}
		return Type{}
	case syntax.KindPrimitiveType:
		return ParseType(strings.ToLower(strings.TrimSpace(n.Text())))
	case syntax.KindNamedType:
		name := n.FirstChildOfKind(syntax.KindUnqualifiedName)
		if name == nil {
			name = n.FirstChildOfKind(syntax.KindQualifiedName)
		}
		if name == nil {
			name = n.FirstChildOfKind(syntax.KindFullyQualifiedName)
		}
		if name == nil {
			name = n.FirstChildOfKind(syntax.KindRelativeName)
		}
		if name == nil && len(n.Children()) > 0 {
			name = n.Child(0)
		}
		fqn := b.BindName(name, "type")
		return ClassType(fqn)
	case syntax.KindCallableType:
		b.bindCallableTypeNames(n)
		return ParseType("callable")
	default:
		return ParseType(syntax.TypeText(n))
	}
}

func (b *Binder) bindCallableTypeNames(n *syntax.RedNode) {
	if n == nil {
		return
	}
	switch n.Kind() {
	case syntax.KindCallableParamList, syntax.KindCallableParam, syntax.KindCallableType:
		for _, c := range n.Children() {
			if c.Kind() == syntax.KindToken {
				continue
			}
			b.bindCallableTypeNames(c)
		}
	case syntax.KindNamedType, syntax.KindNullableType, syntax.KindUnionType,
		syntax.KindIntersectionType, syntax.KindParenthesizedType,
		syntax.KindPrimitiveType:
		b.TypeFromSyntax(n)
	default:
		for _, c := range n.Children() {
			if c.Kind() == syntax.KindToken {
				continue
			}
			b.bindCallableTypeNames(c)
		}
	}
}

func (b *Binder) resolveFunction(name string) string {
	name = strings.TrimSpace(name)
	if !strings.Contains(name, `\`) && !strings.HasPrefix(name, `\`) {
		if target, ok := b.FunctionAliases[strings.ToLower(name)]; ok {
			return target
		}
	}
	return resolveFunctionNameInContext(b.Namespace, nil, name)
}

func (b *Binder) resolveConst(name string) string {
	name = strings.TrimSpace(name)
	if !strings.Contains(name, `\`) && !strings.HasPrefix(name, `\`) {
		if target, ok := b.ConstAliases[strings.ToLower(name)]; ok {
			return target
		}
	}
	return b.resolve(name)
}

func memberResolved(owner, name string) string {
	owner = strings.TrimPrefix(owner, `\`)
	name = strings.TrimPrefix(name, "$")
	if i := strings.LastIndexByte(owner, '\\'); i >= 0 {
		return owner[:i+1] + name
	}
	return name
}

func (b *Binder) resolve(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	if strings.HasPrefix(name, `\`) {
		return strings.TrimPrefix(name, `\`)
	}
	if strings.HasPrefix(name, `namespace\`) {
		rest := strings.TrimPrefix(name, `namespace\`)
		if b.Namespace == "" {
			return rest
		}
		return b.Namespace + `\` + rest
	}
	if i := strings.IndexByte(name, '\\'); i >= 0 {
		first, rest := name[:i], name[i+1:]
		if target, ok := b.Aliases[strings.ToLower(first)]; ok {
			return target + `\` + rest
		}
		if b.Namespace != "" {
			return b.Namespace + `\` + name
		}
		return name
	}
	if target, ok := b.Aliases[strings.ToLower(name)]; ok {
		return target
	}
	switch strings.ToLower(name) {
	case "self", "static", "parent":
		return name
	}
	if b.Namespace != "" {
		return b.Namespace + `\` + name
	}
	return name
}

func nullableType(t Type) Type {
	if t.IsEmpty() {
		return ParseType("null")
	}
	return ParseType(t.dnfString() + "|null")
}

func unionTypes(parts ...Type) Type {
	var names []string
	for _, p := range parts {
		if p.IsEmpty() {
			continue
		}
		s := p.dnfString()
		if len(splitTopLevelTypes(stripBalancedOuterTypeParens(s), '&')) > 1 {
			s = "(" + stripBalancedOuterTypeParens(s) + ")"
		}
		names = append(names, s)
	}
	if len(names) == 0 {
		return Type{}
	}
	return ParseType(strings.Join(names, "|"))
}

func intersectionTypes(parts ...Type) Type {
	var names []string
	for _, p := range parts {
		if p.IsEmpty() {
			continue
		}
		names = append(names, p.dnfString())
	}
	if len(names) == 0 {
		return Type{}
	}
	return ParseType(strings.Join(names, "&"))
}
