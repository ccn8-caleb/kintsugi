package audit

import (
	"fmt"
	"io/fs"
	pathpkg "path"
	"sort"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
)

// tfResource is one `resource "type" "name"` block.
type tfResource struct {
	file, typ, name string
	module          string // directory of the .tf file
	tagAttr         string // the argument holding its tags (tagSupport)
	tags            hclsyntax.Expression
	line            int // the tags attribute, else the resource block (1-based)
}

// tfModule is the parsed contents of one directory of .tf files.
type tfModule struct {
	locals map[string]hclsyntax.Expression
}

// checkTerraform evaluates terraform_tag rules against every resource in the
// .tf files under dirs. Tag keys are resolved statically from literal objects,
// locals, merge(...) and provider default tags; anything else (variables,
// function results) is reported as unverified rather than guessed.
func (s *scanner) checkTerraform(dirs []string, rules []Rule) {
	modules := map[string]*tfModule{}
	var resources []tfResource
	// Provider-level default tags, e.g. provider "aws" { default_tags { tags = {...} } }.
	// Applied to every resource of that provider in the scanned tree: an
	// approximation, since provider configuration flows into modules.
	defaults := map[string][]hclsyntax.Expression{}

	for _, dir := range dirs {
		for _, path := range s.collectFiles(dir, ".tf") {
			body, ok := s.parseHCL(path)
			if !ok {
				continue
			}
			modDir := pathpkg.Dir(path)
			mod := modules[modDir]
			if mod == nil {
				mod = &tfModule{locals: map[string]hclsyntax.Expression{}}
				modules[modDir] = mod
			}
			for _, block := range body.Blocks {
				switch block.Type {
				case "locals":
					for name, attr := range block.Body.Attributes {
						mod.locals[name] = attr.Expr
					}
				case "provider":
					if len(block.Labels) == 1 {
						if expr := providerDefaultTags(block); expr != nil {
							defaults[block.Labels[0]] = append(defaults[block.Labels[0]], expr)
						}
					}
				case "resource":
					if len(block.Labels) != 2 {
						continue
					}
					res := tfResource{file: path, typ: block.Labels[0], name: block.Labels[1], module: modDir, line: block.TypeRange.Start.Line}
					tagAttr, taggable := tagSupport(res.typ)
					if !taggable {
						// No policy can ask for tags this type can't carry.
						s.tfUntaggable++
						continue
					}
					res.tagAttr = tagAttr
					if attr, ok := block.Body.Attributes[tagAttr]; ok {
						res.tags = attr.Expr
						res.line = attr.SrcRange.Start.Line
					}
					resources = append(resources, res)
				}
			}
		}
	}

	sort.Slice(resources, func(i, j int) bool {
		if resources[i].file != resources[j].file {
			return resources[i].file < resources[j].file
		}
		return resources[i].typ+resources[i].name < resources[j].typ+resources[j].name
	})

	for _, res := range resources {
		s.tfChecked++
		mod := modules[res.module]
		provider := providerOf(res.typ)

		// Provider default tags first: the resource's own tags override them.
		tags := map[string]Value{}
		complete := true
		sources := []string{}
		for _, expr := range defaults[provider] {
			k, ok := resolveKeys(expr, mod.locals, 0)
			mergeKeys(tags, k)
			complete = complete && ok
			sources = append(sources, "provider default tags")
		}
		if res.tags != nil {
			k, ok := resolveKeys(res.tags, mod.locals, 0)
			mergeKeys(tags, k)
			complete = complete && ok
			sources = append(sources, "resource "+res.tagAttr)
		}
		get := func(k string) Value { return tags[k] }

		for _, rule := range rules {
			if !rule.matches(res.typ, res.name, "") {
				continue
			}
			result := rule.check(get)
			status := StatusPass
			details := map[string]any{"file": s.rel(res.file), "resourceType": res.typ, "tagSources": sources, "line": res.line}
			switch {
			case len(result.Invalid) > 0:
				status = failStatus(rule)
			case len(result.Missing) > 0 && res.tags == nil:
				// Types that take no tags are skipped above; this is one the
				// generated list doesn't know, so never block on it.
				status = StatusDrift
				details["reason"] = "resource sets no tags; add them if this resource type supports tags, or cover them with provider default tags"
			case len(result.Missing) > 0 && !complete:
				status = StatusDrift
				details["reason"] = "tags come from variables or functions that can't be checked statically"
			case len(result.Missing) > 0:
				status = failStatus(rule)
			case len(result.Unverifiable) > 0:
				status = StatusDrift
				details["reason"] = "some tag values come from variables or functions, so their allowed values can't be checked statically"
			}
			s.add(db.PolicyFindingInput{
				RuleID:       rule.ID,
				ResourceKind: "terraform_resource",
				ResourceName: s.rel(res.file) + "#" + res.typ + "." + res.name,
				Status:       status,
				MissingKeys:  result.Missing,
				Details:      result.details(rule, details),
			})
		}
	}
}

func (s *scanner) parseHCL(path string) (*hclsyntax.Body, bool) {
	src, err := fs.ReadFile(s.fsys, path)
	if err != nil {
		s.warnf("could not read %s: %v", s.rel(path), err)
		return nil, false
	}
	file, diags := s.hcl.ParseHCL(src, path)
	if diags.HasErrors() {
		s.warnf("could not parse %s: %s", s.rel(path), firstDiag(diags))
		return nil, false
	}
	body, ok := file.Body.(*hclsyntax.Body)
	return body, ok
}

// firstDiag describes the first HCL error as "line N: summary; detail"
// (without the absolute file path, which the caller already reports).
func firstDiag(diags hcl.Diagnostics) string {
	for _, d := range diags {
		if d.Severity != hcl.DiagError {
			continue
		}
		msg := d.Summary
		if d.Detail != "" {
			msg += "; " + d.Detail
		}
		if d.Subject != nil {
			return fmt.Sprintf("line %d: %s", d.Subject.Start.Line, msg)
		}
		return msg
	}
	return diags.Error()
}

// providerOf returns the provider name from a resource type ("aws_s3_bucket" → "aws").
func providerOf(resourceType string) string {
	provider, _, _ := strings.Cut(resourceType, "_")
	return provider
}

// tagAttribute is the argument holding tags/labels for a resource type the
// generated list (tagtypes.txt) doesn't know.
func tagAttribute(resourceType string) string {
	if providerOf(resourceType) == "google" {
		return "labels"
	}
	return "tags"
}

// providerDefaultTags finds a provider block's default tags expression:
// aws: default_tags { tags = {...} }; google: default_labels = {...}.
func providerDefaultTags(block *hclsyntax.Block) hclsyntax.Expression {
	if attr, ok := block.Body.Attributes["default_labels"]; ok {
		return attr.Expr
	}
	for _, nested := range block.Body.Blocks {
		if nested.Type == "default_tags" {
			if attr, ok := nested.Body.Attributes["tags"]; ok {
				return attr.Expr
			}
		}
	}
	return nil
}

// resolveKeys returns the tags an expression is known to contain (with their
// values when those are static strings), and whether that set is complete.
// Handles object literals, local.<name>, and merge(...); anything else
// (var.*, other functions) is incomplete.
func resolveKeys(expr hclsyntax.Expression, locals map[string]hclsyntax.Expression, depth int) (map[string]Value, bool) {
	keys := map[string]Value{}
	if depth > 8 {
		return keys, false // guard against local cycles
	}
	switch e := expr.(type) {
	case *hclsyntax.ObjectConsExpr:
		complete := true
		for _, item := range e.Items {
			k, diags := item.KeyExpr.Value(nil)
			if diags.HasErrors() || !k.IsKnown() || k.IsNull() || k.Type() != cty.String {
				complete = false
				continue
			}
			v := Value{Present: true}
			if val, diags := item.ValueExpr.Value(nil); !diags.HasErrors() && val.IsKnown() && !val.IsNull() && val.Type() == cty.String {
				v.Known, v.Text = true, val.AsString()
			}
			keys[k.AsString()] = v
		}
		return keys, complete
	case *hclsyntax.ScopeTraversalExpr:
		if len(e.Traversal) == 2 && e.Traversal.RootName() == "local" {
			if attr, ok := e.Traversal[1].(hcl.TraverseAttr); ok {
				if local, ok := locals[attr.Name]; ok {
					return resolveKeys(local, locals, depth+1)
				}
			}
		}
		return keys, false
	case *hclsyntax.FunctionCallExpr:
		if e.Name != "merge" {
			return keys, false
		}
		complete := true
		for _, arg := range e.Args {
			k, ok := resolveKeys(arg, locals, depth+1)
			mergeKeys(keys, k) // later arguments win, as in Terraform
			complete = complete && ok
		}
		return keys, complete
	case *hclsyntax.ParenthesesExpr:
		return resolveKeys(e.Expression, locals, depth+1)
	}
	return keys, false
}

func mergeKeys(dst, src map[string]Value) {
	for k, v := range src {
		dst[k] = v
	}
}
