package analyse

import (
	"sort"
	"strconv"
	"strings"

	"github.com/ayanozturk/tusk/ast"
)

func (idx *ProjectIndex) indexNodes(filename string, nodes []ast.Node, ft FileTypeContext, currentClass string) {
	for _, node := range nodes {
		switch n := node.(type) {
		case *ast.NamespaceNode:
			nft := CollectFileTypeContext(n.Body)
			if nft.Namespace == "" {
				nft.Namespace = n.Name
			}
			idx.indexNodes(filename, n.Body, nft, currentClass)
		case *ast.ClassNode:
			name := ft.resolveClassLike(n.Name)
			templates, templateBounds, genericParents := resolvedGenericMetadata(n.PHPDoc, ft)
			templateVariances := resolvedTemplateVariances(n.PHPDoc)
			class := ResolvedClass{
				Name:                  name,
				Extends:               resolvedList(ft, optionalList(n.Extends)),
				Implements:            resolvedList(ft, n.Implements),
				TemplateParams:        templates,
				TemplateBounds:        templateBounds,
				TemplateVariances:     templateVariances,
				GenericParents:        genericParents,
				TypeAliases:           resolvedClassTypeAliases(n.PHPDoc, ft),
				TypeImports:           resolvedTypeImports(n.PHPDoc, ft),
				Traits:                traitUsesFromMembers(n.Properties, ft),
				Kind:                  "class",
				Final:                 n.Modifiers.HasName("final"),
				Abstract:              n.Modifiers.HasName("abstract"),
				Readonly:              n.Modifiers.HasName("readonly"),
				ConsistentConstructor: hasPHPStanConsistentConstructorTag(n.PHPDoc),
			}
			idx.addClass(filename, class, n)
			idx.indexClassMembers(filename, name, n.Properties, n.Methods, n.Constants, ft, n.PHPDoc, templates)
		case *ast.InterfaceNode:
			name := ft.resolveClassLike(n.Name)
			templates, templateBounds, genericParents := resolvedGenericMetadata(n.PHPDoc, ft)
			templateVariances := resolvedTemplateVariances(n.PHPDoc)
			idx.addClass(filename, ResolvedClass{Name: name, Extends: resolvedList(ft, n.Extends), TemplateParams: templates, TemplateBounds: templateBounds, TemplateVariances: templateVariances, GenericParents: genericParents, TypeAliases: resolvedClassTypeAliases(n.PHPDoc, ft), TypeImports: resolvedTypeImports(n.PHPDoc, ft), Kind: "interface"}, n)
			idx.indexInterfaceMembers(filename, name, n.Members, ft, n.PHPDoc, templates)
		case *ast.TraitNode:
			if n.Name != nil {
				name := ft.resolveClassLike(n.Name.Name)
				idx.addClass(filename, ResolvedClass{Name: name, Kind: "trait", Traits: traitUsesFromMembers(n.Body, ft)}, n)
				idx.indexClassMembers(filename, name, n.Body, nil, nil, ft, nil, nil)
			}
		case *ast.EnumNode:
			name := ft.resolveClassLike(n.Name)
			idx.addClass(filename, ResolvedClass{Name: name, Implements: resolvedList(ft, n.Implements), Kind: "enum", Final: true}, n)
			idx.indexClassMembers(filename, name, nil, n.Methods, nil, ft, nil, nil)
			for _, enumCase := range n.Cases {
				idx.addClassConstant(name, ResolvedConstant{Name: enumCase.Name, DeclaringClass: name, Declaration: sourceLocation(filename, enumCase), ValueType: enumCaseLiteralType(enumCase.Value), Visibility: "public"})
			}
			idx.addEnumNativeMembers(filename, name, n)
		case *ast.FunctionNode:
			if currentClass != "" {
				idx.addMethod(currentClass, methodFromFunction(filename, currentClass, n, ft, nil, nil))
				continue
			}
			name := ft.resolveFunctionDeclarationName(n.Name)
			templates := phpDocTemplateNames(nil, n.PHPDoc)
			nativeReturn := nativeTypeDNF(n.ReturnType, ft)
			returnType := nativeReturn
			conditionalReturn := ""
			if n.PHPDoc != nil && n.PHPDoc.ReturnType != "" {
				returnType = n.PHPDoc.ReturnType
				if _, conditional := parsePHPDocConditionalType(returnType); conditional {
					returnType = expandPHPDocTypeAliases(returnType, phpDocTypeAliasBindings(n.PHPDoc))
					conditionalReturn = normalizePHPDocConditionalType(returnType, ft, templates)
				}
			}
			returnType = collapsePHPDocConditionalType(returnType, nativeReturn)
			returnType = expandPHPDocTypeAliases(returnType, phpDocTypeAliasBindings(n.PHPDoc))
			if indexed, ok := resolvePHPDocIndexedTypes(returnType, ft); ok {
				returnType = indexed
			}
			callableReturn := callableReturnType(returnType, ft)
			normalizedReturn := normalizeTemplateAwareType(returnType, ft, templates)
			if !callableReturn.IsEmpty() {
				normalizedReturn = "callable"
			}
			fn := ResolvedFunction{
				Name:                  name,
				Declaration:           sourceLocation(filename, n),
				ReturnType:            normalizedReturn,
				ConditionalReturnType: conditionalReturn,
				CallableReturnType:    callableReturn.dnfString(),
				Params:                paramsFromNodesWithPHPDoc(n.Params, n.PHPDoc, ft, templates, phpDocTypeAliasBindings(n.PHPDoc), false),
				TemplateParams:        resolvedMethodTemplateParams(n.PHPDoc),
				TemplateBounds:        resolvedMethodTemplateBounds(n.PHPDoc, ft, templates),
			}
			if n.PHPDoc != nil {
				fn.Deprecated = n.PHPDoc.Deprecated
				fn.DeprecationMessage = n.PHPDoc.DeprecationMessage
			}
			idx.addFunction(fn)
		case *ast.ConstantNode:
			idx.addGlobalConstant(filename, ft.resolveClassLike(n.Name))
		case *ast.ExpressionStmt, *ast.FunctionCallNode, *ast.FunctionCall, *ast.IfNode, *ast.BlockNode:
			idx.indexDefineCallsInStmt(filename, n)
		}
	}
}

func (idx *ProjectIndex) indexDefineCallsInStmt(filename string, node ast.Node) {
	switch n := node.(type) {
	case *ast.ExpressionStmt:
		idx.indexDefineCallsInExpr(filename, n.Expr)
	case *ast.FunctionCallNode, *ast.FunctionCall, *ast.BinaryExpr:
		idx.indexDefineCallsInExpr(filename, n)
	case *ast.BlockNode:
		idx.indexDefineCallsInStmts(filename, n.Statements)
	case *ast.IfNode:
		idx.indexDefineCallsInIf(filename, n)
	}
}

func (idx *ProjectIndex) indexDefineCallsInStmts(filename string, stmts []ast.Node) {
	for _, stmt := range stmts {
		idx.indexDefineCallsInStmt(filename, stmt)
	}
}

func (idx *ProjectIndex) indexDefineCallsInIf(filename string, n *ast.IfNode) {
	idx.indexDefineCallsInStmts(filename, n.Body)
	for _, elif := range n.ElseIfs {
		if elif != nil {
			idx.indexDefineCallsInStmts(filename, elif.Body)
		}
	}
	if n.Else != nil {
		idx.indexDefineCallsInStmts(filename, n.Else.Body)
	}
}

func (idx *ProjectIndex) indexDefineCallsInExpr(filename string, node ast.Node) {
	switch n := node.(type) {
	case *ast.FunctionCallNode:
		if ident, ok := n.Name.(*ast.IdentifierNode); ok && strings.EqualFold(strings.TrimPrefix(ident.Value, `\`), "define") {
			if constName, ok := defineConstantNameArg(n.Args); ok {
				idx.addGlobalConstant(filename, constName)
			}
		}
	case *ast.FunctionCall:
		if strings.EqualFold(strings.TrimPrefix(n.Name, `\`), "define") {
			if constName, ok := defineConstantNameArg(n.Arguments); ok {
				idx.addGlobalConstant(filename, constName)
			}
		}
	case *ast.BinaryExpr:
		idx.indexDefineCallsInExpr(filename, n.Left)
		idx.indexDefineCallsInExpr(filename, n.Right)
	}
}

func defineConstantNameArg(args []ast.Node) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	var first ast.Node = args[0]
	for _, arg := range args {
		if named, ok := arg.(*ast.NamedArgumentNode); ok && named.Name == "constant_name" {
			first = named.Value
			break
		}
	}
	if named, ok := first.(*ast.NamedArgumentNode); ok {
		if named.Name != "constant_name" {
			return "", false
		}
		first = named.Value
	}
	raw, ok := stringLiteralValue(first)
	if !ok {
		return "", false
	}
	name := strings.TrimPrefix(strings.TrimSpace(raw), `\`)
	if name == "" {
		return "", false
	}
	return name, true
}

func enumCaseLiteralType(value ast.Node) string {
	switch node := value.(type) {
	case *ast.IntegerLiteral:
		return strconv.FormatInt(node.Value, 10)
	case *ast.IntegerNode:
		return strconv.FormatInt(node.Value, 10)
	case *ast.StringLiteral:
		return quotePHPDocStringLiteral(node.Value)
	case *ast.StringNode:
		return quotePHPDocStringLiteral(node.Value)
	default:
		return ""
	}
}

// indexPromotedProperties registers PHP 8 constructor-promoted parameters
// (e.g. `private readonly Foo $x` in a __construct signature) as properties,
// mirroring promotedClassProperties' handling for return-type inference so
// property-existence checks don't false-positive on them.
func (idx *ProjectIndex) indexPromotedProperties(filename, className string, constructor *ast.FunctionNode, ft FileTypeContext) {
	for _, paramNode := range constructor.Params {
		param, ok := paramNode.(*ast.ParamNode)
		if !ok || !param.IsPromoted {
			continue
		}
		docType := ""
		if param.PHPDoc != nil {
			docType = param.PHPDoc.VarType
		}
		idx.addProperty(className, ResolvedProperty{
			Declaration: sourceLocation(filename, param),
			Name:        param.Name,
			Type:        richerGenericType(nativeTypeDNF(param.TypeHint, ft), docType, ft),
			Visibility:  param.Modifiers.DefaultVisibility(),
			Readonly:    param.IsReadonly,
		})
	}
}

func (idx *ProjectIndex) indexClassMembers(filename, className string, properties, methods, constants []ast.Node, ft FileTypeContext, classDoc *ast.PHPDocNode, templateParams []string) {
	classAliases := phpDocTypeAliasBindings(classDoc)
	for _, propNode := range properties {
		switch p := propNode.(type) {
		case *ast.PropertyNode:
			rawType := nativeTypeDNF(p.TypeHint, ft)
			docType := ""
			if p.PHPDoc != nil {
				docType = p.PHPDoc.VarType
				if docType != "" && len(classAliases) > 0 {
					docType = expandPHPDocTypeAliases(docType, classAliases)
				}
			}
			callableReturn := callableReturnType(docType, ft)
			if callableReturn.IsEmpty() {
				callableReturn = callableReturnType(rawType, ft)
			}
			normalizedType := richerGenericType(rawType, docType, ft)
			if !callableReturn.IsEmpty() {
				normalizedType = "callable"
			}
			idx.addProperty(className, ResolvedProperty{
				Declaration:        sourceLocation(filename, p),
				Name:               p.Name,
				Type:               normalizedType,
				CallableReturnType: callableReturn.dnfString(),
				Visibility:         p.Modifiers.DefaultVisibility(),
				IsStatic:           p.IsStatic,
				Readonly:           p.IsReadonly,
			})
		case *ast.TraitUseNode:
			// Trait use is checked by level-0 rules; no index entry needed.
		case *ast.FunctionNode:
			idx.addMethod(className, methodFromFunction(filename, className, p, ft, classDoc, templateParams))
		}
	}
	for _, methodNode := range methods {
		fn, ok := methodNode.(*ast.FunctionNode)
		if !ok {
			continue
		}
		idx.addMethod(className, methodFromFunction(filename, className, fn, ft, classDoc, templateParams))
		if strings.EqualFold(fn.Name, "__construct") {
			idx.indexPromotedProperties(filename, className, fn, ft)
		}
	}
	for _, constNode := range constants {
		if c, ok := constNode.(*ast.ConstantNode); ok {
			idx.addClassConstant(className, constantFromNode(filename, className, c, ft))
		}
	}
}

func (idx *ProjectIndex) indexInterfaceMembers(filename, className string, members []ast.Node, ft FileTypeContext, classDoc *ast.PHPDocNode, templateParams []string) {
	for _, member := range members {
		switch m := member.(type) {
		case *ast.InterfaceMethodNode:
			aliases := phpDocTypeAliasBindings(classDoc, m.PHPDoc)
			nativeReturn := ""
			if m.ReturnType != nil {
				nativeReturn = nativeTypeDNF(m.ReturnType, ft)
			}
			returnType := nativeReturn
			conditionalReturn := ""
			if m.PHPDoc != nil && m.PHPDoc.ReturnType != "" {
				returnType = m.PHPDoc.ReturnType
				if _, conditional := parsePHPDocConditionalType(returnType); conditional {
					returnType = expandPHPDocTypeAliases(returnType, aliases)
					conditionalReturn = returnType
				}
			}
			returnType = collapsePHPDocConditionalType(returnType, nativeReturn)
			returnType = expandPHPDocTypeAliases(returnType, aliases)
			templates := templateNames(templateParams)
			if m.PHPDoc != nil {
				for _, template := range m.PHPDoc.Templates {
					templates = mergeTemplateNames(templates, []string{template.Name})
				}
			}
			for name := range aliases {
				templates = mergeTemplateNames(templates, []string{name})
			}
			if conditionalReturn != "" {
				conditionalReturn = normalizePHPDocConditionalType(conditionalReturn, ft, templates)
			}
			callableReturn := callableReturnType(returnType, ft)
			normalizedReturn := normalizeTemplateAwareType(returnType, ft, templates)
			if !callableReturn.IsEmpty() {
				normalizedReturn = "callable"
			}
			nativeReturnType := ""
			if nativeReturn != "" {
				nativeReturnType = normalizeTemplateAwareType(nativeReturn, ft, templates)
			}
			idx.addMethod(className, ResolvedMethod{Name: m.Name, DeclaringClass: className, Declaration: sourceLocation(filename, m), ReturnType: normalizedReturn, ConditionalReturnType: conditionalReturn, NativeReturnType: nativeReturnType, CallableReturnType: callableReturn.dnfString(), Params: paramsFromNodesWithPHPDoc(m.Params, m.PHPDoc, ft, templates, aliases, true), TemplateParams: resolvedMethodTemplateParams(m.PHPDoc), TemplateBounds: resolvedMethodTemplateBounds(m.PHPDoc, ft, templates), Visibility: "public", Abstract: true, IsStatic: hasModifier(m.Modifiers, "static")})
		case *ast.PropertyNode:
			rawType := nativeTypeDNF(m.TypeHint, ft)
			docType := ""
			if m.PHPDoc != nil {
				docType = m.PHPDoc.VarType
			}
			callableReturn := callableReturnType(docType, ft)
			if callableReturn.IsEmpty() {
				callableReturn = callableReturnType(rawType, ft)
			}
			normalizedType := richerGenericType(rawType, docType, ft)
			if !callableReturn.IsEmpty() {
				normalizedType = "callable"
			}
			idx.addProperty(className, ResolvedProperty{Name: m.Name, DeclaringClass: className, Declaration: sourceLocation(filename, m), Type: normalizedType, CallableReturnType: callableReturn.dnfString(), Visibility: "public", Readonly: m.IsReadonly})
		case *ast.ConstantNode:
			idx.addClassConstant(className, constantFromNode(filename, className, m, ft))
		}
	}
}

func (idx *ProjectIndex) addClass(filename string, class ResolvedClass, node ast.Node) {
	key := indexKey(class.Name)
	class.ID = stableSymbolID("class", "", class.Name)
	class.Declaration = sourceLocation(filename, node)
	internResolvedClass(&class)
	_, exists := idx.Classes[key]
	if exists {
		idx.collidingDefinitions[classDefinitionKey(class.Name)] = struct{}{}
		idx.Duplicates = append(idx.Duplicates, DuplicateSymbol{File: filename, Name: class.Name, Pos: node.GetPos()})
		return
	}
	idx.Classes[key] = class
	idx.classLineages = nil

	// Track class → file mapping for incremental analysis
	if idx.fileClasses[filename] == nil {
		idx.fileClasses[filename] = make(map[string]struct{})
	}
	idx.fileClasses[filename][class.Name] = struct{}{}
}

func (idx *ProjectIndex) addFunction(fn ResolvedFunction) {
	fn.ID = stableSymbolID("function", "", fn.Name)
	key := indexKey(fn.Name)
	existing, exists := idx.Functions[key]
	if exists {
		idx.collidingDefinitions[functionDefinitionKey(fn.Name)] = struct{}{}
		if isSeededBuiltinFunction(existing) && fn.Declaration.File != "" {
			if len(fn.Params) == 0 && len(existing.Params) > 0 {
				fn.Params = existing.Params
			}
			if fn.ReturnType == "" && existing.ReturnType != "" {
				fn.ReturnType = existing.ReturnType
			}
			if fn.CallableReturnType == "" && existing.CallableReturnType != "" {
				fn.CallableReturnType = existing.CallableReturnType
			}
		}
	}
	internResolvedFunction(&fn)
	idx.Functions[key] = fn
}

func isSeededBuiltinFunction(fn ResolvedFunction) bool {
	return fn.Declaration == (SourceLocation{})
}

func (idx *ProjectIndex) addMethod(className string, method ResolvedMethod) {
	idx.addMethodMaybe(className, method, true)
}

func (idx *ProjectIndex) addMethodIfMissing(className string, method ResolvedMethod) {
	idx.addMethodMaybe(className, method, false)
}

func (idx *ProjectIndex) addMethodMaybe(className string, method ResolvedMethod, overwrite bool) {
	key := indexKey(className)
	method.DeclaringClass = className
	method.ID = stableSymbolID("method", className, method.Name)
	if idx.Methods[key] == nil {
		idx.Methods[key] = make(map[string]ResolvedMethod)
	}
	methodKey := asciiLowerIdent(method.Name)
	_, exists := idx.Methods[key][methodKey]
	if exists && !overwrite {
		return
	}
	if exists {
		idx.collidingDefinitions[memberDefinitionKey("method", key, methodKey)] = struct{}{}
	}
	internResolvedMethod(&method)
	idx.Methods[key][methodKey] = method
	idx.methodsDeclared = nil
}

func buildMethodsDeclaredViews(project *ProjectIndex) map[string][]ResolvedMethod {
	views := make(map[string][]ResolvedMethod, len(project.Methods))
	for classKey := range project.Methods {
		className := classKey
		if class, ok := project.Classes[classKey]; ok {
			className = class.Name
		}
		views[classKey] = buildMethodsDeclaredView(project, classKey, className)
	}
	return views
}

func buildMethodsDeclaredView(project *ProjectIndex, classKey, className string) []ResolvedMethod {
	methodMap := project.Methods[classKey]
	methodKeys := make([]string, 0, len(methodMap))
	for methodKey := range methodMap {
		methodKeys = append(methodKeys, methodKey)
	}
	sort.Strings(methodKeys)
	methods := make([]ResolvedMethod, 0, len(methodKeys))
	for _, methodKey := range methodKeys {
		method := methodMap[methodKey]
		method.DeclaringClass = className
		if method.ID == "" {
			method.ID = stableSymbolID("method", className, method.Name)
		}
		methods = append(methods, method)
	}
	return methods
}

func (idx *ProjectIndex) addEnumNativeMembers(filename, enumName string, enum *ast.EnumNode) {
	declaration := sourceLocation(filename, enum)
	idx.addProperty(enumName, ResolvedProperty{
		Name:           "name",
		DeclaringClass: enumName,
		Declaration:    declaration,
		Type:           "string",
		Visibility:     "public",
		Readonly:       true,
	})
	idx.addMethod(enumName, ResolvedMethod{
		Name:           "cases",
		DeclaringClass: enumName,
		Declaration:    declaration,
		ReturnType:     "array",
		Visibility:     "public",
		IsStatic:       true,
	})
	backing := enumBackingType(enum.BackedBy)
	if backing == "" {
		return
	}
	valueTypes := make([]Type, 0, len(enum.Cases))
	for _, enumCase := range enum.Cases {
		valueType := enumCaseLiteralType(enumCase.Value)
		if valueType == "" {
			valueTypes = nil
			break
		}
		valueTypes = append(valueTypes, ParseType(valueType))
	}
	caseValueType := ""
	if len(valueTypes) > 0 {
		caseValueType = unionInferredTypes(valueTypes...).String()
	}
	idx.addProperty(enumName, ResolvedProperty{
		Name:           "value",
		DeclaringClass: enumName,
		Declaration:    declaration,
		Type:           backing,
		ValueType:      caseValueType,
		Visibility:     "public",
		Readonly:       true,
	})
	idx.addMethod(enumName, ResolvedMethod{
		Name:           "from",
		DeclaringClass: enumName,
		Declaration:    declaration,
		ReturnType:     enumName,
		Params:         []ResolvedParam{{Name: "value"}},
		Visibility:     "public",
		IsStatic:       true,
	})
	idx.addMethod(enumName, ResolvedMethod{
		Name:           "tryFrom",
		DeclaringClass: enumName,
		Declaration:    declaration,
		ReturnType:     "?" + enumName,
		Params:         []ResolvedParam{{Name: "value"}},
		Visibility:     "public",
		IsStatic:       true,
	})
}

func enumBackingType(backedBy string) string {
	switch asciiLowerIdent(strings.TrimSpace(backedBy)) {
	case "int":
		return "int"
	case "string":
		return "string"
	default:
		return ""
	}
}

func (idx *ProjectIndex) addProperty(className string, property ResolvedProperty) {
	key := indexKey(className)
	property.DeclaringClass = className
	property.ID = stableSymbolID("property", className, strings.TrimPrefix(property.Name, "$"))
	if idx.Properties[key] == nil {
		idx.Properties[key] = make(map[string]ResolvedProperty)
	}
	propertyKey := asciiLowerIdent(property.Name)
	_, exists := idx.Properties[key][propertyKey]
	if exists {
		idx.collidingDefinitions[memberDefinitionKey("property", key, propertyKey)] = struct{}{}
	}
	internResolvedProperty(&property)
	idx.Properties[key][propertyKey] = property
}

func (idx *ProjectIndex) addClassConstant(className string, constant ResolvedConstant) {
	idx.addClassConstantMaybe(className, constant, true)
}

func (idx *ProjectIndex) addClassConstantIfMissing(className string, constant ResolvedConstant) {
	idx.addClassConstantMaybe(className, constant, false)
}

func (idx *ProjectIndex) addClassConstantMaybe(className string, constant ResolvedConstant, overwrite bool) {
	key := indexKey(className)
	constant.DeclaringClass = className
	constant.ID = stableSymbolID("constant", className, constant.Name)
	if idx.ClassConsts[key] == nil {
		idx.ClassConsts[key] = make(map[string]ResolvedConstant)
	}
	constantKey := asciiLowerIdent(constant.Name)
	_, exists := idx.ClassConsts[key][constantKey]
	if exists && !overwrite {
		return
	}
	if exists {
		idx.collidingDefinitions[memberDefinitionKey("class-constant", key, constantKey)] = struct{}{}
	}
	internResolvedConstant(&constant)
	idx.ClassConsts[key][constantKey] = constant
	idx.Constants[indexKey(className+"::"+constant.Name)] = struct{}{}
}

func (idx *ProjectIndex) addGlobalConstant(filename, name string) {
	key := indexKey(name)
	_, exists := idx.globalConstantFiles[key]
	if exists {
		idx.collidingDefinitions[globalConstantDefinitionKey(key)] = struct{}{}
	}
	idx.Constants[key] = struct{}{}
	idx.globalConstantFiles[key] = internString(filename)
}

func resolvedClassTypeAliases(doc *ast.PHPDocNode, ft FileTypeContext) map[string]string {
	aliases := phpDocTypeAliasBindings(doc)
	if len(aliases) == 0 {
		return nil
	}
	resolved := make(map[string]string, len(aliases))
	for name, target := range aliases {
		expanded := expandPHPDocTypeAliases(target, aliases)
		resolved[name] = qualifyPHPDocTypeNames(expanded, ft)
	}
	return resolved
}

func qualifyPHPDocTypeNames(raw string, ft FileTypeContext) string {
	if raw == "" || (ft.Namespace == "" && len(ft.Aliases) == 0) {
		return raw
	}
	var b strings.Builder
	b.Grow(len(raw) + 16)
	braceDepth := 0
	for i := 0; i < len(raw); {
		ch := raw[i]
		if ch == '\'' || ch == '"' {
			quote := ch
			start := i
			i++
			for i < len(raw) {
				if raw[i] == '\\' && i+1 < len(raw) {
					i += 2
					continue
				}
				if raw[i] == quote {
					i++
					break
				}
				i++
			}
			b.WriteString(raw[start:i])
			continue
		}
		if ch == '{' {
			braceDepth++
			b.WriteByte(ch)
			i++
			continue
		}
		if ch == '}' {
			if braceDepth > 0 {
				braceDepth--
			}
			b.WriteByte(ch)
			i++
			continue
		}
		if isPHPDocTypeIdentStart(ch) {
			start := i
			i++
			for i < len(raw) && isPHPDocTypeIdentPart(raw[i]) {
				i++
			}
			tok := raw[start:i]
			if tok[0] == '\\' || isPHPDocTypeKeyword(tok) {
				b.WriteString(tok)
				continue
			}
			// Skip array-shape keys (`key:` or `key?:`) inside `{...}`.
			if braceDepth > 0 {
				j := i
				for j < len(raw) && (raw[j] == ' ' || raw[j] == '\t') {
					j++
				}
				if j < len(raw) && raw[j] == '?' {
					j++
					for j < len(raw) && (raw[j] == ' ' || raw[j] == '\t') {
						j++
					}
				}
				if j < len(raw) && raw[j] == ':' && (j+1 >= len(raw) || raw[j+1] != ':') {
					b.WriteString(tok)
					continue
				}
			}
			// Skip hyphenated pseudo-types like `non-empty-string`, `int-mask-of`.
			if (start > 0 && raw[start-1] == '-') || (i < len(raw) && raw[i] == '-') {
				b.WriteString(tok)
				continue
			}
			resolved := strings.TrimPrefix(ft.resolveClassLike(tok), `\`)
			if resolved != "" {
				b.WriteByte('\\')
				b.WriteString(resolved)
			} else {
				b.WriteString(tok)
			}
			continue
		}
		b.WriteByte(ch)
		i++
	}
	return b.String()
}

func isPHPDocTypeIdentStart(ch byte) bool {
	return ch == '\\' || ch == '_' || (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z')
}

func isPHPDocTypeIdentPart(ch byte) bool {
	return isPHPDocTypeIdentStart(ch) || (ch >= '0' && ch <= '9')
}

func isPHPDocTypeKeyword(tok string) bool {
	switch asciiLowerIdent(tok) {
	case "int", "integer", "float", "double", "string", "bool", "boolean",
		"true", "false", "null", "void", "never", "mixed", "object",
		"array", "list", "iterable", "callable", "scalar", "numeric",
		"resource", "self", "static", "parent", "max", "min", "is", "not":
		return true
	}
	return false
}

func resolvedTypeImports(doc *ast.PHPDocNode, ft FileTypeContext) []ResolvedTypeImport {
	if doc == nil || len(doc.TypeImports) == 0 {
		return nil
	}
	imports := make([]ResolvedTypeImport, 0, len(doc.TypeImports))
	for _, imp := range doc.TypeImports {
		from := ft.resolveClassLike(imp.From)
		if imp.Name == "" || from == "" || imp.LocalName == "" {
			continue
		}
		imports = append(imports, ResolvedTypeImport{
			Name:      imp.Name,
			From:      from,
			LocalName: imp.LocalName,
		})
	}
	if len(imports) == 0 {
		return nil
	}
	return imports
}

func phpDocTypeAliasBindings(docs ...*ast.PHPDocNode) map[string]string {
	var bindings map[string]string
	for _, doc := range docs {
		if doc == nil || len(doc.TypeAliases) == 0 {
			continue
		}
		if bindings == nil {
			bindings = make(map[string]string, len(doc.TypeAliases))
		}
		for _, alias := range doc.TypeAliases {
			name := strings.TrimSpace(alias.Name)
			typ := strings.TrimSpace(alias.Type)
			if name == "" || typ == "" {
				continue
			}
			bindings[name] = typ
		}
	}
	return bindings
}

// phpDocTypeAliasBindingsForClass collects local @phpstan-type/@psalm-type
// bindings along with @phpstan-import-type/@psalm-import-type bindings and
// inherited class/interface type aliases resolved via ctx.Resolver.
func phpDocTypeAliasBindingsForClass(class *ast.ClassNode, doc *ast.PHPDocNode, ft FileTypeContext, ctx *AnalysisContext) map[string]string {
	var classDoc *ast.PHPDocNode
	if class != nil {
		classDoc = class.PHPDoc
	}
	bindings := phpDocTypeAliasBindings(classDoc, doc)
	if ctx == nil || ctx.Resolver == nil {
		return bindings
	}
	addBinding := func(name, typ string) {
		if name == "" || typ == "" {
			return
		}
		if bindings == nil {
			bindings = make(map[string]string, 4)
		}
		if _, exists := bindings[name]; !exists {
			bindings[name] = typ
		}
	}
	if classDoc != nil && len(classDoc.TypeImports) > 0 {
		for _, imp := range classDoc.TypeImports {
			if source, ok := resolveClassView(ctx.Resolver, ft.resolveClassLike(imp.From)); ok {
				if typ, found := lookupClassTypeAlias(ctx.Resolver, source, imp.Name); found {
					addBinding(imp.LocalName, typ)
				}
			}
		}
	}
	if class != nil && class.Name != "" {
		if resolved, ok := resolveClassView(ctx.Resolver, ft.resolveClassLike(class.Name)); ok {
			for _, parentName := range append(append(append([]string(nil), resolved.Extends...), resolved.Implements...), resolved.Traits...) {
				if parent, ok := resolveClassView(ctx.Resolver, parentName); ok && len(parent.TypeAliases) > 0 {
					for name, typ := range parent.TypeAliases {
						addBinding(name, typ)
					}
				}
			}
		}
	}
	return bindings
}

func lookupClassTypeAlias(resolver SymbolResolver, class ResolvedClass, aliasName string) (string, bool) {
	if typ, ok := class.TypeAliases[aliasName]; ok && typ != "" {
		return typ, true
	}
	if resolver == nil {
		return "", false
	}
	for _, imp := range class.TypeImports {
		if imp.LocalName == aliasName {
			if source, ok := resolveClassView(resolver, imp.From); ok {
				if typ, ok := source.TypeAliases[imp.Name]; ok && typ != "" {
					return typ, true
				}
			}
		}
	}
	return "", false
}

// expandResolvedClassTypeAliases expands any imported or inherited PHPDoc type
// aliases that remained qualified in an indexed method/property type because
// the source class was indexed in a different file.
func expandResolvedClassTypeAliases(resolver SymbolResolver, declaringClass, raw string) string {
	if resolver == nil || declaringClass == "" || raw == "" {
		return raw
	}
	cls, ok := resolveClassView(resolver, declaringClass)
	if !ok {
		return raw
	}
	hasImports := len(cls.TypeImports) > 0
	var aliases map[string]string
	namespacePrefix := ""
	if idx := strings.LastIndex(cls.Name, `\`); idx >= 0 {
		namespacePrefix = cls.Name[:idx+1]
	}
	addAlias := func(localName, typ string) {
		if localName == "" || typ == "" {
			return
		}
		if aliases == nil {
			aliases = make(map[string]string, 4)
		}
		if _, exists := aliases[localName]; !exists {
			aliases[localName] = typ
		}
		if namespacePrefix != "" {
			qualified := namespacePrefix + localName
			if _, exists := aliases[qualified]; !exists {
				aliases[qualified] = typ
			}
		}
	}
	if hasImports {
		for _, imp := range cls.TypeImports {
			if source, ok := resolveClassView(resolver, imp.From); ok {
				if typ, found := lookupClassTypeAlias(resolver, source, imp.Name); found {
					addAlias(imp.LocalName, typ)
				}
			}
		}
	}
	for _, parentName := range cls.Extends {
		if parent, ok := resolveClassView(resolver, parentName); ok && len(parent.TypeAliases) > 0 {
			for name, typ := range parent.TypeAliases {
				addAlias(name, typ)
			}
		}
	}
	if len(aliases) == 0 {
		return raw
	}
	return expandPHPDocTypeAliases(raw, aliases)
}

func methodFromFunction(filename, className string, fn *ast.FunctionNode, ft FileTypeContext, classDoc *ast.PHPDocNode, templateParams []string) ResolvedMethod {
	aliases := phpDocTypeAliasBindings(classDoc, fn.PHPDoc)
	nativeReturn := nativeTypeDNF(fn.ReturnType, ft)
	returnType := nativeReturn
	conditionalReturn := ""
	if fn.PHPDoc != nil && fn.PHPDoc.ReturnType != "" {
		returnType = fn.PHPDoc.ReturnType
		if _, conditional := parsePHPDocConditionalType(returnType); conditional {
			conditionalReturn = expandPHPDocTypeAliases(returnType, aliases)
		}
	}
	returnType = collapsePHPDocConditionalType(returnType, nativeReturn)
	returnType = expandPHPDocTypeAliases(returnType, aliases)
	if indexed, ok := resolvePHPDocIndexedTypes(returnType, ft); ok {
		returnType = indexed
	}
	templates := mergeTemplateNames(templateNames(templateParams), nil)
	if fn.PHPDoc != nil {
		for _, template := range fn.PHPDoc.Templates {
			templates = mergeTemplateNames(templates, []string{template.Name})
		}
	}
	for name := range aliases {
		templates = mergeTemplateNames(templates, []string{name})
	}
	if conditionalReturn != "" {
		conditionalReturn = normalizePHPDocConditionalType(conditionalReturn, ft, templates)
	}
	callableReturn := callableReturnType(returnType, ft)
	normalizedReturn := normalizeTemplateAwareType(returnType, ft, templates)
	if !callableReturn.IsEmpty() {
		normalizedReturn = "callable"
	}
	nativeReturnType := ""
	if nativeReturn != "" {
		nativeReturnType = normalizeTemplateAwareType(nativeReturn, ft, templates)
	}
	method := ResolvedMethod{
		Name:                  fn.Name,
		DeclaringClass:        className,
		Declaration:           sourceLocation(filename, fn),
		ReturnType:            normalizedReturn,
		ConditionalReturnType: conditionalReturn,
		NativeReturnType:      nativeReturnType,
		CallableReturnType:    callableReturn.dnfString(),
		Params:                paramsFromNodesWithPHPDoc(fn.Params, fn.PHPDoc, ft, templates, aliases, true),
		TemplateParams:        resolvedMethodTemplateParams(fn.PHPDoc),
		TemplateBounds:        resolvedMethodTemplateBounds(fn.PHPDoc, ft, templates),
		Visibility:            functionVisibility(fn),
		IsStatic:              hasModifier(fn.Modifiers, "static"),
		Abstract:              hasModifier(fn.Modifiers, "abstract"),
		Final:                 hasModifier(fn.Modifiers, "final"),
	}
	if fn.PHPDoc != nil {
		method.Deprecated = fn.PHPDoc.Deprecated
		method.DeprecationMessage = fn.PHPDoc.DeprecationMessage
	}
	return method
}

func resolvedMethodTemplateParams(doc *ast.PHPDocNode) []string {
	if doc == nil || len(doc.Templates) == 0 {
		return nil
	}
	params := make([]string, len(doc.Templates))
	for index, template := range doc.Templates {
		params[index] = template.Name
	}
	return params
}

func resolvedMethodTemplateBounds(doc *ast.PHPDocNode, ft FileTypeContext, templates map[string]struct{}) []string {
	if doc == nil || len(doc.Templates) == 0 {
		return nil
	}
	bounds := make([]string, len(doc.Templates))
	for index, template := range doc.Templates {
		bounds[index] = normalizeTemplateAwareType(template.Bound, ft, templates)
	}
	return bounds
}

func resolvedGenericMetadata(doc *ast.PHPDocNode, ft FileTypeContext) ([]string, []string, []ResolvedGenericParent) {
	if doc == nil {
		return nil, nil, nil
	}
	templates := make([]string, 0, len(doc.Templates))
	for _, template := range doc.Templates {
		templates = append(templates, template.Name)
	}
	templateSet := templateNames(templates)
	templateBounds := make([]string, 0, len(doc.Templates))
	for _, template := range doc.Templates {
		templateBounds = append(templateBounds, normalizeTemplateAwareType(template.Bound, ft, templateSet))
	}
	// The public AST preserves compound tags. For indexed inheritance,
	// a second tag on a template line is part of the template description.
	if len(templates) != 0 && len(doc.Extends)+len(doc.Implements) != 0 {
		doc = genericParentDoc(doc)
	}
	references := append(append([]ast.PHPDocTypeReference(nil), doc.Extends...), doc.Implements...)
	parents := make([]ResolvedGenericParent, 0, len(references))
	for _, ref := range references {
		parent := ResolvedGenericParent{Name: ft.resolveClassLike(ref.Name)}
		for _, argument := range ref.TypeArguments {
			parent.TypeArguments = append(parent.TypeArguments, normalizeTemplateAwareType(argument, ft, templateSet))
		}
		parents = append(parents, parent)
	}
	return templates, templateBounds, parents
}

func genericParentDoc(doc *ast.PHPDocNode) *ast.PHPDocNode {
	raw := doc.RawContent
	var cleaned strings.Builder
	start, offset := 0, 0
	for line := range strings.SplitAfterSeq(raw, "\n") {
		pos := offset
		offset += len(line)
		tag := strings.IndexByte(line, '@')
		if tag < 0 {
			continue
		}
		rest := line[tag+1:]
		next := strings.IndexByte(rest, '@')
		if next < 0 {
			continue
		}
		tagName, _, _ := strings.Cut(strings.ReplaceAll(rest[:next], "\t", " "), " ")
		switch strings.TrimPrefix(strings.TrimPrefix(tagName, "phpstan-"), "psalm-") {
		case "template", "template-covariant", "template-contravariant":
		default:
			continue
		}
		cleaned.WriteString(raw[start : pos+tag+1+next])
		start = offset
		if strings.Contains(line, "*/") {
			cleaned.WriteString(" */")
		} else {
			cleaned.WriteByte('\n')
		}
	}
	if start == 0 {
		return doc
	}
	cleaned.WriteString(raw[start:])
	return ast.ParsePHPDoc(cleaned.String())
}

func resolvedTemplateVariances(doc *ast.PHPDocNode) []GenericVariance {
	if doc == nil || len(doc.Templates) == 0 {
		return nil
	}
	variances := make([]GenericVariance, len(doc.Templates))
	for index, template := range doc.Templates {
		switch template.Variance {
		case string(GenericCovariant):
			variances[index] = GenericCovariant
		case string(GenericContravariant):
			variances[index] = GenericContravariant
		default:
			variances[index] = GenericInvariant
		}
	}
	return variances
}

func constantFromNode(filename, className string, c *ast.ConstantNode, ft FileTypeContext) ResolvedConstant {
	typ := nativeTypeDNF(c.Type, ft)
	if typ == "" && c.PHPDoc != nil && c.PHPDoc.VarType != "" {
		typ = c.PHPDoc.VarType
	}
	return ResolvedConstant{
		Name:           c.Name,
		DeclaringClass: className,
		Declaration:    sourceLocation(filename, c),
		Type:           normalizeTypeWithContext(typ, ft),
		ValueType:      constantValueLiteralType(c.Value),
		Visibility:     c.Modifiers.DefaultVisibility(),
		Final:          hasModifier(c.Modifiers, "final"),
	}
}

func sourceLocation(filename string, node ast.Node) SourceLocation {
	if node == nil {
		return SourceLocation{}
	}
	return SourceLocation{File: filename, Start: node.GetPos(), End: node.GetEndPos()}
}

func hasModifier(modifiers ast.ModifierList, wanted string) bool {
	return modifiers.HasName(wanted)
}

func defaultVisibility(visibility string) string {
	if visibility == "" {
		return "public"
	}
	return visibility
}

func functionVisibility(fn *ast.FunctionNode) string {
	return fn.Modifiers.DefaultVisibility()
}

func paramsFromNodes(nodes []ast.Node, ft FileTypeContext) []ResolvedParam {
	return paramsFromNodesWithPHPDoc(nodes, nil, ft, nil, nil, false)
}

func paramsFromNodesWithPHPDoc(nodes []ast.Node, doc *ast.PHPDocNode, ft FileTypeContext, templates map[string]struct{}, aliases map[string]string, isMethod bool) []ResolvedParam {
	callableTemplates := collectCallableTemplateNames(doc)
	params := make([]ResolvedParam, 0, len(nodes))
	for _, node := range nodes {
		param, ok := node.(*ast.ParamNode)
		if !ok {
			continue
		}
		params = append(params, resolveParamFromNode(param, doc, ft, templates, callableTemplates, aliases, isMethod))
	}
	return params
}

func collectCallableTemplateNames(doc *ast.PHPDocNode) map[string]struct{} {
	if doc == nil || len(doc.Templates) == 0 {
		return nil
	}
	out := make(map[string]struct{}, len(doc.Templates))
	for _, template := range doc.Templates {
		out[asciiLowerIdent(template.Name)] = struct{}{}
	}
	return out
}

func mergeTemplateNameSets(base, extra map[string]struct{}) map[string]struct{} {
	merged := copyTemplateNameSet(base)
	if len(extra) == 0 {
		return merged
	}
	if merged == nil {
		merged = make(map[string]struct{}, len(extra))
	}
	for template := range extra {
		merged[template] = struct{}{}
	}
	return merged
}

func shouldEraseCallableTemplateType(typ string, templates, callableTemplates map[string]struct{}, allowNested bool) bool {
	return phpDocUsesTemplate(typ, callableTemplates) &&
		!isKnownTemplateName(typ, templates) &&
		!isKnownTemplateName(typ, callableTemplates) &&
		!isClassStringOfKnownTemplate(typ, templates, callableTemplates) &&
		!phpDocUsesTemplate(typ, templates) &&
		!allowNested
}

func resolveMethodParamContract(param *ast.ParamNode, typ, native, effective string, ft FileTypeContext) (string, string) {
	if native == "" {
		return "mixed", effective
	}
	contract := TypeFromAST(param.TypeHint, ft).dnfString()
	// An absolute name can lose its leading separator in a DNF round trip.
	if typ == native && strings.Contains(ast.TypeText(param.TypeHint), `\`) {
		effective = contract
	}
	if isNullLiteral(param.DefaultValue) && contract != "mixed" && !ParseType(contract).hasBuiltin("null") {
		contract += "|null"
	}
	return contract, effective
}

func resolveParamFromNode(param *ast.ParamNode, doc *ast.PHPDocNode, ft FileTypeContext, templates, callableTemplates map[string]struct{}, aliases map[string]string, isMethod bool) ResolvedParam {
	typ := nativeTypeDNF(param.TypeHint, ft)
	native := typ
	if param.PHPDoc != nil && param.PHPDoc.VarType != "" {
		typ = param.PHPDoc.VarType
	}
	if doc != nil {
		if documented := doc.GetParamTypeFromPHPDoc(param.Name); documented != "" {
			typ = documentedParamTypePreservingNativeNull(native, documented)
		}
	}
	typ = expandPHPDocTypeAliases(typ, aliases)
	callableReturn := normalizeTemplateAwareType(rawCallableReturnType(typ), ft, templates)
	callableContract := normalizedCallableContract(typ, ft, templates)
	allowNestedTemplateBinding := isMethod && hasNestedIterableValueTemplate(typ, native, callableTemplates)
	typeTemplates := templates
	if allowNestedTemplateBinding {
		typeTemplates = mergeTemplateNameSets(templates, callableTemplates)
	}
	// Preserve composite types when their templates are available to call-site
	// inference; otherwise keep declaration-local templates conservative.
	if shouldEraseCallableTemplateType(typ, templates, callableTemplates, allowNestedTemplateBinding) {
		typ = "mixed"
	}
	effective := documentedParamTypePreservingNativeNull(native, normalizeTemplateAwareType(typ, ft, typeTemplates))
	var contract string
	if isMethod {
		contract, effective = resolveMethodParamContract(param, typ, native, effective, ft)
	}
	return ResolvedParam{
		NativeType:         contract,
		CallableReturnType: callableReturn,
		CallableSignature:  callableContract,
		DefaultValueType:   constantValueLiteralType(param.DefaultValue),
		Name:               param.Name,
		Type:               effective,
		HasDefault:         param.DefaultValue != nil,
		IsVariadic:         param.IsVariadic,
		IsByRef:            param.IsByRef,
		IsOut:              param.IsByRef,
	}
}

func hasNestedIterableValueTemplate(documented, native string, templates map[string]struct{}) bool {
	if !strings.EqualFold(strings.TrimSpace(native), "iterable") {
		return false
	}
	instance, ok := parseExactGenericTypeFromString(strings.TrimSpace(documented))
	if !ok || !strings.EqualFold(instance.ClassName, "iterable") || len(instance.TypeArguments) != 2 {
		return false
	}
	return phpDocUsesTemplate(instance.TypeArguments[1], templates)
}

func documentedParamTypePreservingNativeNull(native, documented string) string {
	if documented == "" {
		return native
	}
	if phpTypeIncludesNull(native) && !phpTypeIncludesNull(documented) {
		return documented + "|null"
	}
	return documented
}

func phpTypeIncludesNull(raw string) bool {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "?") {
		return true
	}
	if parts := splitTopLevelTypesMulti(raw, '|'); parts != nil {
		for _, part := range parts {
			if strings.EqualFold(strings.TrimPrefix(strings.TrimSpace(part), `\`), "null") {
				return true
			}
		}
		return false
	}
	return strings.EqualFold(strings.TrimPrefix(raw, `\`), "null")
}

func resolvedList(ft FileTypeContext, names []string) []string {
	out := make([]string, 0, len(names))
	for _, name := range names {
		if strings.TrimSpace(name) == "" {
			continue
		}
		out = append(out, ft.resolveClassLike(name))
	}
	return out
}

func traitUsesFromMembers(members []ast.Node, ft FileTypeContext) []string {
	var traits []string
	for _, member := range members {
		use, ok := member.(*ast.TraitUseNode)
		if !ok {
			continue
		}
		for _, trait := range use.Traits {
			traits = append(traits, ft.resolveClassLike(trait))
		}
	}
	return traits
}

func optionalList(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return []string{value}
}

func indexKey(name string) string {
	return asciiLowerIdent(strings.TrimPrefix(strings.TrimSpace(name), `\`))
}

func unqualifiedName(name string) string {
	name = strings.TrimPrefix(strings.TrimSpace(name), `\`)
	if i := strings.LastIndex(name, `\`); i >= 0 {
		return name[i+1:]
	}
	return name
}
