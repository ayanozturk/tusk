package style

import (
	"io"
	"os"
	"testing"
)

func TestFunctionCallArgumentSpacingChecker(t *testing.T) {
	checker := &FunctionCallArgumentSpacingChecker{}
	filename := "test.php"
	cases := []struct {
		lines    []string
		expected int
		msg      string
	}{
		// OK: correct spacing
		{[]string{"foo(1, 2, 3);"}, 0, "correct spacing"},
		// Bad: multiple spaces after comma
		{[]string{"foo(1,  2, 3);"}, 1, "multiple spaces after comma"},
		// Bad: space before comma
		{[]string{"foo(1 ,2, 3);"}, 1, "space before comma"},
		// Bad: no space after comma
		{[]string{"foo(1,2, 3);"}, 1, "no space after comma"},
		// Bad: multiple errors
		{[]string{"foo( 1,2 ,  3 );"}, 1, "multiple errors in one call"},
		// OK: single argument
		{[]string{"foo($x);"}, 0, "single argument"},
		// OK: nested call
		{[]string{"foo(bar(1, 2), 3);"}, 0, "nested call with correct spacing"},
		// OK: commas inside strings are not argument separators
		{[]string{"foo('a,b', $x);"}, 0, "string literal comma ignored"},
		// OK: regex patterns containing commas should not trigger spacing issues
		{[]string{`preg_match('/^[A-Z0-9\\-,_]+$/i', $_COOKIE[$this->session->getName()]);`}, 0, "preg_match pattern comma ignored"},
		// OK: complex method call with array argument and strings
		{[]string{"$result = $repo->findFiltered('user-1', 'type-1', ['ADD', 'SUBTRACT'], $from, $to, 1, 25);"}, 0, "complex method call with array"},
		// OK: instantiation and assertSame
		{[]string{"$expected = [new \\stdClass()];", "$this->assertSame($expected, $result);"}, 0, "instantiation and assertion"},
		// OK: string argument containing parentheses
		{[]string{"$repo->findFiltered('user (1)', 'type (2)', $from, $to);"}, 0, "strings with parentheses"},
		// OK: control structures and declarations should not be treated as function calls
		{[]string{"if ($a, $b) {}", "for ($i = 0, $j = 0; $i < 10; $i++) {}", "function ($a, $b) {}", "fn($a, $b) => $a + $b;"}, 0, "control structures and declarations ignored"},
		// OK: inline comment should be ignored
		{[]string{"$x = foo(1, 2); // bar(1,2)"}, 0, "inline comment ignored"},
		// OK: hash comment should be ignored
		{[]string{"$x = foo(1, 2); # bar(1,2)"}, 0, "hash comment ignored"},
		// OK: block comment should be ignored
		{[]string{"/* foo(1,2) */ bar(1, 2);"}, 0, "inline block comment ignored"},
		// OK: unclosed block comment should be ignored
		{[]string{"bar(1, 2); /* foo(1,2)"}, 0, "unclosed block comment ignored"},
		// OK: backtick string should be ignored
		{[]string{"$out = `cmd(1,2)`;"}, 0, "backtick string ignored"},
		// Bad: violation after inline block comment
		{[]string{"/* foo(1,2) */ bar(1,2);"}, 1, "violation after block comment"},
		// Bad: violation in findFiltered
		{[]string{"$result = $repo->findFiltered('user-1', 'type-1', ['ADD', 'SUBTRACT'], $from, $to, 1,25);"}, 1, "missing space after comma in 1,25"},
	}

	for _, tc := range cases {
		issues := checker.CheckIssues(tc.lines, filename)
		if len(issues) != tc.expected {
			t.Errorf("%s: expected %d issues, got %d: %+v", tc.msg, tc.expected, len(issues), issues)
		}
	}
}

func TestFunctionCallArgumentSpacingFixer(t *testing.T) {
	fixer := FunctionCallArgumentSpacingFixer{}
	cases := []struct {
		input    string
		expected string
		msg      string
	}{
		// No change needed
		{"foo(1, 2, 3);", "foo(1, 2, 3);", "already correct"},
		// Multiple spaces after comma
		{"foo(1,  2, 3);", "foo(1, 2, 3);", "multiple spaces after comma"},
		// Space before comma
		{"foo(1 ,2, 3);", "foo(1, 2, 3);", "space before comma"},
		// No space after comma
		{"foo(1,2, 3);", "foo(1, 2, 3);", "no space after comma"},
		// Multiple errors
		{"foo( 1,2 ,  3 );", "foo( 1, 2, 3 );", "multiple errors in one call"},
		// Nested call
		{"foo(bar(1,2),3);", "foo(bar(1, 2), 3);", "nested call"},
		// String commas should not be treated as argument separators
		{"foo('a,b', $x);", "foo('a,b', $x);", "string literal comma unchanged"},
		// Regex patterns containing commas should not be reformatted
		{`preg_match('/^[A-Z0-9\\-,_]+$/i', $_COOKIE[$this->session->getName()]);`, `preg_match('/^[A-Z0-9\\-,_]+$/i', $_COOKIE[$this->session->getName()]);`, "preg_match pattern unchanged"},
		// Docblock example should not be touched
		{" *  {{ \"one,two,three,four,five\"|split(',', 3) }}", " *  {{ \"one,two,three,four,five\"|split(',', 3) }}", "docblock example unchanged"},
		// Block comments must be preserved verbatim while fixing following code
		{"/* foo(1,2) */ bar(1,2);", "/* foo(1,2) */ bar(1, 2);", "inline block comment preserved"},
		// Unclosed block comments must not be mutated
		{"bar(1,2); /* foo(1,2)", "bar(1, 2); /* foo(1,2)", "unclosed block comment preserved"},
		// Inline // and # comments must be preserved
		{"bar(1,2); // foo(1,2)", "bar(1, 2); // foo(1,2)", "slash comment preserved"},
		{"bar(1,2); # foo(1,2)", "bar(1, 2); # foo(1,2)", "hash comment preserved"},
		// Backtick and escaped double-quoted strings must be preserved
		{"$out = `cmd(1,2)`; foo(\"a\\\",b\",1,2);", "$out = `cmd(1,2)`; foo(\"a\\\",b\", 1, 2);", "backtick and escaped double quotes preserved"},
	}
	for _, tc := range cases {
		output := fixer.Fix(tc.input)
		if output != tc.expected {
			t.Errorf("%s: expected '%s', got '%s'", tc.msg, tc.expected, output)
		}
	}
}

func TestFunctionCallArgumentSpacingFixerDoesNotWriteDebugOutput(t *testing.T) {
	fixer := FunctionCallArgumentSpacingFixer{}
	var output string
	stderr := captureStderr(t, func() {
		output = fixer.Fix("foo(1,2,  3);")
	})

	if output != "foo(1, 2, 3);" {
		t.Fatalf("expected fixed output, got %q", output)
	}
	if stderr != "" {
		t.Fatalf("expected fixer to be silent on stderr, got %q", stderr)
	}
}

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()

	oldStderr := os.Stderr
	readPipe, writePipe, err := os.Pipe()
	if err != nil {
		t.Fatalf("failed to create stderr pipe: %v", err)
	}
	os.Stderr = writePipe
	defer func() {
		os.Stderr = oldStderr
	}()

	fn()

	if err := writePipe.Close(); err != nil {
		t.Fatalf("failed to close stderr pipe: %v", err)
	}

	output, err := io.ReadAll(readPipe)
	if err != nil {
		t.Fatalf("failed to read stderr pipe: %v", err)
	}
	if err := readPipe.Close(); err != nil {
		t.Fatalf("failed to close stderr read pipe: %v", err)
	}

	return string(output)
}
