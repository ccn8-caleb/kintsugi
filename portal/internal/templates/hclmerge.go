package templates

import (
	"fmt"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/zclconf/go-cty/cty"
)

// hclFile is a Terraform file being assembled.
type hclFile struct {
	file *hclwrite.File
}

func newHCLFile() *hclFile { return &hclFile{file: hclwrite.NewEmptyFile()} }

func (f *hclFile) apply(fragment string, p Placement) error {
	frag, err := parseHCLWrite(fragment)
	if err != nil {
		return err
	}
	switch p.Mode {
	case "append", "":
		return f.appendTopLevel(frag)
	case "into":
		return f.mergeInto(fragment, p)
	}
	return fmt.Errorf("placement mode %q is not valid for HCL (use append or into)", p.Mode)
}

func (f *hclFile) render() string {
	return string(hclwrite.Format(f.file.Bytes()))
}

func parseHCLWrite(text string) (*hclwrite.File, error) {
	file, diags := hclwrite.ParseConfig([]byte(text), "fragment.tf", hcl.InitialPos)
	if diags.HasErrors() {
		return nil, fmt.Errorf("invalid HCL: %s", firstHCLError(diags))
	}
	return file, nil
}

func firstHCLError(diags hcl.Diagnostics) string {
	for _, d := range diags {
		if d.Severity == hcl.DiagError {
			msg := d.Summary
			if d.Detail != "" {
				msg += "; " + d.Detail
			}
			if d.Subject != nil {
				return fmt.Sprintf("line %d: %s", d.Subject.Start.Line, msg)
			}
			return msg
		}
	}
	return diags.Error()
}

// blockAddress is "type.label1.label2" (e.g. resource.aws_s3_bucket.logs).
func blockAddress(b *hclwrite.Block) string {
	return strings.Join(append([]string{b.Type()}, b.Labels()...), ".")
}

// appendTopLevel adds the fragment's blocks and attributes to the file.
// A block whose address already exists is a conflict.
func (f *hclFile) appendTopLevel(frag *hclwrite.File) error {
	body := f.file.Body()
	existing := map[string]bool{}
	for _, b := range body.Blocks() {
		existing[blockAddress(b)] = true
	}
	for name, attr := range frag.Body().Attributes() {
		if body.GetAttribute(name) != nil {
			return fmt.Errorf("top-level attribute %q is already set", name)
		}
		body.SetAttributeRaw(name, attr.Expr().BuildTokens(nil))
	}
	for _, b := range frag.Body().Blocks() {
		addr := blockAddress(b)
		// locals/terraform/provider blocks may legitimately repeat; named blocks may not.
		if len(b.Labels()) > 0 && existing[addr] {
			return fmt.Errorf("%s is already defined in this file", addr)
		}
		if len(body.Blocks()) > 0 || len(body.Attributes()) > 0 {
			body.AppendNewline()
		}
		body.AppendBlock(b)
		existing[addr] = true
	}
	return nil
}

// mergeInto merges the fragment body (attributes and nested blocks, not
// wrapped in a block) into every top-level block matching the address.
// Object attributes (e.g. tags = {...}) are merged key by key; other
// attributes conflict when they differ, unless the strategy is "replace".
func (f *hclFile) mergeInto(fragment string, p Placement) error {
	pattern := strings.Split(p.Address, ".")
	if p.Address == "" || len(pattern) < 1 {
		return fmt.Errorf("placement mode \"into\" needs an address such as resource.aws_s3_bucket.*")
	}
	var targets []*hclwrite.Block
	for _, b := range f.file.Body().Blocks() {
		if addressMatches(pattern, b) {
			targets = append(targets, b)
		}
	}
	if len(targets) == 0 {
		return fmt.Errorf("no block in this file matches %s", p.Address)
	}
	replace := p.Strategy == "replace"
	for _, target := range targets {
		// Parse per target: hclwrite nodes must not be shared between blocks.
		frag, err := parseHCLWrite(fragment)
		if err != nil {
			return err
		}
		tb := target.Body()
		for _, name := range sortedKeys(frag.Body().Attributes()) {
			src := frag.Body().GetAttribute(name)
			srcTokens := src.Expr().BuildTokens(nil)
			dst := tb.GetAttribute(name)
			if dst == nil || replace {
				tb.SetAttributeRaw(name, srcTokens)
				continue
			}
			merged, err := mergeHCLValues(dst.Expr().BuildTokens(nil).Bytes(), srcTokens.Bytes())
			if err != nil {
				return fmt.Errorf("%s: %s: %w", blockAddress(target), name, err)
			}
			if merged != nil { // nil: values identical, nothing to change
				tb.SetAttributeRaw(name, merged)
			}
		}
		for _, nested := range frag.Body().Blocks() {
			tb.AppendBlock(nested)
		}
	}
	return nil
}

func addressMatches(pattern []string, b *hclwrite.Block) bool {
	parts := append([]string{b.Type()}, b.Labels()...)
	if len(parts) != len(pattern) {
		return false
	}
	for i := range parts {
		if pattern[i] != "*" && pattern[i] != parts[i] {
			return false
		}
	}
	return true
}

// mergeHCLValues merges two attribute values given as source text. Two object
// constructors are merged by key (a key with different values conflicts);
// otherwise the values must be identical.
func mergeHCLValues(dstSrc, srcSrc []byte) (hclwrite.Tokens, error) {
	dstObj, dstOK := objectItems(dstSrc)
	srcObj, srcOK := objectItems(srcSrc)
	if !dstOK || !srcOK {
		if strings.TrimSpace(string(dstSrc)) == strings.TrimSpace(string(srcSrc)) {
			return nil, nil // identical: nothing to change
		}
		return nil, fmt.Errorf("conflicting values %s and %s (use strategy \"replace\" to override)",
			strings.TrimSpace(string(dstSrc)), strings.TrimSpace(string(srcSrc)))
	}
	merged := dstObj
	index := map[string]int{}
	for i, it := range merged {
		index[it.key] = i
	}
	for _, it := range srcObj {
		if i, ok := index[it.key]; ok {
			if merged[i].value != it.value {
				return nil, fmt.Errorf("key %q: conflicting values %s and %s", it.key, merged[i].value, it.value)
			}
			continue
		}
		merged = append(merged, it)
	}
	var sb strings.Builder
	sb.WriteString("x = {\n")
	for _, it := range merged {
		fmt.Fprintf(&sb, "  %s = %s\n", it.keySrc, it.value)
	}
	sb.WriteString("}\n")
	file, diags := hclwrite.ParseConfig([]byte(sb.String()), "merge.tf", hcl.InitialPos)
	if diags.HasErrors() {
		return nil, fmt.Errorf("could not merge objects: %s", firstHCLError(diags))
	}
	return file.Body().GetAttribute("x").Expr().BuildTokens(nil), nil
}

type objectItem struct {
	key    string // normalized key
	keySrc string // key as written
	value  string // value as written (trimmed)
}

// objectItems returns the items of an object constructor expression, in order.
func objectItems(src []byte) ([]objectItem, bool) {
	expr, diags := hclsyntax.ParseExpression(src, "value.tf", hcl.InitialPos)
	if diags.HasErrors() {
		return nil, false
	}
	obj, ok := expr.(*hclsyntax.ObjectConsExpr)
	if !ok {
		return nil, false
	}
	var items []objectItem
	for _, item := range obj.Items {
		v, d := item.KeyExpr.Value(nil)
		if d.HasErrors() || !v.IsKnown() || v.IsNull() || v.Type() != cty.String {
			return nil, false
		}
		kr, vr := item.KeyExpr.Range(), item.ValueExpr.Range()
		items = append(items, objectItem{
			key:    v.AsString(),
			keySrc: strings.TrimSpace(string(kr.SliceBytes(src))),
			value:  strings.TrimSpace(string(vr.SliceBytes(src))),
		})
	}
	return items, true
}
