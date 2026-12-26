package style

import (
	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/style/helper"
	"regexp"
	"strings"
	"unsafe"
)

const controlStructureSpacingCode = "PSR12.ControlStructures.ControlStructureSpacing"

// ControlStructureSpacingChecker enforces PSR12 control structure spacing rules:
// - Single space after control structure keywords (if, for, while, etc.)
// - No space between function name and opening parenthesis
// - Single space before opening brace of control structures
type ControlStructureSpacingChecker struct {
	controlKeywords []string
	nonCallKeywords map[string]struct{}
}

type stringState struct {
	inSingle     bool
	inDouble     bool
	heredocLabel string
}

var defaultControlStructureSpacingChecker = NewControlStructureSpacingChecker()

// NewControlStructureSpacingChecker creates a new checker with proper initialization
func NewControlStructureSpacingChecker() *ControlStructureSpacingChecker {
	keywords := []string{"if", "else", "elseif", "for", "foreach", "while", "do", "switch", "try", "catch", "finally"}
	nonCallKeywords := map[string]struct{}{
		"array":        {},
		"class":        {},
		"clone":        {},
		"die":          {},
		"echo":         {},
		"empty":        {},
		"eval":         {},
		"exit":         {},
		"fn":           {},
		"function":     {},
		"include":      {},
		"include_once": {},
		"isset":        {},
		"list":         {},
		"match":        {},
		"new":          {},
		"print":        {},
		"require":      {},
		"require_once": {},
		"return":       {},
		"unset":        {},
		"use":          {},
	}
	return &ControlStructureSpacingChecker{controlKeywords: keywords, nonCallKeywords: nonCallKeywords}
}

func (c *ControlStructureSpacingChecker) isNonCallKeyword(name string) bool {
	_, ok := c.nonCallKeywords[name]
	return ok
}

// CheckIssues analyzes the code for control structure spacing violations.
func (c *ControlStructureSpacingChecker) CheckIssues(lines []string, filename string) []StyleIssue {
	var issues []StyleIssue
	commentState := &helper.CommentState{}
	state := stringState{}
	var scratch []byte

	for i, line := range lines {
		masked, nextState := maskControlStructureNonCodeInto(line, commentState, state, &scratch)
		trimmed := strings.TrimSpace(masked)
		state = nextState

		if len(trimmed) == 0 {
			continue
		}

		issues = append(issues, c.checkControlKeywordSpacing(masked, filename, i+1)...)
		issues = append(issues, c.checkFunctionCallSpacing(masked, filename, i+1)...)
		issues = append(issues, c.checkBraceSpacing(masked, filename, i+1)...)
	}

	return issues
}

func maskControlStructureNonCode(line string, commentState *helper.CommentState, state stringState) (string, stringState) {
	var scratch []byte
	res, nextState := maskControlStructureNonCodeInto(line, commentState, state, &scratch)
	if len(scratch) > 0 && len(res) > 0 && unsafe.StringData(res) == unsafe.SliceData(scratch) {
		return string(scratch), nextState
	}
	return res, nextState
}

// maskControlStructureNonCodeInto returns a transient view backed by *scratch
// when masking is needed; callers must not retain the returned string past the
// next call.
func maskControlStructureNonCodeInto(line string, commentState *helper.CommentState, state stringState, scratch *[]byte) (string, stringState) {
	if fast, nextState, ok := fastMaskControlStructureLine(line, commentState, state); ok {
		return fast, nextState
	}

	masked := append((*scratch)[:0], line...)

	for i := 0; i < len(masked); {
		if commentState.InBlockComment {
			i = maskControlBlockCommentStep(line, i, commentState, masked)
			continue
		}
		if !state.inSingle && !state.inDouble {
			next, stop, handled := maskControlUnquotedStep(line, i, commentState, &state, masked)
			if stop {
				break
			}
			if handled {
				i = next
				continue
			}
		}
		if next, handled := maskControlQuoteStep(line, i, &state, masked); handled {
			i = next
			continue
		}
		i++
	}

	*scratch = masked
	if len(masked) == 0 {
		return "", state
	}
	return unsafe.String(unsafe.SliceData(masked), len(masked)), state
}

func fastMaskControlStructureLine(line string, commentState *helper.CommentState, state stringState) (string, stringState, bool) {
	if state.heredocLabel != "" {
		if isHeredocTerminatorLine(line, state.heredocLabel) {
			state.heredocLabel = ""
		}
		return "", state, true
	}
	if commentState.InBlockComment {
		if !strings.Contains(line, "*/") {
			return "", state, true
		}
		return "", state, false
	}
	if state.inSingle || state.inDouble {
		return "", state, false
	}
	if strings.IndexAny(line, "'\"/#<") < 0 {
		return line, state, true
	}
	if isFullLineSingleLineComment(line) {
		return "", state, true
	}
	return "", state, false
}

func isFullLineSingleLineComment(line string) bool {
	k := 0
	for k < len(line) && (line[k] == ' ' || line[k] == '\t') {
		k++
	}
	if k >= len(line) {
		return false
	}
	return line[k] == '#' || (k+1 < len(line) && line[k] == '/' && line[k+1] == '/')
}

func maskControlBlockCommentStep(line string, i int, commentState *helper.CommentState, masked []byte) int {
	masked[i] = ' '
	if i+1 < len(masked) {
		masked[i+1] = ' '
	}
	j := helper.HandleBlockComment(line, i, commentState)
	if j == i {
		return i + 1
	}
	blankBytes(masked, i, j)
	return j
}

func maskControlUnquotedStep(line string, i int, commentState *helper.CommentState, state *stringState, masked []byte) (int, bool, bool) {
	if label, ok := heredocStartAt(line, i); ok {
		blankBytes(masked, i, len(masked))
		state.heredocLabel = label
		return i, true, true
	}
	if line[i] == '#' || (i+1 < len(masked) && line[i] == '/' && line[i+1] == '/') {
		blankBytes(masked, i, len(masked))
		return i, true, true
	}
	if i+1 < len(masked) && line[i] == '/' && line[i+1] == '*' {
		j := helper.HandleBlockComment(line, i, commentState)
		blankBytes(masked, i, j)
		return j, false, true
	}
	return i, false, false
}

func maskControlQuoteStep(line string, i int, state *stringState, masked []byte) (int, bool) {
	if !state.inDouble && line[i] == '\'' {
		state.inSingle = !state.inSingle
		masked[i] = ' '
		return i + 1, true
	}
	if !state.inSingle && line[i] == '"' {
		state.inDouble = !state.inDouble
		masked[i] = ' '
		return i + 1, true
	}
	if !state.inSingle && !state.inDouble {
		return i, false
	}
	if line[i] == '\\' {
		masked[i] = ' '
		if i+1 < len(masked) {
			masked[i+1] = ' '
		}
		return i + 2, true
	}
	masked[i] = ' '
	return i + 1, true
}

// checkControlKeywordSpacing ensures single space after control keywords.
func (c *ControlStructureSpacingChecker) checkControlKeywordSpacing(line, filename string, lineNum int) []StyleIssue {
	var issues []StyleIssue

	hasLetter := false
	for i := 0; i < len(line); i++ {
		if (line[i] >= 'a' && line[i] <= 'z') || (line[i] >= 'A' && line[i] <= 'Z') {
			hasLetter = true
			break
		}
	}
	if !hasLetter {
		return issues
	}

	for i := 0; i < len(line); i++ {
		ch := line[i]
		if !(ch == '_' || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')) {
			continue
		}
		start := i
		for i < len(line) && (line[i] == '_' || (line[i] >= 'a' && line[i] <= 'z') || (line[i] >= 'A' && line[i] <= 'Z') || (line[i] >= '0' && line[i] <= '9')) {
			i++
		}
		end := i
		keyword := line[start:end]

		if start > 0 && (isAlphaNumeric(line[start-1]) || line[start-1] == '_' || isMemberAccessPrefix(line, start-1)) {
			continue
		}
		if end < len(line) && (isAlphaNumeric(line[end]) || line[end] == '_') {
			continue
		}

		isKw := false
		for _, kw := range c.controlKeywords {
			if keyword == kw {
				isKw = true
				break
			}
		}
		if !isKw {
			continue
		}
		if !isControlKeywordUsage(line, start, end, keyword) {
			continue
		}

		if end < len(line) {
			nextChar := line[end]

			if nextChar == '=' {
				continue
			}

			if keyword == "else" {
				if end+2 <= len(line) && line[end:end+2] == "if" {
					continue
				}
				if nextChar == '{' {
					issues = append(issues, StyleIssue{Filename: filename, Line: lineNum, Column: end + 1, EndLine: lineNum, EndColumn: end + 1, Type: Error, Fixable: true, Message: "Expected single space after '" + keyword + "' keyword", Code: controlStructureSpacingCode})
					continue
				}
			}

			if nextChar == '(' {
				issues = append(issues, StyleIssue{Filename: filename, Line: lineNum, Column: end + 1, EndLine: lineNum, EndColumn: end + 1, Type: Error, Fixable: true, Message: "Expected single space after '" + keyword + "' keyword", Code: controlStructureSpacingCode})
			} else if nextChar != ' ' && nextChar != '\t' {
				if keyword != "else" || nextChar != '{' {
					issues = append(issues, StyleIssue{Filename: filename, Line: lineNum, Column: end + 1, EndLine: lineNum, EndColumn: end + 1, Type: Error, Fixable: true, Message: "Expected single space after '" + keyword + "' keyword", Code: controlStructureSpacingCode})
				}
			} else {
				spaceCount := 0
				for j := end; j < len(line) && (line[j] == ' ' || line[j] == '\t'); j++ {
					spaceCount++
				}
				if spaceCount > 1 {
					issues = append(issues, StyleIssue{Filename: filename, Line: lineNum, Column: end + 1, EndLine: lineNum, EndColumn: end + spaceCount + 1, Type: Error, Fixable: true, Message: "Expected single space after '" + keyword + "' keyword, found multiple spaces", Code: controlStructureSpacingCode})
				}
			}
		}
	}

	return issues
}

func heredocStartAt(line string, pos int) (string, bool) {
	if pos+3 > len(line) || line[pos:pos+3] != "<<<" {
		return "", false
	}

	marker := strings.TrimSpace(line[pos+3:])
	if marker == "" {
		return "", false
	}

	if marker[0] == '\'' || marker[0] == '"' {
		quote := marker[0]
		end := strings.IndexByte(marker[1:], quote)
		if end < 0 {
			return "", false
		}
		label := marker[1 : 1+end]
		if label == "" {
			return "", false
		}
		return label, true
	}

	end := 0
	for end < len(marker) {
		ch := marker[end]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' {
			end++
			continue
		}
		break
	}
	if end == 0 {
		return "", false
	}
	return marker[:end], true
}

func isHeredocTerminatorLine(line, label string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return false
	}
	if !strings.HasPrefix(trimmed, label) {
		return false
	}
	if len(trimmed) == len(label) {
		return true
	}
	next := trimmed[len(label)]
	return next == ';' || next == ',' || next == ')' || next == ']' || next == '}'
}

// checkFunctionCallSpacing ensures no space between function name and parenthesis.
func (c *ControlStructureSpacingChecker) checkFunctionCallSpacing(line, filename string, lineNum int) []StyleIssue {
	var issues []StyleIssue

	for i := 0; i < len(line); i++ {
		ch := line[i]
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_') {
			continue
		}
		start := i
		for i < len(line) && ((line[i] >= 'a' && line[i] <= 'z') || (line[i] >= 'A' && line[i] <= 'Z') || (line[i] >= '0' && line[i] <= '9') || line[i] == '_') {
			i++
		}
		end := i
		name := line[start:end]

		isControl := false
		for _, kw := range c.controlKeywords {
			if name == kw {
				isControl = true
				break
			}
		}
		if isControl {
			continue
		}
		if c.isNonCallKeyword(name) {
			continue
		}

		j := end
		spaces := 0
		for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
			spaces++
			j++
		}
		if spaces > 0 && j < len(line) && line[j] == '(' {
			issues = append(issues, StyleIssue{Filename: filename, Line: lineNum, Column: end + 1, EndLine: lineNum, EndColumn: j + 1, Type: Error, Fixable: true, Message: "No space allowed between function name and opening parenthesis", Code: controlStructureSpacingCode})
		}
	}

	return issues
}

// checkBraceSpacing ensures single space before opening brace in control structures.
func (c *ControlStructureSpacingChecker) checkBraceSpacing(line, filename string, lineNum int) []StyleIssue {
	var issues []StyleIssue

	for i := 0; i < len(line)-1; i++ {
		if line[i] == ')' && i+1 < len(line) {
			nextChar := line[i+1]
			if nextChar == '{' {
				issues = append(issues, StyleIssue{
					Filename:  filename,
					Line:      lineNum,
					Column:    i + 2,
					EndLine:   lineNum,
					EndColumn: i + 2,
					Type:      Error,
					Fixable:   true,
					Message:   "Expected single space before opening brace",
					Code:      controlStructureSpacingCode,
				})
			} else if nextChar == ' ' || nextChar == '\t' {
				spaceCount := 0
				j := i + 1
				for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
					spaceCount++
					j++
				}
				if j < len(line) && line[j] == '{' && spaceCount != 1 {
					issues = append(issues, StyleIssue{
						Filename:  filename,
						Line:      lineNum,
						Column:    i + 2,
						EndLine:   lineNum,
						EndColumn: j + 1,
						Type:      Error,
						Fixable:   true,
						Message:   "Expected single space before opening brace, found multiple spaces",
						Code:      controlStructureSpacingCode,
					})
				}
			}
		}
	}

	return issues
}

func isAlphaNumeric(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func isIdentifierChar(c byte) bool {
	return isAlphaNumeric(c) || c == '_'
}

func previousIdentifier(line string, index int) string {
	for index >= 0 && (line[index] == ' ' || line[index] == '\t') {
		index--
	}
	if index < 0 || !isIdentifierChar(line[index]) {
		return ""
	}

	end := index + 1
	for index >= 0 && isIdentifierChar(line[index]) {
		index--
	}

	return line[index+1 : end]
}

func isMemberAccessPrefix(line string, index int) bool {
	if index < 0 || index >= len(line) {
		return false
	}

	if line[index] == '>' {
		return index > 0 && line[index-1] == '-'
	}

	if line[index] != ':' {
		return false
	}

	return index > 0 && line[index-1] == ':'
}

func isControlKeywordUsage(line string, start, end int, keyword string) bool {
	if start > 0 && isMemberAccessPrefix(line, start-1) {
		return false
	}

	prev := previousIdentifier(line, start-1)
	if prev == "function" || prev == "fn" {
		return false
	}

	if end >= len(line) {
		return false
	}

	nextChar := line[end]
	switch keyword {
	case "if", "elseif", "for", "foreach", "while", "switch", "catch":
		return nextChar == '(' || nextChar == ' ' || nextChar == '\t'
	case "else", "do", "try", "finally":
		return nextChar == '{' || nextChar == ' ' || nextChar == '\t'
	default:
		return true
	}
}

// FixControlStructureSpacing fixes control structure spacing issues.
func FixControlStructureSpacing(content string) string {
	lines := strings.Split(content, "\n")
	checker := NewControlStructureSpacingChecker()
	commentState := &helper.CommentState{}
	state := stringState{}

	for i, line := range lines {
		initialCommentState := *commentState
		initialState := state
		masked, nextState := maskControlStructureNonCode(line, commentState, state)
		state = nextState

		for _, keyword := range checker.controlKeywords {
			pattern := regexp.MustCompile(`\b` + keyword + `\(`)
			line = replaceMatchesOutsideMaskWithFilter(line, masked, pattern, keyword+" (", func(src string, matchStart int) bool {
				return isControlKeywordUsage(src, matchStart, matchStart+len(keyword), keyword)
			})

			pattern = regexp.MustCompile(`\b` + keyword + `\s{2,}`)
			line = replaceMatchesOutsideMaskWithFilter(line, masked, pattern, keyword+" ", func(src string, matchStart int) bool {
				return isControlKeywordUsage(src, matchStart, matchStart+len(keyword), keyword)
			})
		}
		masked = remaskControlStructureLine(line, &initialCommentState, initialState)

		line = fixFuncCallSpacingNoRegex(line, masked, checker.controlKeywords, checker.nonCallKeywords)
		masked = remaskControlStructureLine(line, &initialCommentState, initialState)

		line = replaceMatchesOutsideMask(line, masked, regexp.MustCompile(`\)\s*\{`), ") {")

		lines[i] = line
	}

	return strings.Join(lines, "\n")
}

func remaskControlStructureLine(line string, commentState *helper.CommentState, state stringState) string {
	if commentState == nil {
		masked, _ := maskControlStructureNonCode(line, &helper.CommentState{}, state)
		return masked
	}
	clone := *commentState
	masked, _ := maskControlStructureNonCode(line, &clone, state)
	return masked
}

func fixFuncCallSpacingNoRegex(line, masked string, controlKeywords []string, nonCallKeywords map[string]struct{}) string {
	var out strings.Builder
	for i := 0; i < len(line); {
		if i >= len(masked) {
			out.WriteString(line[i:])
			break
		}
		if masked[i] != line[i] {
			out.WriteByte(line[i])
			i++
			continue
		}
		if (line[i] >= 'a' && line[i] <= 'z') || (line[i] >= 'A' && line[i] <= 'Z') || line[i] == '_' {
			start := i
			for i < len(line) && i < len(masked) && masked[i] == line[i] && ((line[i] >= 'a' && line[i] <= 'z') || (line[i] >= 'A' && line[i] <= 'Z') || (line[i] >= '0' && line[i] <= '9') || line[i] == '_') {
				i++
			}
			name := line[start:i]
			out.WriteString(name)
			j := i
			spaceCount := 0
			for j < len(line) && j < len(masked) && masked[j] == line[j] && (line[j] == ' ' || line[j] == '\t') {
				spaceCount++
				j++
			}
			if j < len(line) && j < len(masked) && masked[j] == line[j] && line[j] == '(' {
				isControl := false
				for _, kw := range controlKeywords {
					if name == kw {
						isControl = true
						break
					}
				}
				if !isControl && spaceCount > 0 {
					if _, ok := nonCallKeywords[name]; ok {
						out.WriteByte(' ')
						out.WriteByte('(')
						i = j + 1
						continue
					}
					out.WriteByte('(')
					i = j + 1
					continue
				}
			}
			for k := 0; k < spaceCount; k++ {
				out.WriteByte(' ')
			}
			if j < len(line) {
				out.WriteByte(line[j])
				i = j + 1
			} else {
				i = j
			}
		} else {
			out.WriteByte(line[i])
			i++
		}
	}
	return out.String()
}

func replaceMatchesOutsideMask(line, masked string, pattern *regexp.Regexp, replacement string) string {
	return replaceMatchesOutsideMaskWithFilter(line, masked, pattern, replacement, nil)
}

func replaceMatchesOutsideMaskWithFilter(line, masked string, pattern *regexp.Regexp, replacement string, allow func(string, int) bool) string {
	matches := pattern.FindAllStringIndex(masked, -1)
	if len(matches) == 0 {
		return line
	}

	var out strings.Builder
	last := 0
	for _, match := range matches {
		start, end := match[0], match[1]
		if allow != nil && !allow(line, start) {
			continue
		}
		if start < last {
			start = last
		}
		if start > len(line) {
			break
		}
		if end > len(line) {
			end = len(line)
		}
		if start >= end {
			continue
		}
		out.WriteString(line[last:start])
		out.WriteString(replacement)
		last = end
	}
	if last < len(line) {
		out.WriteString(line[last:])
	}
	return out.String()
}

// ControlStructureSpacingFixer implements StyleFixer for autofix support.
type ControlStructureSpacingFixer struct{}

func (f ControlStructureSpacingFixer) Code() string { return controlStructureSpacingCode }
func (f ControlStructureSpacingFixer) Fix(content string) string {
	return FixControlStructureSpacing(content)
}

func init() {
	RegisterRule(controlStructureSpacingCode, func(filename string, content []byte, _ []ast.Node) []StyleIssue {
		lines := SplitLinesCached(content)
		return defaultControlStructureSpacingChecker.CheckIssues(lines, filename)
	})
	RegisterFixer(ControlStructureSpacingFixer{})
}
