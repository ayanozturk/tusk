package analyse

import (
	"reflect"
	"testing"

	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/phpstubs"
	"github.com/ayanozturk/tusk/syntax"
)

func TestBuildProjectIndexFromContributionsMatchesFullBuild(t *testing.T) {
	files := map[string]string{
		"/proj/stub.php": `<?php
namespace Stub;
class Base {
    public function baseMethod(): int { return 1; }
}
`,
		"/proj/a.php": `<?php
namespace App;
use Stub\Base;
const APP_CONST = 1;
function helper(int $x): string { return (string)$x; }
class Service extends Base {
    public const VERSION = '1.0';
    public string $name = 'svc';
    public function run(): void {}
}
`,
		"/proj/b.php": `<?php
namespace App;
class Service {
    public function run(): int { return 2; }
}
function helper(int $x): int { return $x; }
const APP_CONST = 2;
`,
		"/proj/data.php": `<?php
return ['a' => 1, 'b' => 2];
`,
	}

	parsed := make(map[string][]ast.Node, len(files))
	for name, src := range files {
		nodes, _ := syntax.ParseASTForIndex([]byte(src))
		parsed[name] = nodes
	}

	expected := BuildProjectIndexForVersion(parsed, phpstubs.DefaultPHPVersion)
	expected.DropRetainedTrees(func(filename string) bool {
		return filename != "/proj/stub.php"
	})

	retained := map[string][]ast.Node{"/proj/stub.php": parsed["/proj/stub.php"]}
	var contribs []*ProjectFileContribution
	for _, name := range []string{"/proj/b.php", "/proj/data.php", "/proj/a.php"} {
		contrib := ExtractProjectFileContribution(name, parsed[name])
		if name == "/proj/data.php" && contrib != nil {
			t.Fatalf("expected nil contribution for pure data file %s", name)
		}
		if contrib != nil {
			contribs = append(contribs, contrib)
		}
	}

	actual := BuildProjectIndexFromContributions(phpstubs.DefaultPHPVersion, retained, contribs)

	if !reflect.DeepEqual(actual.Classes, expected.Classes) {
		t.Fatalf("Classes mismatch:\nactual:   %+v\nexpected: %+v", actual.Classes, expected.Classes)
	}
	if !reflect.DeepEqual(actual.Methods, expected.Methods) {
		t.Fatalf("Methods mismatch:\nactual:   %+v\nexpected: %+v", actual.Methods, expected.Methods)
	}
	if !reflect.DeepEqual(actual.Properties, expected.Properties) {
		t.Fatalf("Properties mismatch:\nactual:   %+v\nexpected: %+v", actual.Properties, expected.Properties)
	}
	if !reflect.DeepEqual(actual.ClassConsts, expected.ClassConsts) {
		t.Fatalf("ClassConsts mismatch:\nactual:   %+v\nexpected: %+v", actual.ClassConsts, expected.ClassConsts)
	}
	if !reflect.DeepEqual(actual.Functions, expected.Functions) {
		t.Fatalf("Functions mismatch:\nactual:   %+v\nexpected: %+v", actual.Functions, expected.Functions)
	}
	if !reflect.DeepEqual(actual.Constants, expected.Constants) {
		t.Fatalf("Constants mismatch")
	}
	if !reflect.DeepEqual(actual.Duplicates, expected.Duplicates) {
		t.Fatalf("Duplicates mismatch:\nactual:   %+v\nexpected: %+v", actual.Duplicates, expected.Duplicates)
	}
	if !reflect.DeepEqual(actual.collidingDefinitions, expected.collidingDefinitions) {
		t.Fatalf("collidingDefinitions mismatch:\nactual:   %+v\nexpected: %+v", actual.collidingDefinitions, expected.collidingDefinitions)
	}
	if !reflect.DeepEqual(actual.methodsDeclared, expected.methodsDeclared) {
		t.Fatalf("methodsDeclared mismatch")
	}
	if !reflect.DeepEqual(actual.classLineages, expected.classLineages) {
		t.Fatalf("classLineages mismatch")
	}
	if len(actual.sourceFiles) != 1 {
		t.Fatalf("expected only retained stub in sourceFiles, got %d", len(actual.sourceFiles))
	}
}
