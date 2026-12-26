package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/ayanozturk/tusk/analyse"
	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
	"github.com/ayanozturk/tusk/token"
)

type typeInput struct {
	Input
	Offset  int  `json:"offset" jsonschema:"Zero-based UTF-8 byte offset inside a PHP expression token."`
	Project bool `json:"project,omitempty" jsonschema:"Use declarations from the configured project. Requires a path."`
}
type typeResult struct {
	Known    bool   `json:"known"`
	Type     string `json:"type,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Receiver string `json:"receiver,omitempty"`
	Start    int    `json:"start"`
	End      int    `json:"end"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
}

func (w workspace) typeAt(ctx context.Context, in typeInput) (typeResult, error) {
	var out typeResult
	var src []byte
	var err error
	var resolver *analyse.ProjectIndex
	if in.Project {
		if w.project == nil || in.Path == "" || in.Source != nil {
			return out, errors.New("project type inference requires -root and path")
		}
		in.Path = filepath.ToSlash(in.Path)
		src, resolver, err = w.projectContext(ctx, in.Path)
	} else {
		src, err = w.read(in.Input)
	}
	if err != nil {
		return out, err
	}
	return inferAt(ctx, in, src, resolver)
}
func tokenAtOffset(tokens []token.Token, offset int) *token.Token {
	for i := range tokens {
		tok := &tokens[i]
		if tok.Pos.Offset > offset {
			return nil
		}
		if tok.End.Offset > offset {
			return tok
		}
	}
	return nil
}

func literalType(t token.TokenType) string {
	switch t {
	case token.T_CONSTANT_ENCAPSED_STRING:
		return "string"
	case token.T_LNUMBER:
		return "int"
	case token.T_DNUMBER:
		return "float"
	}
	return ""
}

func inferAt(ctx context.Context, in typeInput, src []byte, resolver *analyse.ProjectIndex) (typeResult, error) {
	var out typeResult
	if in.Offset < 0 || in.Offset >= len(src) || !utf8.RuneStart(src[in.Offset]) {
		return out, errors.New("expected a UTF-8 byte boundary inside source")
	}
	res := syntax.ParseWithContext(ctx, src, syntax.ParseOptions{})
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	tok := tokenAtOffset(res.File.Tokens, in.Offset)
	if tok == nil {
		return out, errors.New("offset is in whitespace or a comment; choose an expression token")
	}
	out.Start, out.End = tok.Pos.Offset, tok.End.Offset
	out.Line, out.Column = tok.Pos.Line, tok.Pos.Column
	// Quoted tokens retain their delimiters, while the AST stores decoded
	// text. Identify scalar literals directly, including at file scope.
	if kind := literalType(tok.Type); kind != "" {
		out.Type = kind
		out.Known = true
		out.Kind = "literal"
		return out, nil
	}
	nodes := syntax.LowerAST(res)
	if resolver == nil {
		if in.Path == "" {
			in.Path = "inline.php"
		}
		resolver = analyse.BuildProjectIndex(map[string][]ast.Node{in.Path: nodes})
	}
	ac := &analyse.AnalysisContext{Content: src, Parsed: res, Resolver: resolver}
	ident := strings.TrimPrefix(tok.Literal, "$")
	if target, ok := analyse.InferHoverTargetAtPositionWithFilename(nodes, in.Path, out.Line, out.Column, ident, ac); ok {
		out.Type = clip(target.Type, 1024)
		out.Known = target.Type != ""
		out.Kind = string(target.Kind)
		out.Receiver = clip(target.ReceiverClass, 512)
	}
	return out, nil
}
