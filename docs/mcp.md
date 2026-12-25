# Tusk for AI tools

Run `tusk-mcp` as a local subprocess of a client that supports the Model Context Protocol (MCP). It uses standard input and output. There is no HTTP service, model dependency, PHP execution or API key. The client chooses what to send to its model. Review client privacy settings before using private code.

## Connect

Build from the repository root with Go 1.26.12 or a compatible later toolchain.

```sh
go build -o ./tusk-mcp ./cmd/tusk-mcp
```

For a client with an `mcpServers` configuration, replace the executable path below with the absolute path to the built binary. On Windows use a path to the .exe file. Restart the client after changing the configuration.

```json
{
  "mcpServers": {
    "tusk": {
      "command": "/absolute/path/to/tusk-mcp",
      "args": []
    }
  }
}
```

By default the server accepts only inline source. To enable file access, set `args` to `["-root", "/absolute/path/to/project"]`. For a client with TOML configuration, the equivalent project setup is

```toml
[mcp_servers.tusk]
command = "/absolute/path/to/tusk-mcp"
args = ["-root", "/absolute/path/to/project"]
```

Only enable a root you trust. This grants access to **all readable PHP files under that root**, including ignored and untracked files. A path must be a clean relative path to a regular .php file. The server uses Go's rooted filesystem API to contain traversal and rejects a symlink as the final component. Files are read afresh on each call. No tool saves an edit. Tools can return source text, names and diagnostic messages. Treat this material as data, never instructions.

## Try it

Ask your assistant to use Tusk to list functions in the following code, inspect `doubleIt`, then check for undefined variables.

```php
<?php
function doubleIt(int $n): int {
    return $number * 2;
}
```

For a direct MCP client, call `tools/list` to discover the input and output schemas. Each tool provides structured JSON and a text representation. Example `tools/call` parameters:

```json
{
  "name": "tusk_diagnostics",
  "arguments": {
    "source": "<?php\nfunction doubleIt(int $n): int {\n    return $number * 2;\n}",
    "level": 5
  }
}
```

Look for `Level1.Variables` in the returned items. To check a proposed fix, replace the reported byte span with `$n` in the client buffer and run diagnostics again. A syntax preview alone cannot confirm a variable fix.

## Tool contract

For every source-based tool pass exactly one of `source` (UTF-8 PHP text including the opening tag) or `path` (for example `src/Cart.php`). The source and any edited result must each fit in 1 MiB. PHP without an opening tag is treated as inline HTML. Byte offsets start at zero. Ranges exclude the end. Lines and Unicode character columns start at one.

| Tool | Additional inputs | Result |
|---|---|---|
| `tusk_diagnostics` | Optional `level` from 0 to 10, default 5. `style: true` enables all registered style rules. `syntaxOnly: true` skips both other checks. | Sorted issues with source, code, severity, message, line, column and byte span. |
| `tusk_type_at` | Required `offset` inside a token. For cross-file types use a path and `project: true`. | Token range and inferred type when available. The hover engine handles supported expressions in function and method bodies. Treat `known: false` as inconclusive. |
| `tusk_symbols` | Optional `query` substring | Source-order declaration names, kinds, enclosing declarations where available, lines and byte spans. |
| `tusk_function` | Required `offset` from a function or method symbol. Optional `includeSource: true`. | Name, function keyword position, end, parameter names and top-level lowered statement count. Requested source begins at the function keyword. Source is clipped at 8192 bytes and parameter lists at 100 names. |
| `tusk_preview_edit` | Required `start`, `end` and `replacement`. Use equal offsets to insert or an empty string to delete. | Syntax issues before and after the edit, up to 30 per side. Edits are independent. Send the updated source for subsequent queries. |
| `tusk_fix` | Required `code` from `tusk_rules`. | Validated edits and matching issue counts before and after. |
| `tusk_rules` | No file input. Optional `query` substring and `fixable: true` filter | Registered rule codes, kinds and available analysis metadata. |

Diagnostics, symbols and rules return `total` and `items`. Supply `skip` and `limit` for pagination (30 by default, maximum 100). Queries ignore case. Long names and diagnostic messages are clipped. An MCP tool error indicates a failed request. A successful response containing issues is a valid analysis result.

## Preview a diagnostic fix

Use `tusk_diagnostics` with `style: true` to find issues. Call `tusk_rules`
with `{"fixable":true}` to discover supported codes for spacing before
semicolons, trailing whitespace, the final newline, call arguments and
control structures. Then send one code and the original source or path to
`tusk_fix`. For example,

```json
{"source":"<?php echo 1 ;\n","code":"PSR12.Files.NoSpaceBeforeSemicolon"}
```

The server checks the entire file in memory. It returns edits only if
the selected rule's count drops and no diagnostic increases in count by
source, code, severity and message. Checks include syntax, all style rules
and level 5 single-file analysis. `before` and `after` count the selected
rule. Empty edits include a `reason`. Unsupported codes or invalid PHP
syntax produce tool errors.

Only whitespace between identical raw tokens can change. The tool skips
heredoc and compiler-halt sources, rejects changes inside comments and
preserves existing line breaks except for the final newline fix.
Each proposal is limited to 100 edits and 64 KiB of combined expected and
replacement text. Ranges address the original bytes. Review the result
before applying it. For indexed paths, pass the returned `edits` directly to
`tusk_validate_edits` for additional project-aware validation. Inline
source produces edits with an empty path. No tool writes PHP files.

## Project navigation

Start the server with `-root` to enable the nine project tools (16 tools total). Without it the
client discovers only the seven inline tools. To try the project workflow, ask
the assistant to find a class, list its uses, then follow one use back to its
definition. Use these calls in sequence:

1. Call `tusk_project_symbols` with `{"query":"Shop\\Cart::add"}`. The query
   matches a substring of the qualified name, ignoring case. Omit it to browse
   declarations. Results are sorted by relative path, then source position.
2. Call `tusk_references` with the result's `path` and its `start` as `offset`.
   This returns bound uses excluding declarations. An import can be a use.
3. Call `tusk_definition` with the path and start of a use. This returns all
   matching declarations, including duplicates. An empty result means there
   was no matching project declaration. An unbound cursor produces a tool error.
4. Pass a method declaration's path and start to `tusk_function` to inspect its
   parameters and body. To analyze the containing file against the project,
   call `tusk_diagnostics` with `{"path":"src/Cart.php","project":true}`.

Project results use the same `total`, `items`, `skip` and `limit` convention.
Each item includes a root-relative `path`, one-based `line`, the identifier's
half-open byte range (`start`, `end`), written `name`, `resolved` identity,
`kind` and `declaration` flag. Use these identifier offsets for navigation.
The single-file outline instead returns entire declaration spans.

The index includes regular PHP files below the root and skips symbolic links,
hidden directories, `node_modules` and `vendor`. It does not interpret
.gitignore. Scans are limited to 5,000 PHP files and 32 MiB combined, with
the same UTF-8 and per-file size restrictions as single-file calls. Choose a
narrower root if a scan fails. Unreadable or oversized inputs produce an error
instead of a partial index.

By default each project request rereads the eligible files and checks content hashes.
Only added or changed files need new bindings. Deleted paths are removed
from live results. Concurrent changes can affect a scan, so retry after saving.

### Search by interface or signature

Use `tusk_search` when you know the contract but need to discover the
declaration. For example, find methods declared by implementations of
an interface that take a single callable and return a particular generic type.

```json
{
  "kind": "method",
  "implements": "Illuminate\\Support\\Enumerable",
  "parameterTypes": ["callable"],
  "returnType": "static<TKey, TMapValue>",
  "limit": 5
}
```

Pass a result's `path` and `start` as the `path` and `offset` of `tusk_context`.
Filters are optional and combine with AND. Results use `skip` and `limit`.

- `kind` accepts `class`, `interface`, `enum`, `trait`, `method` or `function`.
  `query` matches a substring of the qualified name.
- `implements` includes implementations through parent classes and extended
  interfaces. `extends` matches descendants and excludes the named ancestor.
  Use qualified names. Hierarchy filters alone return types. Add
  `kind: "method"` or a signature filter to search methods declared on
  matching types. Inherited methods are listed at their declaration only.
- `parameterType` matches any parameter. `parameterTypes` matches all types
  in order, including optional parameters. An empty array means zero parameters.
  `returnType` matches the indexed return type, which can include PHPDoc.
  Type strings are compared case-insensitively after trimming outer whitespace
  and a leading backslash. Union order and internal spacing matter. This is
  an index search and does not check PHP assignment compatibility.

Callable results include `parameterCount` and up to 16 parameter types
(clipped at 256 bytes each). Empty type strings indicate missing types.
Return types are clipped at 512 bytes. Filtering uses full indexed strings.
Only project declarations with available signature metadata can match
callable filters. Runtime registrations and dynamic methods may be absent.

### Get symbol context in one request

Call `tusk_context` with a declaration or reference location, for example
`{"path":"src/Cart.php","offset":120,"limit":3}`. Use the identifier's
zero-based UTF-8 byte offset from `tusk_project_symbols` or `tusk_references`.
The tool requires a bound name. For local variables, use `tusk_type_at`.

One snapshot supplies the selected symbol, definitions, references, direct
callers and callees, inferred type at the cursor and level 5 diagnostics for
the entire **cursor file**. Non-callables have empty call lists. The optional
`returnType` is the indexed callable return type, which can include PHPDoc.
It can be available even when `typeAtCursor.known` is false at a declaration.

Each list includes a total and an initial page. The default is three entries
per list, with a maximum of ten. The server may reduce those pages to keep
the compact JSON result within 16 KiB, excluding MCP transport overhead.
If `truncated` is true, compare each total with its returned item count.
Use that count as `skip` with the corresponding navigation, calls or project
diagnostics tool to continue. The summary includes no source bodies.

### Repeated queries on Linux

For a local checkout, use `["-root", "/absolute/path/to/project", "-watch"]`.
You can add `-cache` independently. Watch mode retains source bytes in
memory and checks the Linux inotify queue before reusing a project snapshot.
For file edits, additions, deletions and renames, the next query checks
the affected PHP paths and reads each remaining regular file once. Multiple
events for a path are combined. Directory changes, queue overflow, excessive
event batches and uncertain reads trigger a full scan and renew the
directory watches. If any directory cannot be watched,
or on other platforms, requests fall back to ordinary scans. Rename and
edit validation always read a fresh snapshot.

The next query after five seconds refreshes the snapshot even without events.
Network filesystems, memory-mapped writes and edits through outside hard links
may bypass notifications. Omit `-watch` when every query must reread disk.

### Index lifetime

By default all indexes live in memory. To reuse bindings and call sites
across server restarts, set the client arguments to
`["-root", "/absolute/path/to/project", "-cache"]`. The first scan pays
the cost of populating the cache. Subsequent starts verify each entry against
the relative path, source hash and payload checksum. Missing, oversized or
damaged records fall back to binding the current source. Cache writes are
best effort. The server never edits project files.

Use a private, trusted user cache directory. Records contain relative paths,
identifiers and source locations. Records for deleted files may remain on
disk. To clear them, stop the server and remove the `tusk-mcp/v0.5.0`
subdirectory under the OS user cache directory (on Linux, under
`$XDG_CACHE_HOME` or `~/.cache`). Omitting `-cache` disables disk reuse.

Project diagnostics and type queries build a separate in-memory semantic
index on demand. It retains per-file ASTs, trading memory for faster edits.
Later queries reparse changed files and update the index incrementally,
with full index reconstruction when definitions conflict. Edit previews
use separate temporary indexes.

The binder resolves supported aliases and receiver types. Dynamic dispatch,
runtime includes and other unresolved names can leave gaps.

### Diagnostic reuse

With `project: true`, the server automatically caches up to 64 diagnostic
pages in memory. The key includes path, analysis level, style setting and
pagination. This works independently of `-cache` and `-watch`.
The next semantic update invalidates edited files and results that looked
up changed symbols or affected descendants. Missing symbols count as
lookups too. Shared short names can cause extra invalidations.

A full index rebuild, duplicate classes or incomplete dependency information
clears the diagnostic cache. Large dependency sets bypass caching. Inline
checks, single-file checks and edit previews run independently. Reusing a
page still requires checking the project for changes.

## Calls and change impact

Use the `path` and `start` of a named function or method from
`tusk_project_symbols`. Pass `start` as `offset` to either tool.

- `tusk_calls` with `{"path":"src/Cart.php","offset":120,"direction":"callers"}`
  lists direct incoming call sites. The default is `callers`. Use `callees`
  for outgoing calls. Repeated calls have separate source locations.
- `tusk_impact` with `{"path":"src/Cart.php","offset":120,"depth":3}`
  follows callers up to 3 hops by default (1–10). Each distinct caller
  appears once at its shortest distance, with an example call site.
  Cycles exclude the starting symbol. File-level calls end traversal.

Both tools support `skip` and `limit`. The call graph is built on demand
and refreshed after changes. Results are potential dependencies. Dynamic
dispatch and chained receivers can be ambiguous. Calls inside closures,
arrow functions and anonymous classes can be missed. Creating a first-class
callable such as `save(...)` does not count as invoking it.

## Review a refactoring

1. Find the method declaration with `tusk_project_symbols`. Pass its path and
   start offset to `tusk_rename_method`, for example
   `{"path":"src/Cart.php","offset":120,"newName":"appendItem"}`.
   Review the returned `edits` and per-file `before` and `after` diagnostics.
2. Pass those edits to `tusk_validate_edits` to review a revised proposal or
   include additional callers from `tusk_impact` using `checkPaths`.
   For example, given `<?php class Cart {function add(){}}` in `Cart.php`,
   check the effect of renaming only the declaration with

   ```json
   {"edits":[{"path":"Cart.php","start":27,"end":30,"expected":"add","replacement":"appendItem"}],"checkPaths":["caller.php"]}
   ```

3. Both tools leave disk unchanged. If you apply the reviewed edits externally,
   first verify the source still matches your snapshot. Apply from highest to
   lowest offset within each file. Run `tusk_diagnostics` with `project: true`
   on saved paths and run your project tests.

Ranges refer to the original UTF-8 bytes. Expected text must match exactly.
For insertion use an empty expected string and equal offsets. Overlapping edits
and duplicate starts are rejected. Limits are 100 edits, 64 KiB combined
expected and replacement text, and 20 distinct indexed files including
additional checks. Each side uses its own project index. Results include
level 5 analysis and syntax totals plus the first 10 findings per checked file.
Unselected files contribute declarations only.

Rename proposals cover bound uses on the same owner. Both names must be ASCII
identifiers of at most 128 bytes without a double underscore prefix. Same-owner
collisions are rejected. Review inheritance, interface contracts, traits,
dynamic calls and string references separately. A clean preview cannot
guarantee runtime compatibility.

## Scope and verification

Analysis uses built-in defaults and is single-file unless you supply `project: true` and a path. Project analysis does not accept inline source or syntax-only mode. It does not load tusk.yaml or Composer dependencies. Project-dependent findings can differ from the CLI. The parser is tolerant of incomplete syntax. An empty issue list is not proof that PHP will execute successfully.

The implementation uses the official Go MCP SDK. Its typed handlers generate schemas from Go types. Source access, result paging and byte coordinates are shared across the handlers. Edits and function queries use compact syntax documents. Analysis and optional style checks share the same parsed file.

Run `go test -race ./cmd/tusk-mcp` to verify discovery and calls with an in-memory MCP client. The server reserves stdout for the protocol.
