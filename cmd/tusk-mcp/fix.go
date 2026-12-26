package main

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"unicode/utf8"

	"github.com/ayanozturk/tusk/diag"
	"github.com/ayanozturk/tusk/style"
	"github.com/ayanozturk/tusk/syntax"
	"github.com/ayanozturk/tusk/token"
)

const (
	semicolonCode   = "PSR12.Files.NoSpaceBeforeSemicolon"
	trailingCode    = "PSR12.Files.EndFileNoTrailingWhitespace"
	newlineCode     = "PSR12.Files.EndFileNewline"
	argumentCode    = "Generic.Functions.FunctionCallArgumentSpacing"
	controlCode     = "PSR12.ControlStructures.ControlStructureSpacing"
	asciiWhitespace = " \t\r\n"
)

func fixable(code string) bool {
	switch code {
	case semicolonCode, trailingCode, newlineCode, argumentCode, controlCode:
		return true
	}
	return false
}

type fixInput struct {
	Input
	Code string `json:"code" jsonschema:"Exact supported style code from tusk_rules."`
}
type fixResult struct {
	Code   string `json:"code"`
	Edits  []edit `json:"edits"`
	Before int    `json:"before"`
	After  int    `json:"after"`
	Reason string `json:"reason,omitempty"`
}

func countStyleCode(issues []diag.Diagnostic, code string) int {
	n := 0
	for _, d := range issues {
		if d.Source == "style" && d.Code == code {
			n++
		}
	}
	return n
}

func hasUnsupportedFixSyntax(src []byte, tokens []token.Token) bool {
	if bytes.Contains(bytes.ToLower(src), []byte("__halt_compiler")) {
		return true
	}
	// Heredoc indentation can affect the decoded value even if the
	// surrounding tokens look unchanged.
	for _, t := range tokens {
		if t.Type == token.T_START_HEREDOC {
			return true
		}
	}
	return false
}

func (w workspace) fix(ctx context.Context, in fixInput) (fixResult, error) {
	out := fixResult{Code: in.Code, Edits: []edit{}}
	if !fixable(in.Code) {
		return out, errors.New("unsupported code; use tusk_rules with fixable=true")
	}
	src, err := w.read(in.Input)
	if err != nil {
		return out, err
	}
	before := syntax.ParseWithContext(ctx, src, syntax.ParseOptions{})
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	if len(before.Diagnostics) > 0 {
		return out, errors.New("resolve syntax errors before requesting fixes")
	}
	opts := checkInput{Input: in.Input, Style: true}
	issues := collectIssues(opts, src, nil, 5, before)
	out.Before = countStyleCode(issues, in.Code)
	out.After = out.Before
	if out.Before == 0 {
		out.Reason = "no matching diagnostic"
		return out, nil
	}
	out.Reason = "no whitespace-only proposal passed validation"
	if hasUnsupportedFixSyntax(src, before.File.Tokens) {
		return out, nil
	}
	err = applyValidatedFix(ctx, in, opts, src, before, issues, &out)
	return out, err
}

func applyValidatedFix(ctx context.Context, in fixInput, opts checkInput, src []byte, before *syntax.ParseResult, issues []diag.Diagnostic, out *fixResult) error {
	next := candidate(src, before.File.Tokens, in.Code)
	if len(next) > maxBytes || !utf8.Valid(next) || bytes.Equal(src, next) {
		return nil
	}
	after := syntax.ParseWithContext(ctx, next, syntax.ParseOptions{})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(after.Diagnostics) > 0 {
		return nil
	}
	edits := gapEdits(in.Path, before.File, after.File, in.Code)
	if len(edits) == 0 {
		return nil
	}
	remaining := collectIssues(opts, next, nil, 5, after)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if count, ok := improved(issues, remaining, in.Code); ok && count < out.Before {
		out.Edits = edits
		out.After = count
		out.Reason = ""
	}
	return nil
}

// Compare a multiset, since whitespace can shift the positions of unrelated findings.
func improved(before, after []diag.Diagnostic, code string) (int, bool) {
	type key struct{ source, code, message, severity string }
	counts := make(map[key]int)
	id := func(d diag.Diagnostic) key { return key{d.Source, d.Code, d.Message, string(d.Severity)} }
	for _, d := range before {
		counts[id(d)]++
	}
	n := 0
	for _, d := range after {
		k := id(d)
		if counts[k] == 0 {
			return 0, false
		}
		counts[k]--
		if d.Source == "style" && d.Code == code {
			n++
		}
	}
	return n, true
}

var trailingSpaces = regexp.MustCompile(`[ \t]+([\r\n])`)

func newlineCandidate(src []byte) []byte {
	if bytes.Contains(src, []byte("?>")) || !bytes.Contains(src, []byte("<?")) {
		return nil
	}
	ending := "\n"
	if bytes.Contains(src, []byte("\r\n")) && !bytes.HasSuffix(src, []byte("\r")) {
		ending = "\r\n"
	}
	return append(bytes.Clone(src), ending...)
}

func rewriteGap(gap []byte, tokType token.TokenType, code string) []byte {
	if code == semicolonCode && tokType == token.T_SEMICOLON {
		return bytes.TrimRight(gap, " \t")
	}
	if code != trailingCode {
		return gap
	}
	if bytes.IndexAny(gap, "\r\n") >= 0 {
		gap = trailingSpaces.ReplaceAll(gap, []byte("$1"))
	}
	if tokType == token.T_EOF {
		gap = bytes.TrimRight(gap, " \t")
	}
	return gap
}

func candidate(src []byte, tokens []token.Token, code string) []byte {
	switch code {
	case argumentCode, controlCode:
		if fixer := style.GetFixer(code); fixer != nil {
			return []byte(fixer.Fix(string(src)))
		}
		return nil
	case newlineCode:
		return newlineCandidate(src)
	}
	var out bytes.Buffer
	pos := 0
	for _, t := range tokens {
		start := t.Pos.Offset
		gap := src[pos:start]
		if len(bytes.Trim(gap, asciiWhitespace)) == 0 {
			gap = rewriteGap(gap, t.Type, code)
		}
		out.Write(gap)
		out.Write(src[start:t.End.Offset])
		pos = t.End.Offset
	}
	out.Write(src[pos:])
	return out.Bytes()
}

func gapBounds(a, b *syntax.File, i int) (int, int, int, int, bool) {
	if i == len(a.Tokens) {
		return len(a.Source), len(b.Source), 0, 0, true
	}
	t, u := a.Tokens[i], b.Tokens[i]
	x, y := t.Pos.Offset, u.Pos.Offset
	if t.Type != u.Type || !bytes.Equal(a.Source[x:t.End.Offset], b.Source[y:u.End.Offset]) {
		return 0, 0, 0, 0, false
	}
	return x, y, t.End.Offset, u.End.Offset, true
}

func validWhitespaceGap(old, newText []byte, code string) bool {
	if len(bytes.Trim(old, asciiWhitespace)) != 0 || len(bytes.Trim(newText, asciiWhitespace)) != 0 {
		return false
	}
	return code == newlineCode || bytes.Equal(lineEndings(old), lineEndings(newText))
}

// Only expose changes to whitespace between identical raw tokens. Comments
// live in trivia, so any changed gap containing a comment is rejected too.
func gapEdits(path string, a, b *syntax.File, code string) []edit {
	if len(a.Tokens) != len(b.Tokens) {
		return nil
	}
	var edits []edit
	left, right, budget := 0, 0, 0
	for i := 0; i <= len(a.Tokens); i++ {
		x, y, nextLeft, nextRight, ok := gapBounds(a, b, i)
		if !ok {
			return nil
		}
		old, newText := a.Source[left:x], b.Source[right:y]
		if !bytes.Equal(old, newText) {
			budget += len(old) + len(newText)
			if !validWhitespaceGap(old, newText, code) || budget > 65536 || len(edits) >= 100 {
				return nil
			}
			edits = append(edits, edit{path, left, x, string(old), string(newText)})
		}
		left, right = nextLeft, nextRight
	}
	return edits
}

func lineEndings(s []byte) []byte {
	return bytes.Map(func(r rune) rune {
		if r == '\r' || r == '\n' {
			return r
		}
		return -1
	}, s)
}
