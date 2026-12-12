// Package templates renders template compositions into files: it fills in
// parameters, renders each block's text, and merges block fragments into their
// files according to each block's placement. It is pure (no I/O, no database),
// so preview, publish validation and generation all share it.
//
// Design: docs/design/template-builder.md.
package templates

// Format is the file format a block or file is written in.
type Format string

const (
	FormatK8sYAML Format = "k8s-yaml" // Kubernetes manifests (multi-document YAML)
	FormatGHAYAML Format = "gha-yaml" // GitHub Actions workflow
	FormatYAML    Format = "yaml"     // any other YAML
	FormatJSON    Format = "json"     // JSON (merged like YAML, written as JSON)
	FormatHCL     Format = "hcl"      // Terraform
)

// Formats supported by the engine in phase 1.
var supportedFormats = map[Format]bool{FormatK8sYAML: true, FormatGHAYAML: true, FormatYAML: true, FormatJSON: true, FormatHCL: true}

func (f Format) isYAMLFamily() bool {
	return f == FormatK8sYAML || f == FormatGHAYAML || f == FormatYAML || f == FormatJSON
}

// Placement says where a block's rendered fragment goes in its file.
type Placement struct {
	// Mode, YAML formats: "document" (add new documents) or "merge" (merge into
	// existing documents). HCL: "append" (add top-level blocks) or "into"
	// (merge into matching blocks).
	Mode string `json:"mode"`
	// Select chooses YAML documents for "merge" by kind, name, namespace and/or
	// apiVersion (Kubernetes); empty selects every document.
	Select map[string]string `json:"select,omitempty"`
	// Path is where to merge inside each selected YAML document, as dot-separated
	// keys; "key[*]" means every item of a list, "key[name=x]" the item whose name is x.
	// Empty means the document root.
	Path string `json:"path,omitempty"`
	// Strategy for YAML "merge" and HCL "into": "merge" (default), "append"
	// (YAML lists only) or "replace".
	Strategy string `json:"strategy,omitempty"`
	// Address chooses HCL blocks for "into", e.g. "resource.aws_s3_bucket.*".
	Address string `json:"address,omitempty"`
}

// Block is one version of a reusable fragment.
type Block struct {
	ID        string    `json:"id"`
	Slug      string    `json:"slug"`
	Name      string    `json:"name"`
	Version   int       `json:"version"`
	Format    Format    `json:"format"`
	Body      string    `json:"body"`
	Placement Placement `json:"placement"`
	Params    Schema    `json:"parametersSchema"`
	// Requires lists slugs of blocks that must appear earlier in the same file
	// (e.g. a probe block requires a Deployment block).
	Requires []string `json:"requires"`
}

// Composition is a template's content: its files and the blocks in each.
type Composition struct {
	Files []FileSpec `json:"files"`
}

// FileSpec is one generated file.
type FileSpec struct {
	// Path may contain parameters, e.g. "gitops/apps/{{% .app %}}/deployment.yaml".
	Path   string `json:"path"`
	Format Format `json:"format"`
	// Text is the file as the template editor shows it, with placeholders for
	// the template's parameters. Frames mark the lines that came from a block.
	Text   *string `json:"text,omitempty"`
	Frames []Frame `json:"frames,omitempty"`
	// Blocks is how files were stored before they were text: an ordered list
	// of blocks, merged on every render. Only used when Text is nil; ToText
	// converts it.
	Blocks []Instance `json:"blocks,omitempty"`
}

// Frame marks the lines of a file that were added from a block. It stays
// however much they are edited, until someone removes it. Frames nest (a probe
// inside a Deployment) but never overlap partly.
type Frame struct {
	Block   string `json:"block"` // Block.ID the text was copied from; it may be gone since
	Slug    string `json:"slug"`
	Name    string `json:"name"`
	Version int    `json:"version"`
	// Start and End are 0-based line numbers; End is the line after the last.
	Start int `json:"start"`
	End   int `json:"end"`
	// Original is the text as it was added, to show what was edited since.
	Original string `json:"original"`
}

// Instance is a block used in a file.
type Instance struct {
	Block string `json:"block"` // Block.ID (a pinned version)
	// Bind maps block parameters to values; values may reference template
	// parameters, e.g. {"port": "{{% .port %}}"}. Unbound parameters use the
	// block's defaults.
	Bind map[string]string `json:"bind,omitempty"`
	// Select narrows the block's YAML document selection (e.g. which Deployment).
	Select map[string]string `json:"select,omitempty"`
	// Address narrows the block's HCL address (e.g. one resource instead of all).
	Address string `json:"address,omitempty"`
	// Override replaces the block's text for this instance only.
	Override *string `json:"override,omitempty"`
}

// File is a rendered file.
type File struct {
	Path    string `json:"path"`
	Format  Format `json:"format"`
	Content string `json:"content"`
}

// Problem is a rendering error, located as precisely as possible.
type Problem struct {
	File     string `json:"file,omitempty"`  // rendered (or raw) file path
	Instance int    `json:"instance"`        // index of the block instance in the file; -1 for file/template level
	Block    string `json:"block,omitempty"` // block slug
	Param    string `json:"param,omitempty"` // parameter name, for parameter errors
	Message  string `json:"message"`
}

// Result of rendering a composition. Files with problems are omitted.
type Result struct {
	Files    []File    `json:"files"`
	Problems []Problem `json:"problems"`
	// Values are the template parameter values after defaults were applied.
	Values map[string]any `json:"values"`
}

// OK reports whether rendering succeeded without problems.
func (r Result) OK() bool { return len(r.Problems) == 0 }
