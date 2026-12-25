package analyse

import (
	"sort"
	"sync"

	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/phpstubs"
	"github.com/ayanozturk/tusk/syntax"
)

var parsedPHPStubs sync.Map // version -> map[string][]ast.Node

func parsedStubsForVersion(version string) map[string][]ast.Node {
	version = phpstubs.NormalizePHPVersion(version)
	if cached, ok := parsedPHPStubs.Load(version); ok {
		return cached.(map[string][]ast.Node)
	}
	parsed := make(map[string][]ast.Node)
	for _, name := range phpstubs.Names(version) {
		src, err := phpstubs.Read(version, name)
		if err != nil {
			continue
		}
		nodes, _ := syntax.ParseASTForIndex(src)
		parsed[phpstubs.FileName(version, name)] = nodes
	}
	for _, name := range phpstubs.SharedNames() {
		src, err := phpstubs.ReadShared(name)
		if err != nil {
			continue
		}
		nodes, _ := syntax.ParseASTForIndex(src)
		parsed[phpstubs.SharedFileName(name)] = nodes
	}
	actual, _ := parsedPHPStubs.LoadOrStore(version, parsed)
	return actual.(map[string][]ast.Node)
}

func (idx *ProjectIndex) indexPHPStubs(version string) {
	parsed := parsedStubsForVersion(version)
	filenames := make([]string, 0, len(parsed))
	for filename := range parsed {
		filenames = append(filenames, filename)
	}
	sort.Strings(filenames)
	for _, filename := range filenames {
		nodes := parsed[filename]
		ft := CollectFileTypeContext(nodes)
		idx.FileTypes[filename] = ft
		idx.indexNodes(filename, nodes, ft, "")
	}
}

// The catalog has a finite set of normalized versions. Build each version's
// symbols once. Project indexes expose mutable maps and slices, so a shallow
// clone would let one project corrupt other projects' builtin signatures.
var builtinIndexes sync.Map // normalized version -> func() *ProjectIndex

func freshBuiltinIndex(version string) *ProjectIndex {
	load, ok := builtinIndexes.Load(version)
	if !ok {
		load, _ = builtinIndexes.LoadOrStore(version, sync.OnceValue(func() *ProjectIndex {
			idx := newProjectIndex()
			idx.phpVersion = version
			idx.indexPHPStubs(version)
			idx.seedBuiltins()
			return idx
		}))
	}
	base := load.(func() *ProjectIndex)()
	idx := cloneProjectIndex(base)
	idx.sourceFiles = nil
	for k, c := range idx.Classes {
		idx.Classes[k] = cloneResolvedClass(c)
	}
	for k, f := range idx.Functions {
		idx.Functions[k] = cloneResolvedFunction(f)
	}
	for _, methods := range idx.Methods {
		for k, m := range methods {
			methods[k] = cloneResolvedMethod(m)
		}
	}
	// Recreate mutable alias and class maps from the shared immutable stub ASTs.
	for file, nodes := range parsedStubsForVersion(version) {
		idx.FileTypes[file] = CollectFileTypeContext(nodes)
	}
	return idx
}
