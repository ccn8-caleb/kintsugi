package templates

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

// yamlFile is a YAML file being assembled: a list of documents.
type yamlFile struct {
	docs []*yaml.Node // each a DocumentNode
}

// apply merges one rendered fragment into the file according to placement.
func (f *yamlFile) apply(fragment string, p Placement) error {
	switch p.Mode {
	case "document", "":
		docs, err := parseYAMLDocs(fragment)
		if err != nil {
			return err
		}
		if len(docs) == 0 {
			return errors.New("fragment is empty")
		}
		f.docs = append(f.docs, docs...)
		return nil
	case "merge":
		docs, err := parseYAMLDocs(fragment)
		if err != nil {
			return err
		}
		if len(docs) != 1 {
			return fmt.Errorf("a merge fragment must be a single YAML document, got %d", len(docs))
		}
		frag := docs[0].Content[0]
		segments, err := parsePath(p.Path)
		if err != nil {
			return err
		}
		targets := f.selectDocs(p.Select)
		if len(targets) == 0 {
			return fmt.Errorf("no document in this file matches %s", describeSelect(p.Select))
		}
		strategy := p.Strategy
		if strategy == "" {
			strategy = "merge"
		}
		for _, doc := range targets {
			nodes, err := resolvePath(doc.Content[0], segments, strategy)
			if err != nil {
				return err
			}
			for _, n := range nodes {
				if err := applyStrategy(n, frag, strategy, p.Path); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return fmt.Errorf("placement mode %q is not valid for YAML (use document or merge)", p.Mode)
}

// render writes the file as multi-document YAML, or as JSON for FormatJSON.
func (f *yamlFile) render(format Format) (string, error) {
	if format == FormatJSON {
		if len(f.docs) != 1 {
			return "", fmt.Errorf("a JSON file must contain exactly one document, got %d", len(f.docs))
		}
		var v any
		if err := f.docs[0].Decode(&v); err != nil {
			return "", err
		}
		out, err := json.MarshalIndent(v, "", "  ")
		return string(out) + "\n", err
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	for _, d := range f.docs {
		if err := enc.Encode(d); err != nil {
			return "", err
		}
	}
	if err := enc.Close(); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func parseYAMLDocs(text string) ([]*yaml.Node, error) {
	dec := yaml.NewDecoder(strings.NewReader(text))
	var docs []*yaml.Node
	for {
		var doc yaml.Node
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			return docs, nil
		}
		if err != nil {
			return nil, fmt.Errorf("invalid YAML: %w", err)
		}
		if len(doc.Content) == 0 || (doc.Content[0].Kind == yaml.ScalarNode && doc.Content[0].Tag == "!!null") {
			continue // empty document (e.g. a trailing ---)
		}
		docs = append(docs, &doc)
	}
}

// selectDocs returns documents whose root mapping matches every selector:
// "kind" and "apiVersion" are top-level keys; "name" and "namespace" are under metadata.
func (f *yamlFile) selectDocs(sel map[string]string) []*yaml.Node {
	var out []*yaml.Node
	for _, d := range f.docs {
		root := d.Content[0]
		if root.Kind != yaml.MappingNode {
			if len(sel) == 0 {
				out = append(out, d)
			}
			continue
		}
		match := true
		for k, want := range sel {
			var got *yaml.Node
			switch k {
			case "name", "namespace":
				if meta := mapGet(root, "metadata"); meta != nil {
					got = mapGet(meta, k)
				}
			default:
				got = mapGet(root, k)
			}
			if got == nil || got.Value != want {
				match = false
				break
			}
		}
		if match {
			out = append(out, d)
		}
	}
	return out
}

func describeSelect(sel map[string]string) string {
	if len(sel) == 0 {
		return "(any document; the file is empty)"
	}
	parts := make([]string, 0, len(sel))
	for _, k := range sortedKeys(sel) {
		parts = append(parts, k+"="+sel[k])
	}
	return strings.Join(parts, ", ")
}

// pathSegment is one step of a placement path: a map key, optionally
// followed by a list selector ([*] or [name=value]).
type pathSegment struct {
	key        string
	all        bool   // key[*]
	matchKey   string // key[matchKey=matchValue]
	matchValue string
}

var segmentPattern = regexp.MustCompile(`^([^\[\]]+)(?:\[(\*|([A-Za-z0-9_.-]+)=([^\]]+))\])?$`)

func parsePath(path string) ([]pathSegment, error) {
	if path == "" {
		return nil, nil
	}
	var out []pathSegment
	for _, raw := range strings.Split(path, ".") {
		m := segmentPattern.FindStringSubmatch(raw)
		if m == nil {
			return nil, fmt.Errorf("invalid path segment %q in %q", raw, path)
		}
		seg := pathSegment{key: m[1]}
		switch {
		case m[2] == "*":
			seg.all = true
		case m[2] != "":
			seg.matchKey, seg.matchValue = m[3], m[4]
		}
		out = append(out, seg)
	}
	return out, nil
}

// resolvePath walks segments from root and returns the target nodes. Missing
// map keys are created (as a mapping, or for the final key under "append" as a
// sequence); list selectors must match existing items.
func resolvePath(root *yaml.Node, segments []pathSegment, strategy string) ([]*yaml.Node, error) {
	current := []*yaml.Node{root}
	for i, seg := range segments {
		last := i == len(segments)-1
		var next []*yaml.Node
		for _, n := range current {
			if n.Kind != yaml.MappingNode {
				return nil, fmt.Errorf("cannot follow %q: not a mapping", seg.key)
			}
			child := mapGet(n, seg.key)
			if child == nil {
				if seg.all || seg.matchKey != "" {
					return nil, fmt.Errorf("%q does not exist, so [%s] has nothing to match", seg.key, selectorText(seg))
				}
				kind := yaml.MappingNode
				if last && strategy == "append" {
					kind = yaml.SequenceNode
				}
				child = &yaml.Node{Kind: kind, Tag: tagFor(kind)}
				mapSet(n, seg.key, child)
			}
			switch {
			case seg.all:
				if child.Kind != yaml.SequenceNode {
					return nil, fmt.Errorf("%q is not a list", seg.key)
				}
				next = append(next, child.Content...)
			case seg.matchKey != "":
				if child.Kind != yaml.SequenceNode {
					return nil, fmt.Errorf("%q is not a list", seg.key)
				}
				found := false
				for _, item := range child.Content {
					if v := mapGet(item, seg.matchKey); v != nil && v.Value == seg.matchValue {
						next = append(next, item)
						found = true
					}
				}
				if !found {
					return nil, fmt.Errorf("no item in %q has %s=%s", seg.key, seg.matchKey, seg.matchValue)
				}
			default:
				next = append(next, child)
			}
		}
		current = next
	}
	if len(current) == 0 {
		return nil, errors.New("the path matched no nodes")
	}
	return current, nil
}

func selectorText(seg pathSegment) string {
	if seg.all {
		return "*"
	}
	return seg.matchKey + "=" + seg.matchValue
}

func applyStrategy(target, frag *yaml.Node, strategy, path string) error {
	switch strategy {
	case "merge":
		return mergeNodes(target, frag, path)
	case "append":
		if target.Kind != yaml.SequenceNode {
			return fmt.Errorf("%s: append needs a list", describePath(path))
		}
		if frag.Kind == yaml.SequenceNode {
			for _, item := range frag.Content {
				target.Content = append(target.Content, deepCopy(item))
			}
		} else {
			target.Content = append(target.Content, deepCopy(frag))
		}
		return nil
	case "replace":
		*target = *deepCopy(frag)
		return nil
	}
	return fmt.Errorf("unknown strategy %q (merge, append or replace)", strategy)
}

// mergeNodes deep-merges src into dst: mappings key by key, lists of named
// objects by "name", other lists by appending; differing scalars conflict.
func mergeNodes(dst, src *yaml.Node, path string) error {
	if dst.Kind == yaml.MappingNode && len(dst.Content) == 0 && src.Kind != yaml.MappingNode {
		*dst = *deepCopy(src) // a freshly created placeholder takes the fragment's shape
		return nil
	}
	if dst.Kind != src.Kind {
		return fmt.Errorf("%s: conflict between a %s and a %s", describePath(path), kindName(dst.Kind), kindName(src.Kind))
	}
	switch src.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(src.Content); i += 2 {
			key, val := src.Content[i], src.Content[i+1]
			childPath := joinPath(path, key.Value)
			existing := mapGet(dst, key.Value)
			if existing == nil {
				dst.Content = append(dst.Content, deepCopy(key), deepCopy(val))
				continue
			}
			if err := mergeNodes(existing, val, childPath); err != nil {
				return err
			}
		}
	case yaml.SequenceNode:
		if allNamed(dst.Content) && allNamed(src.Content) {
			for _, item := range src.Content {
				name := mapGet(item, "name").Value
				if match := findNamed(dst.Content, name); match != nil {
					if err := mergeNodes(match, item, fmt.Sprintf("%s[name=%s]", describePath(path), name)); err != nil {
						return err
					}
					continue
				}
				dst.Content = append(dst.Content, deepCopy(item))
			}
			return nil
		}
		for _, item := range src.Content {
			dst.Content = append(dst.Content, deepCopy(item))
		}
	case yaml.ScalarNode:
		if dst.Value != src.Value {
			return fmt.Errorf("%s: conflicting values %q and %q (use strategy \"replace\" to override)", describePath(path), dst.Value, src.Value)
		}
	}
	return nil
}

func allNamed(items []*yaml.Node) bool {
	for _, it := range items {
		if it.Kind != yaml.MappingNode || mapGet(it, "name") == nil {
			return false
		}
	}
	return true
}

func findNamed(items []*yaml.Node, name string) *yaml.Node {
	for _, it := range items {
		if v := mapGet(it, "name"); v != nil && v.Value == name {
			return it
		}
	}
	return nil
}

func mapGet(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func mapSet(m *yaml.Node, key string, val *yaml.Node) {
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, val)
}

func deepCopy(n *yaml.Node) *yaml.Node {
	if n == nil {
		return nil
	}
	c := *n
	c.Content = make([]*yaml.Node, len(n.Content))
	for i, child := range n.Content {
		c.Content[i] = deepCopy(child)
	}
	return &c
}

func tagFor(kind yaml.Kind) string {
	if kind == yaml.SequenceNode {
		return "!!seq"
	}
	return "!!map"
}

func kindName(k yaml.Kind) string {
	switch k {
	case yaml.MappingNode:
		return "mapping"
	case yaml.SequenceNode:
		return "list"
	case yaml.ScalarNode:
		return "value"
	}
	return "node"
}

func joinPath(base, key string) string {
	if base == "" {
		return key
	}
	return base + "." + key
}

func describePath(p string) string {
	if p == "" {
		return "document root"
	}
	return p
}
