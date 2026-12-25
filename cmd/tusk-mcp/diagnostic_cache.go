package main

import (
	"context"
	"strings"

	"github.com/ayanozturk/tusk/analyse"
)

type diagnosticKey struct {
	path  string
	level int
	style bool
	page  Page
}

type cachedDiagnostics struct {
	result       list[finding]
	dependencies map[string]struct{}
}

// Invalidate at semantic publication, including updates triggered by type_at.
// Both failed and successful lookups depend on the name being queried.
func (p *project) invalidateDiagnostics(paths []string, changes analyse.ProjectIndexChanges, next *analyse.ProjectIndex) {
	if len(p.diagnostics) == 0 {
		return
	}
	if !changes.Complete || changes.FullRebuild || len(next.Duplicates) > 0 || len(p.resolver.Duplicates) > 0 || len(changes.Symbols) > 0 && len(changes.DependencyNames) == 0 {
		clear(p.diagnostics)
		return
	}
	files := make(map[string]bool, len(paths))
	for _, path := range paths {
		files[path] = true
	}
	names := make(map[string]bool, len(changes.DependencyNames))
	for _, name := range changes.DependencyNames {
		names[strings.ToLower(name)] = true
	}
	for k, v := range p.diagnostics {
		if files[k.path] {
			delete(p.diagnostics, k)
			continue
		}
		for name := range v.dependencies {
			if names[name] {
				delete(p.diagnostics, k)
				break
			}
		}
	}
}

func (w workspace) projectDiagnostics(ctx context.Context, in checkInput, level int) (list[finding], error) {
	src, idx, err := w.projectContext(ctx, in.Path)
	if err != nil {
		return list[finding]{}, err
	}
	return w.project.diagnosticsAt(ctx, in, level, src, idx)
}
func (p *project) diagnosticsAt(ctx context.Context, in checkInput, level int, src []byte, idx *analyse.ProjectIndex) (list[finding], error) {
	key := diagnosticKey{in.Path, level, in.Style, in.Page}
	p.mu.Lock()
	hit := p.diagnostics[key]
	current := p.resolver == idx
	p.mu.Unlock()
	if current && hit != nil {
		return hit.result, nil
	}

	r := &dependencyResolver{index: idx, names: make(map[string]struct{})}
	result, err := checkSource(ctx, in, src, r, level)
	if err != nil {
		return list[finding]{}, err
	}
	if err := ctx.Err(); err != nil {
		return list[finding]{}, err
	}
	// Analysis runs outside the project lock. An older request must never
	// populate a newer generation, even if its target file has not changed.
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.resolver == idx && !r.overflow {
		if p.diagnostics == nil {
			p.diagnostics = make(map[diagnosticKey]*cachedDiagnostics)
		}
		if len(p.diagnostics) >= 64 {
			for k := range p.diagnostics {
				delete(p.diagnostics, k)
				break
			}
		}
		p.diagnostics[key] = &cachedDiagnostics{result, r.names}
	}
	return result, nil
}

// Implement the interface explicitly so new resolver operations cannot
// silently bypass dependency recording. Member changes include their owner.
type dependencyResolver struct {
	index    *analyse.ProjectIndex
	names    map[string]struct{}
	overflow bool
}

func (r *dependencyResolver) track(name string) {
	if len(r.names) >= 2048 || len(name) > 512 {
		r.overflow = true
		return
	}
	name = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(name), "\\"))
	r.names[name] = struct{}{}
	if i := strings.LastIndexByte(name, '\\'); i >= 0 {
		r.names[name[i+1:]] = struct{}{}
	}
}
func (r *dependencyResolver) DuplicateClasses(file string) []analyse.DuplicateSymbol {
	return r.index.DuplicateClasses(file)
}
func (r *dependencyResolver) ResolveMethodWithGenerics(owner, name string, args []string) (analyse.ResolvedMethod, bool) {
	r.track(owner)
	for _, a := range args {
		r.track(a)
	}
	return r.index.ResolveMethodWithGenerics(owner, name, args)
}
func (r *dependencyResolver) ClassExists(name string) bool {
	r.track(name)
	return r.index.ClassExists(name)
}
func (r *dependencyResolver) FunctionExists(name string) bool {
	r.track(name)
	return r.index.FunctionExists(name)
}
func (r *dependencyResolver) ConstantExists(name string) bool {
	r.track(name)
	if owner, _, ok := strings.Cut(name, "::"); ok {
		r.track(owner)
	}
	return r.index.ConstantExists(name)
}
func (r *dependencyResolver) ResolveClass(name string) (analyse.ResolvedClass, bool) {
	r.track(name)
	return r.index.ResolveClass(name)
}
func (r *dependencyResolver) ResolveFunction(name string) (analyse.ResolvedFunction, bool) {
	r.track(name)
	return r.index.ResolveFunction(name)
}
func (r *dependencyResolver) ResolveMethod(owner, name string) (analyse.ResolvedMethod, bool) {
	r.track(owner)
	return r.index.ResolveMethod(owner, name)
}
func (r *dependencyResolver) ResolveOwnMethod(owner, name string) (analyse.ResolvedMethod, bool) {
	r.track(owner)
	return r.index.ResolveOwnMethod(owner, name)
}
func (r *dependencyResolver) ResolveProperty(owner, name string) (analyse.ResolvedProperty, bool) {
	r.track(owner)
	return r.index.ResolveProperty(owner, name)
}
func (r *dependencyResolver) ResolveConstant(owner, name string) (analyse.ResolvedConstant, bool) {
	r.track(owner)
	return r.index.ResolveConstant(owner, name)
}
func (r *dependencyResolver) ResolveOwnConstant(owner, name string) (analyse.ResolvedConstant, bool) {
	r.track(owner)
	return r.index.ResolveOwnConstant(owner, name)
}
func (r *dependencyResolver) MethodsDeclaredBy(owner string) []analyse.ResolvedMethod {
	r.track(owner)
	return r.index.MethodsDeclaredBy(owner)
}
