# PHPStan Levels 0-3 and 6 vs Current Rule Coverage

## Scope

This document compares PHPStan rule levels 0, 1, 2, and 3, plus the focused level-6 missing-type slice, with the static-analysis rules currently implemented in this project.

Source for PHPStan level descriptions: [PHPStan Rule Levels](https://phpstan.org/user-guide/rule-levels). PHPStan levels are cumulative, so running level 3 includes checks from levels 0, 1, and 2.

This comparison is limited to analysis behavior. The project also implements PSR/formatting style rules, but those do not directly correspond to PHPStan's rule levels.

Executable parity evidence is tracked separately in [the analyser capability matrix](analyser-capability-matrix.md). Current checked-in differential packs contain 148 / 48 / 121 / 60 / 19 / 165 / 30 / 19 / 55 cases at levels 0–8. All nine packs target PHPStan 2.4.1. Descriptive rows in this document are not parity claims unless backed by a checked-in differential fixture there.

## Coverage Summary

| PHPStan level | PHPStan checks introduced at this level | Current project coverage |
| --- | --- | --- |
| 0 | Basic checks, unknown classes, unknown functions, unknown methods called on `$this`, and missing required arguments | Partial, with active compatibility implementation behind `analysis_level: 0`; extra positional arguments start at level 1 |
| 1 | Undefined and possibly undefined variables, unknown magic methods/properties on `$this`, extra arguments, undefined constants, unused constructor parameters and closure captures, and redundant `isset()` / `empty()` / `??` checks | Partial, with 48 PHPStan 2.4.1 differential cases |
| 2 | Unknown methods checked on all expressions, PHPDoc validation | Partial method-receiver, invalid-operation, and PHPDoc declaration coverage, including nested array-shape/callable class references, class-constant/utility types, and a class-template-bound slice (121 differential cases) |
| 3 | Return types, types assigned to properties | Partial, with 58 differential cases |
| 6 | Missing generic type arguments, iterable value types, and missing declaration types | Partial, exact differential-gated slice with 30 cases; broader missing-type parity remains open |

`analysis_level: 0` now runs a level-aware PHPStan compatibility rule set and suppresses current higher-level checks such as return type, property assignment type, argument type, and unreachable-code diagnostics. The implementation is grouped by behavior, not by PHPStan's individual rule classes.

## Detailed Comparison

| PHPStan level | PHPStan rule/check | Implemented? | Current rule code | Notes |
| --- | --- | --- | --- | --- |
| 0 | Basic semantic checks | Partial | `Level0.Language`, `Level0.ClassModel`, parser/command parse-error reporting | Covers selected language legality checks including variadic parameter order, duplicate literal array keys, undefined `goto` labels, literal include/require file existence, invalid `unset`/`void` casts, invalid increment/decrement targets, regex pattern validation, printf/sprintf placeholder count checks, and resolved non-throwable `throw` expressions. Full PHPStan basic-rule parity is not complete. |
| 0 | Unknown classes | Partial | `Level0.Symbols`, `Level0.ClassModel` | Covers unknown classes in `new`, `extends`, `implements`, interface `extends`, trait use, static calls, class constants/static properties, imports, type hints, catch types, and top-level attributes. Class constant checks now resolve inherited constants and report private/protected constant access and final constant overrides. File-level reflection guards now also suppress selected unknown class/function/const import and type-reference diagnostics after `class_exists`, `interface_exists`, `trait_exists`, `enum_exists`, `function_exists`, and `defined`. Still missing scope-sensitive guards and some parser/AST surfaces. |
| 0 | Unknown functions | Partial | `Level0.Symbols` | Covers ordinary function calls and `use function`, backed by project and curated built-in function indexes. Built-in coverage is intentionally partial. |
| 0 | Unknown methods called on `$this` | Partial | `Level0.Symbols` | Covers direct `$this->method()` calls against the current class/project symbol index, with visibility checks for private/protected methods using declaring classes. Also checks method calls on known receiver expressions (for example `new Foo()` and `Foo::class`). Dynamic methods and PHPStan's full magic-method behavior are not covered. |
| 0–1 | Wrong number of arguments passed to functions and constructors | Partial | `Level0.Invocation`, `Level1.Core` | Level 0 reports too few required arguments; level 1 also reports extra positional arguments for known function and constructor signatures. Method calls on arbitrary receivers and complete unpack/signature handling remain incomplete. |
| 0 | Class/model legality | Partial | `Level0.ClassModel` | Covers selected required-method input variance, reference mode, static dispatch, missing native returns, duplicate class declarations, instantiating interface/trait/enum/abstract class, extending final/non-class/unknown classes, implementing non-interface/unknown interfaces, interface extends checks, trait-use validity, static call to instance method, selected property existence/staticness checks, final+abstract classes, abstract methods in non-abstract classes, invalid private/final abstract methods, overriding final parent methods and constants, constructor return types, non-public interface methods and constants, private final constants, `@phpstan-consistent-constructor` private-constructor and child-constructor compatibility checks, missing required methods from implemented interfaces or abstract parents, basic required-method signature compatibility for parameter counts/names, variadic tail input types and selected native return covariance, readonly/non-readonly class inheritance legality, readonly class property legality (including promoted constructor params), readonly property override legality, enum sanity (backing type, case values, duplicate backed values, constructor/destructor, disallowed magic methods, native method redeclaration, and disallowed `Serializable` implementation), and invalid throw expressions for resolved non-throwable classes. Missing full variance/signature compatibility and additional modifier edge cases. |
| 0 | Type/reference legality | Partial | `Level0.Symbols`, `Level0.ClassModel` | Covers class-like type references in params, returns, properties, constants, interface methods, catches, imports, and top-level attributes. Does not yet cover every modern syntax location or PHPDoc references. |
| 0 | Native callable property types | Differential-gated | `Level0.PropertyCallableType` | Six fixtures cover direct, nullable, union, and promoted callable property failures plus PHPDoc callable and native `Closure` clean controls. |
| 1 | Undefined and possibly undefined variables | Partial | `Level1.Variables` | Exact-span immutable facts distinguish undefined, possibly defined, and definitely defined reads. Joined analysis covers conditionals, short-circuit expressions, ternaries, bounded loop convergence, `switch`, `try`/`catch`/`finally`, globals/statics, destructuring, explicit by-value/by-reference closure captures, direct reference assignments, resolved by-reference function outputs, resolved `$this`, static, known-receiver, and constructor outputs, core/standard built-in output versus input/output parameters, numeric multi-level `break`/`continue`, known-string dynamic reads and writes, constant-array and unknown-array `extract()` effects, `compact`, and `isset`/`empty` suppression. Forty-eight PHPStan 2.4.1 differential fixtures gate positive and clean controls. Dynamic calls, dynamic transfer levels, complex dynamic-name expressions, and extension-dependent built-in signatures remain incomplete. |
| 1 | Unknown `$this` methods on classes with `__call` | Partial, differential-gated | `Level0.Symbols` | Level 0 honors the `__call` fallback; level 1 reports an unknown `$this` method, matching PHPStan `method.notFound`. Other receiver forms remain level-2 work. |
| 1 | Unknown `$this` properties on classes with `__get` | Partial, differential-gated | `Level0.Symbols` | Level 0 honors the `__get` fallback; level 1 reports an unknown `$this` property, matching PHPStan `property.notFound`. Other receiver forms remain level-2 work. |
| 1 | Undefined global constants | Partial, differential-gated | `Level1.Core` | Checks bare constant reads against indexed constants and PHPStan `constant.notFound`; namespace/import coverage remains incomplete. |
| 1 | Unused constructor parameters and closure captures | Partial, differential-gated | `Level1.Core` | Reports unused non-promoted constructor parameters and unused closure `use` captures; fixtures include used controls. |
| 1 | Redundant `isset()`, `empty()`, and null-coalescing checks | Partial, differential-gated | `Level1.Core` | Reports redundant checks when function parameter/PHPDoc types prove the result, matching `isset.variable`, `empty.variable`, and `nullCoalesce.variable`; expression-flow inference remains partial. |
| 2 | Unknown methods checked on all expressions | Partial | `Level2.MethodExistence`, `Level2.MethodNonObject`, `Level2.MethodVisibility` | The level-2 pack covers typed and inferred receivers, callable returns, array shapes, unions, intersections, DNF, nullable/non-object branches, and protected methods. Dynamic and unsupported receiver inference remains conservative. |
| 2 | Invalid binary and compound operations | Partial, differential-gated | `A.BINARY.OP.INVALID`, `A.ASSIGN.OP.INVALID` | Covers definitely invalid numeric/string and array/scalar additions with valid integer and array controls. Broader operator and conversion semantics remain conservative. |
| 2 | PHPDoc validation | Partial, differential-gated | `Level2.PHPDocClass`, `Level2.PHPDocGenericLessTypes`, `Level2.PHPDocGenericMoreTypes`, `Level2.PHPDocMethodVariance`, `Level2.PHPDocNotGeneric`, `Level2.PHPDocGenericNotSubtype`, `Level2.PHPDocParamName`, `Level2.PHPDocParamType`, `Level2.PHPDocPropertyType`, `Level2.PHPDocReturnType`, `Level2.PHPDocTemplateVariance` | PHPDoc fixtures cover simple and nested generic class references, unknown classes in array-shape and callable signatures, too few or too many generic arguments, arguments on non-generic classes, class-template bound failures, nested declaration-site variance through generic classes and callable signatures, variance-aware argument subtyping, inherited `@extends`/`@implements` substitutions, nested local aliases through imported class aliases, conditional return branches against native unions, tags for missing parameters, native/PHPDoc compatibility, and clean controls. The new codes map to PHPStan `generics.variance` and `method.variance`; parameterized/imported PHPDoc aliases, property variance, call-site variance, and full tag legality remain incomplete. |
| 3 | Return types | Partial, differential-gated | `A.RETURN.TYPE`, `A.RETURN.VOID`, `A.RETURN.NEVER` | Level-3 fixtures cover function/method mismatches, missing returns, `void` and `never` contracts, inferred arithmetic/comparison/logical/unary/spaceship results, clean scalar/nullable controls, named-function direct/callable template-return binding, method-level callable `@template T` binding, and `@extends` generic-parent method return inference. Coverage remains narrower than PHPStan because inference and symbol knowledge are limited. |
| 3 | Types assigned to properties | Partial, differential-gated | `A.PROP.TYPE` | Level-3 fixtures cover mismatches through `$this` and typed parameters plus a clean control. Static/compound assignments and broader inference remain incomplete. |
| 5 | Function, method, and constructor argument types | Partial, differential-gated | `A.ARG.TYPE` | Level-5 fixtures (111 cases) cover mismatches plus scalar, subtype, `self`, generic Collection, direct and aliased PHPDoc lists, unbound template-return, structured/nullable generics, class-constant and utility types, InputBag query `get`, Closure-filter, assignment `@var`, conditional `createForm` return, interface method-template, parameter-dependent conditional PHPDoc function and method returns, flow-narrowing controls, plus an empty-string mismatch at level 5. Failing cases are silent at level 4. |
| 6 | Missing generic, iterable, and declaration types | Partial, differential-gated | `Level6.MissingGenericType`, `Level6.MissingIterableValueType`, `Level6.MissingParameterType`, `Level6.MissingReturnType`, `Level6.MissingPropertyType` | Level-6 fixtures (30 cases) cover missing generic arguments and iterable value types, missing named-function and method parameter/return types, a missing property type, and clean generic, typed-array, array-shape, named and anonymous inherited contracts, enum-method, inline promoted-parameter, explicit `mixed`/`void`, PHPDoc declaration, and typed-constructor controls. Failing cases are silent at level 5; aliases, conditional/dynamic types, extension-provided signatures, and other declaration surfaces remain outside this exact gate. |

## Currently Implemented Analysis Rules

| Rule code | Description | Closest PHPStan level mapping |
| --- | --- | --- |
| `Level0.Symbols` | Groups PHPStan level-0 compatibility checks for unknown symbols, class-like references, imports, static calls, `$this` calls, constants, attributes, and selected property existence checks. | Partial PHPStan level 0 coverage. Enabled only when the selected analysis level includes 0. |
| `Level0.ClassModel` | Internal diagnostic code emitted by the level-0 rule group for class hierarchy/model legality. | Partial PHPStan level 0 coverage. |
| `Level0.Invocation` | Internal diagnostic code emitted by the level-0 rule group for argument-count and named-argument validity. | Partial PHPStan level 0 coverage. |
| `Level1.Variables` | Joined undefined-variable diagnostics for both always-undefined and possibly-defined reads. | Partial PHPStan level 1 coverage. |
| `Level1.Core` | Groups undefined constants, unused constructor/closure parameters, redundant nullability checks, and no-constructor instantiation diagnostics. | Partial PHPStan level 1 coverage; 48 differential cases gate the level-1 pack. |
| `Level0.Language` | Internal diagnostic code emitted by the level-0 rule group for selected language legality checks. | Partial PHPStan level 0 coverage. |
| `A.ARG.COUNT` | Legacy non-level-aware argument-count rule for resolved method and constructor calls. | Historical partial PHPStan level 0 coverage; explicit `analysis_level: 0` uses `Level0.Invocation` instead. |
| `A.RETURN.TYPE` | Checks function/method return expressions against declared return types. | Partial PHPStan level 3 coverage. Registered above level 0 so it is suppressed for `analysis_level: 0`. |
| `A.PROP.TYPE` | Checks assigned values against resolved property types. | Partial PHPStan level 3 coverage. Registered above level 0 so it is suppressed for `analysis_level: 0`. |
| `A.ARG.TYPE` | Checks resolved named-function, method, and constructor argument value types against declared parameter types. | Partial PHPStan level 5 coverage, gated by 111 differential fixtures. |
| `Generic.CodeAnalysis.UnreachableCode` | Reports statements after terminating statements such as `return`, `throw`, `exit`, or `die`. | Similar to PHPStan level 4 dead-code checks, outside this level 0-3 comparison. Registered above level 0. |
| `Generic.CodeAnalysis.EmptyStatement` | Reports standalone empty statements and empty control-structure bodies. | PHPCS-style code-quality rule; no direct PHPStan level 0-3 mapping. |
| `Generic.CodeAnalysis.AssignmentInCondition` | Reports assignments inside conditions. | PHPCS-style code-quality rule; no direct PHPStan level 0-3 mapping. |
| `PSR1.Files.SideEffects` | Reports files that mix symbol declarations with side effects. | PSR-1/style rule; no direct PHPStan level 0-3 mapping. |

## Currently Implemented Style Rules

These rules are implemented in the project but are not PHPStan rule-level checks:

| Rule code |
| --- |
| `Generic.Arrays.DisallowLongArraySyntax` |
| `Generic.Formatting.DisallowMultipleStatements` |
| `Generic.Functions.FunctionCallArgumentSpacing` |
| `PSR1.Classes.ClassConstantName` |
| `PSR1.Classes.ClassDeclaration.PascalCase` |
| `PSR1.Classes.ClassInstantiation` |
| `PSR1.Methods.CamelCapsMethodName` |
| `PSR12.Classes.ClosingBraceOnOwnLine` |
| `PSR12.Classes.OpenBraceOnOwnLine` |
| `PSR12.ControlStructures.ControlStructureSpacing` |
| `PSR12.ControlStructures.ElseIfDeclaration` |
| `PSR12.Files.EndFileNewline` |
| `PSR12.Files.EndFileNoTrailingWhitespace` |
| `PSR12.Files.NoBlankLineAfterPHPOpeningTag` |
| `PSR12.Files.NoSpaceBeforeSemicolon` |
| `PSR12.Methods.VisibilityDeclared` |

## Implementation Gaps for PHPStan Level 0-3 Parity

To get closer to PHPStan levels 0-3, the next missing areas are:

1. Complete PHPStan latest stable level-0 rule parity across all registered rule classes, especially remaining modifier legality, broader class constant legality, deeper constructor-signature variance, remaining enum edge cases (for example non-literal case values), and PHPStan API restriction rules.
2. Complete namespace/use and parser coverage for all syntax locations: grouped use imports, function/const aliases, nested attributes, promoted-property attributes, anonymous classes, magic constants, declare placement/value checks, break/continue levels, property hooks, pipe operator, and newer PHP-version-gated syntax.
3. Full PHPStan-style scoped reflection guards and context suppressions for `class_exists`, `interface_exists`, `trait_exists`, `enum_exists`, `function_exists`, `method_exists`, and `defined`. A file-level guard approximation currently suppresses selected unknown class/function/constant import, type-reference, class-constant access, and `$this` method diagnostics after these checks, but it is not yet scope-sensitive and does not cover every symbol kind.
4. A broader built-in function/class/constant/signature database, including extension-sensitive symbols and more precise constructor/function signatures.
5. More precise call handling: variadics, named args to variadics, unpacked constant arrays, dynamic names with known constant-string values, and instance calls when the receiver type is not a known class expression (known receivers such as `new Class()` and class constants are now partially covered).
6. Complete level-1 variable-flow precision for dynamically typed method receivers, extension-dependent built-in output metadata, complex dynamic-name and `extract()` flag/prefix behavior, and non-literal `break`/`continue` levels. Resolved `$this`, `self`/`parent`, explicit static, known `new` receiver, constructor by-reference calls, core/standard built-in output and input/output references, positive-integer multi-level loop/switch transfers, known-string dynamic reads, and constant/unknown-array `extract()` effects are covered.
8. PHPStan level 2 arbitrary-expression method existence checks and PHPDoc validation.
9. Broader type inference and symbol resolution to make existing level-3 return/property checks closer to PHPStan behavior.

## Current Level-0 Compatibility Tests

Focused regression tests currently cover:

| Fixture/test area | Coverage |
| --- | --- |
| Unknown symbols and function arguments | Unknown functions, unknown instantiated classes, named-argument ordering, unknown named parameters. |
| Class model and `$this` methods | Extending final classes, implementing unknown interfaces, undefined `$this` methods, invalid class/method modifier combinations, constructor return types, non-public interface methods, missing required interface/abstract parent methods, basic required-method signature mismatches, and enum sanity (backing type, case values, duplicate values, native method redeclaration). |
| Cross-file project index | Namespaced classes and functions resolved across files. |
| Duplicate declarations | Duplicate class declarations reported only for the file containing the duplicate declaration. |
| Type/use/catch/attribute references | Unknown imports, function imports, const imports, param/return/property type references, catch types, and top-level attributes. |
| Properties | Undefined `$this` properties, undefined static properties, and static access to instance properties. |
| Reflection guards | File-level suppression for selected unknown classes, functions, constants, imports, type references, and `$this` methods guarded by `class_exists`, `interface_exists`, `trait_exists`, `enum_exists`, `function_exists`, `method_exists`, and `defined`. |
| Throw expressions | Resolved non-throwable classes (for example `DateTime`) reported; built-in `Exception` hierarchy treated as throwable. |
| Readonly inheritance | Readonly classes cannot extend non-readonly parents; non-readonly classes cannot extend readonly parents. |
| Readonly properties | Readonly classes cannot declare non-readonly properties; overriding a readonly parent property requires readonly; report readonly instance properties without guaranteed constructor initialization, including partial branch assignment. Promoted properties and assignments on every constructor path remain clean. |
| Constructor and call legality | Private/protected constructor access (including inherited constructors), extra constructor args when no constructor exists, static/instance method call direction, private/protected method access with declaring-class checks, protected methods from subclasses, protected calls on known receivers outside class scope. |
| `$this` in static methods | `$this` property/method access inside static methods is reported. |
| Final method overrides | Child classes cannot override a parent `final` method. |
| Readonly class properties | Non-readonly properties and promoted constructor params in readonly classes; readonly parent property overrides; uninitialized readonly instance properties reported when constructor assignment is missing or conditional. |
| Variables and language checks | Always undefined variable reads, `isset`/`empty` allowances, simple `compact('var')` checks, undefined labels, and duplicate array keys. |
| Level filtering | `analysis_level: 0` does not emit current higher-level return/property/argument type or unreachable-code diagnostics. |
