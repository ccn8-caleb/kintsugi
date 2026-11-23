package templates

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Starter blocks ship with the portal (one YAML file per block under
// starter/<category>/) and are loaded into the database as published version 1
// of each slug that doesn't exist yet.
//
//go:embed starter
var starterFS embed.FS

// Categories a block can belong to (mirrors the database CHECK constraint).
var Categories = map[string]bool{"kubernetes": true, "terraform": true, "cicd": true, "dockerfile": true, "config": true}

// CatalogBlock is a block plus the catalog fields that don't affect rendering.
type CatalogBlock struct {
	Block
	Category    string `json:"category"`
	Description string `json:"description"`
}

// StarterBlocks returns the built-in blocks, sorted by slug. Each file is
// checked: slug matches the file name, category and format are known, the
// parameter schema is valid.
func StarterBlocks() ([]CatalogBlock, error) {
	var out []CatalogBlock
	err := fs.WalkDir(starterFS, "starter", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(p) != ".yaml" {
			return err
		}
		raw, err := starterFS.ReadFile(p)
		if err != nil {
			return err
		}
		b, err := parseCatalogBlock(raw)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		if want := strings.TrimSuffix(path.Base(p), ".yaml"); b.Slug != want {
			return fmt.Errorf("%s: slug %q must match the file name", p, b.Slug)
		}
		if dir := path.Base(path.Dir(p)); b.Category != dir {
			return fmt.Errorf("%s: category %q must match the directory %q", p, b.Category, dir)
		}
		out = append(out, b)
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out, err
}

// parseCatalogBlock reads a block definition written in YAML. It goes through
// JSON so the same field names (camelCase) apply as in the API.
func parseCatalogBlock(raw []byte) (CatalogBlock, error) {
	var generic map[string]any
	if err := yaml.Unmarshal(raw, &generic); err != nil {
		return CatalogBlock{}, err
	}
	if params, ok := generic["parameters"]; ok {
		generic["parametersSchema"] = params
		delete(generic, "parameters")
	}
	asJSON, err := json.Marshal(generic)
	if err != nil {
		return CatalogBlock{}, err
	}
	dec := json.NewDecoder(strings.NewReader(string(asJSON)))
	dec.DisallowUnknownFields()
	var b CatalogBlock
	if err := dec.Decode(&b); err != nil {
		return CatalogBlock{}, err
	}
	if problems := CheckBlock(b); len(problems) > 0 {
		return CatalogBlock{}, fmt.Errorf("%s", strings.Join(problems, "; "))
	}
	b.Version = 1
	return b, nil
}

var slugPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,62}$`)

// CheckBlock validates a block definition (used for starter files and API saves).
func CheckBlock(b CatalogBlock) []string {
	var problems []string
	if !slugPattern.MatchString(b.Slug) {
		problems = append(problems, "slug must be lowercase letters, digits and dashes (2–63 characters)")
	}
	if strings.TrimSpace(b.Name) == "" {
		problems = append(problems, "name is required")
	}
	if !Categories[b.Category] {
		problems = append(problems, fmt.Sprintf("unknown category %q", b.Category))
	}
	if !supportedFormats[b.Format] {
		problems = append(problems, fmt.Sprintf("unsupported format %q", b.Format))
	}
	if strings.TrimSpace(b.Body) == "" {
		problems = append(problems, "body is empty")
	}
	switch {
	case b.Format == FormatHCL && b.Placement.Mode != "append" && b.Placement.Mode != "into":
		problems = append(problems, "HCL placement mode must be append or into")
	case b.Format == FormatHCL && b.Placement.Mode == "into" && b.Placement.Address == "":
		problems = append(problems, `HCL placement "into" needs an address`)
	case b.Format != FormatHCL && b.Placement.Mode != "document" && b.Placement.Mode != "merge":
		problems = append(problems, "YAML placement mode must be document or merge")
	}
	if b.Placement.Path != "" {
		if _, err := parsePath(b.Placement.Path); err != nil {
			problems = append(problems, err.Error())
		}
	}
	switch b.Placement.Strategy {
	case "", "merge", "append", "replace":
	default:
		problems = append(problems, fmt.Sprintf("unknown strategy %q", b.Placement.Strategy))
	}
	if _, err := renderTextParseOnly(b.Slug, b.Body); err != nil {
		problems = append(problems, "body: "+err.Error())
	}
	problems = append(problems, CheckSchema(b.Params)...)
	return problems
}
