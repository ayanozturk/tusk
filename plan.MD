# Current implementation plan

Status: in progress

Roadmap source: short-term item 1, “Complete the semantic and type system,” explicitly reprioritized by the user ahead of the remaining 1.0 release gates.

Scope: complete PHPDoc/type semantics, control-flow and variable/property flow, interprocedural summaries with precise invalidation, and testable semantic extension contracts. Preserve parser losslessness, deterministic diagnostics, public API compatibility, and PHP Strom integration. Full-analyser release acceptance evidence and open gates remain in [docs/releasing-1.0.md](docs/releasing-1.0.md).

## Current baseline

- **Differential packs:** 9 checked-in packs targeting PHPStan 2.4.1 with **148 / 48 / 121 / 60 / 19 / 165 / 30 / 19 / 55** cases across levels 0–8 (665 total); see [docs/analyser-capability-matrix.md](docs/analyser-capability-matrix.md).
- **Shipped capabilities outside this checklist:** local read-only MCP server (`cmd/tusk-mcp`, documented in [docs/mcp.md](docs/mcp.md)), compact `syntax.ParseDocument` API, native contract and constructor-attribute checks, PHPDoc class-constant and `int-mask`/`key-of`/`value-of` types, `@phpstan-*`/`@psalm-*` tag precedence (`@var`/`@param`/`@return`), `@phpstan-import-type`/`@psalm-import-type` and inherited class type aliases, Level 6 inherited PHPDoc method/constructor signature resolution, structured/nullable generic parameter inference slices, and embedded-assignment / short-circuit variable-flow improvements.
- **Open parser throughput target:** the original four-core, 17,888-file full-file parser performance target remains open and must be rechecked with the original dependency set before closing.

## Work sequence

Conditional PHPDoc returns support literal defaults for omitted arguments.
The boolean predicate slice also preserves both branches for partially
matching simple unions and selects branches directly for boolean literals.
General predicate overlap remains open.

1. [ ] Complete PHPDoc and generic type semantics: templates, bounds, variance, generic inheritance, aliases/imports, conditional and indexed types, key/value projections, callable signatures, shapes, non-empty and literal types, and integer ranges. Next slices need explicit regression/reference evidence for unsupported union structures, dependent bounds, generic callback contracts, arguments without recoverable generic context, and static-method argument checking.
2. [ ] Extend CFG and variable/property flow through loops, exceptions, generators, closures, references, property initialization, readonly constraints, and dynamic properties. Keep state joins deterministic and add behavioral regression tests for each supported path.
3. [ ] Add interprocedural summaries and invalidate dependants only when exported semantic facts change. Cover cache identity, dependency invalidation, and concurrent deterministic output.
4. [ ] Define testable extension contracts for dynamic returns, assertions, generated members, reflection, service containers, and ORMs. Keep extension behavior isolated, documented, and independently testable.
5. [ ] Validate the completed semantic slices with focused unit and differential fixtures, relevant reviewed corpora, snapshot/incremental tests, and pinned plus sibling-development PHP Strom tests. Update capability documentation and release-plan evidence to reflect actual support.

A separate PHPStan rule-class track now has exact source-line evidence for
the stock file-whitespace, abstract-private method and file-level name
collision rules, and the partial variadic-parameter declaration rule.
The partial native callable-property rule now matches reviewed physical source
locations, including commented type arms and promoted parameters. Trait
diagnostics still differ in how they are grouped by consuming class.
The partial PHP 8.5 cast deprecation rule is available through the explicit
analysis context; CLI target selection and trait projection remain open. The partial interface
method visibility rule now covers nested named declarations, including after
return and in conditional and switch statements; interface trait-use
projection remains open.
Broader control-flow-dependent classes and release acceptance remain open.

## First milestone acceptance

- Structured PHPDoc generic parameters infer templates only from matching, known argument structure; unresolved or incompatible shapes remain conservative and respect declared bounds. Small non-empty unkeyed scalar list literals also supply a direct iterable value template; mixed/unknown elements and unsupported shapes do not.
- Clean and mismatching argument/return fixtures cover the supported forms and compare against the reference analyser at the exact rule level.
- Existing generic, callable, shape, alias, conditional-return, differential, and snapshot tests remain green.
- Any newly supported diagnostic behavior has a regression fixture and matching rule/capability documentation.
- No public API change is made without compatibility review and pinned/sibling-development PHP Strom validation.

## Open follow-ups in current slice

- [ ] Keep strict diagnostic identifier/location matching separate from expectation conformance and review the remaining unsupported return cases.
- [ ] Review and disposition the remaining pinned PSL corpus differences (`150` engine-only `A.ARG.TYPE` and `7` `A.RETURN.TYPE` findings in [docs/reviewed-corpus-quality.md](docs/reviewed-corpus-quality.md)) and complete the wider PHPStan/release gates.

## Deferred release work

- The full-analyser release gates remain deferred until this roadmap item is completed or the user changes priority again. Track correctness, reviewed-corpus quality, performance/resource, compatibility, packaging, and publication gates in [docs/releasing-1.0.md](docs/releasing-1.0.md).
- Do not claim completion based on unit tests alone: keep full corpus accounting, differential parity, race safety, and reproducible performance evidence as release gates.

## PHPStan rule-class completion track

Measure the version-pinned reference registry by individual rule class, with explicit reviewed statuses, exact diagnostic evidence, and paired performance checks. See [PHPStan rule coverage](docs/phpstan-rule-coverage.md). Existing semantic work remains open.
