package templates

import (
	"errors"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"
)

// errNoTarget: nothing in the file is what the block goes into.
var errNoTarget = errors.New("nowhere to put it")

func noTarget(format string, args ...any) error {
	return fmt.Errorf("%s%w", fmt.Sprintf(format, args...)+": ", errNoTarget)
}

// yamlPlacer finds where the lines of a fragment go in a YAML file. It follows
// the same rules as mergeNodes, but adds lines instead of changing nodes.
type yamlPlacer struct {
	raw     []string // the file
	lines   []string // the file, as shadow returned it
	control []int
	frag    []string // the fragment's own lines, with placeholders
	fragEnd func(n *yaml.Node) int
	out     []splice
}

func placeYAML(lines []string, fragment string, p Placement, format Format) ([]splice, error) {
	fragLines := strings.Split(fragment, "\n")
	fragShadow, fragControl := shadow(fragLines)
	fragDocs, err := parseYAMLDocs(strings.Join(fragShadow, "\n"))
	if err != nil {
		return nil, fmt.Errorf("the block: %w", err)
	}
	switch p.Mode {
	case "document", "":
		hasContent := false
		for _, l := range lines {
			t := strings.TrimSpace(l)
			hasContent = hasContent || (t != "" && !strings.HasPrefix(t, "#"))
		}
		if hasContent && format == FormatJSON {
			return nil, errors.New("a JSON file holds one document, and this one has it already")
		}
		add := fragLines
		if hasContent && strings.TrimSpace(fragLines[0]) != "---" {
			add = append([]string{"---"}, fragLines...)
		}
		return []splice{{at: len(lines), anchor: -1, lines: add}}, nil
	case "merge":
	default:
		return nil, fmt.Errorf("placement mode %q is not valid for YAML (use document or merge)", p.Mode)
	}
	if format == FormatJSON {
		return nil, errors.New("blocks can't be merged into a JSON file yet; type the text in instead")
	}
	if len(fragDocs) != 1 {
		return nil, fmt.Errorf("a merge fragment must be a single YAML document, got %d", len(fragDocs))
	}

	fileShadow, control := shadow(lines)
	docs, err := parseYAMLDocs(strings.Join(fileShadow, "\n"))
	if err != nil {
		return nil, fmt.Errorf("the file can't be read: %w", err)
	}
	segments, err := parsePath(p.Path)
	if err != nil {
		return nil, err
	}
	file := yamlFile{docs: docs}
	targets := file.selectDocs(p.Select)
	if len(targets) == 0 {
		return nil, noTarget("no document in this file matches %s", describeSelect(p.Select))
	}
	pl := &yamlPlacer{raw: lines, lines: fileShadow, control: control, frag: fragLines,
		fragEnd: func(n *yaml.Node) int { return blockEnd(fragShadow, fragControl, n) }}
	strategy := p.Strategy
	if strategy == "" {
		strategy = "merge"
	}
	for _, doc := range targets {
		if err := pl.walk(doc.Content[0], segments, fragDocs[0].Content[0], strategy, ""); err != nil {
			return nil, err
		}
	}
	return pl.out, nil
}

// walk follows the placement's path from node, adding the keys that are missing.
func (pl *yamlPlacer) walk(node *yaml.Node, segments []pathSegment, frag *yaml.Node, strategy, path string) error {
	if len(segments) == 0 {
		switch strategy {
		case "merge":
			return pl.merge(node, frag, path)
		case "append":
			if node.Kind != yaml.SequenceNode {
				return fmt.Errorf("%s: append needs a list", describePath(path))
			}
			return pl.addToEnd(node, pl.asItems(frag), path)
		}
		return fmt.Errorf("%s: %q needs a key to replace", describePath(path), strategy)
	}
	seg, rest := segments[0], segments[1:]
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("%s: cannot follow %q: not a mapping", describePath(path), seg.key)
	}
	childPath := joinPath(path, seg.key)
	key, child := mapEntry(node, seg.key)
	if child == nil || isEmpty(child) {
		if seg.all || seg.matchKey != "" {
			return noTarget("%s has no items", childPath)
		}
		for _, s := range rest {
			if s.all || s.matchKey != "" {
				return noTarget("%s doesn't exist", joinPath(childPath, s.key))
			}
		}
		// Everything below is missing: write the keys, then the fragment.
		lines := pl.text(frag)
		if strategy == "append" {
			lines = pl.asItems(frag)
		}
		for i := len(rest) - 1; i >= 0; i-- {
			lines = append([]string{rest[i].key + ":"}, indentLines(lines, 2)...)
		}
		if child == nil {
			return pl.addToEnd(node, append([]string{seg.key + ":"}, indentLines(lines, 2)...), path)
		}
		return pl.fill(key, child, lines)
	}
	if len(rest) == 0 && strategy == "replace" && !seg.all && seg.matchKey == "" {
		return pl.replaceEntry(node, key, child, pl.text(frag))
	}
	if !seg.all && seg.matchKey == "" {
		return pl.walk(child, rest, frag, strategy, childPath)
	}
	if child.Kind != yaml.SequenceNode {
		return fmt.Errorf("%s is not a list", childPath)
	}
	found := false
	for _, item := range child.Content {
		if seg.matchKey != "" {
			if v := mapGet(item, seg.matchKey); v == nil || v.Value != seg.matchValue {
				continue
			}
		}
		found = true
		if err := pl.walk(item, rest, frag, strategy, childPath); err != nil {
			return err
		}
	}
	if !found {
		return noTarget("no item in %s has %s=%s", childPath, seg.matchKey, seg.matchValue)
	}
	return nil
}

// merge adds what frag has and node doesn't.
func (pl *yamlPlacer) merge(node, frag *yaml.Node, path string) error {
	if node.Kind != frag.Kind {
		return fmt.Errorf("%s: conflict between a %s and a %s", describePath(path), kindName(node.Kind), kindName(frag.Kind))
	}
	switch frag.Kind {
	case yaml.MappingNode:
		var missing []string
		for i := 0; i+1 < len(frag.Content); i += 2 {
			k, v := frag.Content[i], frag.Content[i+1]
			key, existing := mapEntry(node, k.Value)
			switch {
			case existing == nil:
				missing = append(missing, pl.entryText(frag, i)...)
			case isEmpty(existing) && !isEmpty(v):
				if err := pl.fill(key, existing, pl.text(v)); err != nil {
					return err
				}
			default:
				if err := pl.merge(existing, v, joinPath(path, k.Value)); err != nil {
					return err
				}
			}
		}
		return pl.addToEnd(node, missing, path)
	case yaml.SequenceNode:
		if !allNamed(node.Content) || !allNamed(frag.Content) {
			return pl.addToEnd(node, pl.asItems(frag), path)
		}
		var missing []string
		for i, item := range frag.Content {
			name := mapGet(item, "name").Value
			match := findNamed(node.Content, name)
			if match == nil {
				missing = append(missing, pl.itemText(frag, i)...)
				continue
			}
			if err := pl.merge(match, item, fmt.Sprintf("%s[name=%s]", describePath(path), name)); err != nil {
				return err
			}
		}
		return pl.addToEnd(node, missing, path)
	}
	if node.Value != frag.Value {
		return fmt.Errorf("line %d already sets %s to something else", node.Line, describePath(path))
	}
	return nil
}

// addToEnd adds lines after the last line of a mapping or list, at its indentation.
func (pl *yamlPlacer) addToEnd(node *yaml.Node, lines []string, path string) error {
	if len(lines) == 0 {
		return nil
	}
	if node.Style&yaml.FlowStyle != 0 {
		return fmt.Errorf("%s is written between brackets on line %d; put it on lines of its own first", describePath(path), node.Line)
	}
	pl.out = append(pl.out, splice{at: blockEnd(pl.lines, pl.control, node), anchor: node.Line - 1, lines: indentLines(lines, node.Column-1)})
	return nil
}

// fill gives a key that has no value ("labels:" or "labels: {}") its lines.
func (pl *yamlPlacer) fill(key, value *yaml.Node, lines []string) error {
	col := key.Column - 1
	body := indentLines(lines, col+2)
	if value.Kind == yaml.ScalarNode {
		pl.out = append(pl.out, splice{at: key.Line, anchor: key.Line - 1, lines: body})
		return nil
	}
	at := key.Line - 1
	line := pl.lines[at]
	if value.Line != key.Line || indentOf(line) != col {
		return fmt.Errorf("line %d: put %q on a line of its own first", key.Line, key.Value)
	}
	head := []string{pl.keyText(at, value)}
	pl.out = append(pl.out, splice{at: at, del: 1, anchor: at, lines: append(head, body...)})
	return nil
}

// keyText is a key as written ("  labels:"), without the value on its line.
func (pl *yamlPlacer) keyText(line int, value *yaml.Node) string {
	text := pl.raw[line]
	if value.Line-1 == line {
		text = string([]rune(text)[:value.Column-1])
	}
	return strings.TrimRight(text, " ")
}

// replaceEntry writes a key's value anew.
func (pl *yamlPlacer) replaceEntry(parent, key, old *yaml.Node, value []string) error {
	col := key.Column - 1
	at := key.Line - 1
	if parent.Style&yaml.FlowStyle != 0 || indentOf(pl.lines[at]) != col {
		return fmt.Errorf("line %d: put %q on a line of its own first", key.Line, key.Value)
	}
	end := blockEnd(pl.lines, pl.control, parent)
	for i := 0; i+1 < len(parent.Content); i += 2 {
		if l := parent.Content[i].Line - 1; l > at && l < end {
			end = l
		}
	}
	head := pl.keyText(at, old)
	lines := append([]string{head}, indentLines(value, col+2)...)
	if len(value) == 1 && !strings.HasPrefix(value[0], "- ") && !strings.Contains(value[0], ": ") {
		lines = []string{head + " " + value[0]}
	}
	pl.out = append(pl.out, splice{at: at, del: end - at, anchor: at, lines: lines})
	return nil
}

// ---- The fragment's text ---------------------------------------------------------------

// text is a fragment node as lines without indentation.
func (pl *yamlPlacer) text(n *yaml.Node) []string {
	if n.Kind == yaml.ScalarNode || n.Style&yaml.FlowStyle != 0 {
		line := pl.frag[n.Line-1]
		first := string([]rune(line)[n.Column-1:])
		if n.Style&(yaml.LiteralStyle|yaml.FoldedStyle) == 0 {
			return []string{first}
		}
		return append([]string{first}, pl.frag[n.Line:pl.fragEnd(n)]...)
	}
	from := n.Line - 1
	for n.Column == 1 && from > 0 && strings.HasPrefix(strings.TrimSpace(pl.frag[from-1]), "#") {
		from--
	}
	return dedent(pl.frag, from, pl.fragEnd(n), n.Column-1)
}

// asItems is a fragment as list items.
func (pl *yamlPlacer) asItems(n *yaml.Node) []string {
	lines := pl.text(n)
	if n.Kind == yaml.SequenceNode {
		return lines
	}
	out := indentLines(lines, 2)
	out[0] = "- " + lines[0]
	return out
}

// entryText is the i-th entry of a fragment's mapping, with the comments above it.
func (pl *yamlPlacer) entryText(m *yaml.Node, i int) []string {
	return pl.partText(m, i, 2)
}

func (pl *yamlPlacer) itemText(s *yaml.Node, i int) []string {
	return pl.partText(s, i, 1)
}

func (pl *yamlPlacer) partText(n *yaml.Node, i, step int) []string {
	from := func(i int) int {
		start := n.Content[i].Line - 1
		first := n.Line - 1
		if n.Line == n.Content[0].Line && n.Column == 1 {
			first = 0 // the fragment itself: with the comments it starts with
		}
		for start > first && strings.HasPrefix(strings.TrimSpace(pl.frag[start-1]), "#") {
			start--
		}
		return start
	}
	end := pl.fragEnd(n)
	if i+step < len(n.Content) {
		end = from(i + step)
	}
	return dedent(pl.frag, from(i), end, n.Column-1)
}

// dedent returns lines[from:to] without their first col characters. The first
// line may start after something else ("- name: x").
func dedent(lines []string, from, to, col int) []string {
	out := make([]string, 0, to-from)
	for _, l := range lines[from:to] {
		r := []rune(l)
		if len(r) <= col {
			l = strings.TrimSpace(l)
		} else {
			l = string(r[col:])
		}
		out = append(out, l)
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	return out
}

// ---- Lines of a node --------------------------------------------------------------------

// blockEnd is the line after the last one of a block mapping, list or scalar (0-based).
// The parser only says where a node starts; it ends before the first line
// that's indented less.
func blockEnd(lines []string, control []int, n *yaml.Node) int {
	start, col := n.Line-1, n.Column-1
	if n.Kind == yaml.ScalarNode {
		col = indentOf(lines[start]) + 1
	}
	last, depth := start, control[start]
	for i := start + 1; i < len(lines); i++ {
		depth += control[i]
		l := strings.TrimRight(lines[i], " \t")
		if l == "" {
			continue
		}
		in := indentOf(l)
		if strings.HasPrefix(l, "---") || strings.HasPrefix(l, "...") {
			break
		}
		if l[in] == '#' && (in < col || control[i] != 0) {
			// An {{% end %}} closes what was opened inside; other comments
			// further left belong to what follows.
			if control[i] < 0 && depth >= 0 {
				last = i
			}
			continue
		}
		if in < col || (n.Kind == yaml.SequenceNode && in == col && l[in] != '-') {
			break
		}
		last = i
	}
	return last + 1
}

func mapEntry(m *yaml.Node, key string) (k, v *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i], m.Content[i+1]
		}
	}
	return nil, nil
}

func isEmpty(n *yaml.Node) bool {
	if n.Kind == yaml.ScalarNode {
		return n.Tag == "!!null" && n.Value == ""
	}
	return len(n.Content) == 0 && n.Kind != yaml.AliasNode
}
