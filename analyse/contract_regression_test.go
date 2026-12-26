package analyse

import (
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/ast"
)

func TestNativeMethodContracts(t *testing.T) {
	files := map[string]string{
		"contract.php": `<?php namespace Lib;
 class Animal {}
 class Dog extends Animal {}
 interface Sink {
 /** @param Dog $pet */
 public function accept(Animal $pet): void;
 public function nullable(string $text = null): void;
 public function flags(true $ok): void;
 public function values(array $items): void;
 }
 `,
		"impl.php": `<?php namespace Clients;
 use Lib\Animal as Pet;
 use Lib\Dog as Puppy;
 class Good implements \Lib\Sink {
 /** @param Puppy $pet */
 public function accept(Pet $pet): void {}
 public function nullable(?string $text = null): void {}
 public function flags(bool $ok): void {}
 public function values(iterable $items): void {}
 }
 class Bad extends Good implements \Lib\Sink {
 public function accept(\Lib\Dog $pet): void {}
 }
 `,
	}
	issues := runLevel0OnFiles(t, files)
	var found int
	for _, i := range issues {
		if i.Code != level0ClassModelCode {
			continue
		}
		if !strings.Contains(i.Message, "Bad::accept() narrows") || i.Filename != "impl.php" || i.Line != 12 {
			t.Errorf("unexpected contract issue %+v", i)
		}
		found++
	}
	if found != 1 {
		t.Fatalf("expected one narrower method: %+v", issues)
	}
}

func TestRuleRegistrationDuringDispatch(t *testing.T) {
	defer restoreAnalysisRuleRegistry(t)
	ClearAnalysisRules()
	calls := 0
	RegisterAnalysisRule("first", func(string, []ast.Node) []AnalysisIssue {
		RegisterAnalysisRule("later", func(string, []ast.Node) []AnalysisIssue { calls++; return nil })
		return nil
	})
	RunAnalysisRules("a.php", nil)
	if calls != 0 {
		t.Fatal("registration changed an in-flight dispatch")
	}
	RunAnalysisRules("a.php", nil)
	if calls != 1 {
		t.Fatal("next dispatch missed registration")
	}
}

func TestBuiltinIndexIsolation(t *testing.T) {
	a, b := NewProjectIndex(), NewProjectIndex()
	for name, fn := range a.Functions {
		if len(fn.Params) == 0 {
			continue
		}
		fn.Params[0].Name = "mutated"
		if b.Functions[name].Params[0].Name == "mutated" {
			t.Fatal("shared function parameters")
		}
		break
	}
	for owner, methods := range a.Methods {
		for name, m := range methods {
			if len(m.Params) == 0 {
				continue
			}
			m.Params[0].Name = "mutated"
			delete(methods, name)
			if other, ok := b.Methods[owner][name]; !ok || other.Params[0].Name == "mutated" {
				t.Fatal("shared method storage")
			}
			return
		}
	}
	t.Fatal("missing builtins")
}

func TestVariadicMethodContractPositions(t *testing.T) {
	files := map[string]string{"tail.php": `<?php
interface Writer {
    public function write(int $first, int &$second, string $last): void;
}
class BadWriter implements Writer {
    public function write(int ...$items): void {}
}
class GoodWriter implements Writer {
    public function write(int|string ...$items): void {}
}`}
	var found int
	for _, issue := range runLevel0OnFiles(t, files) {
		if issue.Code != level0ClassModelCode {
			continue
		}
		if issue.Line != 6 || !strings.Contains(issue.Message, "Parameter 3 of method BadWriter::write() narrows") {
			t.Errorf("unexpected issue: %+v", issue)
		}
		found++
	}
	if found != 1 {
		t.Fatalf("got %d contract issues, want 1", found)
	}
}
