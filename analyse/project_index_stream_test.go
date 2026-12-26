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

	assertProjectIndexFieldEqual(t, "Classes", actual.Classes, expected.Classes)
	assertProjectIndexFieldEqual(t, "Methods", actual.Methods, expected.Methods)
	assertProjectIndexFieldEqual(t, "Properties", actual.Properties, expected.Properties)
	assertProjectIndexFieldEqual(t, "ClassConsts", actual.ClassConsts, expected.ClassConsts)
	assertProjectIndexFieldEqual(t, "Functions", actual.Functions, expected.Functions)
	assertProjectIndexFieldEqual(t, "Constants", actual.Constants, expected.Constants)
	assertProjectIndexFieldEqual(t, "Duplicates", actual.Duplicates, expected.Duplicates)
	assertProjectIndexFieldEqual(t, "collidingDefinitions", actual.collidingDefinitions, expected.collidingDefinitions)
	assertProjectIndexFieldEqual(t, "methodsDeclared", actual.methodsDeclared, expected.methodsDeclared)
	assertProjectIndexFieldEqual(t, "classLineages", actual.classLineages, expected.classLineages)
	if len(actual.sourceFiles) != 1 {
		t.Fatalf("expected only retained stub in sourceFiles, got %d", len(actual.sourceFiles))
	}
}

func assertProjectIndexFieldEqual(t *testing.T, name string, actual, expected any) {
	t.Helper()
	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf("%s mismatch:\nactual:   %+v\nexpected: %+v", name, actual, expected)
	}
}
