<p align="center">
  <img src="docs/assets/tusk-logo.png" alt="Tusk logo" width="180">
</p>

<h1 align="center">Tusk</h1>

A PHP parser, code-style checker, and project-aware static analyzer written in Go.

Tusk parses PHP into a lossless concrete syntax tree and a lower-level AST, applies configurable style rules, and analyzes symbols, PHPDoc types, and control flow across a project. It provides the analysis engine used by the `analyze` command and the PHP Strom language server, with diagnostics emitted in deterministic source order.

The long-term target is a production-grade, full PHP static analyzer. The active implementation checklist is in [plan.MD](plan.MD); future work and sequencing are maintained in the [project roadmap](roadmap.md).

## Features

- **AI integration** — [Connect an MCP client](docs/mcp.md) to check PHP, infer types, trace callers and callees, assess change impact, follow definitions and references across files, search rules, preview validated whitespace fixes and method renames and validate multi-file edits locally. Use `-root PATH -cache` for persistent navigation and add `-watch` on Linux to speed up repeated queries and refresh individual changed PHP files. Use `tusk_search` to find implementations and signatures, then `tusk_context` for a symbol summary. Project diagnostics reuse unaffected results in memory. Build with `go build -o tusk-mcp ./cmd/tusk-mcp`.
- **PHP parsing:** a lossless concrete syntax tree with a PHP 8.3 grammar baseline and selected PHP 8.4 syntax, source-preserving trivia, AST lowering, and source positions. See the [1.0 compatibility contract](docs/compatibility-1.0.md) for supported scope and known boundaries.
- **Editor support:** tolerant parsing with error nodes, reusable parse results, and the shared analysis engine used by the [PHP Strom language server](https://github.com/ayanozturk/vscode-php-strom).
- **Project analysis:** cross-file symbol resolution, PHPDoc types and aliases, generic and shape types, argument/return/property checks, and control-flow narrowing and joins.
- **Configurable diagnostics:** analysis levels 0–10 plus unlevelled rules, deterministic diagnostic ordering, and stable command exit codes.
- **Code style:** configurable style rules, including the PSR-12 checks documented below.
- **Developer tooling:** command-line project discovery, configuration inspection, file listing, style-rule inventory, corpus checks, and benchmarks.

The analyzer is under active development; see [plan.MD](plan.MD) for the current implementation scope and known acceptance gates. Release scope and the open 1.0 readiness checks are tracked in [docs/releasing-1.0.md](docs/releasing-1.0.md).

## Installation

Building from source requires Go 1.27 or newer. GNU Make is needed for the `make build` command.

```bash
git clone https://github.com/ayanozturk/tusk.git
cd tusk
go mod download
make build
```

The resulting executable is `tusk` (`tusk.exe` when built for Windows). Without Make, build it directly with `go build -o tusk .` (use `tusk.exe` as the output name for Windows).

## Usage

The command is optional; with no command, `tusk` runs `style`. Project commands use the configuration found in the current working directory, or the file supplied with `-config` before the command.

| Command | Purpose |
| --- | --- |
| `init` | Create the default `tusk.yaml` in the current directory |
| `style [file]` | Check style for the configured project or one file |
| `analyze [file-or-folder]` | Analyze the configured project; an optional path limits reported files |
| `ast [file]` | Print the lowered AST for configured files or one file |
| `tokens [file]` | Print lexer tokens for configured files or one file |
| `config` | Print the effective configuration |
| `list-files` | List files selected by the effective configuration |
| `list-style-rules` | List registered style rule codes; no config is needed |

### Project configuration

#### Pointing tusk at your project

Commands that scan or inspect a project require a config in the current working directory unless `-config` is supplied. The CLI does not search parent directories or the executable's directory. It discovers only `tusk.yaml`; other filenames are not read automatically.

To create the default `tusk.yaml` in the current directory, run:

```bash
./tusk init
```

Edit `tusk.yaml`'s `path` to point to the PHP project root. To use a config in another location, pass `-config path/to/tusk.yaml` before the command name.

To inspect which config, path, extensions, ignore list, rules, and analysis level are actually in effect, run:

```bash
./tusk config
```

To print exactly which files the resolved config will scan:

```bash
./tusk list-files
```

#### Running the style checker

```bash
./tusk
```

Optionally export the report into a file:

```bash
./tusk -o report.log
```

### Run from source without building

From the repository root, run the CLI with Go and specify the project config:

```bash
go run . -config path/to/tusk.yaml analyze
```

For the style checker, omit `analyze` or pass `style`. The equivalent Make target is `make run ARGS="-config path/to/tusk.yaml analyze"`.

### Static analysis

The [diagnostic fixture packs](docs/analyser-capability-matrix.md#evidence-contract)
track the latest stable PHPStan release across levels 0–8. The scheduled
comparison checks for new releases daily. Local Go tests stay offline with
respect to PHPStan. The [rule-class compatibility ledger](docs/phpstan-rule-coverage.md)
tracks reviewed PHPStan rule implementations. See the [rule guide](docs/rules/README.md) for rule-by-rule
coverage and [compatibility-1.0.md](docs/compatibility-1.0.md) for Go API and
index cache notes.

Level 0 includes [variadic parameter order](docs/rules/level-0.md#variadic-parameter-order)
checks and [class-like name and import collisions](docs/rules/level-0.md#class-like-name-and-import-collisions).

Run project-aware static analysis for the files selected by the resolved config:

```bash
./tusk analyze
```

Or analyze one file using the same project pipeline:

```bash
./tusk analyze src/Example.php
```

Or scope the analysis to a subfolder (the whole project is still indexed for cross-file symbol resolution, but only files under `src/Module` are reported on):

```bash
./tusk analyze src/Module
```

The folder walk respects the configured `extensions` and `ignore` lists, so `./tusk analyze src` and a config pointed at `src` produce the same file set.

Set `analysis_level` to zero or greater to run rules up to that level. Leaving it unset runs every registered analysis rule.

```yaml
path: ./src
extensions:
  - php
analysis_level: 0
```

The analyzer parses each selected file once, builds one immutable project snapshot, and emits diagnostics in deterministic source order. Exit code `0` means clean, `1` means analysis or parser findings, and `2` means an invocation, configuration, discovery, or file-read failure.

#### Stock PHPStan rule-class parity

**Snapshot:** PHPStan 2.4.1; 330 distinct stock rule classes across levels 0–10. The class ledger is the source of truth. This is not a percentage of PHP programs analysed correctly.

| Class status | Classes | Share of 330 |
| --- | ---: | ---: |
| Full | 4 | 1.2% |
| Partial | 21 | 6.4% |
| Unsupported | 0 | 0.0% |
| Unreviewed | 305 | 92.4% |
| **Total** | **330** | **100%** |

These are registered PHPStan class counts, not diagnostic-fixture executions. The 1,196 pinned fixture executions are separate regression evidence and are not the parity denominator. Keep this compact snapshot in sync with the canonical [PHPStan rule-class compatibility ledger](docs/phpstan-rule-coverage.md), updating both in the same PR whenever the reference, registry or class statuses change.

#### Analysis rules by PHPStan level

The counts below are registered engine rules, not PHPStan error-identifier counts. A single engine rule can cover several PHPStan identifiers through one shared traversal. “Cumulative” reflects the rules enabled when `analysis_level` is set to that level. Unlevelled rules run only when `analysis_level` is omitted.

For a rule-by-rule guide with examples and reasons for each check, start at the [rule documentation index](docs/rules/README.md). It links to the analysis rules by level and to the style rule guide.

<!-- analysis-rule-level-table:start -->
| PHPStan level | Rules introduced | Cumulative levelled rules | Detail |
| ---: | ---: | ---: | --- |
| 0 | 3 | 3 | [Level 0 rules](docs/rules/level-0.md) |
| 1 | 2 | 5 | [Level 1 rules](docs/rules/level-1.md) |
| 2 | 17 | 22 | [Level 2 rules](docs/rules/level-2.md) |
| 3 | 5 | 27 | [Level 3 rules](docs/rules/level-3.md) |
| 4 | 2 | 29 | [Level 4 rules](docs/rules/level-4.md) |
| 5 | 1 | 30 | [Level 5 rules](docs/rules/level-5.md) |
| 6 | 5 | 35 | [Level 6 rules](docs/rules/level-6.md) |
| 7 | 1 | 36 | [Level 7 rules](docs/rules/level-7.md) |
| 8 | 1 | 37 | [Level 8 rules](docs/rules/level-8.md) |
| 9 | 1 | 38 | [Level 9 rules](docs/rules/level-9.md) |
| 10 | 0 | 38 | [Level 10 rules](docs/rules/level-10.md) |
| Unlevelled | 4 | 42 total registered | [Unlevelled rules](docs/rules/unlevelled.md) |
<!-- analysis-rule-level-table:end -->

Run `go run ./cmd/rule-inventory` after adding or moving an analysis rule. The Go test suite compares this table and each detail page's inventory metadata with the live registry. It also checks that every registered analysis and style rule has a documented entry, example, and rationale. Update the entry and coverage notes in the same change as any rule addition, removal, rename, or behavior change; see the rule-documentation instructions in [AGENTS.md](AGENTS.md).

### Listing All Style Rules

List the registered style rule codes supported by this tool:

```bash
./tusk list-style-rules
```

The [style rule guide](docs/rules/style.md) explains every registered style check, with an example and why it helps. You can enable or disable codes under `rules:` in the selected config file; if the setting is omitted, all registered style rules run.

### Inspecting syntax

Print the lowered AST for one PHP file:

```bash
./tusk ast path/to/Example.php
```

To check all files selected by the project configuration, use `./tusk` (style checks) or `./tusk analyze` (project-aware analysis). Use `./tusk -p 4 analyze` to set the worker count; by default it uses the number of CPUs visible to Go.

### Compatibility Metrics

First, fetch the pinned corpora (not committed to this repository — see [test_projects/manifest.json](test_projects/manifest.json)):

```bash
go run ./cmd/fetch-test-projects
```

To track parser compatibility progress across the checked-in corpus under `test_projects`, run:

```bash
make compat-metrics
```

This prints overall file compatibility, per-project compatibility, total parse errors, and a small sample of the first failing files per project.

You can also emit a machine-readable snapshot for tracking over time:

```bash
go run ./cmd/compat-metrics -json -output compatibility-report.json
```

Useful flags:

- `-root` to scan a different corpus root
- `-workers` to control parallelism
- `-top` to control how many failing-file examples are shown per project

Parser compatibility and PHPStan diagnostic compatibility are separate metrics. To report a corpus-scoped `Level N: X% PHPStan compatible`, use the exact-location precision/recall/F1 report documented in [docs/phpstan-compatibility-metric.md](docs/phpstan-compatibility-metric.md):

```bash
go run ./cmd/phpstan-compat \
  --root /path/to/project \
  --paths src,tests \
  --index-paths vendor \
  --phpstan-bin /path/to/project/vendor/bin/phpstan \
  --phpstan-config /path/to/project/phpstan.neon
```

### Full-Analyser Benchmark

Performance is tracked against our own best accepted results. For each change, use the same pinned workload and environment, confirm complete file and diagnostic parity, and keep timing and peak memory at or better than the current best. The [1.0 release checklist](docs/releasing-1.0.md) defines the measurement gate.

To measure the analysis engine itself (not the style checker) against the checked-in `test_projects` corpus — index-only, process-cold full analysis, and warm-loop full analysis, with timing, RSS, and diagnostic counts per the [rolling performance process](roadmap.md#5-improve-and-maintain-full-analysis-performance):

```bash
go run ./cmd/benchmark --root test_projects/symfony --json --output benchmark-report.json
```

Or a human-readable summary:

```bash
go run ./cmd/benchmark --root test_projects/phpunit
```

For a selected-path workload, pass the same source/include boundary used by the reference analyser. Paths are relative to `--root`; missing paths fail instead of silently shrinking the corpus:

```bash
go run ./cmd/benchmark \
  --root test_projects/wordpress-develop \
  --paths src,tests,vendor \
  --excludes src/js \
  --json
```

Cold-full-analysis runs each re-exec the binary as a fresh subprocess (10 by default) so no in-process cache state leaks between measured runs. The parent times the entire child lifetime, including startup, discovery, reads, parsing, indexing, analysis, reduction, and result serialization. Warm-full-analysis loops the indexed analysis pipeline in a single process after one unmeasured warmup iteration. Incremental-edit timing is reported as unsupported — the engine has no incremental invalidation API yet.

### Pinned Benchmark Corpora

`test_projects/*` (other than `manifest.json`) are fetched on demand, not committed — each is large (tens to hundreds of MB) and Git has no reliable way to pin an external directory's exact revision without either committing its full content or a real submodule. `go run ./cmd/fetch-test-projects` reads `test_projects/manifest.json` and checks out each project's exact pinned commit (a shallow, single-commit fetch, not a full clone) into `test_projects/<name>`, skipping projects already at the pinned commit. The manifest records the parser's required workloads (`php-standard-library`, `wordpress-develop`, `magento2`) alongside representative framework corpora (Composer, Drupal, Laravel, PHPUnit, Symfony), each with its exact commit per the [rolling performance process](roadmap.md#5-improve-and-maintain-full-analysis-performance).

```bash
go run ./cmd/fetch-test-projects                       # fetch everything in the manifest
go run ./cmd/fetch-test-projects --only psl,magento2    # fetch a subset
go run ./cmd/fetch-test-projects --force                # re-fetch even if already at the pinned commit
```

To re-pin a project to a newer revision, update its `commit` (and `ref`, for readability) in `test_projects/manifest.json` and re-run with `--force`.

Useful flags:

- `--root` corpus root to scan
- `--paths` comma-separated paths within the root to scan
- `--excludes` comma-separated paths within the root to exclude
- `--level` analysis rule level filter (`-1` = run every registered rule)
- `--cold-runs` number of measured process-cold runs (contract minimum is 10)
- `--warm-iterations` in-process warm-loop iterations, including the unmeasured warmup
- `--skip-cold` skip the process-cold subprocess runs for a quick check
- `--cpuprofile`/`--memprofile` write a `go tool pprof`-compatible CPU or heap profile from a single in-process full-analysis run (bypasses the cold/warm harness so the profiler attaches directly to the profiled work); pair with `--profile-iterations` to profile several in-process passes at once

For a faster syntax-optimization feedback loop, run `make syntax-bench-quick`.
It preloads a deterministic 128-file WordPress sample, includes the largest-file
tail, verifies lossless identity before timing, and reports CST parsing, AST
lowering, and combined allocations separately. Override the sample with
`SYNTAX_BENCH_ROOT=/path`, `SYNTAX_BENCH_FILES=256`, or
`SYNTAX_BENCH_COUNT=10`. Use this directional benchmark to reject weak ideas;
the full corpus identity, accounting, and cold-CV protocol remains the gate for
accepted performance claims.

### Configuration

File scanning is controlled by the selected config file (by default, `tusk.yaml`):

```yaml
path: .
includes: []
extensions:
  - php
ignore:
  - vendor
  - node_modules
  - cache
  - .git
rules:
  - all
analysis_level: 0
```

- `path`: Directory to scan
- `includes`: Additional index-only files/directories for symbol resolution. Composer `vendor` and the nearest `composer.json` autoload PSR-4, PSR-0, and classmap paths are indexed automatically; those files do not receive diagnostics.
- `extensions`: File extensions to include
- `ignore`: Directories to skip
- `rules`: Style rule codes to run (`all` runs every registered style rule)
- `analysis_level`: Cumulative PHPStan analysis level (`0`–`10`), or omit/`null` to run all registered analysis rules

See the [configuration schema](docs/compatibility-1.0.md#configuration-schema) for additional keys such as `path_mappings` and `overrides`.

### Programmatic Usage

```go
package main

import (
    "fmt"

    "github.com/ayanozturk/tusk/printer"
    "github.com/ayanozturk/tusk/syntax"
)

func main() {
    src := []byte(`<?php
    function test($param) {
        echo "Hello, $param!";
    }`)

    nodes, diags := syntax.ParseAST(src)

    if len(diags) > 0 {
        fmt.Println("Parsing errors:")
        for _, d := range diags {
            fmt.Printf("\t%s\n", d.Message)
        }
        return
    }

    printer.PrintAST(nodes, 0)
}
```

### Editing PHP documents

Use `syntax.ParseDocument` for repeated edits or queries on the same file.
The snapshot owns its input. Reads are safe concurrently. Treat all returned
views as read-only.

```go
doc := syntax.ParseDocument([]byte("<?php function f() { return 1; }"))
fn := doc.FunctionAt(21) // lower just f
next, err := doc.Edit(syntax.Span{Start: 28, End: 29}, []byte("42"))
if err != nil {
    panic(err)
}
fmt.Println(fn.Name, syntax.Print(next.Root()))
nodes := next.AST() // lower and cache the complete AST on demand
fmt.Println(len(nodes))
```

Offsets are zero-based bytes and the end is exclusive. An edit inside a
function or method can reuse unchanged subtrees. A signature change, a
damaged boundary or a snapshot with diagnostics triggers a new parse.
Each edit copies the source and rebuilds line offsets. AST positions and
caches belong to a single snapshot. Release old snapshots when no longer needed.

`doc.Root()` and `doc.Diagnostics()` need no AST. `doc.Tokens()` lexes once on
demand and caches the positioned stream. The compact document leaves
`doc.Root().File.Tokens` nil. Use `syntax.Parse` or `syntax.ParseAndLower`
when an existing caller expects that field to be populated.

## Project Structure

```
tusk/
├── analyse/     # Static analysis rules, symbol index, type & flow inference
├── ast/         # Lowered AST node definitions and PHPDoc parser
├── cmd/         # Developer tools, benchmarks, differential runners, and tusk-mcp
├── command/     # CLI command handlers
├── config/      # Configuration loading and resolution
├── diag/        # Diagnostic types and formatting
├── docs/        # Rule guides, compatibility contract, and benchmark reports
├── lexer/       # PHP tokenizer
├── overrides/   # Per-diagnostic override filtering
├── phpstubs/    # Curated PHP built-in symbol stubs
├── printer/     # AST and source printers
├── sharedcache/ # Shared line and parse caches
├── style/       # Code-style rules
├── syntax/      # Lossless CST parser, document API, and AST lowering
├── testdata/    # Differential and regression fixtures
├── token/       # Token type definitions
└── main.go      # CLI entry point
```

## AST Node Types

### Core Nodes

- `Node` - Base interface for all AST nodes
- `Position` - Line/column/offset information

### Expression Nodes

- `Identifier` - Variable or function names
- `VariableNode` - PHP variables ($var)
- `StringLiteral` - String literals
- `InterpolatedStringLiteral` - Strings with variable interpolation
- `IntegerLiteral` - Integer literals
- `FloatLiteral` - Floating-point literals
- `BooleanLiteral` - Boolean literals (true/false)
- `NullLiteral` - Null literal
- `BinaryExpr` - Binary expressions
- `FunctionCall` - Function calls

### Statement Nodes

- `FunctionNode` - Function declarations
- `ParameterNode` - Function parameters
- `AssignmentNode` - Variable assignments
- `ExpressionStmt` - Expression statements
- `ReturnNode` - Return statements
- `IfNode` - If statements
- `ElseIfNode` - Elseif clauses
- `ElseNode` - Else clauses
- `WhileNode` - While loops
- `CommentNode` - Comments

## Contributing

Contributions are welcome! Please feel free to submit a Pull Request.

## License

This project is licensed under the MIT License - see the LICENSE file for details.
