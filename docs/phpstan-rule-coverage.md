# PHPStan rule-class compatibility ledger

This is the primary **rule coverage** measurement, distinct from the
[fixture expectations](analyser-capability-matrix.md) and
[corpus diagnostic precision/recall](phpstan-compatibility-metric.md).
It replaces the practice of treating a fixture count as a percentage of
analyser compatibility.

## Reference and denominator

The reference is the official PHPStan 2.4.1 PHAR, SHA-256
`cffaef13a39181cf196706da6540a9a987430306716044860cb04677d5406690`.
The corresponding public source tag points to
[commit 6fc7e3f](https://github.com/phpstan/phpstan-src/tree/6fc7e3f8c06cac1e320576643e0f9803d9f5c3d5).
The checked-in registry was read from the released runtime's compiled tagged
rule services, with each numeric level 0–10 built in an isolated process,
stock configuration, explicit PHP 8.5 target and no project extensions.
This includes conditional and attribute-registered rules; it does not count
helper classes or unregistered features simply because source files exist.
All 330 distinct registered class names exist at the pinned source commit.

| Level | Enabled distinct classes | Services |
| ---: | ---: | ---: |
| 0 | 154 | 154 |
| 1 | 160 | 160 |
| 2 | 229 | 229 |
| 3 | 262 | 262 |
| 4 | 312 | 312 |
| 5 | 321 | 321 |
| 6 | 330 | 330 |
| 7 | 330 | 330 |
| 8 | 330 | 330 |
| 9 | 330 | 330 |
| 10 | 330 | 330 |

Equal class counts at higher levels do not imply equal behavior: the registry
records effective configuration checks, including union, nullable and mixed
strictness. Future release updates must regenerate the registry, review
registration and semantic changes, and revalidate affected ledger rows.

## Reproduction

```sh
# Supply the verified official PHAR.
go run ./cmd/phpstan-rule-coverage -registry-phar /absolute/phpstan.phar > /tmp/registry.json
diff -u <(jq -S . testdata/phpstan-rules/registry.json) <(jq -S . /tmp/registry.json)
go run ./cmd/phpstan-rule-coverage
go run ./cmd/phpstan-rule-coverage -phpstan-bin /absolute/phpstan
```

The optional live proof step checks the pinned version and independently runs
exact source-location diagnostic evidence against PHPStan. The registry
generator validates the PHAR digest before loading it. The registry comparison
normalizes JSON object key order and escaping, without changing list order,
class counts, settings or values. The basic Go command
checks the inventory, mappings and expected fixture references without
downloading external tools. Current historic evidence is not a substitute
for a fresh proof run.

The [registry](../testdata/phpstan-rules/registry.json) includes every
enabled class and its per-level registration multiplicity, while the
[review ledger](../testdata/phpstan-rules/ledger.json) contains explicit
class decisions, implementation diagnostic codes, fixtures, identifiers, exact
start lines and boundaries. The initial mappings were individually reviewed
against the reference class and diagnostic semantics, not guessed by
identifier alone. Because the PHPStan CLI emits identifiers rather than
originating class names, a reviewer must explicitly attribute each
class-specific proof; one identifier shared by multiple classes must never
automatically give all of those classes coverage credit.

## Scoring and completion

- **Full:** the complete reviewed reference class contract is supported for
  the declared stock profile and supported PHP syntax/version scope.
  Positive and clean controls must pass by exact file/line for each mapped
  identifier at every level where the class is active. The reviewer records
  scope, tests all meaningful rule branches and version/level switches,
  checks preserved diagnostics and complete corpus issue accounting, and
  documents known boundaries. Local evidence is provisional until exact
  candidate CI passes and the PR is reviewed.
- **Partial:** some behavior is supported and explicitly evidenced, but
  other branches, contexts, levels, or type semantics remain incomplete.
- **Unsupported:** a reviewed missing implementation with reference evidence.
- **Not applicable:** an explicit reviewed exclusion for the agreed stock
  target. Never exclude a class merely because it is difficult.
- **Unreviewed:** no sufficiently verified class-specific decision yet.
  Included in the denominator; not misrepresented as proven absent.

Report full classes divided by active classes minus approved not-applicable
classes, with all other categories separately visible. Do not assign
fractional full-credit to partial rules. This is a conservative completion
ledger, not an estimate of the percentage of all PHP programs analysed
correctly.

The ledger records **4 full / 21 partial / 0 unsupported / 305 unreviewed**
out of **330** stock classes at level 10. The first full class,
`PHPStan\Rules\Whitespace\FileWhitespaceRule`, maps `Level0.FileWhitespace`
to both `whitespace.bom` and `whitespace.fileEnd`. The crosswalk uses reviewed
positive fixtures for both identifiers. The
[48-case class suite](../analyse/testdata/phpstan-file-whitespace.json) checks
both identifiers and exact lines (including repeated findings on one line)
at each stock level, a total of 528 combinations, independently of the
representative ledger controls. Source-backed valid PHP is the rule's scope;
parse errors and AST-only callers do not count as rule findings.

The existing `UnsetCastRule` mapping remains **partial**. The pinned
reachable source has nine reference findings; Tusk matches five and omits
four in switch contexts. Ordinary `unset()` calls, normal casts, strings
and comments stay silent. A separate adversarial fixture confirms that
Tusk emits an unset cast after an unconditional return while PHPStan does
not. The proofs replay deliberately mismatching and negative inputs as
source data without counting the mismatches as matched expectations. This
ledger does not change the analyzer's runtime rule behavior.

`PHPStan\Rules\Functions\VariadicParametersDeclarationRule` is **partial**.
The positive and clean declaration fixtures match exact lines and
multiplicity across stock levels 0–10. Trait controls at levels 0 and 10
verify the boundary: Tusk reports once on the definition; PHPStan reports
nothing for an unused trait and once per consuming class otherwise.

The partial interface method-visibility mapping uses exact private and
protected messages and physical declaration lines, including multiline
attribute groups. Public/default visibility, classes and actual trait
methods remain clean for this rule. Nested named declarations inside functions, after return, conditional and
switch statements now use the same declaration scan as the direct cases.
A private trait method projected into an interface that illegally uses a
trait still reports in the reference but is not claimed by this mapping.

The partial reserved class-constant name mapping checks each declaration
name, effectively case-insensitively, without treating `Type::class` in
constant values as a declaration. It matches direct classes, interfaces,
enums and top-level anonymous classes. Used traits can duplicate PHPStan
findings per consumer, which this direct declaration pass does not implement.

The partial final-private class constant mapping matches named class,
interface and enum declarations, one finding per constant at the start of
the statement or its first attribute group. Consumer-scoped trait findings
and anonymous class display names are not covered by the exact proof.

The full `PHPStan\\Rules\\Methods\\AbstractPrivateMethodRule` mapping checks
explicit abstract/private methods of named abstract classes and interfaces,
including attributes and physical declaration lines. The stock rule does not
report private implicit interface declarations, non-abstract classes or trait
methods. Exact reference and engine controls cover all stock levels, namespace
forms, a nested class in a named function, and file-level reachability. Invalid
named class declarations inside class or trait methods cause an internal
reference error and are outside the supported analyzable input contract.

The partial `PHPStan\\Rules\\EnumCases\\EnumCaseOutsideEnumRule` mapping
reports enum cases directly declared in ordinary classes, interfaces and
reachable anonymous classes, including first-attribute source lines. Unit
and backed enum cases remain clean. Named declarations are analyzed even
when placed after return; uncertain expression reachability is conservative.
Used trait cases are reported once per consuming class/enum by the stock
reference, but engine consumer-context projection is not implemented here.

The partial `PHPStan\\Rules\\Functions\\RedefinedParametersRule`
mapping matches repeated parameter names case-sensitively and preserves each
repeated occurrence at the physical function-like declaration start. Named
functions, class/interface methods, directly reachable closures/arrow
functions and property hooks have exact controls, including multiline
attribute groups and wide signatures. Independently analyzed named functions
after return are reported while unreachable closures are not. Trait-consumer
projection and uncertain expression/control-flow reachability remain partial.

The full `PHPStan\\Rules\\Properties\\PropertiesInInterfaceRule` mapping checks each
interface property item at its physical variable line, with the stock ordered
first violation for missing hooks, read visibility, readonly/static, explicit
abstract/final, final hooks and hooks with concrete bodies. Valid hooked
properties and setter-only visibility remain clean; PHP versions before 8.4
are outside the pinned PHP 8.5 rule-profile contract.

The partial `PHPStan\\Rules\\Classes\\DuplicateDeclarationRule` mapping checks
separate direct named class, interface and enum symbol spaces. Constant/case
collisions and property names are case-sensitive; method names use ASCII
case folding. Constructor-promoted properties are compared after explicit
properties. Anonymous class display paths are not yet covered, and the
separate trait-consumer rule is outside this mapping.

The partial `PHPStan\\Rules\\Functions\\InvalidLexicalVariablesInClosureUseRule`
mapping reports direct reachable closure captures of `$this`, superglobals
and names already declared as parameters. By-reference physical start lines
and repeated occurrences are preserved; ordinary repeated captures are
clean. Trait consumer projection and complex reachability remain partial.

The full `PHPStan\Rules\Names\UsedNamesRule` mapping checks four
class-like declaration kinds and import aliases, with exact messages and
source lines across levels 0–10. Class-like names declared successfully in
one namespace block still matter in later blocks of that namespace. Import
aliases reserve names only in their own block. Grouped imports check each
class item individually, and function and constant imports keep their
separate name spaces. The check uses PHP's ASCII case folding and reads
immediate file and namespace statements. The contract covers files that
reach the stock rule after parsing and name resolution.

## No Tusk-only analysis findings during parity work

Treat PHPStan diagnostics as the analysis contract. Operational/parse errors
and explicit formatting/style tools are separate, not compatibility findings.
Do not create custom analysis diagnostics. Audit existing extra findings
against the pinned stock reference rather than hiding true incompatibilities
or inventing mappings.

The first executable audit proves three legacy **nil-level** findings that the
same source does not produce at PHPStan level 10 or in Tusk's explicit
level-10 mode:

- `Generic.CodeAnalysis.AssignmentInCondition`
- `Generic.CodeAnalysis.EmptyStatement`
- `PSR1.Files.SideEffects`

These are a removal/disable queue for a reviewed default-analysis change,
not PHPStan-compatible rules or evidence that all legacy extras are known.
Keep direct style APIs separate. Update the audit expectation when each
legacy-only finding is removed from default analysis; never hide reference
diagnostics to improve the score.

## Daily delivery and performance

Aim to merge one complete reviewed reference class implementation per day,
subject to exact CI and normal review. Select a missing or partial class,
review its complete semantics, add positive/clean and adversarial fixtures,
measure exact reference results, update the ledger and rule guide, then run
full Go tests/vet, relevant race and differential gates. Verify unchanged
diagnostic issue sets on pinned real corpora except explicitly reviewed
reference-aligned changes. Do not merge with a weakened quality gate.

Every production change includes paired performance measurements on the same
baseline/candidate toolchain, workloads and worker count, recording wall time
and allocations (and peak RSS for process-level workloads). Profile distinct
hot paths and accept optimisations only with equivalent outputs and repeatable
evidence; inconclusive/noisy comparisons do not establish speedups.

`PHPStan\\Rules\\Keywords\\DeclareStrictTypesRule` is **partial**.
The candidate checks direct declarations in files, namespaces, named
function bodies and concrete methods, with simple scalar values, integer
addition and straight-line ordering. Positive and clean evidence covers both
identifiers, including suppression after a nested return. Trait use can
duplicate PHPStan findings per consuming class while an unused trait stays
silent; the candidate does not yet expand traits. Other expression values
and broader control flow remain unimplemented.

`PHPStan\\Rules\\Classes\\TraitAttributeClassRule` is partial. An ordinary trait declaration with resolved built-in `Attribute` emits one `attribute.trait` finding even with repeated entries, independently of trait consumption or executable reachability. Controls include alias scope, import order, qualified and relative names, nested ordinary declarations and negative cases. PHPStan also parses invalid nested class declarations in a trait method and emits once per consuming class; Tusk omits that unimplemented consumer context. No new Tusk-specific rule is registered.
