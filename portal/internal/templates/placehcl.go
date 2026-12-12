package templates

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// placeHCL finds where the lines of a fragment go in a Terraform file. It
// follows the same rules as mergeInto, but adds lines instead of rewriting.
func placeHCL(lines []string, fragment string, p Placement) ([]splice, error) {
	fragLines := strings.Split(fragment, "\n")
	frag, _, err := parseHCLShadow(fragLines)
	if err != nil {
		return nil, fmt.Errorf("the block: %w", err)
	}
	file, src, err := parseHCLShadow(lines)
	if err != nil {
		return nil, fmt.Errorf("the file can't be read: %w", err)
	}
	switch p.Mode {
	case "append", "":
		existing := map[string]int{}
		for _, b := range file.Blocks {
			existing[syntaxAddress(b)] = b.TypeRange.Start.Line
		}
		for _, b := range frag.Blocks {
			if line, ok := existing[syntaxAddress(b)]; ok && len(b.Labels) > 0 {
				return nil, fmt.Errorf("%s is already defined on line %d", syntaxAddress(b), line)
			}
		}
		for name := range frag.Attributes {
			if a, ok := file.Attributes[name]; ok {
				return nil, fmt.Errorf("%s is already set on line %d", name, a.NameRange.Start.Line)
			}
		}
		s := splice{at: len(lines), anchor: -1, lines: fragLines}
		if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
			s.before = []string{""}
		}
		return []splice{s}, nil
	case "into":
	default:
		return nil, fmt.Errorf("placement mode %q is not valid for HCL (use append or into)", p.Mode)
	}
	if p.Address == "" {
		return nil, errors.New(`placement mode "into" needs an address such as resource.aws_s3_bucket.*`)
	}

	var out []splice
	found := false
	pattern := strings.Split(p.Address, ".")
	for _, b := range file.Blocks {
		if !partsMatch(pattern, append([]string{b.Type}, b.Labels...)) {
			continue
		}
		found = true
		places, err := intoHCLBlock(src, b, frag, fragLines, p.Strategy == "replace")
		if err != nil {
			return nil, fmt.Errorf("%s: %w", syntaxAddress(b), err)
		}
		out = append(out, places...)
	}
	if !found {
		return nil, noTarget("no block in this file matches %s", p.Address)
	}
	return out, nil
}

// parseHCLShadow parses lines that may hold placeholders, and returns them as
// parsed. An attribute given in both branches of a condition isn't an error here.
func parseHCLShadow(lines []string) (*hclsyntax.Body, []string, error) {
	src, _ := shadow(lines)
	file, diags := hclsyntax.ParseConfig([]byte(strings.Join(src, "\n")+"\n"), "file.tf", hcl.InitialPos)
	var real hcl.Diagnostics
	for _, d := range diags {
		if d.Severity == hcl.DiagError && d.Summary != "Attribute redefined" {
			real = append(real, d)
		}
	}
	if len(real) > 0 {
		return nil, nil, fmt.Errorf("invalid HCL: %s", firstHCLError(real))
	}
	return file.Body.(*hclsyntax.Body), src, nil
}

func syntaxAddress(b *hclsyntax.Block) string {
	return strings.Join(append([]string{b.Type}, b.Labels...), ".")
}

func partsMatch(pattern, parts []string) bool {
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

func intoHCLBlock(src []string, b *hclsyntax.Block, frag *hclsyntax.Body, fragLines []string, replace bool) ([]splice, error) {
	open, shut := b.OpenBraceRange.Start.Line, b.CloseBraceRange.Start.Line
	if open == shut {
		return nil, fmt.Errorf("it's all on line %d; put its closing brace on a line of its own first", open)
	}
	anchor := b.TypeRange.Start.Line - 1
	indent := b.TypeRange.Start.Column - 1 + 2

	var out []splice
	skip := map[int]bool{} // fragment lines that don't go at the end of the block
	for _, name := range sortedKeys(frag.Attributes) {
		attr := frag.Attributes[name]
		existing, ok := b.Body.Attributes[name]
		if !ok {
			continue
		}
		from, to := attr.SrcRange.Start.Line-1, attr.SrcRange.End.Line
		for i := from; i < to; i++ {
			skip[i] = true
		}
		oldFrom, oldTo := existing.SrcRange.Start.Line-1, existing.SrcRange.End.Line
		if replace {
			out = append(out, splice{at: oldFrom, del: oldTo - oldFrom, anchor: anchor, lines: indentLines(fragLines[from:to], indent)})
			continue
		}
		fragSrc, _ := shadow(fragLines)
		missing, err := missingItems(src, existing, fragSrc, fragLines, attr)
		if err != nil {
			return nil, err
		}
		if len(missing) > 0 {
			out = append(out, splice{at: oldTo - 1, anchor: oldFrom, lines: indentLines(missing, indent+2)})
		}
	}
	var rest []string
	for i, l := range fragLines {
		if !skip[i] && (strings.TrimSpace(l) != "" || len(rest) > 0) {
			rest = append(rest, l)
		}
	}
	for len(rest) > 0 && strings.TrimSpace(rest[len(rest)-1]) == "" {
		rest = rest[:len(rest)-1]
	}
	if len(rest) > 0 {
		out = append(out, splice{at: shut - 1, anchor: anchor, lines: indentLines(rest, indent)})
	}
	return out, nil
}

// missingItems compares an attribute both have: the items to add to an object
// such as tags = {…}, nothing when they're the same, or an error.
func missingItems(src []string, existing *hclsyntax.Attribute, fragSrc, fragLines []string, attr *hclsyntax.Attribute) ([]string, error) {
	line := existing.SrcRange.Start.Line
	have, haveOK := syntaxItems(src, existing.Expr)
	add, addOK := syntaxItems(fragSrc, attr.Expr)
	if !haveOK || !addOK {
		if sourceOf(src, existing.Expr.Range()) == sourceOf(fragSrc, attr.Expr.Range()) {
			return nil, nil
		}
		return nil, fmt.Errorf("line %d already sets %s to something else", line, attr.Name)
	}
	var out []string
	order := sortedKeys(add)
	sort.SliceStable(order, func(i, j int) bool { return add[order[i]].from < add[order[j]].from })
	for _, key := range order {
		it := add[key]
		old, ok := have[it.key]
		if !ok {
			for _, l := range fragLines[it.from-1 : it.to] {
				out = append(out, strings.TrimSpace(l))
			}
			continue
		}
		if old.value != it.value {
			return nil, fmt.Errorf("line %d already sets %s.%s to something else", old.from, attr.Name, it.key)
		}
	}
	if len(out) > 0 && existing.SrcRange.Start.Line == existing.SrcRange.End.Line {
		return nil, fmt.Errorf("%s is all on line %d; put its closing brace on a line of its own first", attr.Name, line)
	}
	if len(out) > 0 && attr.SrcRange.Start.Line == attr.SrcRange.End.Line {
		return nil, fmt.Errorf("the block writes %s on one line, so it can't be added to the one on line %d", attr.Name, line)
	}
	return out, nil
}

type syntaxItem struct {
	key, value string
	from, to   int
}

// syntaxItems returns the items of an object constructor by key.
func syntaxItems(src []string, e hclsyntax.Expression) (map[string]syntaxItem, bool) {
	obj, ok := e.(*hclsyntax.ObjectConsExpr)
	if !ok {
		return nil, false
	}
	out := map[string]syntaxItem{}
	for _, item := range obj.Items {
		v, d := item.KeyExpr.Value(nil)
		if d.HasErrors() || !v.IsKnown() || v.IsNull() || v.Type() != cty.String {
			return nil, false
		}
		out[v.AsString()] = syntaxItem{key: v.AsString(), value: sourceOf(src, item.ValueExpr.Range()),
			from: item.KeyExpr.Range().Start.Line, to: item.ValueExpr.Range().End.Line}
	}
	return out, true
}

func sourceOf(src []string, r hcl.Range) string {
	return strings.TrimSpace(string(r.SliceBytes([]byte(strings.Join(src, "\n") + "\n"))))
}
