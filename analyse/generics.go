package analyse

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ApplyTemplateBindings substitutes template identifiers in a PHPDoc type.
// Identifiers are replaced token-by-token so T does not alter names such as
// Type or App\TEntity.
func ApplyTemplateBindings(raw string, bindings map[string]string) string {
	return substituteTemplateTokens(raw, bindings, false)
}

func applyScopeTemplateBounds(typ Type, scope *functionScope) Type {
	if typ.IsEmpty() || scope == nil || len(scope.templateBounds) == 0 {
		return typ
	}
	bindings := make(map[string]string)
	for _, atom := range typ.atoms {
		name := asciiLowerIdent(atom.display)
		bound, ok := scope.templateBounds[name]
		if !ok && atom.kind == typeKindClass {
			if separator := strings.LastIndex(atom.display, `\`); separator >= 0 && separator+1 < len(atom.display) {
				name = asciiLowerIdent(atom.display[separator+1:])
				bound, ok = scope.templateBounds[name]
			}
		}
		if ok && bound != "" {
			bindings[atom.display] = bound
		}
	}
	if len(bindings) == 0 {
		return typ
	}
	return ParseType(substituteTemplateTokens(typ.dnfString(), bindings, false))
}

func substituteTemplateTokens(raw string, bindings map[string]string, skipGenericArgs bool) string {
	if raw == "" || len(bindings) == 0 {
		return raw
	}
	var out strings.Builder
	depth := 0
	var quote rune
	for start := 0; start < len(raw); {
		r, size := utf8.DecodeRuneInString(raw[start:])
		if quote != 0 {
			out.WriteString(raw[start : start+size])
			if r == '\\' && start+size < len(raw) {
				_, nextSize := utf8.DecodeRuneInString(raw[start+size:])
				out.WriteString(raw[start+size : start+size+nextSize])
				start += size + nextSize
				continue
			}
			if r == quote {
				quote = 0
			}
			start += size
			continue
		}
		if r == '\'' || r == '"' {
			quote = r
			out.WriteString(raw[start : start+size])
			start += size
			continue
		}
		switch r {
		case '<':
			depth++
			out.WriteString(raw[start : start+size])
			start += size
			continue
		case '>':
			if depth > 0 {
				depth--
			}
			out.WriteString(raw[start : start+size])
			start += size
			continue
		}
		if !isTemplateIdentifierRune(r) {
			out.WriteString(raw[start : start+size])
			start += size
			continue
		}
		end := start + size
		for end < len(raw) {
			next, nextSize := utf8.DecodeRuneInString(raw[end:])
			if !isTemplateIdentifierRune(next) {
				break
			}
			end += nextSize
		}
		token := raw[start:end]
		if skipGenericArgs && depth > 0 {
			out.WriteString(token)
		} else if replacement, ok := bindings[token]; ok {
			out.WriteString(replacement)
		} else {
			out.WriteString(token)
		}
		start = end
	}
	return out.String()
}

func isTemplateIdentifierRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '\\'
}

func templateNames(docTemplates []string) map[string]struct{} {
	names := make(map[string]struct{}, len(docTemplates)*2)
	for _, name := range docTemplates {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		names[name] = struct{}{}
		names[asciiLowerIdent(name)] = struct{}{}
	}
	return names
}

func isKnownTemplateName(raw string, templates map[string]struct{}) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(templates) == 0 {
		return false
	}
	if _, ok := templates[raw]; ok {
		return true
	}
	_, ok := templates[asciiLowerIdent(raw)]
	return ok
}

func mergeTemplateNames(base map[string]struct{}, extra []string) map[string]struct{} {
	if len(extra) == 0 {
		return base
	}
	if base == nil {
		base = make(map[string]struct{}, len(extra)*2)
	}
	for _, name := range extra {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		base[name] = struct{}{}
		base[asciiLowerIdent(name)] = struct{}{}
	}
	return base
}

func genericReceiver(typ Type) (className string, typeArgs []string, ok bool) {
	name, ok := typ.SingleClassName()
	if !ok {
		return "", nil, false
	}
	if inst, parsed := parseGenericTypeFromString(name); parsed {
		return eraseGenericArgs(inst.ClassName), inst.TypeArguments, true
	}
	return eraseGenericArgs(name), nil, true
}

func richerGenericType(native, documented string, ft FileTypeContext) string {
	return richerGenericTypeWithTemplates(native, documented, ft, nil)
}

func richerGenericTypeWithTemplates(native, documented string, ft FileTypeContext, templates map[string]struct{}) string {
	native = strings.TrimSpace(native)
	documented = strings.TrimSpace(documented)
	nativeNorm := normalizeTypeWithContext(native, ft)
	docNorm := normalizeTemplateAwareType(documented, ft, templates)
	if nativeNorm == "" {
		return docNorm
	}
	if docNorm == "" {
		return nativeNorm
	}
	documentedType := ParseType(docNorm)
	nativeType := ParseType(nativeNorm)
	if documentedType.hasOnlyBuiltinAtoms() && nativeType.Accepts(documentedType) {
		return docNorm
	}
	if nativeNorm == "string" && docNorm == "non-empty-string" {
		return docNorm
	}
	if nativeNorm == "string" && ParseType(docNorm).hasStringLiteralAtom() {
		return docNorm
	}
	docInst, docOK := parseGenericTypeFromString(docNorm)
	if !docOK || len(docInst.TypeArguments) == 0 {
		return nativeNorm
	}
	nativeInst, nativeOK := parseGenericTypeFromString(nativeNorm)
	if nativeOK && len(nativeInst.TypeArguments) >= len(docInst.TypeArguments) {
		return nativeNorm
	}
	nativeBase := nativeNorm
	if nativeOK {
		nativeBase = nativeInst.ClassName
	}
	if strings.EqualFold(eraseGenericArgs(nativeBase), eraseGenericArgs(docInst.ClassName)) {
		return docNorm
	}
	return nativeNorm
}

func phpDocGenericRefinesNativeType(documented, native Type) bool {
	if documented.IsEmpty() || native.IsEmpty() || len(native.alternatives) != 1 {
		return false
	}
	documentedName, ok := documented.SingleClassName()
	if !ok {
		return false
	}
	documentedInstance, ok := parseExactGenericTypeFromString(documentedName)
	if !ok || len(documentedInstance.TypeArguments) == 0 {
		return false
	}
	nativeName, ok := native.SingleClassName()
	if !ok {
		return false
	}
	return strings.EqualFold(eraseGenericArgs(nativeName), eraseGenericArgs(documentedInstance.ClassName))
}

func promotedPHPDocRefinesNativeType(documented, native Type) bool {
	if documented.IsEmpty() || native.IsEmpty() {
		return false
	}
	if documented.hasOnlyBuiltinAtoms() && native.Accepts(documented) {
		return true
	}
	return phpDocGenericRefinesNativeType(documented, native)
}

func expandPHPDocTypeAliases(raw string, aliases map[string]string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(aliases) == 0 {
		return raw
	}
	for i := 0; i < 32; i++ {
		next := substitutePHPDocTypeAliasTokens(raw, aliases)
		if next == raw {
			return raw
		}
		raw = next
	}
	return raw
}

func phpDocTypeIsConditional(raw string) bool {
	_, ok := parsePHPDocConditionalType(raw)
	return ok
}

func collapsePHPDocConditionalType(raw, native string) string {
	raw = strings.TrimSpace(raw)
	conditional, ok := parsePHPDocConditionalType(raw)
	if !ok {
		return raw
	}
	if native = strings.TrimSpace(native); native != "" {
		return native
	}
	return conditional.thenType + "|" + conditional.elseType
}

type phpDocConditionalType struct {
	variable string
	tested   string
	negated  bool
	thenType string
	elseType string
}

func (c phpDocConditionalType) branch(matches bool) Type {
	if matches != c.negated {
		return ParseType(c.thenType)
	}
	return ParseType(c.elseType)
}

func parsePHPDocConditionalType(raw string) (phpDocConditionalType, bool) {
	raw = stripBalancedOuterTypeParens(strings.TrimSpace(raw))
	question := indexTopLevelByte(raw, '?')
	if question < 0 {
		return phpDocConditionalType{}, false
	}
	colon := indexTopLevelByte(raw[question+1:], ':')
	if colon < 0 {
		return phpDocConditionalType{}, false
	}
	colon += question + 1
	variable, tested, negated, ok := splitPHPDocConditionalCondition(strings.TrimSpace(raw[:question]))
	thenType := strings.TrimSpace(raw[question+1 : colon])
	elseType := strings.TrimSpace(raw[colon+1:])
	if !ok || thenType == "" || elseType == "" {
		return phpDocConditionalType{}, false
	}
	return phpDocConditionalType{variable: variable, tested: tested, negated: negated, thenType: thenType, elseType: elseType}, true
}

func phpDocConditionalBranches(raw string) (string, string, bool) {
	conditional, ok := parsePHPDocConditionalType(raw)
	if !ok {
		return "", "", false
	}
	return conditional.thenType, conditional.elseType, true
}

func splitPHPDocConditionalCondition(condition string) (variable, tested string, negated, ok bool) {
	condition = strings.TrimSpace(condition)
	if !strings.HasPrefix(condition, "$") {
		return "", "", false, false
	}
	separator := " is not "
	index := strings.Index(condition, separator)
	if index >= 0 {
		negated = true
	} else {
		separator = " is "
		index = strings.Index(condition, separator)
	}
	if index < 0 {
		return "", "", false, false
	}
	name := strings.TrimSpace(condition[1:index])
	if name == "" || strings.ContainsAny(name, "$\\/()<>|&!?=:,[]{} \t\r\n") {
		return "", "", false, false
	}
	tested = strings.TrimSpace(condition[index+len(separator):])
	if tested == "" {
		return "", "", false, false
	}
	return name, tested, negated, true
}

func normalizePHPDocConditionalType(raw string, typeCtx FileTypeContext, templates map[string]struct{}) string {
	conditional, ok := parsePHPDocConditionalType(raw)
	if !ok {
		return raw
	}
	negation := ""
	if conditional.negated {
		negation = " not"
	}
	tested := normalizeTemplateAwareType(conditional.tested, typeCtx, templates)
	thenType := normalizeTemplateAwareType(conditional.thenType, typeCtx, templates)
	elseType := normalizeTemplateAwareType(conditional.elseType, typeCtx, templates)
	return "($" + conditional.variable + " is" + negation + " " + tested + " ? " + thenType + " : " + elseType + ")"
}

func indexTopLevelByte(raw string, target byte) int {
	depth := 0
	for i := 0; i < len(raw); i++ {
		switch raw[i] {
		case '<', '(', '{', '[':
			depth++
		case '>', ')', '}', ']':
			if depth > 0 {
				depth--
			}
		default:
			if raw[i] == target && depth == 0 {
				return i
			}
		}
	}
	return -1
}

func expandUnboundClassTemplates(raw, className string, ctx *AnalysisContext) string {
	return expandUnboundClassTemplatesExcept(raw, className, ctx, nil)
}

func expandUnboundClassTemplatesExcept(raw, className string, ctx *AnalysisContext, except map[string]struct{}) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || ctx == nil || ctx.Resolver == nil || className == "" {
		return raw
	}
	class, ok := resolveClassView(ctx.Resolver, className)
	if !ok || len(class.TemplateParams) == 0 {
		return raw
	}
	bindings := make(map[string]string, len(class.TemplateParams))
	for i, name := range class.TemplateParams {
		if isKnownTemplateName(name, except) {
			continue
		}
		if i >= len(class.TemplateBounds) {
			continue
		}
		bound := strings.TrimSpace(class.TemplateBounds[i])
		if bound == "" {
			continue
		}
		bindings[name] = bound
	}
	if len(bindings) == 0 {
		return raw
	}
	return substituteTemplateTokens(raw, bindings, true)
}

func unboundTemplateArgNames(typeArgs []string, ctx *AnalysisContext) map[string]struct{} {
	if len(typeArgs) == 0 {
		return nil
	}
	names := make(map[string]struct{})
	for _, arg := range typeArgs {
		arg = strings.TrimSpace(arg)
		if arg == "" || strings.ContainsAny(arg, `\|<>()&`) {
			continue
		}
		if atom, ok := normalizeTypeAtom(arg); ok && atom.kind == typeKindBuiltin {
			continue
		}
		if ctx != nil && ctx.Resolver != nil {
			if _, ok := resolveClassView(ctx.Resolver, arg); ok {
				continue
			}
		}
		r, _ := utf8.DecodeRuneInString(arg)
		if !unicode.IsUpper(r) {
			continue
		}
		names = mergeTemplateNames(names, []string{arg})
	}
	if len(names) == 0 {
		return nil
	}
	return names
}

func classTemplatePreserveSet(scope *functionScope, ctx *AnalysisContext) map[string]struct{} {
	if scope == nil || ctx == nil || ctx.Resolver == nil || scope.className == "" {
		return nil
	}
	class, ok := resolveClassView(ctx.Resolver, scope.className)
	if !ok || len(class.TemplateParams) == 0 {
		return nil
	}
	return templateNames(class.TemplateParams)
}

func normalizeTemplateAwareType(raw string, ctx FileTypeContext, templates map[string]struct{}) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	prefix := ""
	if strings.HasPrefix(raw, "?") {
		prefix = "?"
		raw = strings.TrimSpace(strings.TrimPrefix(raw, "?"))
	}
	return prefix + normalizeTemplateAwareTypeExpression(raw, ctx, templates)
}

func normalizeTemplateAwareTypeExpression(raw string, ctx FileTypeContext, templates map[string]struct{}) string {
	raw = stripBalancedOuterTypeParens(strings.TrimSpace(raw))
	if raw == "" {
		return ""
	}
	if interval, ok := parseIntegerRange(raw); ok {
		return "int<" + interval.lowerText + ", " + interval.upperText + ">"
	}
	if isQuotedPHPDocString(raw) {
		return raw
	}

	if strings.IndexByte(raw, '<') >= 0 {
		if instance, ok := parseGenericTypeFromString(raw); ok {
			base := asciiLowerIdent(strings.TrimPrefix(strings.TrimSpace(instance.ClassName), `\`))
			if len(instance.TypeArguments) == 1 {
				switch base {
				case "value-of":
					if projected, supported := projectArrayShapeValueTypes(instance.TypeArguments[0], ctx, templates); supported {
						return projected
					}
					return "mixed"
				case "key-of":
					if projected, ok := resolvePHPDocKeyValueProjection(raw, ctx); ok {
						return projected
					}
					return "mixed"
				}
			}
			if (base == "int-mask" || base == "int-mask-of") && len(instance.TypeArguments) >= 1 {
				return "int"
			}
		}
	}
	if classPart, constPart, ok := splitPHPDocClassConstantType(raw); ok {
		return ctx.resolveClassLike(classPart) + "::" + constPart
	}
	if parts := splitTopLevelTypesMulti(raw, '|'); parts != nil {
		for idx, part := range parts {
			normalized := normalizeTemplateAwareTypeExpression(part, ctx, templates)
			if hasTopLevelTypeSep(normalized, '&') {
				normalized = "(" + normalized + ")"
			}
			parts[idx] = normalized
		}
		return strings.Join(parts, "|")
	}
	if parts := splitTopLevelTypesMulti(raw, '&'); parts != nil {
		for idx, part := range parts {
			parts[idx] = normalizeTemplateAwareTypeExpression(part, ctx, templates)
		}
		return strings.Join(parts, "&")
	}
	if _, _, ok := phpDocCallableSignature(raw); ok {
		return normalizeTypeWithContext(raw, ctx)
	}
	// Array shorthand binds to one type atom, not to a complete union. Check
	// top-level union/intersection delimiters first so `string|Item[]` becomes
	// `string|array<Item>` rather than `array<string|Item>`.
	if strings.HasSuffix(raw, "[]") {
		element := strings.TrimSpace(strings.TrimSuffix(raw, "[]"))
		return "array<" + normalizeTemplateAwareTypeExpression(element, ctx, templates) + ">"
	}
	if instance, ok := parseGenericTypeFromString(raw); ok {
		name := instance.ClassName
		switch asciiLowerIdent(name) {
		case "class-string", "interface-string", "trait-string":
			// Keep PHPDoc class-string<T> instead of collapsing to string<T>.
		default:
			if strings.HasPrefix(name, `\`) {
				name = ctx.resolveClassLike(name)
			} else {
				name = normalizeTemplateAwareTypeExpression(name, ctx, templates)
			}
		}
		args := make([]string, len(instance.TypeArguments))
		for idx, argument := range instance.TypeArguments {
			args[idx] = normalizeTemplateAwareTypeExpression(argument, ctx, templates)
		}
		return name + "<" + strings.Join(args, ", ") + ">"
	}
	if isKnownTemplateName(raw, templates) {
		return raw
	}
	return normalizeTypeWithContext(raw, ctx)
}

func bindGenericParent(parent ResolvedClass, relation ResolvedGenericParent, current map[string]string) map[string]string {
	if len(parent.TemplateParams) == 0 || len(relation.TypeArguments) == 0 {
		return nil
	}
	bindings := make(map[string]string, len(parent.TemplateParams))
	for i, name := range parent.TemplateParams {
		if i >= len(relation.TypeArguments) {
			break
		}
		bindings[name] = ApplyTemplateBindings(relation.TypeArguments[i], current)
	}
	return bindings
}

func genericRelationTo(class ResolvedClass, parentName string) (ResolvedGenericParent, bool) {
	for _, relation := range class.GenericParents {
		if strings.EqualFold(strings.TrimPrefix(relation.Name, `\`), strings.TrimPrefix(parentName, `\`)) {
			return relation, true
		}
	}
	return ResolvedGenericParent{}, false
}

// parseGenericTypeFromString extracts class name and type arguments from strings like "Collection<User>"
// Returns (GenericInstance, true) if the string contains type arguments, (empty, false) otherwise.
func parseGenericTypeFromString(typeStr string) (GenericInstance, bool) {
	typeStr = strings.TrimSpace(typeStr)
	if !strings.Contains(typeStr, "<") || !strings.Contains(typeStr, ">") {
		return GenericInstance{}, false
	}

	openIdx := strings.Index(typeStr, "<")
	closeIdx := strings.LastIndex(typeStr, ">")
	if openIdx < 0 || closeIdx <= openIdx {
		return GenericInstance{}, false
	}

	className := strings.TrimSpace(typeStr[:openIdx])
	if className == "" {
		return GenericInstance{}, false
	}

	argsStr := typeStr[openIdx+1 : closeIdx]
	var typeArgs []string
	if args := splitTopLevelTypesMulti(argsStr, ','); args != nil {
		typeArgs = args[:0]
		for _, arg := range args {
			arg = strings.TrimSpace(arg)
			if arg != "" {
				typeArgs = append(typeArgs, arg)
			}
		}
	} else if arg := strings.TrimSpace(argsStr); arg != "" {
		typeArgs = []string{arg}
	}

	if len(typeArgs) == 0 {
		return GenericInstance{}, false
	}

	return GenericInstance{ClassName: className, TypeArguments: typeArgs}, true
}

func parseExactGenericTypeFromString(typeStr string) (GenericInstance, bool) {
	typeStr = strings.TrimSpace(typeStr)
	instance, ok := parseGenericTypeFromString(typeStr)
	if !ok {
		return GenericInstance{}, false
	}
	closeIdx := strings.LastIndex(typeStr, ">")
	if closeIdx < 0 || strings.TrimSpace(typeStr[closeIdx+1:]) != "" {
		return GenericInstance{}, false
	}
	return instance, true
}

func isClassStringOfKnownTemplate(typ string, templates, extra map[string]struct{}) bool {
	instance, ok := parseExactGenericTypeFromString(strings.TrimPrefix(strings.TrimSpace(typ), "?"))
	if !ok || !strings.EqualFold(instance.ClassName, "class-string") || len(instance.TypeArguments) != 1 {
		return false
	}
	inner := strings.TrimSpace(instance.TypeArguments[0])
	return isKnownTemplateName(inner, templates) || isKnownTemplateName(inner, extra)
}

type arrayShapeField struct {
	callable         Type
	nested           map[string]arrayShapeField
	typ              Type
	stringRefinement string
}

func (f arrayShapeField) empty() bool {
	return f.callable.IsEmpty() && len(f.nested) == 0 && f.typ.IsEmpty()
}

func arrayShapeCallableReturns(raw string, typeCtx FileTypeContext) map[string]Type {
	fields := flattenArrayShapeCallables(parseArrayShapeFields(raw, typeCtx))
	if len(fields) == 0 {
		return nil
	}
	return fields
}

func flattenArrayShapeCallables(fields map[string]arrayShapeField) map[string]Type {
	if len(fields) == 0 {
		return nil
	}
	flat := make(map[string]Type, len(fields))
	for key, field := range fields {
		if !field.callable.IsEmpty() {
			flat[key] = field.callable
		}
	}
	if len(flat) == 0 {
		return nil
	}
	return flat
}

func parseArrayShapeFields(raw string, typeCtx FileTypeContext) map[string]arrayShapeField {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	body, ok := arrayShapeBody(raw)
	if !ok {
		return nil
	}
	fields := make(map[string]arrayShapeField)
	nextIndex := 0
	for _, entry := range splitTopLevelTypes(body, ',') {
		key, value, ok := splitArrayShapeEntry(entry)
		if !ok {
			continue
		}
		if key == "" {
			key = strconv.Itoa(nextIndex)
			nextIndex++
		}
		field := arrayShapeField{callable: callableReturnType(value, typeCtx)}
		if nested := parseArrayShapeFields(value, typeCtx); len(nested) > 0 {
			field.nested = nested
		}
		if field.callable.IsEmpty() && len(field.nested) == 0 {
			if parsed := arrayShapeValueType(value, typeCtx); !parsed.IsEmpty() {
				field.typ = parsed
			}
			if isQuotedPHPDocString(value) {
				if len(strings.TrimSpace(value)) == 2 {
					field.stringRefinement = "empty-string"
				} else {
					field.stringRefinement = "non-empty-string"
				}
			}
		}
		if field.empty() {
			continue
		}
		fields[key] = field
	}
	if len(fields) == 0 {
		return nil
	}
	return fields
}

func arrayShapeValueType(raw string, typeCtx FileTypeContext) Type {
	raw = stripBalancedOuterTypeParens(strings.TrimSpace(raw))
	if parts := splitTopLevelTypesMulti(raw, '|'); parts != nil {
		normalized := make([]string, 0, len(parts))
		for _, part := range parts {
			part = strings.TrimSpace(part)
			if isQuotedPHPDocString(part) {
				normalized = append(normalized, part)
				continue
			}
			normalized = append(normalized, normalizeTypeWithContext(part, typeCtx))
		}
		return ParseType(strings.Join(normalized, "|"))
	}
	if isQuotedPHPDocString(raw) {
		return ParseType(raw)
	}
	return ParseType(normalizeTypeWithContext(raw, typeCtx))
}

// projectArrayShapeValueTypes resolves value-of over an explicit finite array
// shape. Unknown spreads and malformed entries return unsupported so callers
// can conservatively use mixed rather than inventing a partial projection.
func projectArrayShapeValueTypes(raw string, typeCtx FileTypeContext, templates map[string]struct{}) (string, bool) {
	body, ok := arrayShapeBody(raw)
	if !ok {
		return "", false
	}
	entries := splitTopLevelTypes(body, ',')
	if len(entries) == 0 {
		return "", false
	}
	values := make([]Type, 0, len(entries))
	for _, entry := range entries {
		_, value, valid := splitArrayShapeEntry(entry)
		if !valid || strings.TrimSpace(value) == "" {
			return "", false
		}
		valueType := projectedArrayShapeFieldType(value, typeCtx, templates)
		if valueType.IsEmpty() {
			return "", false
		}
		values = append(values, valueType)
	}
	projected := unionTypes(values...)
	if projected.IsEmpty() {
		return "", false
	}
	return projected.dnfString(), true
}

func projectedArrayShapeFieldType(raw string, typeCtx FileTypeContext, templates map[string]struct{}) Type {
	raw = stripBalancedOuterTypeParens(strings.TrimSpace(raw))
	if phpDocUsesTemplate(raw, templates) {
		return EmptyType()
	}
	if _, nestedShape := arrayShapeBody(raw); nestedShape {
		return EmptyType()
	}
	if parts := splitTopLevelTypesMulti(raw, '|'); parts != nil {
		values := make([]Type, 0, len(parts))
		for _, part := range parts {
			values = append(values, projectedArrayShapeFieldType(part, typeCtx, templates))
		}
		return unionTypes(values...)
	}
	if isQuotedPHPDocString(raw) {
		return ParseType(raw)
	}
	return ParseType(normalizeTemplateAwareType(raw, typeCtx, templates))
}

func isQuotedPHPDocString(raw string) bool {
	raw = strings.TrimSpace(raw)
	if len(raw) < 2 {
		return false
	}
	quote := raw[0]
	if (quote != '\'' && quote != '"') || raw[len(raw)-1] != quote {
		return false
	}
	escaped := false
	for i := 1; i < len(raw)-1; i++ {
		if escaped {
			escaped = false
			continue
		}
		if raw[i] == '\\' {
			escaped = true
			continue
		}
		if raw[i] == quote {
			return false
		}
	}
	return true
}

func arrayShapeBody(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "?")
	lower := asciiLowerIdent(raw)
	start := -1
	for _, prefix := range []string{"non-empty-array{", "non-empty-list{", "array{", "list{"} {
		if idx := strings.Index(lower, prefix); idx >= 0 {
			start = idx + len(prefix) - 1
			break
		}
	}
	if start < 0 || start >= len(raw) || raw[start] != '{' {
		return "", false
	}
	depth := 0
	for idx := start; idx < len(raw); idx++ {
		switch raw[idx] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return raw[start+1 : idx], true
			}
		}
	}
	return "", false
}

func splitArrayShapeEntry(entry string) (string, string, bool) {
	entry = strings.TrimSpace(entry)
	if entry == "" || entry == "..." {
		return "", "", false
	}
	depthAngle, depthParen, depthBrace := 0, 0, 0
	var quote byte
	for idx := 0; idx < len(entry); idx++ {
		c := entry[idx]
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
		case ':':
			if depthAngle == 0 && depthParen == 0 && depthBrace == 0 {
				key := normalizeArrayShapeKey(entry[:idx])
				value := strings.TrimSpace(entry[idx+1:])
				if key == "" || strings.ContainsAny(key, "()<>") {
					return "", entry, true
				}
				return key, value, value != ""
			}
		}
	}
	return "", entry, true
}

func normalizeArrayShapeKey(raw string) string {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimSuffix(raw, "?")
	raw = strings.TrimSpace(raw)
	if value, quoted := phpDocStringLiteralValue(raw); quoted {
		return value
	}
	return raw
}

func callableReturnType(raw string, typeCtx FileTypeContext) Type {
	raw = strings.TrimSpace(raw)
	open := strings.Index(raw, "(")
	if open < 0 || (!strings.EqualFold(strings.TrimSpace(raw[:open]), "callable") && !strings.EqualFold(strings.TrimPrefix(strings.TrimSpace(raw[:open]), `\\`), "Closure")) {
		return EmptyType()
	}
	depth := 0
	closeIdx := -1
	for idx, r := range raw[open:] {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				closeIdx = open + idx
			}
		}
		if closeIdx >= 0 {
			break
		}
	}
	if closeIdx < 0 {
		return EmptyType()
	}
	suffix := strings.TrimSpace(raw[closeIdx+1:])
	if !strings.HasPrefix(suffix, ":") {
		return EmptyType()
	}
	returnType := strings.TrimSpace(strings.TrimPrefix(suffix, ":"))
	if returnType == "" {
		return EmptyType()
	}
	return ParseType(normalizeTypeWithContext(returnType, typeCtx))
}
