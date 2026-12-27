package ast

import (
	"slices"
	"testing"
)

func TestParsePHPDoc(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected PHPDocNode
	}{
		{
			name: "Simple PHPDoc with param and return",
			input: `/**
 * This is a test function
 * @param string $name The name parameter
 * @return int The return value
 */`,
			expected: PHPDocNode{
				Description: "This is a test function",
				Params: []PHPDocParam{
					{Name: "name", Type: "string", Description: "The name parameter"},
				},
				ReturnType: "int",
			},
		},
		{
			name: "PHPDoc with multiple params",
			input: `/**
 * Test function with multiple parameters
 * @param string $first First parameter
 * @param int $second Second parameter
 * @return bool
 */`,
			expected: PHPDocNode{
				Description: "Test function with multiple parameters",
				Params: []PHPDocParam{
					{Name: "first", Type: "string", Description: "First parameter"},
					{Name: "second", Type: "int", Description: "Second parameter"},
				},
				ReturnType: "bool",
			},
		},
		{
			name: "@var tag",
			input: `/**
 * @var string This is a string variable
 */`,
			expected: PHPDocNode{
				VarType: "string",
			},
		},
		{
			name:     "Empty PHPDoc",
			input:    `/** */`,
			expected: PHPDocNode{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ParsePHPDoc(tt.input)

			if result.Description != tt.expected.Description {
				t.Errorf("Description: got %q, want %q", result.Description, tt.expected.Description)
			}

			if result.ReturnType != tt.expected.ReturnType {
				t.Errorf("ReturnType: got %q, want %q", result.ReturnType, tt.expected.ReturnType)
			}

			if result.VarType != tt.expected.VarType {
				t.Errorf("VarType: got %q, want %q", result.VarType, tt.expected.VarType)
			}

			if len(result.Params) != len(tt.expected.Params) {
				t.Errorf("Params length: got %d, want %d", len(result.Params), len(tt.expected.Params))
			}

			for i, expectedParam := range tt.expected.Params {
				if i >= len(result.Params) {
					t.Errorf("Missing param at index %d", i)
					continue
				}
				actualParam := result.Params[i]
				if actualParam.Name != expectedParam.Name {
					t.Errorf("Param[%d].Name: got %q, want %q", i, actualParam.Name, expectedParam.Name)
				}
				if actualParam.Type != expectedParam.Type {
					t.Errorf("Param[%d].Type: got %q, want %q", i, actualParam.Type, expectedParam.Type)
				}
				if actualParam.Description != expectedParam.Description {
					t.Errorf("Param[%d].Description: got %q, want %q", i, actualParam.Description, expectedParam.Description)
				}
			}
		})
	}
}

func TestParsePHPDocPreservesMultilineArrayShapeReturnSuffix(t *testing.T) {
	doc := ParsePHPDoc(`/**
 * @return array{
 *   label: string,
 *   nested: array<int, string>
 * }|null Payload when available
 */`)
	if doc.ReturnType != "array{ label: string, nested: array<int, string> }|null" {
		t.Fatalf("multiline return type = %q", doc.ReturnType)
	}
}

func TestExtractPHPDocFromComment(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		isPHPDoc bool
	}{
		{
			name:     "Valid PHPDoc",
			input:    "/** @return int */",
			isPHPDoc: true,
		},
		{
			name:     "Regular comment",
			input:    "// This is a comment",
			isPHPDoc: false,
		},
		{
			name:     "Block comment",
			input:    "/* This is a block comment */",
			isPHPDoc: false,
		},
		{
			name:     "PHPDoc without proper closing",
			input:    "/** @return int",
			isPHPDoc: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ExtractPHPDocFromComment(tt.input)
			if tt.isPHPDoc && result == nil {
				t.Error("Expected PHPDoc but got nil")
			}
			if !tt.isPHPDoc && result != nil {
				t.Error("Expected nil but got PHPDoc")
			}
		})
	}
}

func TestParsePHPDocVarName(t *testing.T) {
	doc := ParsePHPDoc(`/**
 * @var User $user
 */`)
	if doc.VarType != "User" {
		t.Fatalf("VarType = %q, want User", doc.VarType)
	}
	if doc.VarName != "user" {
		t.Fatalf("VarName = %q, want user", doc.VarName)
	}
}

func TestParsePHPDocPreservesWhitespaceInsideGenericTypes(t *testing.T) {
	doc := ParsePHPDoc(`/**
 * @param Map<string, Item> $items Items to process
 * @return Sequence<string, Item> Processed items
 * @var Bucket<int, Item>
 */`)

	if doc.ReturnType != "Sequence<string, Item>" {
		t.Fatalf("expected complete generic return type, got %q", doc.ReturnType)
	}
	if doc.VarType != "Bucket<int, Item>" {
		t.Fatalf("expected complete generic var type, got %q", doc.VarType)
	}
	if len(doc.Params) != 1 || doc.Params[0].Type != "Map<string, Item>" || doc.Params[0].Name != "items" {
		t.Fatalf("expected complete generic param type, got %#v", doc.Params)
	}
}

func TestParsePHPDocPreservesCallableParamReturnType(t *testing.T) {
	doc := ParsePHPDoc(`/**
 * @param callable(): A $factory Factory callback
 */`)

	if len(doc.Params) != 1 {
		t.Fatalf("expected one callable parameter, got %#v", doc.Params)
	}
	param := doc.Params[0]
	if param.Type != "callable(): A" {
		t.Fatalf("callable parameter type = %q, want %q", param.Type, "callable(): A")
	}
	if param.Name != "factory" || param.Description != "Factory callback" {
		t.Fatalf("unexpected callable parameter metadata: %#v", param)
	}
}

func TestParsePHPDocPreservesCallableReturnAndVarTypes(t *testing.T) {
	doc := ParsePHPDoc(`/**
 * @return callable(): Result Factory callback
 * @var callable(): Result
 */`)

	if doc.ReturnType != "callable(): Result" {
		t.Fatalf("callable return type = %q, want %q", doc.ReturnType, "callable(): Result")
	}
	if doc.VarType != "callable(): Result" {
		t.Fatalf("callable var type = %q, want %q", doc.VarType, "callable(): Result")
	}
}

func TestParsePHPDocPreservesArrayShapeCallableParamType(t *testing.T) {
	doc := ParsePHPDoc(`/**
 * @param array{service: callable(): ShapeService} $factories Factory map
 */`)

	if len(doc.Params) != 1 {
		t.Fatalf("expected one array-shape parameter, got %#v", doc.Params)
	}
	param := doc.Params[0]
	if param.Type != "array{service: callable(): ShapeService}" {
		t.Fatalf("array-shape parameter type = %q, want preserved shape", param.Type)
	}
	if param.Name != "factories" || param.Description != "Factory map" {
		t.Fatalf("unexpected array-shape parameter metadata: %#v", param)
	}
}

func TestParsePHPDocTypeAlias(t *testing.T) {
	doc := ParsePHPDoc(`/**
 * @phpstan-type ManagerSummaries list<ManagerTeamHealthSummary>
 * @psalm-type Names = list<string>
 */
`)
	if len(doc.TypeAliases) != 2 {
		t.Fatalf("expected 2 type aliases, got %#v", doc.TypeAliases)
	}
	if doc.TypeAliases[0].Name != "ManagerSummaries" || doc.TypeAliases[0].Type != "list<ManagerTeamHealthSummary>" {
		t.Fatalf("unexpected phpstan-type alias: %#v", doc.TypeAliases[0])
	}
	if doc.TypeAliases[1].Name != "Names" || doc.TypeAliases[1].Type != "list<string>" {
		t.Fatalf("unexpected psalm-type alias: %#v", doc.TypeAliases[1])
	}
}

func TestGetParamTypeFromPHPDoc(t *testing.T) {
	phpdoc := &PHPDocNode{
		Params: []PHPDocParam{
			{Name: "userId", Type: "int"},
			{Name: "name", Type: "string"},
		},
	}

	tests := []struct {
		paramName string
		expected  string
	}{
		{"userId", "int"},
		{"name", "string"},
		{"nonexistent", ""},
	}

	for _, tt := range tests {
		t.Run(tt.paramName, func(t *testing.T) {
			result := phpdoc.GetParamTypeFromPHPDoc(tt.paramName)
			if result != tt.expected {
				t.Errorf("GetParamTypeFromPHPDoc(%q): got %q, want %q", tt.paramName, result, tt.expected)
			}
		})
	}
}

func TestParsePHPDocSplitsCompoundTemplateLines(t *testing.T) {
	doc := ParsePHPDoc(`/** @template TKey of array-key @template T @extends \IteratorAggregate<TKey, T> */`)

	if len(doc.Templates) != 2 || doc.Templates[0].Name != "TKey" || doc.Templates[0].Bound != "array-key" || doc.Templates[1].Name != "T" {
		t.Fatalf("unexpected templates: %#v", doc.Templates)
	}
	if len(doc.Extends) != 1 || doc.Extends[0].Name != "\\IteratorAggregate" || len(doc.Extends[0].TypeArguments) != 2 {
		t.Fatalf("unexpected extends references: %#v", doc.Extends)
	}
}

func TestParsePHPDocGenerics(t *testing.T) {
	doc := ParsePHPDoc(`/**
 * @template T of EntityInterface
 * @template-covariant TValue
 * @template-contravariant TInput of object
 * @template-extends BaseRepository<T>
 * @implements IteratorAggregate<string, list<TValue>>
 */`)

	if len(doc.Templates) != 3 || doc.Templates[0].Name != "T" || doc.Templates[0].Bound != "EntityInterface" || doc.Templates[1].Name != "TValue" || doc.Templates[1].Variance != "covariant" || doc.Templates[2].Name != "TInput" || doc.Templates[2].Bound != "object" || doc.Templates[2].Variance != "contravariant" {
		t.Fatalf("unexpected templates: %#v", doc.Templates)
	}
	if len(doc.Extends) != 1 || doc.Extends[0].Name != "BaseRepository" || len(doc.Extends[0].TypeArguments) != 1 || doc.Extends[0].TypeArguments[0] != "T" {
		t.Fatalf("unexpected extends references: %#v", doc.Extends)
	}
	if len(doc.Implements) != 1 || doc.Implements[0].Name != "IteratorAggregate" || len(doc.Implements[0].TypeArguments) != 2 || doc.Implements[0].TypeArguments[1] != "list<TValue>" {
		t.Fatalf("unexpected implements references: %#v", doc.Implements)
	}
}

func TestParsePHPDocPrefersPhpstanParamAndReturn(t *testing.T) {
	doc := ParsePHPDoc(`/**
 * @param string $className
 * @phpstan-param class-string<T> $className
 * @return object|null
 * @phpstan-return T|null
 * @template T of object
 */
`)
	if doc.ReturnType != "T|null" {
		t.Fatalf("expected phpstan-return to win, got %q", doc.ReturnType)
	}
	if got := doc.GetParamTypeFromPHPDoc("className"); got != "class-string<T>" {
		t.Fatalf("expected phpstan-param to win, got %q", got)
	}
	if len(doc.Templates) != 1 || doc.Templates[0].Name != "T" || doc.Templates[0].Bound != "object" {
		t.Fatalf("expected template T of object, got %#v", doc.Templates)
	}
}

func TestParsePHPDocPrefersPHPStanParamOverStandardParam(t *testing.T) {
	doc := ParsePHPDoc(`/**
 * @param Closure $p
 * @phpstan-param Closure(T, int|string):bool $p
 * @return Collection
 */
`)
	if got := doc.GetParamTypeFromPHPDoc("p"); got != "Closure(T, int|string):bool" {
		t.Fatalf("expected phpstan-param to override @param, got %q", got)
	}
	if doc.ReturnType != "Collection" {
		t.Fatalf("expected @return Collection, got %q", doc.ReturnType)
	}
}

func TestIsTemplateBindingParamTypeAndUnionReturn(t *testing.T) {
	if !IsTemplateBindingParamType("TValue") {
		t.Fatalf("expected TValue to be a template binding type")
	}
	if !IsTemplateBindingParamType("?T") {
		t.Fatalf("expected ?T to be a template binding type")
	}
	if IsTemplateBindingParamType("") || IsTemplateBindingParamType("string") || IsTemplateBindingParamType("T|U") {
		t.Fatalf("unexpected template binding positives")
	}
	if IsTemplateBindingParamType("tx") || IsTemplateBindingParamType("T!") {
		t.Fatalf("unexpected bare template name positives")
	}

	doc := ParsePHPDoc(`/**
 * @return string|null
 * @phpstan-return T|null
 * @template T
 */
`)
	if doc.ReturnType != "T|null" {
		t.Fatalf("expected template union return to prefer phpstan-return, got %q", doc.ReturnType)
	}

	docNested := ParsePHPDoc(`/**
 * @return mixed
 * @phpstan-return array<string, T>|null
 * @template T
 */
`)
	// Nested generics with | at depth should not count as a bare template union.
	if docNested.ReturnType != "array<string, T>|null" && docNested.ReturnType != "mixed" {
		t.Fatalf("unexpected nested return %q", docNested.ReturnType)
	}

	doc2 := ParsePHPDoc(`/**
 * @return Foo
 * @phpstan-return ?
 */
`)
	if doc2.ReturnType != "Foo" {
		t.Fatalf("empty template-union (? ) should not overwrite return, got %q", doc2.ReturnType)
	}
}

func TestLogicalPHPDocLinesPreserveCompoundTagBoundaries(t *testing.T) {
	cases := []struct {
		input string
		want  []string
	}{
		{"", []string{""}},
		{" * Narrative with example@example.com", []string{"Narrative with example@example.com"}},
		{" * Narrative with @return int", []string{"Narrative with @return int"}},
		{" * @return list<@nested> text", []string{"@return list<@nested> text"}},
		{" * @param string $foo  @return int	@deprecated", []string{"@param string $foo", "@return int", "@deprecated"}},
		{" * @return array{\r\n * field: '@nested'\r\n * }|null @deprecated old", []string{"@return array{ field: '@nested' }|null", "@deprecated old"}},
	}
	for _, tt := range cases {
		if got := logicalPHPDocLines(tt.input); !slices.Equal(got, tt.want) {
			t.Errorf("logicalPHPDocLines(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestParsePHPDocTagPrecedenceAndTypeImports(t *testing.T) {
	doc := ParsePHPDoc(`/**
 * @phpstan-import-type Payload from SourceClass
 * @psalm-import-type Item from OtherClass as LocalItem
 * @var array
 * @psalm-var array<string, mixed>
 * @phpstan-var array{
 *   id: int,
 *   name: string
 * }
 * @param mixed $data
 * @psalm-param array<string, mixed> $data
 * @phpstan-param Payload $data
 * @return mixed
 * @psalm-return array<int, LocalItem>
 * @phpstan-return list<LocalItem>
 */`)

	if doc.VarType != "array{ id: int, name: string }" {
		t.Fatalf("expected @phpstan-var to win over @psalm-var and @var, got %q", doc.VarType)
	}
	if got := doc.GetParamTypeFromPHPDoc("data"); got != "Payload" {
		t.Fatalf("expected @phpstan-param to win over @psalm-param and @param, got %q", got)
	}
	if doc.ReturnType != "list<LocalItem>" {
		t.Fatalf("expected @phpstan-return to win over @psalm-return and @return, got %q", doc.ReturnType)
	}
	if len(doc.TypeImports) != 2 {
		t.Fatalf("expected 2 type imports, got %#v", doc.TypeImports)
	}
	if doc.TypeImports[0] != (PHPDocTypeImport{Name: "Payload", From: "SourceClass", LocalName: "Payload"}) {
		t.Fatalf("unexpected first type import: %#v", doc.TypeImports[0])
	}
	if doc.TypeImports[1] != (PHPDocTypeImport{Name: "Item", From: "OtherClass", LocalName: "LocalItem"}) {
		t.Fatalf("unexpected second type import: %#v", doc.TypeImports[1])
	}
}

func TestParsePHPDocVarPrecedenceKeepsTypeAndTargetTogether(t *testing.T) {
	for _, tc := range []struct {
		name, input, typ, target string
	}{
		{"higher unnamed", "/** @var string $old @phpstan-var int */", "int", ""},
		{"lower named ignored", "/** @phpstan-var int @var string $old */", "int", ""},
		{"higher named", "/** @var string @phpstan-var int $current */", "int", "current"},
		{"malformed higher ignored", "/** @var string $old @phpstan-var ? */", "string", "old"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := ParsePHPDoc(tc.input)
			if doc.VarType != tc.typ || doc.VarName != tc.target {
				t.Fatalf("got @var type %q for %q, want %q for %q", doc.VarType, doc.VarName, tc.typ, tc.target)
			}
		})
	}
}
