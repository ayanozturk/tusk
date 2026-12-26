# Current implementation plan

Status: in progress

Roadmap source: short-term item 2, “Complete the semantic and type system,” explicitly reprioritized by the user ahead of the active 1.0 stabilization work.

Scope: complete PHPDoc/type semantics, control-flow and variable/property flow, interprocedural summaries with precise invalidation, and testable semantic extension contracts. Preserve parser losslessness, deterministic diagnostics, public API compatibility, and PHP Strom integration. The 1.0 release remains blocked and deferred; its acceptance evidence and outstanding gates remain in [docs/releasing-1.0.md](docs/releasing-1.0.md).

## AI integration

Provide a local, read-only MCP interface in a separate command. Keep parser and analyzer APIs independent of the transport.

1. Expose diagnostics, symbol discovery, function inspection, rule lookup and an in-memory syntax preview through typed tools.
2. Accept inline source by default. Scope optional path reads to a configured root and bound source size and list responses.
3. Verify discovery, the symbol-to-function workflow, errors, UTF-8 ranges, file isolation and preview behavior with an MCP client. Document setup and the single-file analysis boundary in [the integration guide](docs/mcp.md).
4. Enable project search, references, definition lookup and optional project-aware diagnostics only under a configured root. Verify identity across aliases and owners, content-based refresh, removal and failed scans. Project tools use the existing binder and semantic index.
5. Reuse hover inference for token types and bind call expressions for direct navigation and bounded caller impact. Verify aliases, recursion, repeated sites and refresh after edits.
6. Preview bound method renames and validate simultaneous edits in isolated project snapshots. Compare diagnostics in changed files and selected callers while keeping the server read-only.
7. Reuse file ASTs for incremental semantic updates and support opt-in, content-verified binding and call-site caches across restarts. Test cancellation, corruption, edits and removals.
8. Offer Linux directory notifications for repeated project queries. Refresh affected paths on file events, verify periodically and fall back to full scans when coverage is incomplete.
9. Coalesce Linux file events, reconcile both ends of renames, and merge new declarations with retained search keys. Compare watched results with clean scans after edits and recovery.
11. Combine bound symbol navigation, direct call dependencies, cursor types and file diagnostics in one bounded snapshot. Verify standalone tool parity and JSON size limits.
12. Search indexed types and callable signatures with transitive interface and inheritance filters. Check aliases, cycles, pagination, refresh and navigation into symbol context.
13. Offer read-only style fix proposals with rule discovery, unchanged tokens and comments, syntax checks and before-and-after single-file diagnostic comparison.
10. Cache bounded project diagnostic pages by analysis settings. Invalidate edited paths and resolver dependencies, including missing names and descendants. Compare against uncached analysis.

## Parser performance priority

The current user request prioritizes full-file throughput. Keep full bodies, lossless printing, token positions, diagnostics and AST output intact. The first pass reduces allocation and copying in lexing, lookahead and green tree construction. The second pass stores compact position-independent leaves and trivia in blocks, shares bounded text windows, and reads those leaves directly during lowering. The original four-core, 17,888-file performance target remains open. Recheck it with the original dependency set before marking it complete.

The document API now streams tokens into a compact tree, caches function bodies and the complete AST on demand, and reparses isolated function and method bodies. Keep full parsing as the fallback for uncertain boundaries. The AST-only entry point also uses compact parsing. Verify with `go test ./syntax -run TestDocument -bench BenchmarkDocument` and the race detector.

## Analyzer architecture and coverage

Track the latest stable PHPStan release across all differential packs and
the reviewed corpus lockfile. Run the reference comparison daily and on
relevant pull requests. Check known-name writes, conditional definitions
and unknown names against the reference before refreshing expectations.


Reuse the shared method receiver type for discarded throwable getters.
Measure indexed analysis and level-1 input tracking separately, including
the cost of checking constructor attributes. Resolve attribute markers from
declaration siblings using namespace imports. Check the AST-only path and
benchmark files with multiple constructor diagnostics.

Reuse versioned builtin symbols across project builds, isolate mutable index
data and dispatch rules from a stable registry snapshot. Validate native
method contracts independently of PHPDoc using the level-0 differential pack.
Check native return covariance and variadic replacements against fixed
parameter positions. Benchmark classes without parents, single-file analysis
and pre-indexed analysis separately and verify both editor build modes.

## Work sequence

1. [ ] Complete PHPDoc and generic type semantics: templates, bounds, variance, generic inheritance, aliases/imports, conditional and indexed types, key/value projections, callable signatures, shapes, non-empty and literal types, and integer ranges. Initial slices share function/method template inference nested in supported generic parameters from known argument generic contexts, while retaining declared bounds.
2. [ ] Extend CFG and variable/property flow through loops, exceptions, generators, closures, references, property initialization, readonly constraints, and dynamic properties. Keep state joins deterministic and add behavioral regression tests for each supported path.
3. [ ] Add interprocedural summaries and invalidate dependants only when exported semantic facts change. Cover cache identity, dependency invalidation, and concurrent deterministic output.
4. [ ] Define testable extension contracts for dynamic returns, assertions, generated members, reflection, service containers, and ORMs. Keep extension behavior isolated, documented, and independently testable.
5. [ ] Validate the completed semantic slices with focused unit and differential fixtures, relevant reviewed corpora, snapshot/incremental tests, and pinned plus sibling-development PHP Strom tests. Update capability documentation and release-plan evidence to reflect actual support.

## First milestone acceptance

- Structured PHPDoc generic parameters infer templates only from matching, known argument structure; unresolved or incompatible shapes remain conservative and respect declared bounds.
- Clean and mismatching argument/return fixtures cover the supported forms and compare against the reference analyser at the exact rule level.
- Existing generic, callable, shape, alias, conditional-return, differential, and snapshot tests remain green.
- Any newly supported diagnostic behavior has a regression fixture and matching rule/capability documentation.
- No public API change is made without compatibility review and pinned/sibling-development PHP Strom validation.

### Verified structured-template slices

- [x] Share declared-template inference between functions and methods for direct,
  callable-return, and matching known generic arguments, including nested generic
  arguments and repeated variadic contributions. Preserve legacy class-string
  forms and conservative method callback-signature checking.
- [x] Substitute method/constructor argument templates without mutating indexed
  signatures. Invalid inferred bindings retain their declared return bound.
  Expand forwarded local template bounds through nullable/union/intersection
  argument types.
- [x] Compare complete level-3 and level-5 packs against the restored pinned
  PHPStan 2.2.16 executable: 56/56 and 107/107 cases respectively, with zero
  engine or reference expectation mismatches.
- [x] Run `go test ./...`, `go vet ./...`, focused semantic/template/callable race
  tests, rule-inventory/style documentation checks, and PHP Strom sibling
  server tests/vet.
- [x] Compare production-registry corpus snapshots against the preceding
  structured-function commit: Composer has zero issue-set differences across
  532 files. Symfony has 10,026 files (one unchanged parse-error file), with
  nine changed files, 12 removed diagnostic locations, five refined messages
  at existing locations, and no new diagnostic locations. These are intentional
  semantic changes, not a claim of exact Symfony issue-set parity.

- [x] Support PHPDoc class-constant types (`self::CONST_*`, `static::CONST_*`,
  `parent::CONST_*`, `ClassName::CONST_*`, `ClassName::CONST`) and utility
  types (`int-mask<...>`, `int-mask-of<...>`, `key-of<...>`, `value-of<...>`)
  across Level-2 PHPDoc validation, name resolution, and Level-5+ argument/return
  checking, with lazy constant-value expansion, `<` fast-path guards on generic
  parsing, and differential fixtures at levels 2 and 5 (121/121 and 111/111).
  Verified on `composer-src` (`cmd/phpstan-compat` levels 2/3/5/8: -85/-90/-113/-113
  engine-only false positives, F1 +0.62pp to +0.82pp) and `symfony` snapshots.

- [x] Fix PHP embedded-assignment precedence (`false !== $pos = ...`, `$a && $file = ...`, `null ?? $c = ...`, `!$a = ...`) in `syntax/expr.go` and extend `analyse/variable_flow.go` with true/false condition-state splitting (`&&`/`and`, `||`/`or`, `!`, `isset`, `empty`), `??`/`??=` LHS suppression, `apcu_fetch` out-param, and scoped receiver-class tracking for method by-reference parameters, plus zero-allocation 2-state flow joins (`joinedTwoVariableFlowStates`).
  Verified with new Level-1 differential fixtures (48/48 engine-only, both new cases matching PHPStan 2.2.16), `composer-src` `cmd/phpstan-compat` (-380 engine-only `Level1.Variables` across levels 1/2/3/5/8; Level-1 F1 9.29% -> 22.56%, +13.27pp; reviewed F1 9.77% -> 25.64%, +15.87pp; 0 exact matches lost), Composer/Symfony corpus snapshots (-395 / -1,977 `Level1.Variables`, 0 added), and interleaved `wordpress-develop` cold benchmark (1166.9ms -> 1170.9ms, CV 0.021, peakRSS 368.6MB -> 369.6MB).

These slices do not complete the first milestone or the broader roadmap item.
Next, continue PHPDoc/type semantics with explicit regression/reference evidence
for unsupported union structures, dependent bounds, and generic callback
contracts before moving to flow or interprocedural work. Arguments without
recoverable generic context and static-method argument checking remain partial.
The latest level-8 PSL comparison (2026-10-31T20:34:43Z) analyzed all 1,775
selected files without parse/read failures and reports 150 engine-only
`A.ARG.TYPE` plus 7 `A.RETURN.TYPE` findings. Against the freshly pulled
`main` baseline, this batch removes 144 argument and 64 return findings with
regression fixtures and clean controls and adds none in those families. The
remaining source locations and release-wide diagnostic gate stay open in
[reviewed corpus quality](docs/reviewed-corpus-quality.md).

### Nullable structured parameter slice

- [x] Verify top-level and nested nullable generic parameter inference against
  the pinned PHPStan 2.2.16 level-3 pack: all 58 cases conform. A nested
  `list<list<Value>|null>` fixture adds one exact diagnostic match that the
  preceding draft missed, without reporting its clean control. Only a single
  generic arm with nullable syntax is unwrapped; other unions remain conservative.
- [x] Compare all-rule engine snapshots with the pre-slice `main` at `0a95ce3a`
  against the manifest-pinned Composer (532 files) and Symfony (10,026 files)
  checkouts. Both issue sets are unchanged; Symfony retains one known malformed
  test fixture. This is engine regression evidence, not corpus-wide PHPStan parity.
- [x] Cover nullable nested-list argument compatibility at level 5 in the
  union and question-mark forms, with an incompatible bound control. The
  guarded fallback does not change return locations or general union subtyping.
- [x] Check exact source locations for direct named template results on
  multiline single returns. Four of seven diagnostic locations in the focused
  PHPStan 2.2.16 nullable-generic matrix now match at both levels 3 and 5
  (previously zero); the other three return diagnostics are still missing.
  Composer and Symfony engine snapshots remain unchanged.
- [x] Infer from known nested nullable lists when the corresponding parameter
  also has a compatible nullable arm, preserving bounds and the unsupported
  union boundaries. PHPStan 2.2.16 confirms two additional exact return
  diagnostics at both levels 3 and 5, with no extra diagnostics in the focused
  fixture. This is separate from fixture expectation conformance.
- [x] Verify the location of single incompatible returns against PHPStan
  2.2.16. Exact file, line, and identifier-family matches increase from 44/58
  to 57/58 fixtures at level 3. Level 5 stays at 108/109. The Composer and
  Symfony snapshots contain 24 and 262 relocated diagnostics respectively,
  with identical counts, analysis findings, and parse-error accounting.
- [ ] Keep strict diagnostic identifier/location matching separate from
  expectation conformance and review the unsupported return cases.
- [ ] Review the remaining pinned PSL corpus differences and complete the wider
  PHPStan/release gates; the fixture slice does not establish general union
  inference or full parity.

## Deferred release work

- The full-analyser 1.0 release is not authorized by this reprioritization. Continue its separate correctness, reviewed-corpus quality, performance/resource, compatibility, packaging, and publication gates only after this roadmap item is completed or the user changes priority again.
- Do not claim completion based on unit tests alone: keep full corpus accounting, differential parity, race safety, and reproducible performance evidence as release gates.
