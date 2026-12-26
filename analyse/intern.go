package analyse

import "unique"

// internString canonicalizes non-empty strings via Go's runtime unique table
// so repeated type names, visibilities, declaring classes, and file paths
// across a ProjectIndex share backing storage and are reclaimed when unused.
func internString(s string) string {
	if s == "" {
		return ""
	}
	return unique.Make(s).Value()
}

func internStrings(ss []string) {
	for i, s := range ss {
		ss[i] = internString(s)
	}
}

func internParams(params []ResolvedParam) {
	for i := range params {
		params[i].Name = internString(params[i].Name)
		params[i].Type = internString(params[i].Type)
		params[i].NativeType = internString(params[i].NativeType)
		params[i].CallableReturnType = internString(params[i].CallableReturnType)
		params[i].CallableSignature = internString(params[i].CallableSignature)
	}
}

func internResolvedClass(c *ResolvedClass) {
	c.Name = internString(c.Name)
	c.Kind = internString(c.Kind)
	c.Declaration.File = internString(c.Declaration.File)
	internStrings(c.Extends)
	internStrings(c.Implements)
	internStrings(c.Traits)
	internStrings(c.TemplateParams)
	internStrings(c.TemplateBounds)
	for i := range c.GenericParents {
		c.GenericParents[i].Name = internString(c.GenericParents[i].Name)
		internStrings(c.GenericParents[i].TypeArguments)
	}
}

func internResolvedMethod(m *ResolvedMethod) {
	m.Name = internString(m.Name)
	m.DeclaringClass = internString(m.DeclaringClass)
	m.Declaration.File = internString(m.Declaration.File)
	m.ReturnType = internString(m.ReturnType)
	m.NativeReturnType = internString(m.NativeReturnType)
	m.ConditionalReturnType = internString(m.ConditionalReturnType)
	m.CallableReturnType = internString(m.CallableReturnType)
	m.Visibility = internString(m.Visibility)
	internParams(m.Params)
	internStrings(m.TemplateParams)
	internStrings(m.TemplateBounds)
}

func internResolvedProperty(p *ResolvedProperty) {
	p.Name = internString(p.Name)
	p.DeclaringClass = internString(p.DeclaringClass)
	p.Declaration.File = internString(p.Declaration.File)
	p.Type = internString(p.Type)
	p.ValueType = internString(p.ValueType)
	p.CallableReturnType = internString(p.CallableReturnType)
	p.Visibility = internString(p.Visibility)
}

func internResolvedConstant(c *ResolvedConstant) {
	c.Name = internString(c.Name)
	c.DeclaringClass = internString(c.DeclaringClass)
	c.Declaration.File = internString(c.Declaration.File)
	c.Type = internString(c.Type)
	c.ValueType = internString(c.ValueType)
	c.Visibility = internString(c.Visibility)
}

func internResolvedFunction(fn *ResolvedFunction) {
	fn.Name = internString(fn.Name)
	fn.Declaration.File = internString(fn.Declaration.File)
	fn.ReturnType = internString(fn.ReturnType)
	fn.ConditionalReturnType = internString(fn.ConditionalReturnType)
	fn.CallableReturnType = internString(fn.CallableReturnType)
	internParams(fn.Params)
	internStrings(fn.TemplateParams)
	internStrings(fn.TemplateBounds)
}

func internProjectIndex(idx *ProjectIndex) {
	for k, c := range idx.Classes {
		internResolvedClass(&c)
		idx.Classes[k] = c
	}
	for ck, methods := range idx.Methods {
		for mk, m := range methods {
			internResolvedMethod(&m)
			methods[mk] = m
		}
		idx.Methods[ck] = methods
	}
	for ck, props := range idx.Properties {
		for pk, p := range props {
			internResolvedProperty(&p)
			props[pk] = p
		}
		idx.Properties[ck] = props
	}
	for ck, consts := range idx.ClassConsts {
		for k, c := range consts {
			internResolvedConstant(&c)
			consts[k] = c
		}
		idx.ClassConsts[ck] = consts
	}
	for k, fn := range idx.Functions {
		internResolvedFunction(&fn)
		idx.Functions[k] = fn
	}
	for k, f := range idx.globalConstantFiles {
		idx.globalConstantFiles[k] = internString(f)
	}
}
