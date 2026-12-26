package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ayanozturk/tusk/analyse"
	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
)

// Each server owns a cache. Hold mu across refresh and lookup so readers
// cannot see the intermediate state of a multi-file change.
type project struct {
	diagnostics  map[diagnosticKey]*cachedDiagnostics
	watched      *snapshot
	expires      time.Time
	names        []string
	cacheDir     string
	parsed       map[string][]ast.Node
	indexHashes  map[string][32]byte
	dirty        bool
	mu           sync.Mutex
	graph        *analyse.ProjectUsageGraph
	hashes       map[string][32]byte
	declarations []analyse.NameUse
	resolver     *analyse.ProjectIndex
	sites        map[string][]callSite
	calls        *callGraph
}

type snapshot struct {
	hashes map[string][32]byte
	paths  []string
	files  map[string][]byte
}

type directoryWatch interface {
	reset() bool
	add(*os.Root, string) bool
	changes() (map[string]bool, bool)
	close()
}

func (w workspace) reuseWatched(ctx context.Context) (snapshot, bool) {
	p := w.project
	if p.watched == nil || !time.Now().Before(p.expires) {
		return snapshot{}, false
	}
	paths, ok := w.watch.changes()
	if !ok {
		return snapshot{}, false
	}
	if len(paths) == 0 {
		return *p.watched, true
	}
	// Events have been consumed. Never reuse the prior snapshot after an error.
	prev := p.watched
	p.watched = nil
	next, ok := w.updateSnapshot(ctx, *prev, paths)
	if !ok {
		return snapshot{}, false
	}
	p.watched = &next
	return next, true
}

func (w workspace) walkWatched(ctx context.Context) (snapshot, error) {
	valid := true
	start := time.Now()
	s, err := w.walk(ctx, func(dir string) {
		if valid && !w.watch.add(w.root, dir) {
			valid = false
		}
	})
	if paths, ok := w.watch.changes(); err == nil && valid && ok && len(paths) == 0 {
		s.hashes = hashSnapshotFiles(s.files)
		w.project.watched = &s
		w.project.expires = start.Add(5 * time.Second)
	} else {
		w.watch.close()
	}
	return s, err
}

func hashSnapshotFiles(files map[string][]byte) map[string][32]byte {
	hashes := make(map[string][32]byte, len(files))
	for path, src := range files {
		hashes[path] = sha256.Sum256(src)
	}
	return hashes
}

// Caller holds the project lock. Check the kernel queue synchronously so
// completed writes cannot race a notification goroutine. Revalidate periodically
// for changes that bypass directory events (e.g. through another hard link).
func (w workspace) current(ctx context.Context) (snapshot, error) {
	p := w.project
	if err := ctx.Err(); err != nil {
		return snapshot{}, err
	}
	if w.watch == nil {
		return w.scan(ctx)
	}
	if s, ok := w.reuseWatched(ctx); ok {
		return s, nil
	}
	p.watched = nil
	if !w.watch.reset() {
		return w.scan(ctx)
	}
	return w.walkWatched(ctx)
}

// Resolve the final filesystem state rather than replaying individual writes.
// Any uncertain read falls back to a full walk, including project limit checks.
func (w workspace) updateSnapshot(ctx context.Context, prev snapshot, paths map[string]bool) (snapshot, bool) {
	next := snapshot{files: maps.Clone(prev.files), hashes: maps.Clone(prev.hashes)}
	total := 0
	for _, src := range next.files {
		total += len(src)
	}
	for path := range paths {
		if ctx.Err() != nil {
			return snapshot{}, false
		}
		total -= len(next.files[path])
		info, err := w.root.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) || (err == nil && !info.Mode().IsRegular()) {
			delete(next.files, path)
			delete(next.hashes, path)
			continue
		}
		if err != nil {
			return snapshot{}, false
		}
		src, err := w.read(Input{Path: path})
		if err != nil {
			return snapshot{}, false
		}
		total += len(src)
		if total > 32<<20 {
			return snapshot{}, false
		}
		next.files[path] = src
		next.hashes[path] = sha256.Sum256(src)
	}
	if len(next.files) > 5000 {
		return snapshot{}, false
	}
	for path := range next.files {
		next.paths = append(next.paths, path)
	}
	sort.Strings(next.paths)
	return next, true
}

// Read file contents once per request. Detect replacements even when a file's
// size and mtime have not changed. Never return results from an incomplete scan.
func (w workspace) scan(ctx context.Context) (snapshot, error) {
	return w.walk(ctx, nil)
}
func shouldSkipDir(path, name string) bool {
	return path != "." && (strings.HasPrefix(name, ".") || name == "vendor" || name == "node_modules")
}

func (w workspace) walk(ctx context.Context, watch func(string)) (snapshot, error) {
	s := snapshot{files: make(map[string][]byte)}
	total := 0
	err := fs.WalkDir(w.root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("cannot scan %q", path)
		}
		return w.walkEntry(ctx, path, d, watch, &s, &total)
	})
	sort.Strings(s.paths)
	return s, err
}

func (w workspace) walkEntry(ctx context.Context, path string, d fs.DirEntry, watch func(string), s *snapshot, total *int) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if d.IsDir() {
		if shouldSkipDir(path, d.Name()) {
			return fs.SkipDir
		}
		if watch != nil {
			watch(path)
		}
		return nil
	}
	if !d.Type().IsRegular() || !strings.EqualFold(filepath.Ext(path), ".php") {
		return nil
	}
	if len(s.paths) >= 5000 {
		return errors.New("project exceeds 5000 PHP files; choose a narrower -root")
	}
	src, err := w.read(Input{Path: path})
	if err != nil {
		return fmt.Errorf("%q: %w", path, err)
	}
	*total += len(src)
	if *total > 32<<20 {
		return errors.New("project exceeds 32 MiB of PHP; choose a narrower -root")
	}
	s.paths = append(s.paths, path)
	s.files[path] = src
	return nil
}

// refresh is called under the project lock. Stage all changed bindings before
// publishing them so a cancelled request cannot leave stale declarations.
func (p *project) refresh(ctx context.Context, s snapshot) error {
	changed, sites, hashes, err := p.stageChanges(ctx, s)
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(changed) == 0 && len(hashes) == len(p.hashes) {
		return nil
	}
	p.applyFileChanges(changed, sites, hashes)
	p.mergeDeclarations(changed, hashes)
	return nil
}

func (p *project) stageChanges(ctx context.Context, s snapshot) (map[string][]analyse.NameUse, map[string][]callSite, map[string][32]byte, error) {
	changed := make(map[string][]analyse.NameUse)
	sites := make(map[string][]callSite)
	hashes := make(map[string][32]byte, len(s.paths))
	for _, path := range s.paths {
		src := s.files[path]
		sum, known := s.hashes[path]
		if !known {
			sum = sha256.Sum256(src)
		}
		hashes[path] = sum
		if prev, ok := p.hashes[path]; ok && prev == sum {
			continue
		}
		if r, ok := p.loadRecord(path, sum); ok {
			changed[path], sites[path] = r.Uses, r.Sites
			continue
		}
		res := syntax.ParseWithContext(ctx, src, syntax.ParseOptions{})
		if ctx.Err() != nil {
			return nil, nil, nil, ctx.Err()
		}
		changed[path] = analyse.BindSyntaxResult(path, res).Uses
		sites[path] = collectCalls(res.File.Root, changed[path])
		p.storeRecord(path, sum, bindingRecord{changed[path], sites[path]})
	}
	return changed, sites, hashes, nil
}

func (p *project) applyFileChanges(changed map[string][]analyse.NameUse, sites map[string][]callSite, hashes map[string][32]byte) {
	for path := range p.hashes {
		if _, ok := hashes[path]; !ok {
			p.graph.RemoveFile(path)
			delete(p.sites, path)
		}
	}
	if p.sites == nil {
		p.sites = make(map[string][]callSite)
	}
	for path, uses := range changed {
		p.sites[path] = sites[path]
		p.graph.PutFile(path, uses)
	}
	p.hashes = hashes
	p.dirty = true
	p.calls = nil
}

func collectAddedDeclarations(changed map[string][]analyse.NameUse) []analyse.NameUse {
	var added []analyse.NameUse
	for _, uses := range changed {
		for _, u := range uses {
			if u.Declaration {
				added = append(added, u)
			}
		}
	}
	sortUses(added)
	return added
}

func (p *project) mergeDeclarations(changed map[string][]analyse.NameUse, hashes map[string][32]byte) {
	// Keep unchanged declarations and their normalized search keys.
	decls := p.declarations[:0]
	names := p.names[:0]
	for i, u := range p.declarations {
		_, replaced := changed[u.URI]
		if _, exists := hashes[u.URI]; exists && !replaced {
			decls = append(decls, u)
			names = append(names, p.names[i])
		}
	}
	clear(p.declarations[len(decls):])
	clear(p.names[len(names):])
	added := collectAddedDeclarations(changed)
	// Retained and new declarations have disjoint file sets. Merge from the
	// end so moving retained entries cannot overwrite an unread search key.
	n := len(decls) + len(added)
	p.declarations = slices.Grow(decls, len(added))[:n]
	p.names = slices.Grow(names, len(added))[:n]
	for i, j := len(decls)-1, len(added)-1; j >= 0; {
		k := i + j + 1
		if i >= 0 && decls[i].URI > added[j].URI {
			p.declarations[k], p.names[k] = decls[i], names[i]
			i--
		} else {
			p.declarations[k] = added[j]
			p.names[k] = strings.ToLower(qualified(added[j]))
			j--
		}
	}
}

func sortUses(uses []analyse.NameUse) {
	sort.Slice(uses, func(i, j int) bool {
		a, b := uses[i], uses[j]
		if a.URI != b.URI {
			return a.URI < b.URI
		}
		if a.Span.Start != b.Span.Start {
			return a.Span.Start < b.Span.Start
		}
		return a.NodeID < b.NodeID
	})
}

type location struct {
	Path        string `json:"path"`
	Name        string `json:"name"`
	Resolved    string `json:"resolved"`
	Kind        string `json:"kind"`
	Declaration bool   `json:"declaration"`
	Line        int    `json:"line"`
	Start       int    `json:"start"`
	End         int    `json:"end"`
}
type projectQuery struct {
	Page
	Query string `json:"query,omitempty" jsonschema:"Case-insensitive substring of a qualified symbol name."`
}
type cursor struct {
	Page
	Path   string `json:"path" jsonschema:"Relative project PHP path returned by tusk_project_symbols."`
	Offset int    `json:"offset" jsonschema:"Zero-based UTF-8 byte offset inside the identifier, e.g. its start."`
}

// The binder stores the declaring type separately from the member name.
func qualified(u analyse.NameUse) string {
	switch u.Kind {
	case "method", "property", "const":
		if u.Owner != "" {
			return u.Owner + "::" + u.Written
		}
	}
	return u.Resolved
}

func locations(uses []analyse.NameUse, p Page) (list[location], error) {
	slice, err := page(uses, p)
	if err != nil {
		return list[location]{}, err
	}
	out := list[location]{Total: slice.Total, Items: make([]location, 0, len(slice.Items))}
	for _, u := range slice.Items {
		out.Items = append(out.Items, location{Path: u.URI, Name: clip(u.Written, 256), Resolved: clip(qualified(u), 512), Kind: u.Kind, Declaration: u.Declaration, Line: u.StartLine + 1, Start: u.Span.Start, End: u.Span.End})
	}
	return out, nil
}

func (w workspace) projectSymbols(ctx context.Context, in projectQuery) (list[location], error) {
	p := w.project
	p.mu.Lock()
	defer p.mu.Unlock()
	s, err := w.current(ctx)
	if err != nil {
		return list[location]{}, err
	}
	if err = p.refresh(ctx, s); err != nil {
		return list[location]{}, err
	}
	query := strings.ToLower(strings.TrimPrefix(in.Query, "\\"))
	if query == "" {
		return locations(p.declarations, in.Page)
	}
	var hits []analyse.NameUse
	for i, name := range p.names {
		if strings.Contains(name, query) {
			hits = append(hits, p.declarations[i])
		}
	}
	return locations(hits, in.Page)
}

// Caller holds the project lock through the lookup.
func (w workspace) resolveCursor(ctx context.Context, in cursor) (analyse.NameUse, error) {
	s, err := w.current(ctx)
	if err != nil {
		return analyse.NameUse{}, err
	}
	return w.project.resolveIn(ctx, s, in)
}
func (p *project) resolveIn(ctx context.Context, s snapshot, in cursor) (analyse.NameUse, error) {
	var empty analyse.NameUse
	path := filepath.ToSlash(in.Path)
	src, ok := s.files[path]
	if !ok {
		return empty, errors.New("path is outside the indexed PHP files")
	}
	if in.Offset < 0 || in.Offset >= len(src) || !utf8.RuneStart(src[in.Offset]) {
		return empty, errors.New("expected a UTF-8 byte offset within the file")
	}
	if err := p.refresh(ctx, s); err != nil {
		return empty, err
	}
	needle, ok := analyse.UseAtOffset(p.graph.UsesForURI(path), in.Offset)
	if !ok || in.Offset >= needle.Span.End || needle.Resolved == "" {
		return empty, errors.New("no bound symbol here; use the identifier start from tusk_project_symbols")
	}
	return needle, nil
}

func (w workspace) lookup(declarations bool) func(context.Context, cursor) (list[location], error) {
	return func(ctx context.Context, in cursor) (list[location], error) {
		p := w.project
		p.mu.Lock()
		defer p.mu.Unlock()
		var empty list[location]
		needle, err := w.resolveCursor(ctx, in)
		if err != nil {
			return empty, err
		}
		return locations(p.matching(needle, declarations), in.Page)
	}
}
func (p *project) matching(needle analyse.NameUse, declarations bool) []analyse.NameUse {
	// A class-like use's owner is its lexical context, not its identity.
	switch needle.Kind {
	case "class", "interface", "enum", "trait", "name", "attr", "type":
		needle.Owner = ""
	}
	var hits []analyse.NameUse
	for _, u := range p.graph.FindMatching(needle) {
		if u.Declaration == declarations {
			hits = append(hits, u)
		}
	}
	sortUses(hits)
	return hits
}

// Build semantic declarations only for callers requesting project analysis.
// Keep the target bytes and resolver from the same scan.
func (w workspace) projectContext(ctx context.Context, path string) ([]byte, *analyse.ProjectIndex, error) {
	p := w.project
	p.mu.Lock()
	defer p.mu.Unlock()
	s, err := w.current(ctx)
	if err != nil {
		return nil, nil, err
	}
	src, ok := s.files[path]
	if !ok {
		return nil, nil, errors.New("path is outside the indexed PHP files")
	}
	if err = p.refresh(ctx, s); err != nil {
		return nil, nil, err
	}
	idx, err := p.semanticIndex(ctx, s)
	return src, idx, err
}

func (s snapshot) index(ctx context.Context) (*analyse.ProjectIndex, error) {
	return analyse.BuildProjectIndexFromFiles(s.paths, func(name string) ([]ast.Node, error) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		nodes, _ := syntax.ParseASTForIndex(s.files[name])
		return nodes, nil
	})
}
