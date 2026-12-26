package main

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/ayanozturk/tusk/analyse"
)

type edit struct {
	Path        string `json:"path"`
	Start       int    `json:"start"`
	End         int    `json:"end"`
	Expected    string `json:"expected"`
	Replacement string `json:"replacement"`
}
type batchInput struct {
	CheckPaths []string `json:"checkPaths,omitempty" jsonschema:"Additional indexed caller paths to validate alongside edited files."`
	Edits      []edit   `json:"edits"`
}
type renameInput struct {
	Path    string `json:"path"`
	Offset  int    `json:"offset"`
	NewName string `json:"newName"`
}
type comparison struct {
	Path   string        `json:"path"`
	Before list[finding] `json:"before"`
	After  list[finding] `json:"after"`
}
type batchResult struct {
	Edits []edit       `json:"edits"`
	Files []comparison `json:"files"`
}

var methodName = regexp.MustCompile("^[A-Za-z_][A-Za-z_0-9]{0,127}$")

func (w workspace) renameMethod(ctx context.Context, in renameInput) (batchResult, error) {
	var empty batchResult
	if !methodName.MatchString(in.NewName) || strings.HasPrefix(in.NewName, "__") {
		return empty, errors.New("expected a non-magic ASCII method name up to 128 bytes")
	}
	s, err := w.scan(ctx)
	if err != nil {
		return empty, err
	}
	edits, err := w.project.methodEdits(ctx, s, in)
	if err != nil {
		return empty, err
	}
	return compareEdits(ctx, s, edits, nil)
}

func (p *project) methodEdits(ctx context.Context, s snapshot, in renameInput) ([]edit, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// A fresh preview may have observed a change invisible to the watcher.
	p.watched = nil
	if err := p.refresh(ctx, s); err != nil {
		return nil, err
	}
	target, ok := analyse.UseAtOffset(p.graph.UsesForURI(in.Path), in.Offset)
	if !ok || !target.Declaration || target.Kind != "method" || !callable(target) || in.Offset < target.Span.Start || in.Offset >= target.Span.End || strings.HasPrefix(target.Written, "__") || !methodName.MatchString(target.Written) {
		return nil, errors.New("select a non-magic ASCII method declaration")
	}
	for _, d := range p.declarations {
		if d.Kind == "method" && strings.EqualFold(d.Owner, target.Owner) && strings.EqualFold(d.Written, in.NewName) {
			return nil, errors.New("method name already declared on this owner")
		}
	}
	var edits []edit
	declarations := 0
	for _, u := range p.graph.FindMatching(target) {
		if u.Kind != "method" || !strings.EqualFold(u.Owner, target.Owner) || !strings.EqualFold(u.Written, target.Written) {
			return nil, errors.New("ambiguous method binding")
		}
		if u.Declaration {
			declarations++
		}
		edits = append(edits, edit{u.URI, u.Span.Start, u.Span.End, u.Written, in.NewName})
	}
	if declarations != 1 {
		return nil, errors.New("expected a unique method declaration")
	}
	return edits, nil
}

func (w workspace) validateEdits(ctx context.Context, in batchInput) (batchResult, error) {
	s, err := w.scan(ctx)
	if err != nil {
		return batchResult{}, err
	}
	return compareEdits(ctx, s, in.Edits, in.CheckPaths)
}

// All ranges address the original snapshot. Build a separate overlay so
// speculative declarations cannot leak into later project requests.
func compareEdits(ctx context.Context, s snapshot, edits []edit, checks []string) (batchResult, error) {
	var empty batchResult
	if len(edits) == 0 || len(edits) > 100 {
		return empty, errors.New("expected 1 to 100 edits")
	}
	sort.Slice(edits, func(i, j int) bool {
		if edits[i].Path != edits[j].Path {
			return edits[i].Path < edits[j].Path
		}
		return edits[i].Start < edits[j].Start
	})
	overlay, files, err := buildEditOverlay(s, edits)
	if err != nil {
		return empty, err
	}
	files, err = appendCheckPaths(files, s, checks)
	if err != nil {
		return empty, err
	}
	if err := evaluateSnapshot(ctx, s, files, false); err != nil {
		return empty, err
	}
	if err := evaluateSnapshot(ctx, overlay, files, true); err != nil {
		return empty, err
	}
	return batchResult{Edits: edits, Files: files}, nil
}

func buildEditOverlay(s snapshot, edits []edit) (snapshot, []comparison, error) {
	overlay := snapshot{paths: s.paths, files: make(map[string][]byte, len(s.files))}
	for path, src := range s.files {
		overlay.files[path] = src
	}
	var files []comparison
	size := 0
	for i := 0; i < len(edits); {
		path := edits[i].Path
		src, ok := s.files[path]
		if !ok || len(files) >= 20 {
			return snapshot{}, nil, errors.New("use at most 20 indexed PHP paths")
		}
		end := i + 1
		for end < len(edits) && edits[end].Path == path {
			end++
		}
		updated, err := applyFileEdits(src, edits[i:end], &size)
		if err != nil {
			return snapshot{}, nil, err
		}
		overlay.files[path] = updated
		files = append(files, comparison{Path: path})
		i = end
	}
	return overlay, files, nil
}

func applyFileEdits(src []byte, edits []edit, size *int) ([]byte, error) {
	var b strings.Builder
	pos, last := 0, -1
	for _, e := range edits {
		*size += len(e.Expected) + len(e.Replacement)
		if !validEdit(src, e, pos, last, *size) {
			return nil, errors.New("check expected text, UTF-8 boundaries, overlapping ranges and 64 KiB edit budget")
		}
		b.Write(src[pos:e.Start])
		b.WriteString(e.Replacement)
		pos, last = e.End, e.Start
	}
	b.Write(src[pos:])
	if b.Len() > maxBytes {
		return nil, errors.New("edited file exceeds 1 MiB")
	}
	return []byte(b.String()), nil
}

func validEdit(src []byte, e edit, pos, last, size int) bool {
	if size > 65536 || e.Start <= last || e.Start < pos || e.End < e.Start || e.End > len(src) {
		return false
	}
	if string(src[e.Start:e.End]) != e.Expected || !utf8.ValidString(e.Expected) || !utf8.ValidString(e.Replacement) {
		return false
	}
	return e.Start >= len(src) || utf8.RuneStart(src[e.Start])
}

func appendCheckPaths(files []comparison, s snapshot, checks []string) ([]comparison, error) {
	seen := make(map[string]bool, len(files))
	for _, f := range files {
		seen[f.Path] = true
	}
	for _, path := range checks {
		if seen[path] {
			continue
		}
		if _, ok := s.files[path]; !ok || len(files) >= 20 {
			return nil, errors.New("use at most 20 indexed PHP paths")
		}
		seen[path] = true
		files = append(files, comparison{Path: path})
	}
	return files, nil
}

func evaluateSnapshot(ctx context.Context, snap snapshot, files []comparison, after bool) error {
	idx, err := snap.index(ctx)
	if err != nil {
		return err
	}
	for i, f := range files {
		issues, err := checkSource(ctx, checkInput{Input: Input{Path: f.Path}, Page: Page{Limit: 10}}, snap.files[f.Path], idx, 5)
		if err != nil {
			return err
		}
		if after {
			files[i].After = issues
		} else {
			files[i].Before = issues
		}
	}
	return nil
}
