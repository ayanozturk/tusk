package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func connect(t *testing.T, w workspace) *mcp.ClientSession {
	t.Helper()
	a, b := mcp.NewInMemoryTransports()
	ss, err := server(w).Connect(t.Context(), a, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := c.Connect(t.Context(), b, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func call(t *testing.T, c *mcp.ClientSession, name string, args map[string]any, out any) {
	t.Helper()
	result, err := c.CallTool(t.Context(), &mcp.CallToolParams{Name: "tusk_" + name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	if out == nil {
		if !result.IsError {
			t.Fatal("expected tool error")
		}
		return
	}
	if result.IsError || result.StructuredContent == nil || len(result.Content) == 0 {
		t.Fatalf("unexpected response: %+v", result)
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, out); err != nil {
		t.Fatal(err)
	}
}

func assertToolDiscovery(t *testing.T, c *mcp.ClientSession) {
	t.Helper()
	tools, err := c.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 7 {
		t.Fatalf("tools: %v", tools.Tools)
	}
	for _, tool := range tools.Tools {
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint || tool.InputSchema == nil || tool.OutputSchema == nil {
			t.Fatalf("bad discovery: %+v", tool)
		}
	}
}

func assertProtocolDiagnostics(t *testing.T, src string, issues list[finding]) {
	t.Helper()
	var analysis, style bool
	for _, issue := range issues.Items {
		if issue.Code == "Level1.Variables" && src[issue.Start:issue.End] == "$unknown" {
			analysis = true
		}
		if issue.Source == "style" {
			style = true
		}
	}
	if !analysis || !style {
		t.Fatalf("%+v", issues)
	}
}

func TestProtocol(t *testing.T) {
	c := connect(t, workspace{})
	assertToolDiscovery(t, c)
	src := "<?php\nnamespace App; class Sample { public function test(int $x): int {return $unknown;} }"
	var syms list[symbol]
	call(t, c, "symbols", map[string]any{"source": src, "query": "TEST"}, &syms)
	if len(syms.Items) != 1 || syms.Items[0].Kind != "MethodDecl" || syms.Items[0].Container != "Sample" || syms.Items[0].Line != 2 {
		t.Fatalf("%+v", syms)
	}
	var info functionInfo
	call(t, c, "function", map[string]any{"source": src, "offset": syms.Items[0].Start}, &info)
	if info.Name != "test" || info.Source != "" || info.Statements != 1 || len(info.Parameters) != 1 || info.Parameters[0] != "x" {
		t.Fatalf("%+v", info)
	}
	var issues list[finding]
	call(t, c, "diagnostics", map[string]any{"source": src, "style": true, "level": 10}, &issues)
	assertProtocolDiagnostics(t, src, issues)
	var codes list[rule]
	call(t, c, "rules", map[string]any{"query": "level1.variables", "limit": 1}, &codes)
	if len(codes.Items) != 1 || codes.Items[0].Code != "Level1.Variables" {
		t.Fatalf("%+v", codes)
	}
	call(t, c, "symbols", map[string]any{"path": "a.php"}, nil)
	call(t, c, "diagnostics", map[string]any{"source": src, "level": 11}, nil)
	call(t, c, "symbols", map[string]any{"source": src, "path": "a.php"}, nil)
	call(t, c, "function", map[string]any{"source": src, "offset": -1}, nil)
}

func TestFilePreview(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "input.php")
	src := "<?php function f(){ return 'é'; }"
	if err := os.WriteFile(file, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	c := connect(t, workspace{root: root})
	var result previewResult
	call(t, c, "preview_edit", map[string]any{"path": "input.php", "start": len(src) - 1, "end": len(src), "replacement": ""}, &result)
	if result.Before.Total != 0 || result.After.Total != 1 || result.After.Items[0].Code != "Parser.Syntax" {
		t.Fatalf("%+v", result)
	}
	b, err := os.ReadFile(file)
	if err != nil || string(b) != src {
		t.Fatal("file changed")
	}
	call(t, c, "preview_edit", map[string]any{"path": "input.php", "start": strings.Index(src, "é") + 1, "end": len(src), "replacement": ""}, nil)
	for _, path := range []string{"../input.php", file, "input.txt", "absent.php"} {
		call(t, c, "symbols", map[string]any{"path": path}, nil)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "a.php"), b, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err == nil {
		call(t, c, "symbols", map[string]any{"path": "link/a.php"}, nil)
	}
}

func TestBoundsAndPagination(t *testing.T) {
	c := connect(t, workspace{})
	var result list[symbol]
	src := "<?php function a(){} function b(){}"
	call(t, c, "symbols", map[string]any{"source": src, "limit": 1, "skip": 1}, &result)
	if result.Total != 2 || len(result.Items) != 1 || result.Items[0].Name != "b" {
		t.Fatal(result)
	}
	call(t, c, "symbols", map[string]any{"source": src, "skip": 2}, &result)
	if result.Total != 2 || len(result.Items) != 0 {
		t.Fatal(result)
	}
	call(t, c, "symbols", map[string]any{"source": src, "limit": 101}, nil)
	call(t, c, "symbols", map[string]any{}, nil)
	huge := strings.Repeat("a", maxBytes+1)
	if _, err := (workspace{}).read(Input{Source: &huge}); err == nil {
		t.Fatal("accepted oversized input")
	}
	var issue list[finding]
	call(t, c, "diagnostics", map[string]any{"source": "<?php\nfunction f(){", "syntaxOnly": true}, &issue)
	if len(issue.Items) != 1 || issue.Items[0].Line != 2 || issue.Items[0].Column != 14 {
		t.Fatalf("unexpected position: %+v", issue)
	}
}
