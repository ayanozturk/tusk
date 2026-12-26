package style

import (
	"strings"
	"unsafe"

	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/style/helper"
)

const methodVisibilityDeclaredCode = "PSR12.Methods.VisibilityDeclared"

type MethodVisibilityDeclaredChecker struct{}

func (c *MethodVisibilityDeclaredChecker) CheckIssues(lines []string, filename string) []StyleIssue {
	var issues []StyleIssue
	inClass := false
	braceDepth := 0
	commentState := &helper.CommentState{}
	var scratch []byte
	for i, line := range lines {
		codeLine := codeOnlyLineInto(line, commentState, &scratch)
		trimmed := helper.TrimWhitespace(codeLine)
		if shouldSkipLine(trimmed) {
			continue
		}
		if helper.IsClassDeclaration(trimmed) {
			inClass = true
			continue
		}
		if inClass {
			braceDepth, inClass = updateBraceState(trimmed, braceDepth, inClass)
			if !inClass {
				continue
			}
			if isMethodDeclaration(trimmed) && !hasVisibility(trimmed) {
				column := helper.IndexOfWord(trimmed, "function") + 1
				issues = append(issues, StyleIssue{
					Filename:  filename,
					Line:      i + 1,
					Column:    column,
					EndLine:   i + 1,
					EndColumn: column + len("function"),
					Type:      Error,
					Fixable:   false,
					Message:   "Visibility must be declared on all class methods",
					Code:      methodVisibilityDeclaredCode,
				})
			}
		}
	}
	return issues
}

func shouldSkipLine(line string) bool {
	return len(line) > 0 && (line[0] == '/' || line[0] == '*')
}

func codeOnlyLine(line string, commentState *helper.CommentState) string {
	var scratch []byte
	res := codeOnlyLineInto(line, commentState, &scratch)
	if len(scratch) > 0 && len(res) > 0 && unsafe.StringData(res) == unsafe.SliceData(scratch) {
		return string(scratch)
	}
	return res
}

// codeOnlyLineInto returns a transient view backed by *scratch when masking is
// needed; callers must not retain the returned string past the next call.
func codeOnlyLineInto(line string, commentState *helper.CommentState, scratch *[]byte) string {
	if fast, ok := fastCodeOnlyLine(line, commentState); ok {
		return fast
	}

	var quoteState helper.QuoteState
	out := append((*scratch)[:0], line...)
	for j := 0; j < len(line); {
		if commentState.InBlockComment {
			j = maskCodeOnlyBlockComment(line, j, commentState, out)
			continue
		}
		if !quoteState.InSingle && !quoteState.InDouble {
			next, stop, handled := maskCodeOnlyUnquoted(line, j, commentState, out)
			if stop {
				break
			}
			if handled {
				j = next
				continue
			}
		}
		j = maskCodeOnlyQuotedOrAdvance(line, j, &quoteState, out)
	}

	*scratch = out
	if len(out) == 0 {
		return ""
	}
	return unsafe.String(unsafe.SliceData(out), len(out))
}

func fastCodeOnlyLine(line string, commentState *helper.CommentState) (string, bool) {
	if helper.HandleHeredocEnd(line, commentState) || commentState.InHeredoc {
		return "", true
	}
	if commentState.InBlockComment {
		return "", !strings.Contains(line, "*/")
	}
	if strings.IndexAny(line, "'\"/#<") < 0 {
		return line, true
	}
	if isFullLineSingleLineComment(line) {
		return "", true
	}
	return "", false
}

func maskCodeOnlyBlockComment(line string, j int, commentState *helper.CommentState, out []byte) int {
	out[j] = ' '
	next := helper.HandleBlockComment(line, j, commentState)
	blankBytes(out, j+1, next)
	return next
}

func maskCodeOnlyUnquoted(line string, j int, commentState *helper.CommentState, out []byte) (int, bool, bool) {
	if line[j] == '#' || (j+1 < len(line) && line[j] == '/' && line[j+1] == '/') {
		blankBytes(out, j, len(out))
		return j, true, true
	}
	if next := helper.HandleBlockComment(line, j, commentState); next != j {
		blankBytes(out, j, next)
		return next, false, true
	}
	if next := helper.HandleHeredocStart(line, j, commentState); next != j {
		blankBytes(out, j, len(out))
		return j, true, true
	}
	return j, false, false
}

func maskCodeOnlyQuotedOrAdvance(line string, j int, quoteState *helper.QuoteState, out []byte) int {
	if quoteState.InSingle || quoteState.InDouble {
		out[j] = ' '
	}
	if next := helper.HandleQuotes(line, j, quoteState); next != j {
		blankBytes(out, j, next)
		return next
	}
	return j + 1
}

func blankBytes(out []byte, start int, end int) {
	for i := start; i < end && i < len(out); i++ {
		out[i] = ' '
	}
}

func updateBraceState(line string, braceDepth int, inClass bool) (int, bool) {
	if line == "{" {
		braceDepth++
		return braceDepth, inClass
	}
	if line == "}" {
		braceDepth--
		if braceDepth <= 0 {
			return braceDepth, false
		}
		return braceDepth, inClass
	}
	return braceDepth, inClass
}

func isMethodDeclaration(line string) bool {
	idx := helper.IndexOfWord(line, "function")
	if idx == -1 {
		return false
	}
	// `$function` — the word "function" is preceded by `$`, making it a
	// variable name, not the keyword.
	if idx > 0 && line[idx-1] == '$' {
		return false
	}
	n := idx + len("function")
	for n < len(line) && (line[n] == ' ' || line[n] == '\t') {
		n++
	}
	if n < len(line) && line[n] == '(' {
		return false
	}
	return true
}

func hasVisibility(line string) bool {
	return helper.HasWord(line, "public") || helper.HasWord(line, "protected") || helper.HasWord(line, "private")
}

func init() {
	RegisterRule(methodVisibilityDeclaredCode, func(filename string, content []byte, _ []ast.Node) []StyleIssue {
		lines := SplitLinesCached(content)
		checker := &MethodVisibilityDeclaredChecker{}
		return checker.CheckIssues(lines, filename)
	})
}
