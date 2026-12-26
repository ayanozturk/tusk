package analyse

import (
	"sort"

	"github.com/ayanozturk/tusk/ast"
)

// ProjectFileContribution holds the extracted, AST-free project index symbols
// for a single parsed PHP file. Workers can build contributions concurrently
// and release parsed ASTs immediately, avoiding retaining all workspace trees
// in memory during initial indexing.
type ProjectFileContribution struct {
	Filename             string
	classes              map[string]ResolvedClass
	methods              map[string]map[string]ResolvedMethod
	properties           map[string]map[string]ResolvedProperty
	classConsts          map[string]map[string]ResolvedConstant
	functions            map[string]ResolvedFunction
	globalConstantFiles  map[string]string
	fileClasses          map[string]struct{}
	duplicates           []DuplicateSymbol
	collidingDefinitions map[string]struct{}
}

// ExtractProjectFileContribution indexes a single file's AST into a compact
// contribution that retains no ast.Node or FileTypeContext references.
// Returns nil when the file declares no project-index symbols.
func ExtractProjectFileContribution(filename string, nodes []ast.Node) *ProjectFileContribution {
	if len(nodes) == 0 {
		return nil
	}
	idx := newProjectIndex()
	ft := CollectFileTypeContext(nodes)
	idx.indexNodes(filename, nodes, ft, "")

	if len(idx.Classes) == 0 &&
		len(idx.Methods) == 0 &&
		len(idx.Properties) == 0 &&
		len(idx.ClassConsts) == 0 &&
		len(idx.Functions) == 0 &&
		len(idx.globalConstantFiles) == 0 &&
		len(idx.Duplicates) == 0 {
		return nil
	}

	return &ProjectFileContribution{
		Filename:             filename,
		classes:              idx.Classes,
		methods:              idx.Methods,
		properties:           idx.Properties,
		classConsts:          idx.ClassConsts,
		functions:            idx.Functions,
		globalConstantFiles:  idx.globalConstantFiles,
		fileClasses:          idx.fileClasses[filename],
		duplicates:           idx.Duplicates,
		collidingDefinitions: idx.collidingDefinitions,
	}
}

// BuildProjectIndexFromContributions merges retained parsed files (such as
// stubs) and streaming per-file contributions in deterministic filename order.
// Retained files keep their sourceFiles entries for incremental updates;
// contributions do not retain ASTs or FileTypeContexts.
func BuildProjectIndexFromContributions(phpVersion string, retained map[string][]ast.Node, contributions []*ProjectFileContribution) *ProjectIndex {
	idx := NewProjectIndexForVersion(phpVersion)
	idx.sourceFiles = make(map[string][]ast.Node, len(retained))

	type entry struct {
		filename string
		nodes    []ast.Node
		contrib  *ProjectFileContribution
	}

	entries := make([]entry, 0, len(retained)+len(contributions))
	for filename, nodes := range retained {
		idx.sourceFiles[filename] = nodes
		entries = append(entries, entry{filename: filename, nodes: nodes})
	}
	for _, contrib := range contributions {
		if contrib == nil {
			continue
		}
		entries = append(entries, entry{filename: contrib.Filename, contrib: contrib})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].filename < entries[j].filename
	})

	for _, e := range entries {
		if e.contrib == nil {
			ft := CollectFileTypeContext(e.nodes)
			ft.ClassNodes = nil
			idx.FileTypes[e.filename] = ft
			idx.indexNodes(e.filename, e.nodes, ft, "")
			continue
		}
		idx.mergeContribution(e.contrib)
	}

	idx.methodsDeclared = buildMethodsDeclaredViews(idx)
	idx.classLineages = buildClassLineageViews(idx)
	return idx
}

func (idx *ProjectIndex) mergeContribution(c *ProjectFileContribution) {
	for defKey := range c.collidingDefinitions {
		idx.collidingDefinitions[defKey] = struct{}{}
	}
	if len(c.duplicates) > 0 {
		idx.Duplicates = append(idx.Duplicates, c.duplicates...)
	}

	idx.mergeContributionClasses(c)
	idx.mergeContributionMethods(c)
	idx.mergeContributionProperties(c)
	idx.mergeContributionClassConsts(c)
	idx.mergeContributionFunctions(c)
	idx.mergeContributionGlobalConsts(c)
}

func (idx *ProjectIndex) mergeContributionClasses(c *ProjectFileContribution) {
	for key, class := range c.classes {
		if _, exists := idx.Classes[key]; exists {
			idx.collidingDefinitions[classDefinitionKey(class.Name)] = struct{}{}
			idx.Duplicates = append(idx.Duplicates, DuplicateSymbol{
				File: c.Filename,
				Name: class.Name,
				Pos:  class.Declaration.Start,
			})
			continue
		}
		idx.Classes[key] = class
		if idx.fileClasses[c.Filename] == nil {
			idx.fileClasses[c.Filename] = make(map[string]struct{}, len(c.fileClasses))
		}
		idx.fileClasses[c.Filename][class.Name] = struct{}{}
	}
}

func (idx *ProjectIndex) mergeContributionMethods(c *ProjectFileContribution) {
	for classKey, methods := range c.methods {
		dst := idx.Methods[classKey]
		if dst == nil {
			dst = make(map[string]ResolvedMethod, len(methods))
			idx.Methods[classKey] = dst
		}
		for methodKey, method := range methods {
			if _, exists := dst[methodKey]; exists {
				idx.collidingDefinitions[memberDefinitionKey("method", classKey, methodKey)] = struct{}{}
			}
			dst[methodKey] = method
		}
	}
}

func (idx *ProjectIndex) mergeContributionProperties(c *ProjectFileContribution) {
	for classKey, properties := range c.properties {
		dst := idx.Properties[classKey]
		if dst == nil {
			dst = make(map[string]ResolvedProperty, len(properties))
			idx.Properties[classKey] = dst
		}
		for propKey, prop := range properties {
			if _, exists := dst[propKey]; exists {
				idx.collidingDefinitions[memberDefinitionKey("property", classKey, propKey)] = struct{}{}
			}
			dst[propKey] = prop
		}
	}
}

func (idx *ProjectIndex) mergeContributionClassConsts(c *ProjectFileContribution) {
	for classKey, constants := range c.classConsts {
		dst := idx.ClassConsts[classKey]
		if dst == nil {
			dst = make(map[string]ResolvedConstant, len(constants))
			idx.ClassConsts[classKey] = dst
		}
		for constKey, constant := range constants {
			if _, exists := dst[constKey]; exists {
				idx.collidingDefinitions[memberDefinitionKey("class-constant", classKey, constKey)] = struct{}{}
			}
			dst[constKey] = constant
			idx.Constants[indexKey(constant.DeclaringClass+"::"+constant.Name)] = struct{}{}
		}
	}
}

func (idx *ProjectIndex) mergeContributionFunctions(c *ProjectFileContribution) {
	for key, fn := range c.functions {
		if existing, exists := idx.Functions[key]; exists {
			idx.collidingDefinitions[functionDefinitionKey(fn.Name)] = struct{}{}
			fn = mergeSeededBuiltinFunction(existing, fn)
		}
		idx.Functions[key] = fn
	}
}

func mergeSeededBuiltinFunction(existing, fn ResolvedFunction) ResolvedFunction {
	if !isSeededBuiltinFunction(existing) || fn.Declaration.File == "" {
		return fn
	}
	if len(fn.Params) == 0 && len(existing.Params) > 0 {
		fn.Params = existing.Params
	}
	if fn.ReturnType == "" && existing.ReturnType != "" {
		fn.ReturnType = existing.ReturnType
	}
	if fn.CallableReturnType == "" && existing.CallableReturnType != "" {
		fn.CallableReturnType = existing.CallableReturnType
	}
	return fn
}

func (idx *ProjectIndex) mergeContributionGlobalConsts(c *ProjectFileContribution) {
	for key, owner := range c.globalConstantFiles {
		if _, exists := idx.globalConstantFiles[key]; exists {
			idx.collidingDefinitions[globalConstantDefinitionKey(key)] = struct{}{}
		}
		idx.Constants[key] = struct{}{}
		idx.globalConstantFiles[key] = owner
	}
}
