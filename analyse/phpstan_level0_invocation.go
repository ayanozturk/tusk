package analyse

import (
	"fmt"
	"github.com/ayanozturk/tusk/ast"
)

func checkCallArguments(filename string, pos ast.Position, target, name string, args []ast.Node, method ResolvedMethod, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	if method.Name == "" && len(method.Params) == 0 {
		return
	}
	actualCount, hasUnpacked := countCallArguments(args)
	if !hasUnpacked {
		required, max, variadic := parameterBounds(method.Params)
		if actualCount < required {
			*issues = append(*issues, issue(filename, pos, level0InvocationCode, fmt.Sprintf("%s invoked with %d %s, at least %d required.", target, actualCount, pluralizeParameters(actualCount), required)))
		} else if !variadic && actualCount > max && analysisLevelAtLeast(ctx, 1) {
			*issues = append(*issues, issue(filename, pos, level0InvocationCode, fmt.Sprintf("%s invoked with %d %s, at most %d allowed.", target, actualCount, pluralizeParameters(actualCount), max)))
		}
	}
	checkNamedArguments(filename, pos, name, args, method.Params, issues)
}

func checkNamedArguments(filename string, pos ast.Position, name string, args []ast.Node, params []ResolvedParam, issues *[]AnalysisIssue) {
	if len(args) == 0 {
		return
	}
	seenNamed := false
	seenUnpacked := false
	var used map[string]struct{}
	var paramsByName map[string]struct{}
	var variadic bool
	paramsIndexed := false
	for _, arg := range args {
		switch a := arg.(type) {
		case *ast.NamedArgumentNode:
			if !paramsIndexed {
				paramsIndexed = true
				used = make(map[string]struct{}, len(args))
				paramsByName = make(map[string]struct{}, len(params))
				for _, param := range params {
					paramsByName[param.Name] = struct{}{}
					if param.IsVariadic {
						variadic = true
					}
				}
			}
			seenNamed = true
			if _, ok := paramsByName[a.Name]; !ok && !variadic {
				*issues = append(*issues, issueSpan(filename, a, level0InvocationCode, fmt.Sprintf("Unknown parameter $%s in call to %s.", a.Name, name)))
			}
			if _, exists := used[a.Name]; exists {
				*issues = append(*issues, issueSpan(filename, a, level0InvocationCode, fmt.Sprintf("Argument for parameter $%s has already been passed.", a.Name)))
			}
			used[a.Name] = struct{}{}
		case *ast.UnpackedArgumentNode:
			if seenNamed {
				*issues = append(*issues, issueSpan(filename, a, level0InvocationCode, "Named argument cannot be followed by an unpacked (...) argument."))
			}
			seenUnpacked = true
		default:
			if seenNamed {
				*issues = append(*issues, issueSpan(filename, arg, level0InvocationCode, "Named argument cannot be followed by a positional argument."))
			}
			if seenUnpacked {
				*issues = append(*issues, issueSpan(filename, arg, level0InvocationCode, "Unpacked argument (...) cannot be followed by a non-unpacked argument."))
			}
		}
	}
}

func parameterBounds(params []ResolvedParam) (int, int, bool) {
	required := 0
	max := 0
	variadic := false
	for _, param := range params {
		if param.IsVariadic {
			variadic = true
			continue
		}
		max++
		if !param.HasDefault {
			required++
		}
	}
	return required, max, variadic
}

func constructorFor(className string, ctx *AnalysisContext) ResolvedMethod {
	if ctx == nil || ctx.Resolver == nil {
		return ResolvedMethod{Name: "__construct"}
	}
	class, ok := resolveClassView(ctx.Resolver, className)
	if !ok {
		return ResolvedMethod{Name: "__construct"}
	}
	if method, found := resolveOwnMethodView(ctx.Resolver, class.Name, "__construct"); found {
		return method
	}
	if len(class.Traits) == 0 && len(class.Extends) == 0 && len(class.Implements) == 0 {
		return ResolvedMethod{Name: "__construct"}
	}
	seen := make(map[string]struct{}, 4)
	seen[indexKey(class.Name)] = struct{}{}
	return constructorForParents(class, ctx.Resolver, seen)
}

func constructorForParents(class ResolvedClass, resolver SymbolResolver, seen map[string]struct{}) ResolvedMethod {
	for _, parent := range class.Traits {
		if method := constructorForSeen(parent, resolver, seen); method.DeclaringClass != "" {
			return method
		}
	}
	for _, parent := range class.Extends {
		if method := constructorForSeen(parent, resolver, seen); method.DeclaringClass != "" {
			return method
		}
	}
	for _, parent := range class.Implements {
		if method := constructorForSeen(parent, resolver, seen); method.DeclaringClass != "" {
			return method
		}
	}
	return ResolvedMethod{Name: "__construct"}
}

func constructorForSeen(className string, resolver SymbolResolver, seen map[string]struct{}) ResolvedMethod {
	class, ok := resolveClassView(resolver, className)
	if !ok {
		return ResolvedMethod{Name: "__construct"}
	}
	key := indexKey(class.Name)
	if _, visited := seen[key]; visited {
		return ResolvedMethod{Name: "__construct"}
	}
	seen[key] = struct{}{}
	if method, found := resolveOwnMethodView(resolver, class.Name, "__construct"); found {
		return method
	}
	return constructorForParents(class, resolver, seen)
}

func checkMethodVisibility(filename string, pos ast.Position, method ResolvedMethod, className string, currentClass *ast.ClassNode, ft FileTypeContext, resolver SymbolResolver, static bool, issues *[]AnalysisIssue) {
	declaringClass := method.DeclaringClass
	if declaringClass == "" {
		declaringClass = className
	}
	caller := callerClassName(currentClass, ft)
	switch method.Visibility {
	case "private":
		if caller == "" || (indexKey(caller) != indexKey(declaringClass) && !classUsesTrait(resolver, caller, declaringClass)) {
			*issues = append(*issues, issue(filename, pos, level0InvocationCode, fmt.Sprintf("Call to private method %s::%s().", declaringClass, method.Name)))
		}
	}
	if static && !method.IsStatic {
		*issues = append(*issues, issue(filename, pos, level0InvocationCode, fmt.Sprintf("Static call to instance method %s::%s().", className, method.Name)))
	}
}

func classUsesTrait(resolver SymbolResolver, className, traitName string) bool {
	if resolver == nil || className == "" || traitName == "" {
		return false
	}
	trait, ok := resolveClassView(resolver, traitName)
	if !ok || trait.Kind != "trait" {
		return false
	}
	return classUsesTraitSeen(resolver, className, trait.Name, make(map[string]struct{}))
}

func classUsesTraitSeen(resolver SymbolResolver, className, traitName string, seen map[string]struct{}) bool {
	class, ok := resolveClassView(resolver, className)
	if !ok {
		return false
	}
	key := indexKey(class.Name)
	if _, visited := seen[key]; visited {
		return false
	}
	seen[key] = struct{}{}
	for _, used := range class.Traits {
		if indexKey(used) == indexKey(traitName) || classUsesTraitSeen(resolver, used, traitName, seen) {
			return true
		}
	}
	for _, parent := range class.Extends {
		if classUsesTraitSeen(resolver, parent, traitName, seen) {
			return true
		}
	}
	for _, parent := range class.Implements {
		if classUsesTraitSeen(resolver, parent, traitName, seen) {
			return true
		}
	}
	return false
}

func checkConstructorAccess(filename string, pos ast.Position, targetClass string, currentClass *ast.ClassNode, ft FileTypeContext, resolver SymbolResolver, constructor ResolvedMethod, issues *[]AnalysisIssue) {
	if constructor.Name != "__construct" || constructor.Visibility == "public" || constructor.Visibility == "" {
		return
	}
	caller := callerClassName(currentClass, ft)
	switch constructor.Visibility {
	case "private":
		if caller == "" || indexKey(caller) != indexKey(targetClass) {
			*issues = append(*issues, issue(filename, pos, level0InvocationCode, fmt.Sprintf("Cannot instantiate class %s via private constructor.", targetClass)))
		}
	case "protected":
		if caller == "" || !isSubclassOf(resolver, caller, targetClass) {
			*issues = append(*issues, issue(filename, pos, level0InvocationCode, fmt.Sprintf("Cannot instantiate class %s via protected constructor.", targetClass)))
		}
	}
}
