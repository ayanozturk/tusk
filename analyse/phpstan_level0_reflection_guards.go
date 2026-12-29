package analyse

import (
	"strings"

	"github.com/ayanozturk/tusk/ast"
)

type reflectionGuards struct {
	classes   map[string]struct{}
	functions map[string]struct{}
	constants map[string]struct{}
	methods   map[string]struct{}
}

func collectReflectionGuards(nodes []ast.Node, ctx *AnalysisContext, fileCtx FileTypeContext) reflectionGuards {
	if ctx != nil && ctx.hasReflectionGuards {
		return ctx.reflectionGuards
	}
	var guards reflectionGuards
	needAliases := ctx == nil || ctx.phpDocTypeAliases == nil
	var aliases map[string]struct{}
	walkAllWithFileContext(nodes, fileCtx, ctx, func(node ast.Node, class *ast.ClassNode, _ *ast.FunctionNode, ft FileTypeContext) {
		if needAliases {
			collectPHPDocAliasNamesOnNode(node, &aliases)
		}
		call, ok := node.(*ast.FunctionCallNode)
		if !ok {
			return
		}
		name := asciiLowerIdent(functionCallName(call))
		switch name {
		case "class_exists", "interface_exists", "trait_exists", "enum_exists":
			if len(call.Args) == 0 {
				return
			}
			if className, ok := classNameGuardValue(argumentValue(call.Args[0]), ft); ok {
				addReflectionGuard(&guards.classes, indexKey(className))
			}
		case "function_exists":
			if len(call.Args) == 0 {
				return
			}
			if functionName, ok := stringLiteralValue(argumentValue(call.Args[0])); ok {
				addReflectionGuard(&guards.functions, indexKey(functionName))
				addReflectionGuard(&guards.functions, indexKey(ft.resolveClassLike(functionName)))
			}
		case "defined":
			if len(call.Args) == 0 {
				return
			}
			if constantName, ok := stringLiteralValue(argumentValue(call.Args[0])); ok {
				addReflectionGuard(&guards.constants, indexKey(constantName))
			}
		case "method_exists":
			if len(call.Args) < 2 {
				return
			}
			methodName, ok := stringLiteralValue(argumentValue(call.Args[1]))
			if !ok {
				return
			}
			if receiver, ok := methodGuardClass(argumentValue(call.Args[0]), class, ft); ok {
				addReflectionGuard(&guards.methods, methodKey(receiver, methodName))
			}
		}
	})
	if ctx != nil {
		ctx.reflectionGuards = guards
		ctx.hasReflectionGuards = true
		if needAliases {
			if aliases == nil {
				aliases = map[string]struct{}{}
			}
			ctx.phpDocTypeAliases = aliases
		}
	}
	return guards
}

// Most files do not use a reflection guard. Allocate each set only
// when a supported guard has a statically known subject.
func addReflectionGuard(set *map[string]struct{}, key string) {
	if *set == nil {
		*set = make(map[string]struct{})
	}
	(*set)[key] = struct{}{}
}

func (guards reflectionGuards) hasClass(name string) bool {
	if len(guards.classes) == 0 {
		return false
	}
	_, ok := guards.classes[indexKey(name)]
	return ok
}

func (guards reflectionGuards) hasFunction(name string) bool {
	if len(guards.functions) == 0 {
		return false
	}
	_, ok := guards.functions[indexKey(name)]
	return ok
}

func (guards reflectionGuards) hasMethod(className, methodName string) bool {
	if len(guards.methods) == 0 {
		return false
	}
	_, ok := guards.methods[methodKey(className, methodName)]
	return ok
}

func (guards reflectionGuards) hasConstant(name string) bool {
	if len(guards.constants) == 0 {
		return false
	}
	_, ok := guards.constants[indexKey(name)]
	return ok
}

func classNameGuardValue(node ast.Node, ft FileTypeContext) (string, bool) {
	if value, ok := stringLiteralValue(node); ok {
		return ft.resolveClassLike(value), true
	}
	if fetch, ok := node.(*ast.ClassConstFetchNode); ok && fetch.Const == "class" {
		return ft.resolveClassLike(fetch.Class), true
	}
	return "", false
}

func methodGuardClass(node ast.Node, current *ast.ClassNode, ft FileTypeContext) (string, bool) {
	if receiver, ok := node.(*ast.VariableNode); ok && receiver.Name == "this" {
		className := currentClassName(current, ft)
		return className, className != ""
	}
	if className, ok := classNameGuardValue(node, ft); ok {
		return className, true
	}
	return "", false
}

func methodKey(className, methodName string) string {
	return indexKey(className) + "::" + asciiLowerIdent(strings.TrimSpace(methodName))
}
