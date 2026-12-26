package analyse

import (
	"strconv"
	"strings"

	"github.com/ayanozturk/tusk/ast"
)

// splitPHPDocClassConstantType parses PHPDoc class-constant type expressions
// such as `self::FORMAT_*`, `Auditor::FORMAT_PLAIN`, or `\Foo\Bar::*`.
func splitPHPDocClassConstantType(raw string) (classPart, constPart string, ok bool) {
	idx := strings.Index(raw, "::")
	if idx <= 0 || idx+2 >= len(raw) {
		return "", "", false
	}
	if isQuotedPHPDocString(raw) {
		return "", "", false
	}
	classPart = raw[:idx]
	constPart = raw[idx+2:]
	if strings.Contains(constPart, "::") {
		return "", "", false
	}
	if strings.ContainsAny(classPart, " \t\r\n<>{}()[]|&,$?'\"*") {
		return "", "", false
	}
	if strings.ContainsAny(constPart, " \t\r\n<>{}()[]|&,$?'\"\\") {
		return "", "", false
	}
	for i := 0; i < len(constPart); i++ {
		c := constPart[i]
		isIdent := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '*'
		if !isIdent {
			return "", "", false
		}
	}
	return classPart, constPart, true
}

// matchClassConstantPattern matches a class constant name against an exact name
// or a glob-like `*` wildcard pattern (e.g. `FORMAT_*`, `*_TYPE`, `*`).
func matchClassConstantPattern(name, pattern string) bool {
	if pattern == "*" {
		return true
	}
	if !strings.Contains(pattern, "*") {
		return name == pattern
	}
	parts := strings.Split(pattern, "*")
	if parts[0] != "" && !strings.HasPrefix(name, parts[0]) {
		return false
	}
	rest := name[len(parts[0]):]
	last := parts[len(parts)-1]
	if last != "" {
		if !strings.HasSuffix(rest, last) {
			return false
		}
		rest = rest[:len(rest)-len(last)]
	}
	for _, mid := range parts[1 : len(parts)-1] {
		if mid == "" {
			continue
		}
		idx := strings.Index(rest, mid)
		if idx < 0 {
			return false
		}
		rest = rest[idx+len(mid):]
	}
	return true
}

// constantValueLiteralType extracts a narrow PHPDoc literal or scalar type from
// a class constant initializer expression. Complex expressions return "".
func constantValueLiteralType(value ast.Node) string {
	switch node := value.(type) {
	case *ast.IntegerLiteral:
		return strconv.FormatInt(node.Value, 10)
	case *ast.IntegerNode:
		return strconv.FormatInt(node.Value, 10)
	case *ast.UnaryExpr:
		if node.Operator == "-" || node.Operator == "+" {
			switch op := node.Operand.(type) {
			case *ast.IntegerLiteral:
				if node.Operator == "-" {
					return strconv.FormatInt(-op.Value, 10)
				}
				return strconv.FormatInt(op.Value, 10)
			case *ast.IntegerNode:
				if node.Operator == "-" {
					return strconv.FormatInt(-op.Value, 10)
				}
				return strconv.FormatInt(op.Value, 10)
			case *ast.FloatLiteral, *ast.FloatNode:
				return "float"
			}
		}
		return ""
	case *ast.StringLiteral:
		return quotePHPDocStringLiteral(node.Value)
	case *ast.StringNode:
		return quotePHPDocStringLiteral(node.Value)
	case *ast.BooleanLiteral:
		if node.Value {
			return "true"
		}
		return "false"
	case *ast.BooleanNode:
		if node.Value {
			return "true"
		}
		return "false"
	case *ast.FloatLiteral, *ast.FloatNode:
		return "float"
	case *ast.NullLiteral, *ast.NullNode:
		return "null"
	case *ast.ArrayNode:
		return "array"
	default:
		return ""
	}
}

func (t Type) hasClassConstantAtom() bool {
	for _, atom := range t.atoms {
		if atom.kind == typeKindClass && strings.Contains(atom.display, "::") {
			return true
		}
	}
	return false
}

func backingProjectIndex(resolver SymbolResolver) *ProjectIndex {
	switch r := resolver.(type) {
	case *ProjectIndex:
		return r
	case *SemanticSnapshot:
		if r != nil {
			return r.project
		}
	case fallbackSymbolResolver:
		if idx := backingProjectIndex(r.primary); idx != nil {
			return idx
		}
		return backingProjectIndex(r.fallback)
	}
	return nil
}

func resolveClassConstantType(className, constPattern string, ctx *AnalysisContext) (Type, bool) {
	if ctx == nil || ctx.Resolver == nil || className == "" || constPattern == "" {
		return EmptyType(), false
	}
	className = strings.TrimPrefix(strings.TrimSpace(className), `\`)
	if !strings.Contains(constPattern, "*") {
		constant, ok := ctx.Resolver.ResolveConstant(className, constPattern)
		if !ok {
			return EmptyType(), false
		}
		resolved := strings.TrimSpace(constant.ValueType)
		if resolved == "" {
			resolved = strings.TrimSpace(constant.Type)
		}
		if resolved == "" {
			return EmptyType(), false
		}
		typ := ParseType(resolved)
		if typ.IsEmpty() {
			return EmptyType(), false
		}
		return typ, true
	}

	idx := backingProjectIndex(ctx.Resolver)
	if idx == nil {
		return EmptyType(), false
	}
	seen := make(map[string]struct{})
	var union Type
	matched := 0
	for _, candidate := range idx.classLineage(className) {
		constants, ok := lookupLowerKey(idx.ClassConsts, candidate)
		if !ok || len(constants) == 0 {
			continue
		}
		for _, constant := range constants {
			if !matchClassConstantPattern(constant.Name, constPattern) {
				continue
			}
			if _, duplicate := seen[constant.Name]; duplicate {
				continue
			}
			seen[constant.Name] = struct{}{}
			matched++
			resolved := strings.TrimSpace(constant.ValueType)
			if resolved == "" {
				resolved = strings.TrimSpace(constant.Type)
			}
			if resolved == "" {
				return EmptyType(), false
			}
			parsed := ParseType(resolved)
			if parsed.IsEmpty() {
				return EmptyType(), false
			}
			union = unionInferredTypes(union, parsed)
		}
	}
	if matched == 0 || union.IsEmpty() {
		return EmptyType(), false
	}
	return union, true
}

func expandClassConstantTypes(typ Type, currentClass string, ctx *AnalysisContext) Type {
	if typ.IsEmpty() || ctx == nil || ctx.Resolver == nil || !typ.hasClassConstantAtom() {
		return typ
	}
	var out Type
	for _, alternative := range typeAlternativeKeys(typ) {
		// Most PHPDoc constant types appear as single-atom union arms.
		if len(alternative) == 1 {
			atom, ok := typ.atoms[alternative[0]]
			if ok && atom.kind == typeKindClass {
				if classPart, constPart, isConst := splitPHPDocClassConstantType(atom.display); isConst {
					resolvedClass := resolveRelativeClassConstantTarget(classPart, currentClass, ctx)
					if !strings.Contains(constPart, "*") {
						if resolvedView, ok := resolveClassView(ctx.Resolver, resolvedClass); ok && resolvedView.Kind == "enum" {
							out = unionInferredTypes(out, Type{
								atoms:        map[string]typeAtom{atom.key: atom},
								alternatives: [][]string{{atom.key}},
							})
							continue
						}
					}
					if expanded, resolved := resolveClassConstantType(resolvedClass, constPart, ctx); resolved {
						out = unionInferredTypes(out, expanded)
					} else {
						out = unionInferredTypes(out, ParseType("mixed"))
					}
					continue
				}
			}
			if ok {
				out = unionInferredTypes(out, Type{
					atoms:        map[string]typeAtom{atom.key: atom},
					alternatives: [][]string{{atom.key}},
				})
			}
			continue
		}
		// Intersection arm containing a class constant atom: keep conservative.
		hasConst := false
		for _, key := range alternative {
			if atom, ok := typ.atoms[key]; ok && atom.kind == typeKindClass && strings.Contains(atom.display, "::") {
				hasConst = true
				break
			}
		}
		if hasConst {
			out = unionInferredTypes(out, ParseType("mixed"))
			continue
		}
		armAtoms := make(map[string]typeAtom, len(alternative))
		armKeys := make([]string, 0, len(alternative))
		for _, key := range alternative {
			if atom, ok := typ.atoms[key]; ok {
				armAtoms[key] = atom
				armKeys = append(armKeys, key)
			}
		}
		if len(armKeys) > 0 {
			out = unionInferredTypes(out, Type{
				atoms:        armAtoms,
				alternatives: [][]string{armKeys},
			})
		}
	}
	return out
}

func resolveRelativeClassConstantTarget(classPart, currentClass string, ctx *AnalysisContext) string {
	switch asciiLowerIdent(classPart) {
	case "self", "static":
		return strings.TrimPrefix(currentClass, `\`)
	case "parent":
		return relativeParentClass(currentClass, ctx)
	default:
		return strings.TrimPrefix(classPart, `\`)
	}
}

func scopeClassName(scope *functionScope) string {
	if scope == nil {
		return ""
	}
	return scope.className
}
