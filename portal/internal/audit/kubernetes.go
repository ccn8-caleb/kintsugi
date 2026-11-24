package audit

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	pathpkg "path"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
)

// k8sObject is the part of a Kubernetes manifest the label check needs.
type k8sObject struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
	Metadata   struct {
		Name      string         `yaml:"name"`
		Namespace string         `yaml:"namespace"`
		Labels    map[string]any `yaml:"labels"` // values may be unquoted numbers/bools; only keys matter
	} `yaml:"metadata"`
	// line is where the object's labels are (else its metadata, else the
	// document start), 1-based: editors put a finding there.
	line int `yaml:"-"`
}

// kustomizationFile lists the patch files a kustomization.yaml references.
// Patches are partial resources, so they are not checked for labels.
type kustomizationFile struct {
	Patches               []struct{ Path string } `yaml:"patches"`
	PatchesStrategicMerge []string                `yaml:"patchesStrategicMerge"`
	PatchesJSON6902       []struct{ Path string } `yaml:"patchesJson6902"`
}

// checkKubernetes evaluates k8s_label rules against every manifest under dir.
// Each Kubernetes object becomes one finding per rule.
func (s *scanner) checkKubernetes(dir string, rules []Rule) {
	files := s.collectFiles(dir, ".yaml", ".yml")
	patches := s.kustomizePatches(files)

	for _, path := range files {
		if patches[path] {
			continue
		}
		raw, err := fs.ReadFile(s.fsys, path)
		if err != nil {
			s.warnf("could not read %s: %v", s.rel(path), err)
			continue
		}
		if bytes.Contains(raw, []byte("{{")) {
			s.warnf("skipped %s: looks like a template (Helm/Go), not a plain manifest", s.rel(path))
			continue
		}
		objects, err := decodeK8sObjects(raw)
		if err != nil {
			s.warnf("could not parse %s: %v", s.rel(path), err)
			continue
		}
		for _, obj := range objects {
			if obj.Kind == "" || isKustomizeConfig(obj) {
				continue
			}
			s.k8sChecked++
			labels := func(k string) Value {
				v, ok := obj.Metadata.Labels[k]
				text := ""
				if v != nil {
					text = fmt.Sprint(v)
				}
				return Value{Present: ok, Known: true, Text: text}
			}
			for _, rule := range rules {
				if !rule.matches(obj.Kind, obj.Metadata.Name, obj.Metadata.Namespace) {
					continue
				}
				res := rule.check(labels)
				status := StatusPass
				if len(res.Missing) > 0 || len(res.Invalid) > 0 {
					status = failStatus(rule)
				}
				s.add(db.PolicyFindingInput{
					RuleID:       rule.ID,
					ResourceKind: "gitops_manifest",
					ResourceName: s.rel(path) + "#" + k8sObjectName(obj),
					Status:       status,
					MissingKeys:  res.Missing,
					Details:      res.details(rule, map[string]any{"file": s.rel(path), "kind": obj.Kind, "apiVersion": obj.APIVersion, "line": obj.line}),
				})
			}
		}
	}
}

// decodeK8sObjects reads every document in a (possibly multi-document) YAML file.
func decodeK8sObjects(raw []byte) ([]k8sObject, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var objects []k8sObject
	for {
		var doc yaml.Node
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			return objects, nil
		}
		if err != nil {
			return nil, err
		}
		var obj k8sObject
		if err := doc.Decode(&obj); err != nil {
			return nil, err
		}
		obj.line = labelsLine(&doc)
		objects = append(objects, obj)
	}
}

// labelsLine finds metadata.labels in a decoded document (or the nearest parent).
func labelsLine(doc *yaml.Node) int {
	root := doc
	if root.Kind == yaml.DocumentNode && len(root.Content) > 0 {
		root = root.Content[0]
	}
	line := root.Line
	child := func(m *yaml.Node, key string) (*yaml.Node, *yaml.Node) {
		if m == nil || m.Kind != yaml.MappingNode {
			return nil, nil
		}
		for i := 0; i+1 < len(m.Content); i += 2 {
			if m.Content[i].Value == key {
				return m.Content[i], m.Content[i+1]
			}
		}
		return nil, nil
	}
	if k, meta := child(root, "metadata"); k != nil {
		line = k.Line
		if k2, _ := child(meta, "labels"); k2 != nil {
			line = k2.Line
		}
	}
	return line
}

// isKustomizeConfig reports kustomize's own config files (kustomization.yaml),
// which are build instructions, not cluster resources.
func isKustomizeConfig(obj k8sObject) bool {
	return strings.HasPrefix(obj.APIVersion, "kustomize.config.k8s.io/")
}

func k8sObjectName(obj k8sObject) string {
	name := obj.Metadata.Name
	if name == "" {
		name = "(unnamed)"
	}
	if obj.Metadata.Namespace != "" {
		return fmt.Sprintf("%s/%s/%s", obj.Kind, obj.Metadata.Namespace, name)
	}
	return obj.Kind + "/" + name
}

// kustomizePatches returns the absolute paths of patch files referenced by any
// kustomization.yaml / kustomization.yml / Kustomization file in files.
func (s *scanner) kustomizePatches(files []string) map[string]bool {
	patches := map[string]bool{}
	for _, path := range files {
		base := pathpkg.Base(path)
		if base != "kustomization.yaml" && base != "kustomization.yml" && base != "Kustomization" {
			continue
		}
		raw, err := fs.ReadFile(s.fsys, path)
		if err != nil {
			continue // reported when the file itself is scanned
		}
		var k kustomizationFile
		if err := yaml.Unmarshal(raw, &k); err != nil {
			continue
		}
		dir := pathpkg.Dir(path)
		var refs []string
		for _, p := range k.Patches {
			refs = append(refs, p.Path)
		}
		for _, p := range k.PatchesJSON6902 {
			refs = append(refs, p.Path)
		}
		refs = append(refs, k.PatchesStrategicMerge...)
		for _, ref := range refs {
			// Inline patches (YAML text instead of a path) contain newlines; skip them.
			if ref != "" && !strings.Contains(ref, "\n") {
				patches[pathpkg.Join(dir, ref)] = true
			}
		}
	}
	return patches
}
