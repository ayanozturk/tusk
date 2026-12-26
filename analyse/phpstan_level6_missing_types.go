package analyse

import (
	"fmt"
	"strings"

	"github.com/ayanozturk/tusk/ast"
)

const (
	level6MissingGenericTypeCode  = "Level6.MissingGenericType"
	level6MissingIterableTypeCode = "Level6.MissingIterableValueType"
	level6MissingParameterCode    = "Level6.MissingParameterType"
	level6MissingPropertyCode     = "Level6.MissingPropertyType"
	level6MissingReturnCode       = "Level6.MissingReturnType"
)

func missingTypeIssuesForFile(filename string, nodes []ast.Node, ctx *AnalysisContext) []AnalysisIssue {
	return ensureStructuralIssues(filename, nodes, ctx).missingTypeIssues
}

func appendMissingTypeIssuesOnNode(filename string, node ast.Node, class *ast.ClassNode, ft FileTypeContext, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	switch n := node.(type) {
	case *ast.FunctionNode:
		if n.Name != "" {
			isMethod := class != nil || n.Modifiers.Visibility() != "" || len(n.Modifiers) > 0
			appendCallableMissingTypeIssues(filename, n, n.Name, isMethod, n.Params, ast.TypeText(n.ReturnType), n.PHPDoc, class, ft, ctx, issues)
		}
	case *ast.InterfaceMethodNode:
		returnType := ""
		if n.ReturnType != nil {
			returnType = ast.TypeText(n.ReturnType)
		}
		appendCallableMissingTypeIssues(filename, n, n.Name, true, n.Params, returnType, n.PHPDoc, class, ft, ctx, issues)
	case *ast.PropertyNode:
		raw := ast.TypeText(n.TypeHint)
		if n.PHPDoc != nil && n.PHPDoc.VarType != "" {
			raw = n.PHPDoc.VarType
		}
		if raw == "" {
			*issues = append(*issues, issueSpan(filename, n, level6MissingPropertyCode, fmt.Sprintf("Property $%s has no type specified.", n.Name)))
			return
		}
		if aliases := phpDocTypeAliasBindingsForClass(class, n.PHPDoc, ft, ctx); len(aliases) > 0 {
			raw = expandPHPDocTypeAliases(raw, aliases)
		}
		appendMissingTypeIssues(filename, n, raw, ft, ctx, issues)
	}
}

func appendCallableMissingTypeIssues(filename string, declaration ast.Node, name string, isMethod bool, params []ast.Node, nativeReturn string, doc *ast.PHPDocNode, class *ast.ClassNode, ft FileTypeContext, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	aliases := phpDocTypeAliasBindingsForClass(class, doc, ft, ctx)
	var inherited []ResolvedMethod
	inheritedLoaded := false
	loadInherited := func() []ResolvedMethod {
		if !inheritedLoaded {
			inherited = inheritedMethodContracts(class, name, ft, ctx)
			inheritedLoaded = true
		}
		return inherited
	}
	for paramIndex, paramNode := range params {
		param, ok := paramNode.(*ast.ParamNode)
		if !ok {
			continue
		}
		raw := paramTypeName(param)
		hasDocumentedType := false
		inheritsDetailedType := false
		if doc != nil {
			if documented, found := phpDocDocumentedParameter(doc, param.Name); found {
				raw = documented.Type
				hasDocumentedType = true
			}
		}
		if !hasDocumentedType && param.PHPDoc != nil && param.PHPDoc.VarType != "" {
			raw = param.PHPDoc.VarType
			hasDocumentedType = true
		}
		if !hasDocumentedType && typeHasMissingDeclaration(raw, ft, ctx) {
			isCtor := strings.EqualFold(name, "__construct")
			for _, contract := range loadInherited() {
				var inheritedParam ResolvedParam
				var found bool
				if isCtor {
					for _, candidate := range contract.Params {
						if candidate.Name == param.Name {
							inheritedParam = candidate
							found = true
							break
						}
					}
				} else if paramIndex < len(contract.Params) {
					inheritedParam = contract.Params[paramIndex]
					found = true
				}
				if !found {
					continue
				}
				if inheritedParamSatisfiesMissingDeclaration(raw, inheritedParam, ft, ctx) {
					inheritsDetailedType = true
					break
				}
			}
		}
		if raw == "" && !inheritsDetailedType {
			*issues = append(*issues, issueSpan(filename, param, level6MissingParameterCode, fmt.Sprintf("Parameter $%s has no type specified.", param.Name)))
			continue
		}
		if len(aliases) > 0 {
			raw = expandPHPDocTypeAliases(raw, aliases)
		}
		if !inheritsDetailedType {
			appendMissingTypeIssues(filename, param, raw, ft, ctx, issues)
		}
	}
	rawReturn := nativeReturn
	hasDocumentedReturn := doc != nil && doc.ReturnType != ""
	inheritsDetailedReturn := false
	if hasDocumentedReturn {
		rawReturn = doc.ReturnType
	} else if typeHasMissingDeclaration(rawReturn, ft, ctx) && !(rawReturn == "" && isMethod && isReturnTypeExemptMethod(name)) {
		for _, contract := range loadInherited() {
			if inheritedReturnSatisfiesMissingDeclaration(rawReturn, contract.ReturnType, ft, ctx) {
				inheritsDetailedReturn = true
				break
			}
		}
	}
	if rawReturn == "" && !inheritsDetailedReturn && !(isMethod && isReturnTypeExemptMethod(name)) {
		*issues = append(*issues, issueSpan(filename, declaration, level6MissingReturnCode, fmt.Sprintf("Function or method %s has no return type specified.", name)))
		return
	}
	if len(aliases) > 0 {
		rawReturn = expandPHPDocTypeAliases(rawReturn, aliases)
	}
	if !inheritsDetailedReturn {
		appendMissingTypeIssues(filename, declaration, rawReturn, ft, ctx, issues)
	}
}

func inheritedParamSatisfiesMissingDeclaration(raw string, inherited ResolvedParam, ft FileTypeContext, ctx *AnalysisContext) bool {
	if inherited.Type == "" {
		return false
	}
	if raw == "" {
		// PHPStan inherits parent/interface PHPDoc @param types onto untyped
		// child parameters, but does not inherit native-only parameter types
		// when a child widens the parameter by omitting its native type.
		if inherited.NativeType != "" && inherited.NativeType != "mixed" && inherited.NativeType == inherited.Type {
			return false
		}
		return typeSuppliesMissingDeclarationDetail(inherited.Type) || !typeHasMissingDeclaration(inherited.Type, ft, ctx)
	}
	return typeSuppliesMissingDeclarationDetail(inherited.Type)
}

func inheritedReturnSatisfiesMissingDeclaration(rawReturn, inheritedReturn string, ft FileTypeContext, ctx *AnalysisContext) bool {
	if inheritedReturn == "" {
		return false
	}
	if rawReturn == "" {
		return typeSuppliesMissingDeclarationDetail(inheritedReturn) || !typeHasMissingDeclaration(inheritedReturn, ft, ctx)
	}
	return typeSuppliesMissingDeclarationDetail(inheritedReturn)
}

func inheritedMethodContracts(class *ast.ClassNode, methodName string, ft FileTypeContext, ctx *AnalysisContext) []ResolvedMethod {
	if class == nil || ctx == nil || ctx.Resolver == nil || methodName == "" {
		return nil
	}
	var queue []string
	if resolved, ok := resolveClassView(ctx.Resolver, ft.resolveClassLike(class.Name)); ok {
		queue = append(append(append(queue, resolved.Extends...), resolved.Implements...), resolved.Traits...)
	} else {
		// Anonymous classes are deliberately absent from the project symbol
		// index, but their explicit lineage is still available on the AST.
		// Resolve that lineage directly so inherited declaration contracts apply
		// to their overrides just as they do for named classes.
		queue = append(queue, resolvedList(ft, optionalList(class.Extends))...)
		queue = append(queue, resolvedList(ft, class.Implements)...)
		queue = append(queue, traitUsesFromMembers(class.Properties, ft)...)
	}
	if len(queue) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(queue))
	var contracts []ResolvedMethod
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		key := indexKey(name)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		if method, found := ctx.Resolver.ResolveMethod(name, methodName); found {
			contracts = append(contracts, method)
		}
		if parent, found := resolveClassView(ctx.Resolver, name); found {
			queue = append(queue, parent.Extends...)
			queue = append(queue, parent.Implements...)
			queue = append(queue, parent.Traits...)
		}
	}
	return contracts
}

func typeSuppliesMissingDeclarationDetail(raw string) bool {
	raw = stripBalancedOuterTypeParens(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "?")))
	if raw == "" {
		return false
	}
	if parts := splitTopLevelTypesMulti(raw, '|'); parts != nil {
		for _, part := range parts {
			if typeSuppliesMissingDeclarationDetail(part) {
				return true
			}
		}
		return false
	}
	if parts := splitTopLevelTypesMulti(raw, '&'); parts != nil {
		for _, part := range parts {
			if typeSuppliesMissingDeclarationDetail(part) {
				return true
			}
		}
		return false
	}
	if _, ok := parseExactGenericTypeFromString(raw); ok {
		return true
	}
	if _, ok := arrayShapeBody(raw); ok {
		return true
	}
	return strings.HasSuffix(raw, "[]")
}

func typeHasMissingDeclaration(raw string, ft FileTypeContext, ctx *AnalysisContext) bool {
	raw = stripBalancedOuterTypeParens(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "?")))
	if raw == "" {
		return true
	}
	for _, delimiter := range []rune{'|', '&'} {
		if parts := splitTopLevelTypesMulti(raw, delimiter); len(parts) > 1 {
			for _, part := range parts {
				if typeHasMissingDeclaration(part, ft, ctx) {
					return true
				}
			}
			return false
		}
	}
	if params, returnType, ok := phpDocCallableSignature(raw); ok {
		for _, param := range params {
			if typeHasMissingDeclaration(param, ft, ctx) {
				return true
			}
		}
		return typeHasMissingDeclaration(returnType, ft, ctx)
	}
	if instance, ok := parseExactGenericTypeFromString(raw); ok {
		for _, argument := range instance.TypeArguments {
			if typeHasMissingDeclaration(argument, ft, ctx) {
				return true
			}
		}
		return false
	}
	if body, ok := arrayShapeBody(raw); ok {
		for _, entry := range splitTopLevelTypes(body, ',') {
			_, value, valid := splitArrayShapeEntry(entry)
			if valid && typeHasMissingDeclaration(value, ft, ctx) {
				return true
			}
		}
		return false
	}
	if strings.HasSuffix(raw, "[]") {
		return typeHasMissingDeclaration(strings.TrimSpace(strings.TrimSuffix(raw, "[]")), ft, ctx)
	}
	switch asciiLowerIdent(raw) {
	case "array", "iterable", "list", "non-empty-array", "non-empty-list":
		return true
	}
	if ctx == nil || ctx.Resolver == nil {
		return false
	}
	resolved, ok := resolveClassView(ctx.Resolver, ft.resolveClassLike(raw))
	return ok && len(resolved.TemplateParams) > 0
}

func isReturnTypeExemptMethod(name string) bool {
	return strings.EqualFold(name, "__construct") || strings.EqualFold(name, "__destruct")
}

func phpDocDocumentedParameter(doc *ast.PHPDocNode, name string) (ast.PHPDocParam, bool) {
	if doc == nil {
		return ast.PHPDocParam{}, false
	}
	for _, param := range doc.Params {
		if param.Name == name {
			return param, true
		}
	}
	return ast.PHPDocParam{}, false
}

func appendMissingTypeIssues(filename string, declaration ast.Node, raw string, ft FileTypeContext, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	if ctx == nil || ctx.Resolver == nil {
		return
	}
	raw = stripBalancedOuterTypeParens(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "?")))
	if raw == "" {
		return
	}
	if parts := splitTopLevelTypesMulti(raw, '|'); parts != nil {
		for _, part := range parts {
			appendMissingTypeIssues(filename, declaration, part, ft, ctx, issues)
		}
		return
	}
	if parts := splitTopLevelTypesMulti(raw, '&'); parts != nil {
		for _, part := range parts {
			appendMissingTypeIssues(filename, declaration, part, ft, ctx, issues)
		}
		return
	}
	if params, returnType, ok := phpDocCallableSignature(raw); ok {
		for _, param := range params {
			appendMissingTypeIssues(filename, declaration, param, ft, ctx, issues)
		}
		appendMissingTypeIssues(filename, declaration, returnType, ft, ctx, issues)
		return
	}
	if instance, ok := parseExactGenericTypeFromString(raw); ok {
		for _, argument := range instance.TypeArguments {
			appendMissingTypeIssues(filename, declaration, argument, ft, ctx, issues)
		}
		return
	}
	if body, ok := arrayShapeBody(raw); ok {
		for _, entry := range splitTopLevelTypes(body, ',') {
			_, value, valid := splitArrayShapeEntry(entry)
			if valid {
				appendMissingTypeIssues(filename, declaration, value, ft, ctx, issues)
			}
		}
		return
	}
	if strings.HasSuffix(raw, "[]") {
		appendMissingTypeIssues(filename, declaration, strings.TrimSpace(strings.TrimSuffix(raw, "[]")), ft, ctx, issues)
		return
	}

	switch asciiLowerIdent(raw) {
	case "array", "iterable", "list", "non-empty-array", "non-empty-list":
		*issues = append(*issues, issueSpan(filename, declaration, level6MissingIterableTypeCode, fmt.Sprintf("Iterable type %s does not specify its value type.", raw)))
		return
	}

	name := ft.resolveClassLike(raw)
	if isSpecialClassName(name) {
		return
	}
	resolved, ok := resolveClassView(ctx.Resolver, name)
	if ok && len(resolved.TemplateParams) > 0 {
		if isIterableGenericClass(name, ctx) {
			*issues = append(*issues, issueSpan(filename, declaration, level6MissingIterableTypeCode, fmt.Sprintf("Iterable type %s does not specify its value type.", name)))
			return
		}
		*issues = append(*issues, issueSpan(filename, declaration, level6MissingGenericTypeCode, fmt.Sprintf("Generic class %s does not specify its template types.", name)))
	}
}

func isIterableGenericClass(name string, ctx *AnalysisContext) bool {
	if ctx == nil || ctx.Resolver == nil {
		return false
	}
	switch indexKey(name) {
	case "traversable", "iterator", "iteratoraggregate":
		return true
	case indexKey("Doctrine\\Common\\Collections\\Collection"):
		return true
	}
	queue := []string{name}
	seen := make(map[string]struct{})
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		currentKey := indexKey(current)
		if _, exists := seen[currentKey]; exists {
			continue
		}
		seen[currentKey] = struct{}{}
		if currentKey == "traversable" {
			return true
		}
		resolved, ok := resolveClassView(ctx.Resolver, current)
		if !ok {
			continue
		}
		queue = append(queue, resolved.Extends...)
		queue = append(queue, resolved.Implements...)
	}
	return false
}

func init() {
	for _, code := range []string{
		level6MissingGenericTypeCode,
		level6MissingIterableTypeCode,
		level6MissingParameterCode,
		level6MissingPropertyCode,
		level6MissingReturnCode,
	} {
		code := code
		RegisterAnalysisRuleWithLevel(code, 6, "level6", func(filename string, nodes []ast.Node, ctx *AnalysisContext) []AnalysisIssue {
			return filterIssuesByCode(missingTypeIssuesForFile(filename, nodes, ctx), code)
		})
	}
}
