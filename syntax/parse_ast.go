package syntax

import (
	"context"

	"github.com/ayanozturk/tusk/ast"
)

// ParseASTForIndex parses with SkipFunctionBodies and lowers declarations to classic AST.
func ParseASTForIndex(src []byte) ([]ast.Node, []Diagnostic) {
	res := parseCompactForIndex(src)
	if res == nil || res.File == nil {
		return nil, nil
	}
	defer res.Release()
	return LowerFileForIndex(res.File.Root, res.File), res.Diagnostics
}

// ParseAST parses full bodies and lowers KindStatementList method/function
// bodies to classic statements/expressions. KindTokenList bodies stay empty.
func ParseAST(src []byte) ([]ast.Node, []Diagnostic) {
	// The AST owns its positions and does not need a retained lexer stream.
	res := parseCompactFast(src)
	defer res.Release()
	return lowerFromResult(res), res.Diagnostics
}

// ParseASTForIndexWithContext is the cancellable declaration-tier AST adapter.
func ParseASTForIndexWithContext(ctx context.Context, src []byte) ([]ast.Node, []Diagnostic) {
	res := ParseWithContext(ctx, src, ParseOptions{SkipFunctionBodies: true})
	return lowerFromResult(res), res.Diagnostics
}

// ParseASTWithContext is the cancellable full-body AST adapter.
func ParseASTWithContext(ctx context.Context, src []byte) ([]ast.Node, []Diagnostic) {
	res := ParseWithContext(ctx, src, ParseOptions{})
	return lowerFromResult(res), res.Diagnostics
}

// ParseAndLower returns the ParseResult and lowered AST so callers can share
// one CST across lowering and CST-direct analysis.
func ParseAndLower(src []byte) (nodes []ast.Node, res *ParseResult) {
	res = Parse(src)
	return lowerFromResult(res), res
}

// ParseCompactAndLower returns a compact ParseResult (File.Tokens nil) and
// lowered AST for callers that only need CST/AST analysis without retaining
// the full lexer token slice.
func ParseCompactAndLower(src []byte) (nodes []ast.Node, res *ParseResult) {
	res = parseCompactFast(src)
	return lowerFromResult(res), res
}

// ParseCompactForAnalysis returns a compact ParseResult and analysis-tier
// lowered AST (omitting AST expansion of pure static top-level `return [...]`
// data arrays while keeping the full CST intact for CST-direct rules).
func ParseCompactForAnalysis(src []byte) (nodes []ast.Node, res *ParseResult) {
	res = parseCompactFast(src)
	if res == nil || res.File == nil {
		return nil, res
	}
	return LowerFileForAnalysis(res.File.Root, res.File), res
}

// LowerAST lowers an existing syntax ParseResult to classic AST nodes.
// Share one ParseForIndex/Parse result with BindSyntaxResult / symbol extractors.
func LowerAST(res *ParseResult) []ast.Node {
	return lowerFromResult(res)
}

// LowerForIndex lowers a declaration-tier ParseResult to classic AST nodes,
// skipping pure top-level data/return arrays that contribute no symbols.
func LowerForIndex(res *ParseResult) []ast.Node {
	if res == nil || res.File == nil {
		return nil
	}
	return LowerFileForIndex(res.File.Root, res.File)
}

func lowerFromResult(res *ParseResult) []ast.Node {
	if res == nil || res.File == nil {
		return nil
	}
	return LowerFile(res.File.Root, res.File)
}
