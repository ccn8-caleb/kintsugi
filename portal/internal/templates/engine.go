package templates

import (
	"fmt"
	"path"
	"strings"
)

// Limits on a composition (also enforced when saving).
const (
	MaxFiles         = 100
	MaxBlocksPerFile = 100
	maxPathLength    = 300
)

// Render fills in the template parameters and renders every file of the
// composition. blocks maps Block.ID to the block versions the composition
// references. Rendering continues past problems so all of them are reported;
// files with problems are left out of the result.
func Render(c Composition, blocks map[string]Block, schema Schema, values map[string]any) Result {
	res := Result{Files: []File{}, Problems: []Problem{}}
	if problems := checkComposition(c, blocks); len(problems) > 0 {
		res.Problems = problems
		return res
	}

	resolved, errs := Resolve(schema, values)
	res.Values = resolved
	for _, name := range sortedKeys(errs) {
		res.Problems = append(res.Problems, Problem{Instance: -1, Param: name, Message: fmt.Sprintf("%s %s", name, errs[name])})
	}
	if len(errs) > 0 {
		return res
	}

	seenPaths := map[string]string{}
	for _, spec := range c.Files {
		file, problems := renderFile(spec, blocks, resolved)
		res.Problems = append(res.Problems, problems...)
		if len(problems) > 0 {
			continue
		}
		if other, dup := seenPaths[file.Path]; dup {
			res.Problems = append(res.Problems, Problem{File: file.Path, Instance: -1,
				Message: fmt.Sprintf("two files render to the same path (from %q and %q)", other, spec.Path)})
			continue
		}
		seenPaths[file.Path] = spec.Path
		res.Files = append(res.Files, file)
	}
	return res
}

// checkComposition validates structure that doesn't depend on parameter values.
func checkComposition(c Composition, blocks map[string]Block) []Problem {
	var problems []Problem
	add := func(file string, inst int, msg string, args ...any) {
		problems = append(problems, Problem{File: file, Instance: inst, Message: fmt.Sprintf(msg, args...)})
	}
	if len(c.Files) == 0 {
		add("", -1, "the template has no files")
	}
	if len(c.Files) > MaxFiles {
		add("", -1, "too many files (%d; max %d)", len(c.Files), MaxFiles)
	}
	for _, f := range c.Files {
		if !supportedFormats[f.Format] {
			add(f.Path, -1, "unsupported format %q", f.Format)
			continue
		}
		if f.Text != nil {
			for _, msg := range checkText(f) {
				add(f.Path, -1, "%s", msg)
			}
			if strings.TrimSpace(*f.Text) == "" {
				add(f.Path, -1, "the file is empty")
			}
			continue
		}
		if len(f.Blocks) == 0 {
			add(f.Path, -1, "the file is empty")
		}
		if len(f.Blocks) > MaxBlocksPerFile {
			add(f.Path, -1, "too many blocks (%d; max %d)", len(f.Blocks), MaxBlocksPerFile)
		}
		for i, inst := range f.Blocks {
			b, ok := blocks[inst.Block]
			if !ok {
				add(f.Path, i, "block %q not found", inst.Block)
				continue
			}
			if !formatsCompatible(f.Format, b.Format) {
				add(f.Path, i, "block %q is %s but the file is %s", b.Slug, b.Format, f.Format)
			}
		}
	}
	return problems
}

// formatsCompatible: generic YAML blocks fit any YAML-family file; otherwise formats must match.
func formatsCompatible(file, block Format) bool {
	if file == block {
		return true
	}
	return file.isYAMLFamily() && (block == FormatYAML || block == FormatJSON)
}

// renderFile renders one file: its path, then each block instance in order.
func renderFile(spec FileSpec, blocks map[string]Block, values map[string]any) (File, []Problem) {
	var problems []Problem
	filePath, err := renderPath(spec.Path, values)
	label := filePath
	if err != nil {
		label = spec.Path
		problems = append(problems, Problem{File: label, Instance: -1, Message: "path: " + err.Error()})
	}

	if spec.Text != nil {
		content, err := renderTextFile(spec, values)
		if err != nil {
			problems = append(problems, Problem{File: label, Instance: -1, Message: err.Error()})
		}
		if len(problems) > 0 {
			return File{}, problems
		}
		return File{Path: filePath, Format: spec.Format, Content: content}, nil
	}

	var yf *yamlFile
	var hf *hclFile
	if spec.Format == FormatHCL {
		hf = newHCLFile()
	} else {
		yf = &yamlFile{}
	}

	present := map[string]bool{}
	for i, inst := range spec.Blocks {
		b := blocks[inst.Block]
		fail := func(msg string, args ...any) {
			problems = append(problems, Problem{File: label, Instance: i, Block: b.Slug, Message: fmt.Sprintf(msg, args...)})
		}
		for _, req := range b.Requires {
			if !present[req] {
				fail("needs block %q earlier in this file", req)
			}
		}
		present[b.Slug] = true

		blockValues, paramProblems := bindParams(b, inst, values)
		for _, p := range paramProblems {
			p.File, p.Instance, p.Block = label, i, b.Slug
			problems = append(problems, p)
		}
		if len(paramProblems) > 0 {
			continue
		}

		text := b.Body
		if inst.Override != nil {
			text = *inst.Override
		}
		rendered, err := renderText(b.Slug, text, blockValues)
		if err != nil {
			fail("%v", err)
			continue
		}

		placement := effectivePlacement(b.Placement, inst)
		if hf != nil {
			err = hf.apply(rendered, placement)
		} else {
			err = yf.apply(rendered, placement)
		}
		if err != nil {
			fail("%v", err)
		}
	}
	if len(problems) > 0 {
		return File{}, problems
	}

	var content string
	if hf != nil {
		content = hf.render()
	} else if content, err = yf.render(spec.Format); err != nil {
		return File{}, []Problem{{File: label, Instance: -1, Message: err.Error()}}
	}
	return File{Path: filePath, Format: spec.Format, Content: content}, nil
}

// bindParams computes a block's parameter values: each binding is rendered
// against the template values, then validated against the block's schema.
func bindParams(b Block, inst Instance, templateValues map[string]any) (map[string]any, []Problem) {
	raw := map[string]any{}
	var problems []Problem
	for _, name := range sortedKeys(inst.Bind) {
		v, err := renderText(b.Slug+"."+name, inst.Bind[name], templateValues)
		if err != nil {
			problems = append(problems, Problem{Param: name, Message: fmt.Sprintf("binding for %s: %v", name, err)})
			continue
		}
		raw[name] = v
	}
	if len(problems) > 0 {
		return nil, problems
	}
	resolved, errs := Resolve(b.Params, raw)
	for _, name := range sortedKeys(errs) {
		problems = append(problems, Problem{Param: name, Message: fmt.Sprintf("%s %s", name, errs[name])})
	}
	return resolved, problems
}

// effectivePlacement applies an instance's narrowing (Select/Address) to the block's placement.
func effectivePlacement(p Placement, inst Instance) Placement {
	if len(inst.Select) > 0 {
		merged := map[string]string{}
		for k, v := range p.Select {
			merged[k] = v
		}
		for k, v := range inst.Select {
			merged[k] = v
		}
		p.Select = merged
	}
	if inst.Address != "" {
		p.Address = inst.Address
	}
	return p
}

// renderPath renders a file path and checks that it stays inside the repository.
func renderPath(raw string, values map[string]any) (string, error) {
	p, err := renderText("path", raw, values)
	if err != nil {
		return "", err
	}
	if err := CheckPath(p); err != nil {
		return "", err
	}
	return path.Clean(p), nil
}

// CheckPath reports whether p is a safe repository-relative file path. The
// VSCode extension applies the same rules before writing.
func CheckPath(p string) error {
	switch {
	case p == "":
		return fmt.Errorf("is empty")
	case len(p) > maxPathLength:
		return fmt.Errorf("is longer than %d characters", maxPathLength)
	case strings.HasPrefix(p, "/") || strings.Contains(p, "\\") || strings.Contains(p, ":"):
		return fmt.Errorf("%q must be a relative path with forward slashes", p)
	case strings.ContainsAny(p, "\x00\n\r"):
		return fmt.Errorf("contains control characters")
	case strings.HasSuffix(p, "/"):
		return fmt.Errorf("%q names a directory, not a file", p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("%q must not contain empty, . or .. segments", p)
		}
		if seg == ".git" {
			return fmt.Errorf("%q must not write inside .git", p)
		}
	}
	return nil
}
