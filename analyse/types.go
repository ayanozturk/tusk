package analyse

import (
	"sort"
	"strconv"
	"strings"
	"sync"
)

type typeKind int

const (
	typeKindBuiltin typeKind = iota + 1
	typeKindClass
)

type Type struct {
	atoms        map[string]typeAtom
	alternatives [][]string // union alternatives containing intersection atom keys
}

type typeAtom struct {
	key     string
	display string
	kind    typeKind
}

var builtinTypeNames = map[string]struct{}{
	"array":                      {},
	"bool":                       {},
	"callable":                   {},
	"empty-string":               {},
	"empty-array":                {},
	"false":                      {},
	"float":                      {},
	"int":                        {},
	"iterable":                   {},
	"literal-string":             {},
	"lowercase-string":           {},
	"mixed":                      {},
	"never":                      {},
	"null":                       {},
	"non-empty-string":           {},
	"non-empty-lowercase-string": {},
	"non-empty-numeric-string":   {},
	"non-empty-uppercase-string": {},
	"non-empty-array":            {},
	"non-falsy-string":           {},
	"numeric-string":             {},
	"object":                     {},
	"resource":                   {},
	"string":                     {},
	"positive-int":               {},
	"negative-int":               {},
	"non-negative-int":           {},
	"non-positive-int":           {},
	"true":                       {},
	"truthy-string":              {},
	"uppercase-string":           {},
	"void":                       {},
}

const (
	parsedTypeCacheMaxEntries  = 4096
	parsedTypeCacheMaxKeyBytes = 1 << 20
	parsedTypeCacheMaxKeySize  = 1024
)

type boundedTypeCache struct {
	values   sync.Map
	mu       sync.Mutex
	order    []string
	head     int
	keyBytes int
}

func newBoundedTypeCache() *boundedTypeCache {
	return &boundedTypeCache{order: make([]string, 0, parsedTypeCacheMaxEntries)}
}

func (c *boundedTypeCache) Load(key string) (Type, bool) {
	value, ok := c.values.Load(key)
	if !ok {
		return Type{}, false
	}
	return value.(Type), true
}

func (c *boundedTypeCache) Store(key string, value Type) {
	if len(key) > parsedTypeCacheMaxKeySize {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if _, loaded := c.values.Load(key); loaded {
		return
	}

	for len(c.order)-c.head >= parsedTypeCacheMaxEntries || c.keyBytes+len(key) > parsedTypeCacheMaxKeyBytes {
		oldest := c.order[c.head]
		c.head++
		c.keyBytes -= len(oldest)
		c.values.Delete(oldest)
	}
	if c.head > 0 && c.head*2 >= len(c.order) {
		copy(c.order, c.order[c.head:])
		c.order = c.order[:len(c.order)-c.head]
		c.head = 0
	}

	c.values.Store(key, value)
	c.order = append(c.order, key)
	c.keyBytes += len(key)
}

func (c *boundedTypeCache) size() (entries, keyBytes int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.order) - c.head, c.keyBytes
}

var parsedTypeCache = newBoundedTypeCache()

func EmptyType() Type {
	return Type{}
}

func MixedType() Type {
	return ParseType("mixed")
}

func ClassType(name string) Type {
	return ParseType(name)
}

func ParseType(raw string) Type {
	raw = normalizeRawType(raw)
	if raw == "" {
		return EmptyType()
	}

	if strings.HasPrefix(raw, "?") {
		raw = "null|" + strings.TrimSpace(strings.TrimPrefix(raw, "?"))
	}

	if cached, ok := parsedTypeCache.Load(raw); ok {
		return cached
	}

	t := Type{atoms: make(map[string]typeAtom)}
	seenAlternatives := make(map[string]struct{})
	for _, alternative := range parseTypeAlternatives(raw) {
		keys := make([]string, 0, len(alternative))
		seen := make(map[string]struct{}, len(alternative))
		for _, atom := range alternative {
			if _, duplicate := seen[atom.key]; duplicate {
				continue
			}
			seen[atom.key] = struct{}{}
			t.atoms[atom.key] = atom
			keys = append(keys, atom.key)
		}
		if len(keys) > 0 {
			canonicalKeys := append([]string(nil), keys...)
			sort.Strings(canonicalKeys)
			identity := strings.Join(canonicalKeys, "&")
			if _, duplicate := seenAlternatives[identity]; duplicate {
				continue
			}
			seenAlternatives[identity] = struct{}{}
			t.alternatives = append(t.alternatives, keys)
		}
	}

	if len(t.atoms) == 0 {
		return EmptyType()
	}
	parsedTypeCache.Store(raw, t)
	return t
}

func parseTypeAlternatives(raw string) [][]typeAtom {
	raw = stripBalancedOuterTypeParens(strings.TrimSpace(raw))
	if raw == "" {
		return nil
	}
	if isQuotedPHPDocString(raw) {
		atom, ok := normalizeTypeAtom(raw)
		if !ok {
			return nil
		}
		return [][]typeAtom{{atom}}
	}
	if parts := splitTopLevelTypesMulti(raw, '|'); parts != nil {
		var alternatives [][]typeAtom
		for _, part := range parts {
			alternatives = append(alternatives, parseTypeAlternatives(part)...)
		}
		return alternatives
	}
	if parts := splitTopLevelTypesMulti(raw, '&'); parts != nil {
		alternatives := [][]typeAtom{{}}
		for _, part := range parts {
			choices := parseTypeAlternatives(part)
			if len(choices) == 0 {
				continue
			}
			combined := make([][]typeAtom, 0, len(alternatives)*len(choices))
			for _, existing := range alternatives {
				for _, choice := range choices {
					members := make([]typeAtom, 0, len(existing)+len(choice))
					members = append(members, existing...)
					members = append(members, choice...)
					combined = append(combined, members)
				}
			}
			alternatives = combined
		}
		return alternatives
	}

	canonical := raw
	if !isQuotedPHPDocString(raw) {
		canonical = canonicalizeDocType(strings.TrimPrefix(raw, "\\"))
	}
	if canonical != raw && (hasTopLevelTypeSep(canonical, '|') || hasTopLevelTypeSep(canonical, '&')) {
		return parseTypeAlternatives(canonical)
	}
	atom, ok := normalizeTypeAtom(canonical)
	if !ok {
		return nil
	}
	return [][]typeAtom{{atom}}
}

func normalizeRawType(raw string) string {
	raw = strings.TrimSpace(raw)
	for {
		stripped := stripBalancedOuterTypeParens(raw)
		if stripped == raw {
			break
		}
		raw = stripped
	}
	return raw
}

func stripBalancedOuterTypeParens(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) < 2 || raw[0] != '(' || raw[len(raw)-1] != ')' {
		return raw
	}
	depth := 0
	for idx, r := range raw {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 && idx != len(raw)-1 {
				return raw
			}
			if depth < 0 {
				return raw
			}
		}
	}
	if depth != 0 {
		return raw
	}
	return strings.TrimSpace(raw[1 : len(raw)-1])
}

func (t Type) IsEmpty() bool {
	return len(t.atoms) == 0
}

func (t Type) String() string {
	if t.IsEmpty() {
		return ""
	}

	parts := make([]string, 0, len(t.atoms))
	for _, atom := range t.atoms {
		parts = append(parts, atom.display)
	}
	sort.Strings(parts)
	return strings.Join(parts, "|")
}

func (t Type) dnfString() string {
	if t.IsEmpty() {
		return ""
	}
	if len(t.alternatives) == 0 {
		return t.String()
	}
	alternatives := make([]string, 0, len(t.alternatives))
	for _, alternative := range t.alternatives {
		members := make([]string, 0, len(alternative))
		for _, key := range alternative {
			if atom, ok := t.atoms[key]; ok {
				members = append(members, atom.display)
			}
		}
		if len(members) == 0 {
			continue
		}
		sort.Strings(members)
		value := strings.Join(members, "&")
		if len(t.alternatives) > 1 && len(members) > 1 {
			value = "(" + value + ")"
		}
		alternatives = append(alternatives, value)
	}
	sort.Strings(alternatives)
	return strings.Join(alternatives, "|")
}

func (t Type) Accepts(actual Type) bool {
	return t.AcceptsWithContext(actual, nil, nil)
}

func (t Type) AcceptsWithContext(actual Type, scope *functionScope, ctx *AnalysisContext) bool {
	if t.IsEmpty() || actual.IsEmpty() {
		return true
	}
	actual = actual.withoutBuiltin("never")
	if actual.IsEmpty() {
		return true
	}
	if t.hasBuiltin("mixed") || actual.hasBuiltin("mixed") {
		return true
	}
	if t.hasClassConstantAtom() {
		t = expandClassConstantTypes(t, scopeClassName(scope), ctx)
		if t.IsEmpty() || t.hasBuiltin("mixed") {
			return true
		}
	}
	if actual.hasClassConstantAtom() {
		actual = expandClassConstantTypes(actual, scopeClassName(scope), ctx)
		if actual.IsEmpty() || actual.hasBuiltin("mixed") {
			return true
		}
	}
	// A single built-in on each side needs no union coverage or
	// class hierarchy special cases. The atom check includes integer intervals.
	if len(t.atoms) == 1 && len(actual.atoms) == 1 &&
		len(t.alternatives) == 1 && len(t.alternatives[0]) == 1 &&
		len(actual.alternatives) == 1 && len(actual.alternatives[0]) == 1 {
		want, wantOK := t.atoms[t.alternatives[0][0]]
		got, gotOK := actual.atoms[actual.alternatives[0][0]]
		if wantOK && gotOK && want.kind == typeKindBuiltin && got.kind == typeKindBuiltin {
			return atomsCompatibleWithContext(want, got, scope, ctx)
		}
	}
	if integerTypeCoveredBy(actual, t) {
		return true
	}
	// PHPUnit and Mockery describe generated doubles as intersections such as
	// MockObject&RealInstanceType. Until template bindings preserve the concrete
	// mocked class here, the mock marker is the reliable evidence that the value
	// is object-like; the unbound template atom must not create a false mismatch.
	if t.acceptsObjectLike() && actual.hasMockObjectType() {
		return true
	}

	// Every union branch in the actual type must satisfy at least one branch
	// in the declaration. An actual intersection can satisfy a narrower
	// declaration when one of its members is compatible; flattening its atoms
	// here incorrectly treats the intersection as a union.
	for _, actualAlternative := range typeAlternativeKeys(actual) {
		matchedDeclaredAlternative := false
		for _, declaredAlternative := range typeAlternativeKeys(t) {
			declaredAlternativeMatches := true
			for _, declaredKey := range declaredAlternative {
				declaredAtom, ok := t.atoms[declaredKey]
				if !ok {
					declaredAlternativeMatches = false
					break
				}
				memberMatches := false
				for _, actualKey := range actualAlternative {
					actualAtom, ok := actual.atoms[actualKey]
					if ok && atomsCompatibleWithContext(declaredAtom, actualAtom, scope, ctx) {
						memberMatches = true
						break
					}
				}
				if !memberMatches {
					declaredAlternativeMatches = false
					break
				}
			}
			if declaredAlternativeMatches {
				matchedDeclaredAlternative = true
				break
			}
		}
		if !matchedDeclaredAlternative {
			return false
		}
	}

	return true
}

func typeAlternativeKeys(typ Type) [][]string {
	if len(typ.alternatives) > 0 {
		return typ.alternatives
	}
	atoms := typ.sortedAtoms()
	alternatives := make([][]string, len(atoms))
	for i, atom := range atoms {
		alternatives[i] = []string{atom.key}
	}
	return alternatives
}

func (t Type) acceptsObjectLike() bool {
	if t.hasBuiltin("object") {
		return true
	}
	for _, atom := range t.atoms {
		if atom.kind == typeKindClass {
			return true
		}
	}
	return false
}

func (t Type) hasMockObjectType() bool {
	for _, atom := range t.atoms {
		if isMockObjectType(atom.display) {
			return true
		}
	}
	return false
}

func (t Type) hasIntersectionAlternative() bool {
	for _, alternative := range t.alternatives {
		if len(alternative) > 1 {
			return true
		}
	}
	return false
}

// isMockObjectType returns true for PHPUnit and Mockery mock framework types
// that are always valid substitutes for the type they were created from.
func isClosureType(name string) bool {
	return strings.EqualFold(eraseGenericArgs(strings.TrimPrefix(strings.TrimSpace(name), `\`)), "Closure")
}

func isMockObjectType(name string) bool {
	name = strings.TrimPrefix(strings.TrimSpace(name), `\`)
	switch name {
	case `PHPUnit\Framework\MockObject\MockObject`,
		`PHPUnit\Framework\MockObject\MockObjectForAbstractClass`,
		`PHPUnit\Framework\MockObject\MockObjectForTrait`,
		`PHPUnit\Framework\MockObject\Stub`,
		`PHPUnit\Framework\MockObject\StubInternal`,
		`Mockery\MockInterface`,
		`Mockery\LegacyMockInterface`:
		return true
	}
	switch unqualifiedTypeName(name) {
	case "MockObject", "MockObjectForAbstractClass", "MockObjectForTrait", "MockInterface", "LegacyMockInterface":
		return true
	}
	return false
}

// asPhpunitMockIntersection rewrites T|MockObject to T&MockObject. PHPUnit
// doubles are intersections; Type.String() and some PHPDoc still spell them
// as unions, which would otherwise look like partial method-availability.
func (t Type) asPhpunitMockIntersection() Type {
	stripped := t.withoutBuiltin("null")
	if len(stripped.alternatives) != 2 {
		return t
	}
	var mockAlt, classAlt []string
	for _, alternative := range stripped.alternatives {
		if alternativeIsMockOnly(stripped, alternative) {
			if mockAlt != nil {
				return t
			}
			mockAlt = alternative
			continue
		}
		if alternativeIsSingleClass(stripped, alternative) {
			if classAlt != nil {
				return t
			}
			classAlt = alternative
			continue
		}
		return t
	}
	if mockAlt == nil || classAlt == nil {
		return t
	}
	parts := make([]string, 0, len(classAlt)+len(mockAlt))
	for _, key := range classAlt {
		parts = append(parts, stripped.atoms[key].display)
	}
	for _, key := range mockAlt {
		parts = append(parts, stripped.atoms[key].display)
	}
	intersected := ParseType(strings.Join(parts, "&"))
	if _, hasNull := t.atoms["null"]; hasNull {
		return ParseType(intersected.dnfString() + "|null")
	}
	return intersected
}

func alternativeIsMockOnly(t Type, keys []string) bool {
	if len(keys) != 1 {
		return false
	}
	atom, ok := t.atoms[keys[0]]
	return ok && atom.kind == typeKindClass && isMockObjectType(atom.display)
}

func alternativeIsSingleClass(t Type, keys []string) bool {
	if len(keys) != 1 {
		return false
	}
	atom, ok := t.atoms[keys[0]]
	return ok && atom.kind == typeKindClass && !isMockObjectType(atom.display)
}

// refineTypeByInstanceof keeps intersection members that already include the
// asserted class (e.g. MockObject&User instanceof User stays MockObject&User)
// instead of replacing the whole type with the asserted class alone.
func refineTypeByInstanceof(current, asserted Type) Type {
	if asserted.IsEmpty() {
		return current
	}
	if current.IsEmpty() {
		return asserted
	}
	assertedClass, ok := asserted.SingleClassName()
	if !ok {
		return asserted
	}
	stripped := current.withoutBuiltin("null")
	if stripped.IsEmpty() {
		return asserted
	}
	parts := make([]string, 0, len(stripped.alternatives))
	for _, alternative := range stripped.alternatives {
		if !dnfAlternativeIncludesClass(stripped, alternative, assertedClass) {
			continue
		}
		members := make([]string, 0, len(alternative))
		for _, key := range alternative {
			if atom, ok := stripped.atoms[key]; ok {
				members = append(members, atom.display)
			}
		}
		if len(members) == 0 {
			continue
		}
		sort.Strings(members)
		value := strings.Join(members, "&")
		if len(members) > 1 {
			value = "(" + value + ")"
		}
		parts = append(parts, value)
	}
	if len(parts) == 0 {
		return asserted
	}
	return ParseType(strings.Join(parts, "|"))
}

func dnfAlternativeIncludesClass(t Type, keys []string, className string) bool {
	want := asciiLowerIdent(strings.TrimPrefix(className, `\`))
	wantUnqualified := asciiLowerIdent(unqualifiedTypeName(className))
	for _, key := range keys {
		atom, ok := t.atoms[key]
		if !ok || atom.kind != typeKindClass {
			continue
		}
		got := asciiLowerIdent(strings.TrimPrefix(atom.display, `\`))
		if got == want || asciiLowerIdent(unqualifiedTypeName(atom.display)) == wantUnqualified {
			return true
		}
	}
	return false
}

// withoutResolvedFinalClass removes union alternatives containing a known
// final class. Such alternatives cannot reach the false side of instanceof.
func (t Type) withoutResolvedFinalClass(className string) Type {
	if t.IsEmpty() {
		return t
	}
	want := asciiLowerIdent(strings.TrimPrefix(className, `\`))
	parts := make([]string, 0, len(t.alternatives))
	changed := false
	for _, alternative := range t.alternatives {
		contains := false
		members := make([]string, 0, len(alternative))
		for _, key := range alternative {
			atom, ok := t.atoms[key]
			if !ok {
				continue
			}
			if atom.kind == typeKindClass && asciiLowerIdent(strings.TrimPrefix(atom.display, `\`)) == want {
				contains = true
				break
			}
			members = append(members, atom.display)
		}
		if contains {
			changed = true
			continue
		}
		if len(members) == 0 {
			continue
		}
		sort.Strings(members)
		part := strings.Join(members, "&")
		if len(members) > 1 {
			part = "(" + part + ")"
		}
		parts = append(parts, part)
	}
	if !changed || len(parts) == 0 {
		return t
	}
	return ParseType(strings.Join(parts, "|"))
}

// withoutExactClassAlternative removes union alternatives that are exactly a
// known class or interface type. Every value represented by that alternative
// satisfies an instanceof check against the same resolved name, even when the
// class or interface is not final.
func (t Type) withoutExactClassAlternative(className string) Type {
	if t.IsEmpty() || className == "" {
		return t
	}
	want := asciiLowerIdent(strings.TrimPrefix(className, `\`))
	parts := make([]string, 0, len(t.alternatives))
	changed := false
	for _, alternative := range typeAlternativeKeys(t) {
		if len(alternative) == 1 {
			if atom, ok := t.atoms[alternative[0]]; ok && atom.kind == typeKindClass && asciiLowerIdent(strings.TrimPrefix(atom.display, `\`)) == want {
				changed = true
				continue
			}
		}
		members := make([]string, 0, len(alternative))
		for _, key := range alternative {
			if atom, ok := t.atoms[key]; ok {
				members = append(members, atom.display)
			}
		}
		if len(members) == 0 {
			continue
		}
		sort.Strings(members)
		part := strings.Join(members, "&")
		if len(members) > 1 {
			part = "(" + part + ")"
		}
		parts = append(parts, part)
	}
	if !changed {
		return t
	}
	if len(parts) == 0 {
		return ParseType("never")
	}
	return ParseType(strings.Join(parts, "|"))
}

func (t Type) hasClassAtom() bool {
	for _, atom := range t.atoms {
		if atom.kind == typeKindClass {
			return true
		}
	}
	return false
}

func (t Type) SingleClassName() (string, bool) {
	if len(t.atoms) != 1 {
		return "", false
	}
	for _, atom := range t.atoms {
		if atom.kind == typeKindClass {
			return atom.display, true
		}
	}
	return "", false
}

func (t Type) hasBuiltin(name string) bool {
	_, ok := t.atoms[name]
	return ok
}

func (t Type) hasOnlyBuiltinAtoms() bool {
	if t.IsEmpty() {
		return false
	}
	for _, atom := range t.atoms {
		if atom.kind != typeKindBuiltin {
			return false
		}
	}
	for _, alternative := range t.alternatives {
		if len(alternative) > 1 {
			return false
		}
	}
	return true
}

func (t Type) hasStringLiteralAtom() bool {
	for key := range t.atoms {
		if strings.HasPrefix(key, "string-literal:") {
			return true
		}
	}
	return false
}

func (t Type) hasOnlyNonEmptyStringLiteralAtoms() bool {
	if t.IsEmpty() {
		return false
	}
	for key := range t.atoms {
		if !strings.HasPrefix(key, "string-literal:") || key == "string-literal:" {
			return false
		}
	}
	for _, alternative := range t.alternatives {
		if len(alternative) != 1 {
			return false
		}
	}
	return true
}

func (t Type) hasAnyIntegerRefinement() bool {
	if t.hasBuiltin("positive-int") || t.hasBuiltin("negative-int") || t.hasBuiltin("non-negative-int") || t.hasBuiltin("non-positive-int") {
		return true
	}
	for key := range t.atoms {
		if strings.HasPrefix(key, "int-range:") {
			return true
		}
	}
	return false
}

func (t Type) withoutBuiltin(name string) Type {
	if t.IsEmpty() || !t.hasBuiltin(name) {
		return t
	}

	refined := Type{atoms: make(map[string]typeAtom, len(t.atoms)-1)}
	for key, atom := range t.atoms {
		if key == name {
			continue
		}
		refined.atoms[key] = atom
	}
	for _, alternative := range t.alternatives {
		members := make([]string, 0, len(alternative))
		for _, key := range alternative {
			if key != name {
				members = append(members, key)
			}
		}
		if len(members) > 0 {
			refined.alternatives = append(refined.alternatives, members)
		}
	}
	return refined
}

func (t Type) replacingBuiltin(name, replacement string) Type {
	if t.IsEmpty() || !t.hasBuiltin(name) {
		return t
	}
	replacementAtom, ok := normalizeTypeAtom(replacement)
	if !ok {
		return t
	}
	refined := Type{atoms: make(map[string]typeAtom, len(t.atoms))}
	for key, atom := range t.atoms {
		if key == name {
			refined.atoms[replacementAtom.key] = replacementAtom
			continue
		}
		refined.atoms[key] = atom
	}
	for _, alternative := range t.alternatives {
		members := make([]string, 0, len(alternative))
		seen := make(map[string]struct{}, len(alternative))
		for _, key := range alternative {
			if key == name {
				key = replacementAtom.key
			}
			if _, duplicate := seen[key]; duplicate {
				continue
			}
			seen[key] = struct{}{}
			members = append(members, key)
		}
		if len(members) > 0 {
			refined.alternatives = append(refined.alternatives, members)
		}
	}
	return refined
}

func (t Type) sortedAtoms() []typeAtom {
	n := len(t.atoms)
	if n == 0 {
		return nil
	}
	atoms := make([]typeAtom, 0, n)
	for _, atom := range t.atoms {
		atoms = append(atoms, atom)
	}
	if n == 2 {
		if atoms[1].key < atoms[0].key {
			atoms[0], atoms[1] = atoms[1], atoms[0]
		}
		return atoms
	}
	if n > 2 {
		sort.Slice(atoms, func(i, j int) bool {
			return atoms[i].key < atoms[j].key
		})
	}
	return atoms
}

func normalizeTypeAtom(raw string) (typeAtom, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return typeAtom{}, false
	}
	if value, literal := phpDocStringLiteralValue(raw); literal {
		return typeAtom{key: "string-literal:" + value, display: quotePHPDocStringLiteral(value), kind: typeKindBuiltin}, true
	}

	raw = strings.TrimPrefix(raw, "\\")
	raw = canonicalizeDocType(raw)
	if bounds, ok := parseIntegerRange(raw); ok {
		return typeAtom{key: "int-range:" + bounds.lowerText + "," + bounds.upperText, display: "int<" + bounds.lowerText + ", " + bounds.upperText + ">", kind: typeKindBuiltin}, true
	}

	if isIntLiteralType(raw) {
		if _, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return typeAtom{key: "int-literal:" + raw, display: raw, kind: typeKindBuiltin}, true
		}
		return typeAtom{key: "int", display: "int", kind: typeKindBuiltin}, true
	}

	lower := asciiLowerIdent(raw)
	if _, ok := builtinTypeNames[lower]; ok {
		return typeAtom{key: lower, display: lower, kind: typeKindBuiltin}, true
	}

	trimmed := strings.TrimPrefix(raw, "\\")
	if trimmed == "" {
		return typeAtom{}, false
	}

	return typeAtom{
		key:     "class:" + asciiLowerIdent(trimmed),
		display: trimmed,
		kind:    typeKindClass,
	}, true
}

func isIntLiteralType(raw string) bool {
	if raw == "" {
		return false
	}
	i := 0
	if raw[0] == '-' {
		if len(raw) == 1 {
			return false
		}
		i = 1
	}
	for ; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return false
		}
	}
	return true
}

func integerLiteralAtomValue(atom typeAtom) (int64, bool) {
	if !strings.HasPrefix(atom.key, "int-literal:") {
		return 0, false
	}
	value, err := strconv.ParseInt(strings.TrimPrefix(atom.key, "int-literal:"), 10, 64)
	return value, err == nil
}

type integerInterval struct {
	lower, upper         int64
	lowerUnbounded       bool
	upperUnbounded       bool
	lowerText, upperText string
}

func parseIntegerRange(raw string) (integerInterval, bool) {
	if len(raw) < len("int<,>") || !strings.HasPrefix(asciiLowerIdent(raw), "int<") || raw[len(raw)-1] != '>' {
		return integerInterval{}, false
	}
	parts := strings.Split(raw[len("int<"):len(raw)-1], ",")
	if len(parts) != 2 {
		return integerInterval{}, false
	}
	lowerText := strings.TrimSpace(asciiLowerIdent(parts[0]))
	upperText := strings.TrimSpace(asciiLowerIdent(parts[1]))
	interval := integerInterval{lowerUnbounded: lowerText == "min", upperUnbounded: upperText == "max", lowerText: lowerText, upperText: upperText}
	if !interval.lowerUnbounded {
		value, err := strconv.ParseInt(lowerText, 10, 64)
		if err != nil {
			return integerInterval{}, false
		}
		interval.lower = value
	}
	if !interval.upperUnbounded {
		value, err := strconv.ParseInt(upperText, 10, 64)
		if err != nil {
			return integerInterval{}, false
		}
		interval.upper = value
	}
	if !interval.lowerUnbounded && !interval.upperUnbounded && interval.lower > interval.upper {
		return integerInterval{}, false
	}
	return interval, true
}

func integerAtomInterval(atom typeAtom) (integerInterval, bool) {
	if value, ok := integerLiteralAtomValue(atom); ok {
		return integerInterval{lower: value, upper: value, lowerText: strconv.FormatInt(value, 10), upperText: strconv.FormatInt(value, 10)}, true
	}
	switch atom.key {
	case "int":
		return integerInterval{lowerUnbounded: true, upperUnbounded: true, lowerText: "min", upperText: "max"}, true
	case "positive-int":
		return integerInterval{lower: 1, upperUnbounded: true, lowerText: "1", upperText: "max"}, true
	case "negative-int":
		return integerInterval{lowerUnbounded: true, upper: -1, lowerText: "min", upperText: "-1"}, true
	case "non-negative-int":
		return integerInterval{lower: 0, upperUnbounded: true, lowerText: "0", upperText: "max"}, true
	case "non-positive-int":
		return integerInterval{lowerUnbounded: true, upper: 0, lowerText: "min", upperText: "0"}, true
	}
	if strings.HasPrefix(atom.key, "int-range:") {
		return parseIntegerRange("int<" + strings.TrimPrefix(atom.key, "int-range:") + ">")
	}
	return integerInterval{}, false
}

func integerIntervalSubset(actual, declared integerInterval) bool {
	lowerWithin := declared.lowerUnbounded || (!actual.lowerUnbounded && actual.lower >= declared.lower)
	upperWithin := declared.upperUnbounded || (!actual.upperUnbounded && actual.upper <= declared.upper)
	return lowerWithin && upperWithin
}

func integerTypeCoveredBy(actual, declared Type) bool {
	if len(actual.atoms) == 0 || len(declared.atoms) == 0 {
		return false
	}
	if len(actual.atoms) == 1 && len(declared.atoms) == 1 {
		var actualInterval, declaredInterval integerInterval
		for _, atom := range actual.atoms {
			var ok bool
			actualInterval, ok = integerAtomInterval(atom)
			if !ok {
				return false
			}
		}
		for _, atom := range declared.atoms {
			var ok bool
			declaredInterval, ok = integerAtomInterval(atom)
			if !ok {
				return false
			}
		}
		return integerIntervalSubset(actualInterval, declaredInterval)
	}
	var buf [8]integerInterval
	declaredIntervals := buf[:0]
	for _, atom := range declared.atoms {
		interval, ok := integerAtomInterval(atom)
		if !ok {
			continue
		}
		declaredIntervals = append(declaredIntervals, interval)
	}
	if len(declaredIntervals) == 0 {
		return false
	}
	if len(declaredIntervals) == 1 {
		only := declaredIntervals[0]
		for _, atom := range actual.atoms {
			target, ok := integerAtomInterval(atom)
			if !ok || !integerIntervalSubset(target, only) {
				return false
			}
		}
		return true
	}
	sort.Slice(declaredIntervals, func(i, j int) bool {
		left, right := declaredIntervals[i], declaredIntervals[j]
		if left.lowerUnbounded != right.lowerUnbounded {
			return left.lowerUnbounded
		}
		return left.lower < right.lower
	})
	for _, atom := range actual.atoms {
		target, ok := integerAtomInterval(atom)
		if !ok {
			return false
		}
		covered := false
		var upper int64
		upperUnbounded := false
		for _, interval := range declaredIntervals {
			if !covered {
				lowerCovers := interval.lowerUnbounded || (!target.lowerUnbounded && interval.lower <= target.lower)
				if !lowerCovers {
					continue
				}
				covered = true
				upper, upperUnbounded = interval.upper, interval.upperUnbounded
			} else if upperUnbounded {
				break
			} else if interval.lowerUnbounded || upper == int64(^uint64(0)>>1) || interval.lower <= upper+1 {
				if interval.upperUnbounded || interval.upper > upper {
					upper, upperUnbounded = interval.upper, interval.upperUnbounded
				}
			} else {
				break
			}
			if target.upperUnbounded && upperUnbounded || !target.upperUnbounded && (upperUnbounded || upper >= target.upper) {
				break
			}
		}
		if !covered || target.upperUnbounded && !upperUnbounded || !target.upperUnbounded && !upperUnbounded && upper < target.upper {
			return false
		}
	}
	return true
}

func atomsCompatible(declared, actual typeAtom) bool {
	return atomsCompatibleWithContext(declared, actual, nil, nil)
}

func atomsCompatibleWithContext(declared, actual typeAtom, scope *functionScope, ctx *AnalysisContext) bool {
	if declared.key == actual.key {
		return true
	}
	if declared.kind == typeKindBuiltin && actualArrayShape(actual.display) {
		switch declared.key {
		case "array", "iterable":
			return true
		case "non-empty-array":
			return isNonEmptyArrayShape(actual.display)
		}
	}
	if declared.kind == typeKindBuiltin && actual.kind == typeKindBuiltin {
		if value, literal := stringLiteralAtomValue(actual); literal {
			switch declared.key {
			case "string", "literal-string":
				return true
			case "non-empty-string":
				return value != ""
			case "empty-string":
				return value == ""
			case "non-empty-lowercase-string":
				return value != "" && value == strings.ToLower(value)
			case "lowercase-string":
				return value == strings.ToLower(value)
			case "non-empty-uppercase-string":
				return value != "" && value == strings.ToUpper(value)
			case "uppercase-string":
				return value == strings.ToUpper(value)
			case "numeric-string":
				return isPHPNumericString(value)
			case "non-empty-numeric-string":
				return value != "" && isPHPNumericString(value)
			case "non-falsy-string", "truthy-string":
				return value != "" && value != "0"
			}
		}
		if declared.key == "string" && isStringRefinement(actual.key) {
			return true
		}
		switch declared.key {
		case "non-empty-string":
			if actual.key == "numeric-string" || actual.key == "non-empty-lowercase-string" || actual.key == "non-empty-uppercase-string" || actual.key == "non-empty-numeric-string" || actual.key == "non-falsy-string" || actual.key == "truthy-string" {
				return true
			}
		case "lowercase-string":
			return actual.key == "non-empty-lowercase-string"
		case "uppercase-string":
			return actual.key == "non-empty-uppercase-string"
		case "numeric-string":
			return actual.key == "non-empty-numeric-string"
		case "non-falsy-string", "truthy-string":
			return actual.key == "truthy-string" || actual.key == "non-falsy-string"
		}
		if declaredInterval, declaredOK := integerAtomInterval(declared); declaredOK {
			if actualInterval, actualOK := integerAtomInterval(actual); actualOK {
				return integerIntervalSubset(actualInterval, declaredInterval)
			}
		}
		if declared.key == "float" {
			if _, ok := integerAtomInterval(actual); ok {
				return true
			}
		}
		if declared.key == "string" && actual.key == "non-empty-string" {
			return true
		}
		if declared.key == "string" && actual.key == "empty-string" {
			return true
		}
		if declared.key == "string" && strings.HasPrefix(actual.key, "string-literal:") {
			return true
		}
		if declared.key == "empty-string" && actual.key == "string-literal:" {
			return true
		}
		if declared.key == "non-empty-string" && strings.HasPrefix(actual.key, "string-literal:") && actual.key != "string-literal:" {
			return true
		}
		if declared.key == "array" && (actual.key == "non-empty-array" || actual.key == "empty-array") {
			return true
		}
		if declared.key == "float" && actual.key == "int" {
			return true
		}
		if declared.key == "void" && actual.key == "null" {
			return true
		}
		if declared.key == "bool" && (actual.key == "true" || actual.key == "false") {
			return true
		}
		if declared.key == "iterable" && (actual.key == "array" || actual.key == "non-empty-array" || actual.key == "empty-array") {
			return true
		}
	}
	if declared.kind == typeKindBuiltin && actual.kind == typeKindClass {
		if declared.key == "object" {
			return true
		}
		if declared.key == "callable" {
			if isClosureType(actual.display) {
				return true
			}
			if ctx != nil && ctx.Resolver != nil {
				if _, ok := ctx.Resolver.ResolveMethod(eraseGenericArgs(actual.display), "__invoke"); ok {
					return true
				}
			}
		}
		if declared.key == "iterable" {
			return classHierarchyCompatible("Traversable", actual.display, scope, ctx)
		}
	}
	if declared.kind == typeKindClass && actual.kind == typeKindClass {
		return classHierarchyCompatible(declared.display, actual.display, scope, ctx)
	}
	return false
}

func actualArrayShape(raw string) bool {
	_, ok := arrayShapeBody(raw)
	return ok
}

func isNonEmptyArrayShape(raw string) bool {
	if !actualArrayShape(raw) {
		return false
	}
	lower := asciiLowerIdent(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "?")))
	return strings.HasPrefix(lower, "non-empty-array{") || strings.HasPrefix(lower, "non-empty-list{")
}

func isStringRefinement(key string) bool {
	switch key {
	case "empty-string", "non-empty-string", "literal-string", "numeric-string", "lowercase-string", "uppercase-string", "non-empty-lowercase-string", "non-empty-uppercase-string", "non-empty-numeric-string", "non-falsy-string", "truthy-string":
		return true
	default:
		return false
	}
}

func isPHPNumericString(value string) bool {
	value = strings.Trim(value, " \t\n\r\v\f")
	if value == "" {
		return false
	}
	idx := 0
	if value[idx] == '+' || value[idx] == '-' {
		idx++
		if idx == len(value) {
			return false
		}
	}
	digits := 0
	for idx < len(value) && value[idx] >= '0' && value[idx] <= '9' {
		idx++
		digits++
	}
	if idx < len(value) && value[idx] == '.' {
		idx++
		for idx < len(value) && value[idx] >= '0' && value[idx] <= '9' {
			idx++
			digits++
		}
	}
	if digits == 0 {
		return false
	}
	if idx < len(value) && (value[idx] == 'e' || value[idx] == 'E') {
		idx++
		if idx < len(value) && (value[idx] == '+' || value[idx] == '-') {
			idx++
		}
		exponentStart := idx
		for idx < len(value) && value[idx] >= '0' && value[idx] <= '9' {
			idx++
		}
		if idx == exponentStart {
			return false
		}
	}
	return idx == len(value)
}

func stringLiteralAtomValue(atom typeAtom) (string, bool) {
	if !strings.HasPrefix(atom.key, "string-literal:") {
		return "", false
	}
	return strings.TrimPrefix(atom.key, "string-literal:"), true
}

func phpDocStringLiteralValue(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if len(raw) < 2 || !isQuotedPHPDocString(raw) {
		return "", false
	}
	if raw[0] == '"' {
		value, err := strconv.Unquote(raw)
		if err == nil {
			return value, true
		}
		return raw[1 : len(raw)-1], true
	}
	value := raw[1 : len(raw)-1]
	value = strings.ReplaceAll(value, `\'`, `'`)
	value = strings.ReplaceAll(value, `\\`, `\`)
	return value, true
}

func quotePHPDocStringLiteral(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, "'", `\'`)
	return "'" + value + "'"
}

func canonicalizeDocType(raw string) string {
	if isQuotedPHPDocString(strings.TrimSpace(raw)) {
		return strings.TrimSpace(raw)
	}
	lower := asciiLowerIdent(strings.TrimSpace(raw))
	if strings.HasPrefix(lower, "int<") && strings.HasSuffix(lower, ">") {
		return lower
	}
	if strings.HasPrefix(lower, "[") && strings.HasSuffix(lower, "]") {
		return "array"
	}
	if strings.HasSuffix(lower, "[]") {
		return "array"
	}

	base := lower
	if idx := strings.IndexAny(base, "<("); idx >= 0 {
		base = base[:idx]
	}
	if idx := strings.Index(base, "{"); idx >= 0 {
		base = base[:idx]
	}

	switch base {
	case "boolean":
		return "bool"
	case "integer", "int-mask", "int-mask-of":
		return "int"
	case "double", "real":
		return "float"
	case "callback":
		return "callable"
	case "list", "non-empty-list", "array-key", "array-shape":
		if base == "array-key" {
			return "int|string"
		}
		return "array"
	case "non-empty-array":
		return "non-empty-array"
	case "array", "associative-array":
		return "array"
	case "non-empty-string":
		return "non-empty-string"
	case "non-empty-lowercase-string", "non-empty-uppercase-string", "non-empty-numeric-string", "non-falsy-string", "truthy-string":
		return base
	case "empty-string":
		return "empty-string"
	case "class-string", "interface-string", "trait-string":
		return "string"
	case "literal-string", "numeric-string", "lowercase-string", "uppercase-string":
		return base
	case "positive-int", "negative-int", "non-negative-int", "non-positive-int":
		return base
	case "scalar":
		return "bool|float|int|string"
	}
	if _, ok := builtinTypeNames[base]; ok {
		return base
	}

	return raw
}

type typeScanState struct {
	depthAngle int
	depthParen int
	depthBrace int
	quote      byte
}

func decNonNeg(n *int) {
	if *n > 0 {
		*n--
	}
}

func (s *typeScanState) step(c byte) (skipNext, atTopLevel bool) {
	if s.quote != 0 {
		if c == '\\' {
			return true, false
		}
		if c == s.quote {
			s.quote = 0
		}
		return false, false
	}
	if c == '\'' || c == '"' {
		s.quote = c
		return false, false
	}
	switch c {
	case '<':
		s.depthAngle++
	case '>':
		decNonNeg(&s.depthAngle)
	case '(':
		s.depthParen++
	case ')':
		decNonNeg(&s.depthParen)
	case '{':
		s.depthBrace++
	case '}':
		decNonNeg(&s.depthBrace)
	default:
		return false, s.depthAngle == 0 && s.depthParen == 0 && s.depthBrace == 0
	}
	return false, false
}

// splitTopLevelTypesMulti splits raw on top-level sep occurrences, returning nil
// without allocating when raw contains no top-level sep.
func splitTopLevelTypesMulti(raw string, sep rune) []string {
	if sep >= 0 && sep < 0x80 && strings.IndexByte(raw, byte(sep)) < 0 {
		return nil
	}
	var parts []string
	start := 0
	var state typeScanState
	for idx := 0; idx < len(raw); idx++ {
		c := raw[idx]
		skipNext, atTopLevel := state.step(c)
		if skipNext {
			idx++
			continue
		}
		if atTopLevel && rune(c) == sep {
			parts = append(parts, raw[start:idx])
			start = idx + 1
		}
	}
	if len(parts) == 0 {
		return nil
	}
	parts = append(parts, raw[start:])
	return parts
}

func hasTopLevelTypeSep(raw string, sep byte) bool {
	if strings.IndexByte(raw, sep) < 0 {
		return false
	}
	var state typeScanState
	for idx := 0; idx < len(raw); idx++ {
		c := raw[idx]
		skipNext, atTopLevel := state.step(c)
		if skipNext {
			idx++
			continue
		}
		if atTopLevel && c == sep {
			return true
		}
	}
	return false
}

func splitTopLevelTypes(raw string, sep rune) []string {
	// Most native/PHPDoc types are a single atom. Avoid walking every byte to
	// track nesting when the delimiter is absent altogether.
	if sep >= 0 && sep < 0x80 && strings.IndexByte(raw, byte(sep)) < 0 {
		return []string{raw}
	}
	var parts []string
	start := 0
	depthAngle := 0
	depthParen := 0
	depthBrace := 0
	var quote byte
	for idx := 0; idx < len(raw); idx++ {
		c := raw[idx]
		if quote != 0 {
			if c == '\\' {
				idx++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			continue
		}
		switch c {
		case '<':
			depthAngle++
		case '>':
			if depthAngle > 0 {
				depthAngle--
			}
		case '(':
			depthParen++
		case ')':
			if depthParen > 0 {
				depthParen--
			}
		case '{':
			depthBrace++
		case '}':
			if depthBrace > 0 {
				depthBrace--
			}
		default:
			if rune(c) == sep && depthAngle == 0 && depthParen == 0 && depthBrace == 0 {
				parts = append(parts, raw[start:idx])
				start = idx + 1
			}
		}
	}
	parts = append(parts, raw[start:])
	return parts
}

func bindCalleeSignatureType(raw, declaringClass, calleeClass string, ctx *AnalysisContext) Type {
	selfName := strings.TrimPrefix(declaringClass, `\`)
	staticName := strings.TrimPrefix(calleeClass, `\`)
	if staticName == "" {
		staticName = selfName
	}
	if selfName == "" {
		selfName = staticName
	}
	typ := ParseType(raw)
	var parentName string
	if selfName != "" && ctx != nil && ctx.Resolver != nil {
		// Only parent or parent::CONST can use the declaring class's base.
		for _, atom := range typ.atoms {
			if atom.kind != typeKindClass {
				continue
			}
			name, _, _ := strings.Cut(atom.display, "::")
			if strings.EqualFold(name, "parent") {
				parentName = relativeParentClass(selfName, ctx)
				break
			}
		}
	}
	return typ.withRelativeClassNames(selfName, staticName, parentName)
}

func relativeClassReplacement(atom typeAtom, selfName, staticName, parentName string) string {
	if atom.kind != typeKindClass {
		return ""
	}
	if classPart, constPart, ok := splitPHPDocClassConstantType(atom.display); ok {
		switch asciiLowerIdent(classPart) {
		case "self":
			if trimmed := strings.TrimPrefix(selfName, `\`); trimmed != "" {
				return trimmed + "::" + constPart
			}
		case "static":
			target := strings.TrimPrefix(staticName, `\`)
			if target == "" {
				target = strings.TrimPrefix(selfName, `\`)
			}
			if target != "" {
				return target + "::" + constPart
			}
		case "parent":
			if trimmed := strings.TrimPrefix(parentName, `\`); trimmed != "" {
				return trimmed + "::" + constPart
			}
		}
		return ""
	}
	switch asciiLowerIdent(atom.display) {
	case "self":
		return strings.TrimPrefix(selfName, `\`)
	case "static":
		if staticName != "" {
			return strings.TrimPrefix(staticName, `\`)
		}
		return strings.TrimPrefix(selfName, `\`)
	case "$this":
		if staticName != "" {
			return strings.TrimPrefix(staticName, `\`)
		}
		return strings.TrimPrefix(selfName, `\`)
	case "parent":
		return strings.TrimPrefix(parentName, `\`)
	default:
		return ""
	}
}

func relativeParentClass(className string, ctx *AnalysisContext) string {
	className = strings.TrimPrefix(strings.TrimSpace(className), `\`)
	if className == "" || ctx == nil || ctx.Resolver == nil {
		return ""
	}
	resolved, ok := resolveClassView(ctx.Resolver, className)
	if !ok || len(resolved.Extends) == 0 {
		return ""
	}
	return strings.TrimPrefix(resolved.Extends[0], `\`)
}

func (t Type) withRelativeClassNames(selfName, staticName, parentName string) Type {
	if t.IsEmpty() {
		return t
	}
	selfName = strings.TrimPrefix(selfName, `\`)
	staticName = strings.TrimPrefix(staticName, `\`)
	parentName = strings.TrimPrefix(parentName, `\`)
	if selfName == "" && staticName == "" && parentName == "" {
		return t
	}

	// Most call sites have no relative class atoms. Scan for a real mapping
	// first so that unchanged types keep their original maps and allocate zero.
	needsMapping := false
	for _, atom := range t.atoms {
		replacement := relativeClassReplacement(atom, selfName, staticName, parentName)
		if replacement == "" || strings.EqualFold(replacement, atom.display) {
			continue
		}
		// Relative replacements come from declared class names. Checking that
		// normalization will have a non-empty class name avoids constructing a
		// temporary typeAtom here, which the rebuild pass creates only once.
		if strings.TrimPrefix(strings.TrimSpace(replacement), `\`) != "" {
			needsMapping = true
			break
		}
	}
	if !needsMapping {
		return t
	}

	newAtoms := make(map[string]typeAtom, len(t.atoms))
	keyMap := make(map[string]string, len(t.atoms))
	for key, atom := range t.atoms {
		replacement := relativeClassReplacement(atom, selfName, staticName, parentName)
		if replacement == "" || strings.EqualFold(replacement, atom.display) {
			newAtoms[key] = atom
			keyMap[key] = key
			continue
		}
		newAtom, ok := normalizeTypeAtom(replacement)
		if !ok {
			newAtoms[key] = atom
			keyMap[key] = key
			continue
		}
		newAtoms[newAtom.key] = newAtom
		keyMap[key] = newAtom.key
	}

	newAlts := make([][]string, 0, len(t.alternatives))
	for _, alternative := range t.alternatives {
		keys := make([]string, 0, len(alternative))
		seen := make(map[string]struct{}, len(alternative))
		for _, old := range alternative {
			mappedKey := keyMap[old]
			if mappedKey == "" {
				mappedKey = old
			}
			if _, duplicate := seen[mappedKey]; duplicate {
				continue
			}
			seen[mappedKey] = struct{}{}
			keys = append(keys, mappedKey)
		}
		if len(keys) > 0 {
			newAlts = append(newAlts, keys)
		}
	}
	return Type{atoms: newAtoms, alternatives: newAlts}
}

func eraseGenericArgs(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || !strings.Contains(name, "<") {
		return name
	}
	depth := 0
	for idx, r := range name {
		switch r {
		case '<':
			if depth == 0 {
				return strings.TrimSpace(name[:idx])
			}
			depth++
		case '>':
			if depth > 0 {
				depth--
			}
		}
	}
	return name
}

func classHierarchyCompatible(declaredName, actualName string, scope *functionScope, ctx *AnalysisContext) bool {
	declaredName = eraseGenericArgs(declaredName)
	actualName = eraseGenericArgs(actualName)
	declaredName = canonicalClassName(declaredName, scope, ctx)
	actualName = canonicalClassName(actualName, scope, ctx)
	if declaredName == "" || actualName == "" {
		return false
	}
	if strings.EqualFold(declaredName, actualName) {
		return true
	}

	seen := map[string]struct{}{}
	queue := []string{actualName}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		key := asciiLowerIdent(strings.TrimPrefix(current, `\`))
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}

		resolved, ok := resolveHierarchyClass(current, scope, ctx)
		if !ok {
			continue
		}
		for _, parent := range resolved.Extends {
			parent = canonicalClassName(parent, scope, ctx)
			if parent == "" {
				continue
			}
			if strings.EqualFold(parent, declaredName) {
				return true
			}
			queue = append(queue, parent)
		}
		for _, implemented := range resolved.Implements {
			implemented = canonicalClassName(implemented, scope, ctx)
			if implemented == "" {
				continue
			}
			if strings.EqualFold(implemented, declaredName) {
				return true
			}
			queue = append(queue, implemented)
		}
	}

	return false
}

func canonicalClassName(name string, scope *functionScope, ctx *AnalysisContext) string {
	name = eraseGenericArgs(strings.TrimPrefix(strings.TrimSpace(name), `\`))
	if name == "" {
		return ""
	}
	if ctx != nil && ctx.Resolver != nil {
		if resolved, ok := resolveClassView(ctx.Resolver, name); ok && resolved.Name != "" {
			return strings.TrimPrefix(resolved.Name, `\`)
		}
	}
	if scope == nil {
		return name
	}
	switch asciiLowerIdent(name) {
	case "self", "static":
		return strings.TrimPrefix(scope.className, `\`)
	case "parent":
		if resolved, ok := resolveHierarchyClass(scope.className, scope, ctx); ok && len(resolved.Extends) > 0 {
			return strings.TrimPrefix(resolved.Extends[0], `\`)
		}
		return name
	default:
		return strings.TrimPrefix(name, `\`)
	}
}

func resolveHierarchyClass(name string, scope *functionScope, ctx *AnalysisContext) (ResolvedClass, bool) {
	trimmed := strings.TrimPrefix(strings.TrimSpace(name), `\`)
	if trimmed == "" {
		return ResolvedClass{}, false
	}
	if scope != nil {
		if resolved, ok := scope.typeCtx.resolveClass(trimmed); ok {
			return resolved, true
		}
	}
	if ctx != nil && ctx.Resolver != nil {
		return resolveClassView(ctx.Resolver, trimmed)
	}
	return ResolvedClass{}, false
}
