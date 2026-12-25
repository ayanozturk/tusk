package analyse

import (
	"strings"

	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
)

func functionCallName(call *ast.FunctionCallNode) string {
	switch name := call.Name.(type) {
	case *ast.IdentifierNode:
		return trimFunctionCallNamePrefix(name.Value)
	case *ast.Identifier:
		return trimFunctionCallNamePrefix(name.Name)
	}
	return ""
}

// trimFunctionCallNamePrefix strips a leading namespace separator for global
// function calls (e.g. "\strlen" -> "strlen"). Qualified names like
// "\Vendor\makeService" keep the leading "\" so resolveFunctionNameForCall
// does not treat them as relative to the current namespace.
func trimFunctionCallNamePrefix(raw string) string {
	if strings.Contains(raw, "::") {
		return raw
	}
	if strings.HasPrefix(raw, `\`) && strings.Contains(raw[1:], `\`) {
		return raw
	}
	return strings.TrimPrefix(raw, `\`)
}

func resolveNewClassName(node *ast.NewNode, ft FileTypeContext) string {
	if node.ClassName != "" {
		if strings.HasPrefix(node.ClassName, "$") {
			return ""
		}
		return ft.resolveClassLike(node.ClassName)
	}
	if ident, ok := node.ClassExpr.(*ast.IdentifierNode); ok {
		return ft.resolveClassLike(ident.Value)
	}
	return ""
}

func resolveClassLikeForCall(name string, current *ast.ClassNode, ft FileTypeContext, ctx *AnalysisContext) string {
	switch asciiLowerIdent(strings.TrimPrefix(name, `\`)) {
	case "self", "static":
		if current != nil {
			return ft.resolveClassLike(current.Name)
		}
	case "parent":
		if current != nil {
			if ctx != nil && ctx.Resolver != nil {
				currentName := ft.resolveClassLike(current.Name)
				if class, ok := resolveClassView(ctx.Resolver, currentName); ok && len(class.Extends) > 0 {
					return class.Extends[0]
				}
			}
			if class, ok := ft.resolveClass(ft.resolveClassLike(current.Name)); ok && len(class.Extends) > 0 {
				return class.Extends[0]
			}
		}
	}
	return ft.resolveClassLike(name)
}

func resolveFunctionNameForCall(name string, ft FileTypeContext, ctx *AnalysisContext) string {
	raw := strings.TrimSpace(name)
	if raw == "" || strings.Contains(raw, "::") {
		return raw
	}
	fullyQualified := strings.HasPrefix(raw, `\`)
	name = strings.TrimPrefix(raw, `\`)
	exists := func(candidate string) bool {
		return candidate != "" && ctx != nil && ctx.Resolver != nil && ctx.Resolver.FunctionExists(candidate)
	}

	if !fullyQualified {
		if rest, ok := namespaceRelativeRemainder(name); ok {
			if ft.Namespace == "" {
				return rest
			}
			if rest == "" {
				return ft.Namespace
			}
			return ft.Namespace + `\` + rest
		}
		first, remainder := splitNameSegment(name)
		if remainder != "" {
			if target, ok := ft.Aliases[asciiLowerIdent(first)]; ok {
				return target + `\` + remainder
			}
		}
		if target, ok := ft.FunctionAliases[asciiLowerIdent(first)]; ok {
			if remainder == "" {
				return target
			}
			return target + `\` + remainder
		}
	}
	if fullyQualified {
		return name
	}
	if strings.Contains(name, `\`) {
		if ft.Namespace != "" {
			return ft.Namespace + `\` + name
		}
		return name
	}
	if ft.Namespace != "" {
		namespaced := ft.Namespace + `\` + name
		if exists(namespaced) {
			return namespaced
		}
	}
	if exists(name) {
		return name
	}
	if ft.Namespace != "" {
		return ft.Namespace + `\` + name
	}
	return name
}

func currentClassName(class *ast.ClassNode, ft FileTypeContext) string {
	if class == nil {
		return ""
	}
	return ft.resolveClassLike(class.Name)
}

func isSpecialClassName(name string) bool {
	switch asciiLowerIdent(strings.TrimPrefix(name, `\`)) {
	case "", "self", "static", "parent":
		return true
	default:
		return false
	}
}

func isWritableExpr(node ast.Node) bool {
	switch node.(type) {
	case *ast.VariableNode, *ast.ArrayAccessNode, *ast.PropertyFetchNode:
		return true
	default:
		return false
	}
}

func titleKind(kind string) string {
	if kind == "" {
		return ""
	}
	return strings.ToUpper(kind[:1]) + kind[1:]
}

func stringLiteralValue(node ast.Node) (string, bool) {
	switch n := node.(type) {
	case *ast.StringLiteral:
		return n.Value, true
	case *ast.StringNode:
		return n.Value, true
	}
	return "", false
}

func cloneBoolMap(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func issue(filename string, pos ast.Position, code, message string) AnalysisIssue {
	return AnalysisIssue{Filename: filename, Line: pos.Line, Column: pos.Column, Code: code, Message: message}
}

// headerEndPositioner is implemented by declaration nodes (currently
// *ast.FunctionNode) that can point diagnostics at the end of their
// signature/header rather than the end of their full body. Without this,
// a diagnostic about a function/method declaration itself (e.g. a missing
// return type) would span the entire body, underlining the whole
// method/function instead of just its declaration.
type headerEndPositioner interface {
	GetHeaderEndPos() ast.Position
}

// issueSpan is like issue but also records the node's end position, giving
// the diagnostic a full [start, end) source span instead of a single
// point. Prefer this over issue() wherever a concrete offending ast.Node
// (rather than a bare position) is available.
func issueSpan(filename string, n ast.Node, code, message string) AnalysisIssue {
	start := n.GetPos()
	end := n.GetEndPos()
	if h, ok := n.(headerEndPositioner); ok {
		end = h.GetHeaderEndPos()
	}
	return AnalysisIssue{
		Filename:  filename,
		Line:      start.Line,
		Column:    start.Column,
		EndLine:   end.Line,
		EndColumn: end.Column,
		Code:      code,
		Message:   message,
	}
}

// issueSpanWarning is like issueSpan but marks the diagnostic as a warning
// rather than an error, e.g. for deprecated API usage that doesn't indicate
// incorrect code.
func issueSpanWarning(filename string, n ast.Node, code, message string) AnalysisIssue {
	iss := issueSpan(filename, n, code, message)
	iss.Severity = "warning"
	return iss
}

// issueSpanRed is like issueSpan but for a CST node, letting rules that walk
// the syntax tree directly report diagnostics without lowering to ast.Node.
func issueSpanRed(filename string, n *syntax.RedNode, code, message string) AnalysisIssue {
	start := n.Pos()
	end := n.EndPos()
	return AnalysisIssue{
		Filename:  filename,
		Line:      start.Line,
		Column:    start.Column,
		EndLine:   end.Line,
		EndColumn: end.Column,
		Code:      code,
		Message:   message,
	}
}

func resolveThrownClassName(node ast.Node, ft FileTypeContext) string {
	switch n := node.(type) {
	case *ast.NewNode:
		return resolveNewClassName(n, ft)
	case *ast.IdentifierNode:
		return ft.resolveClassLike(n.Value)
	case *ast.Identifier:
		return ft.resolveClassLike(n.Name)
	case *ast.ClassConstFetchNode:
		if n.Const == "class" {
			return ft.resolveClassLike(n.Class)
		}
	}
	return ""
}

func isSubclassOf(resolver SymbolResolver, current, target string) bool {
	return isSubclassOfSeen(resolver, current, target, map[string]struct{}{})
}

func isSubclassOfSeen(resolver SymbolResolver, current, target string, seen map[string]struct{}) bool {
	if resolver == nil || current == "" || target == "" {
		return false
	}
	if indexKey(current) == indexKey(target) {
		return true
	}
	key := indexKey(current)
	if _, visited := seen[key]; visited {
		return false
	}
	seen[key] = struct{}{}
	class, ok := resolveClassView(resolver, current)
	if !ok {
		return false
	}
	for _, parent := range class.Extends {
		if isSubclassOfSeen(resolver, parent, target, seen) {
			return true
		}
	}
	return false
}

func callerClassName(class *ast.ClassNode, ft FileTypeContext) string {
	if class == nil {
		return ""
	}
	return ft.resolveClassLike(class.Name)
}

func isThrowableClass(name string, resolver SymbolResolver) bool {
	if name == "" || isSpecialClassName(name) {
		return false
	}
	seen := map[string]struct{}{}
	var walk func(string) bool
	walk = func(className string) bool {
		key := indexKey(className)
		if key == "" {
			return false
		}
		if _, ok := seen[key]; ok {
			return false
		}
		seen[key] = struct{}{}
		if indexKey(className) == indexKey("Throwable") {
			return true
		}
		class, ok := resolveClassView(resolver, className)
		if !ok {
			return false
		}
		if class.Kind == "interface" {
			for _, iface := range class.Extends {
				if walk(iface) {
					return true
				}
			}
			return indexKey(class.Name) == indexKey("Throwable")
		}
		for _, parent := range class.Extends {
			if walk(parent) {
				return true
			}
		}
		for _, iface := range class.Implements {
			if walk(iface) {
				return true
			}
		}
		return false
	}
	return walk(name)
}
