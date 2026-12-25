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
	semicolonCode = "PSR12.Files.NoSpaceBeforeSemicolon"
	trailingCode  = "PSR12.Files.EndFileNoTrailingWhitespace"
	newlineCode   = "PSR12.Files.EndFileNewline"
	argumentCode  = "Generic.Functions.FunctionCallArgumentSpacing"
	controlCode   = "PSR12.ControlStructures.ControlStructureSpacing"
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
	for _, d := range issues {
		if d.Source == "style" && d.Code == in.Code {
			out.Before++
		}
	}
	out.After = out.Before
	if out.Before == 0 {
		out.Reason = "no matching diagnostic"
		return out, nil
	}
	out.Reason = "no whitespace-only proposal passed validation"
	if bytes.Contains(bytes.ToLower(src), []byte("__halt_compiler")) {
		return out, nil
	}
	// Heredoc indentation can affect the decoded value even if the
	// surrounding tokens look unchanged.
	for _, t := range before.File.Tokens {
		if t.Type == token.T_START_HEREDOC {
			return out, nil
		}
	}
	next := candidate(src, before.File.Tokens, in.Code)
	if len(next) > maxBytes || !utf8.Valid(next) || bytes.Equal(src, next) {
		return out, nil
	}
	after := syntax.ParseWithContext(ctx, next, syntax.ParseOptions{})
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	if len(after.Diagnostics) > 0 {
		return out, nil
	}
	edits := gapEdits(in.Path, before.File, after.File, in.Code)
	if len(edits) == 0 {
		return out, nil
	}
	remaining := collectIssues(opts, next, nil, 5, after)
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	count, ok := improved(issues, remaining, in.Code)
	if ok && count < out.Before {
		out.Edits = edits
		out.After = count
		out.Reason = ""
	}
	return out, nil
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

func candidate(src []byte, tokens []token.Token, code string) []byte {
	switch code {
	case argumentCode, controlCode:
		if fixer := style.GetFixer(code); fixer != nil {
			return []byte(fixer.Fix(string(src)))
		}
		return nil
	case newlineCode:
		if bytes.Contains(src, []byte("?>")) || !bytes.Contains(src, []byte("<?")) {
			return nil
		}
		ending := "\n"
		if bytes.Contains(src, []byte("\r\n")) && !bytes.HasSuffix(src, []byte("\r")) {
			ending = "\r\n"
		}
		return append(bytes.Clone(src), ending...)
	}
	var out bytes.Buffer
	pos := 0
	for _, t := range tokens {
		start := t.Pos.Offset
		gap := src[pos:start]
		if len(bytes.Trim(gap, " \t\r\n")) > 0 {
			out.Write(src[pos:t.End.Offset])
			pos = t.End.Offset
			continue
		}
		if code == semicolonCode && t.Type == token.T_SEMICOLON {
			gap = bytes.TrimRight(gap, " \t")
		} else if code == trailingCode {
			if bytes.IndexAny(gap, "\r\n") >= 0 {
				gap = trailingSpaces.ReplaceAll(gap, []byte("$1"))
			}
			if t.Type == token.T_EOF {
				gap = bytes.TrimRight(gap, " \t")
			}
		}
		out.Write(gap)
		out.Write(src[start:t.End.Offset])
		pos = t.End.Offset
	}
	out.Write(src[pos:])
	return out.Bytes()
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
		x, y := len(a.Source), len(b.Source)
		if i < len(a.Tokens) {
			t, u := a.Tokens[i], b.Tokens[i]
			x, y = t.Pos.Offset, u.Pos.Offset
			if t.Type != u.Type || !bytes.Equal(a.Source[x:t.End.Offset], b.Source[y:u.End.Offset]) {
				return nil
			}
		}
		old, newText := a.Source[left:x], b.Source[right:y]
		if !bytes.Equal(old, newText) {
			if len(bytes.Trim(old, " \t\r\n")) != 0 || len(bytes.Trim(newText, " \t\r\n")) != 0 {
				return nil
			}
			if code != newlineCode && !bytes.Equal(lineEndings(old), lineEndings(newText)) {
				return nil
			}
			budget += len(old) + len(newText)
			if budget > 65536 || len(edits) >= 100 {
				return nil
			}
			edits = append(edits, edit{path, left, x, string(old), string(newText)})
		}
		if i < len(a.Tokens) {
			left, right = a.Tokens[i].End.Offset, b.Tokens[i].End.Offset
		}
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
