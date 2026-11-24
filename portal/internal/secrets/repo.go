package secrets

import (
	"bufio"
	"bytes"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

const maxScanFileBytes = 1 << 20

var (
	skipDirs     = map[string]bool{".git": true, "node_modules": true, "vendor": true, ".kintsugi": true, "dist": true, "out": true, "test-results": true}
	composeRe    = regexp.MustCompile(`^(docker-)?compose(\.[\w-]+)?\.ya?ml$`)
	varRefRe     = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)`)
	envExampleRe = regexp.MustCompile(`(^|\.)env(\.[\w-]+)?\.(example|sample|template)$`)
	envLineRe    = regexp.MustCompile(`^\s*(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=(.*)$`)
)

// Declared is what a repository scan found.
type Declared struct {
	Sources map[string][]Source // by Normalize(key)
	Names   map[string]string   // normalized → display name (first seen)
	Kinds   map[string]string   // normalized → secret | config, when the source decides it
	// EnvFiles are the env_file paths Compose services read (their keys come
	// from the matching *.example file, when there is one).
	EnvFiles []string
	Warnings []string
	Files    int

	composeNames map[string]string // directory → Compose project name
}

func newDeclared() *Declared {
	return &Declared{Sources: map[string][]Source{}, Names: map[string]string{}, Kinds: map[string]string{}, EnvFiles: []string{}, Warnings: []string{}, composeNames: map[string]string{}}
}

func (d *Declared) add(name, kind string, s Source) {
	s.Layer = "declared"
	k := Normalize(name)
	if k == "" {
		return
	}
	if _, ok := d.Names[k]; !ok {
		d.Names[k] = name
	}
	if kind == KindSecret || d.Kinds[k] == "" {
		if kind != "" {
			d.Kinds[k] = kind
		}
	}
	if kind == KindSecret || d.Kinds[k] == KindSecret || (kind == "" && SecretByName(name)) {
		s.Value = "" // never keep a secret's value
	}
	d.Sources[k] = append(d.Sources[k], s)
}

// ScanRepository walks fsys (a repository checkout) for declared configs and secrets.
func ScanRepository(fsys fs.FS) *Declared {
	d := newDeclared()
	_ = fs.WalkDir(fsys, ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if e.IsDir() {
			if p != "." && (skipDirs[e.Name()] || strings.HasPrefix(e.Name(), ".") && e.Name() != ".github") {
				return fs.SkipDir
			}
			return nil
		}
		name := e.Name()
		// .env.example, prod.env.example, .env.container.example, .env.sample…
		isEnvExample := envExampleRe.MatchString(name)
		isCompose := composeRe.MatchString(name)
		isYAML := strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml")
		if !isEnvExample && !isYAML {
			return nil
		}
		if info, err := e.Info(); err != nil || info.Size() > maxScanFileBytes {
			return nil
		}
		raw, err := fs.ReadFile(fsys, p)
		if err != nil {
			d.Warnings = append(d.Warnings, fmt.Sprintf("could not read %s: %v", p, err))
			return nil
		}
		switch {
		case isEnvExample:
			d.Files++
			scanEnvExample(d, p, raw)
		case isCompose:
			d.Files++
			scanCompose(d, p, raw)
		default:
			if scanKubernetes(d, p, raw) {
				d.Files++
			}
		}
		return nil
	})
	// An example file next to a Compose file with an explicit name: belongs to that project.
	for k, sources := range d.Sources {
		for i, src := range sources {
			if src.Origin == "env-example" {
				if project, ok := d.composeNames[path.Dir(src.File)]; ok {
					d.Sources[k][i].Scope = project
				}
			}
		}
	}
	for k := range d.Sources {
		sort.SliceStable(d.Sources[k], func(i, j int) bool {
			a, b := d.Sources[k][i], d.Sources[k][j]
			return a.File < b.File || a.File == b.File && a.Line < b.Line
		})
	}
	return d
}

// scanEnvExample reads KEY=value lines (commented-out ones are optional settings, also listed).
func scanEnvExample(d *Declared, file string, raw []byte) {
	project := path.Base(path.Dir(file))
	if project == "." {
		project = ""
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for line := 1; sc.Scan(); line++ {
		text := sc.Text()
		optional := false
		if t := strings.TrimSpace(text); strings.HasPrefix(t, "#") {
			text = strings.TrimSpace(strings.TrimPrefix(t, "#"))
			optional = true
		}
		m := envLineRe.FindStringSubmatch(text)
		if m == nil || (optional && strings.Contains(m[2], " ") && !strings.HasPrefix(strings.TrimSpace(m[2]), `"`)) {
			continue // a comment that merely contains "="
		}
		value := strings.Trim(strings.TrimSpace(m[2]), `"'`)
		detail := ""
		if optional {
			detail = "optional (commented out)"
		}
		// Compose names a project after its directory by default, so an example
		// file's directory is the project whose containers it configures.
		d.add(m[1], "", Source{Origin: "env-example", File: file, Line: line, Scope: project, Value: value, Detail: detail})
	}
}

func mapGet(m *yaml.Node, key string) (*yaml.Node, *yaml.Node) {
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

func mapEach(m *yaml.Node, fn func(k, v *yaml.Node)) {
	if m == nil || m.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		fn(m.Content[i], m.Content[i+1])
	}
}

func scanCompose(d *Declared, file string, raw []byte) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil || len(doc.Content) == 0 {
		d.Warnings = append(d.Warnings, fmt.Sprintf("could not parse %s", file))
		return
	}
	root := doc.Content[0]
	project := path.Base(path.Dir(file))
	if _, n := mapGet(root, "name"); n != nil && n.Value != "" {
		project = n.Value
	}
	d.composeNames[path.Dir(file)] = project
	// ${VAR} references anywhere (interpolated from the environment or .env).
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for line := 1; sc.Scan(); line++ {
		text := sc.Text()
		if t := strings.TrimSpace(text); strings.HasPrefix(t, "#") {
			continue
		}
		for _, m := range varRefRe.FindAllStringSubmatchIndex(text, -1) {
			if m[0] > 0 && text[m[0]-1] == '$' {
				continue // $${VAR} is an escaped literal
			}
			d.add(text[m[2]:m[3]], "", Source{Origin: "compose-variable", File: file, Line: line, Scope: project})
		}
	}
	_, services := mapGet(root, "services")
	mapEach(services, func(svcKey, svc *yaml.Node) {
		scope := project + "/" + svcKey.Value
		_, env := mapGet(svc, "environment")
		addEnv := func(name string, value *yaml.Node, line int) {
			s := Source{Origin: "compose-environment", File: file, Line: line, Scope: scope}
			if value != nil && value.Tag != "!!null" {
				s.Value = value.Value
				s.Literal = s.Value != "" && !strings.Contains(s.Value, "${")
			}
			d.add(name, "", s)
		}
		switch {
		case env != nil && env.Kind == yaml.MappingNode:
			mapEach(env, func(k, v *yaml.Node) { addEnv(k.Value, v, k.Line) })
		case env != nil && env.Kind == yaml.SequenceNode:
			for _, item := range env.Content {
				name, value, has := strings.Cut(item.Value, "=")
				var v *yaml.Node
				if has {
					v = &yaml.Node{Kind: yaml.ScalarNode, Value: value}
				}
				addEnv(name, v, item.Line)
			}
		}
		_, secrets := mapGet(svc, "secrets")
		if secrets != nil {
			for _, item := range secrets.Content {
				name := item.Value
				if item.Kind == yaml.MappingNode {
					if _, src := mapGet(item, "source"); src != nil {
						name = src.Value
					}
				}
				d.add(name, KindSecret, Source{Origin: "compose-secret", File: file, Line: item.Line, Scope: scope, Detail: "mounted at /run/secrets/" + name})
			}
		}
		_, envFile := mapGet(svc, "env_file")
		if envFile != nil {
			files := []*yaml.Node{envFile}
			if envFile.Kind == yaml.SequenceNode {
				files = envFile.Content
			}
			for _, f := range files {
				name := f.Value
				if f.Kind == yaml.MappingNode {
					if _, p := mapGet(f, "path"); p != nil {
						name = p.Value
					}
				}
				d.EnvFiles = appendOnce(d.EnvFiles, path.Clean(path.Join(path.Dir(file), name)))
			}
		}
	})
}

func appendOnce(list []string, s string) []string {
	for _, x := range list {
		if x == s {
			return list
		}
	}
	return append(list, s)
}

// scanKubernetes handles every document of a YAML file; it reports whether any was relevant.
func scanKubernetes(d *Declared, file string, raw []byte) bool {
	if bytes.Contains(raw, []byte("{{")) {
		return false // Helm/Go template, not a manifest
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	found := false
	for {
		var doc yaml.Node
		if err := dec.Decode(&doc); err != nil {
			return found
		}
		if len(doc.Content) == 0 {
			continue
		}
		root := doc.Content[0]
		_, kindNode := mapGet(root, "kind")
		_, meta := mapGet(root, "metadata")
		_, nameNode := mapGet(meta, "name")
		_, nsNode := mapGet(meta, "namespace")
		kind, objName, ns := "", "", ""
		if kindNode != nil {
			kind = kindNode.Value
		}
		if nameNode != nil {
			objName = nameNode.Value
		}
		if nsNode != nil {
			ns = nsNode.Value
		}
		if _, sops := mapGet(root, "sops"); sops != nil {
			found = true
			target := root
			if _, data := mapGet(root, "data"); data != nil {
				target = data
			} else if _, sd := mapGet(root, "stringData"); sd != nil {
				target = sd
			}
			mapEach(target, func(k, _ *yaml.Node) {
				if k.Value != "sops" && k.Value != "apiVersion" && k.Value != "kind" && k.Value != "metadata" {
					d.add(k.Value, KindSecret, Source{Origin: "sops", File: file, Line: k.Line, Scope: ns, Detail: "SOPS-encrypted"})
				}
			})
			continue
		}
		_, spec := mapGet(root, "spec")
		switch kind {
		case "ExternalSecret":
			found = true
			_, data := mapGet(spec, "data")
			if data != nil {
				for _, item := range data.Content {
					_, sk := mapGet(item, "secretKey")
					_, ref := mapGet(item, "remoteRef")
					_, key := mapGet(ref, "key")
					_, prop := mapGet(ref, "property")
					if sk == nil {
						continue
					}
					s := Source{Origin: "ExternalSecret", File: file, Line: sk.Line, Scope: ns, Detail: "ExternalSecret " + objName}
					if key != nil {
						s.Ref = key.Value
						if prop != nil {
							s.Detail += " (property " + prop.Value + ")"
						}
					}
					d.add(sk.Value, KindSecret, s)
				}
			}
			_, dataFrom := mapGet(spec, "dataFrom")
			if dataFrom != nil {
				for _, item := range dataFrom.Content {
					_, extract := mapGet(item, "extract")
					_, key := mapGet(extract, "key")
					if key != nil {
						d.add(key.Value, KindSecret, Source{Origin: "ExternalSecret", File: file, Line: key.Line, Scope: ns, Ref: key.Value, Detail: "ExternalSecret " + objName + " (all keys)"})
					}
				}
			}
		case "SealedSecret":
			found = true
			_, enc := mapGet(spec, "encryptedData")
			mapEach(enc, func(k, _ *yaml.Node) {
				d.add(k.Value, KindSecret, Source{Origin: "SealedSecret", File: file, Line: k.Line, Scope: ns, Detail: "SealedSecret " + objName})
			})
		case "Secret":
			found = true
			for _, field := range []string{"data", "stringData"} {
				_, m := mapGet(root, field)
				mapEach(m, func(k, _ *yaml.Node) {
					d.add(k.Value, KindSecret, Source{Origin: "Secret", File: file, Line: k.Line, Scope: ns, Detail: "Secret " + objName, Literal: true})
				})
			}
		case "ConfigMap":
			found = true
			_, data := mapGet(root, "data")
			mapEach(data, func(k, v *yaml.Node) {
				d.add(k.Value, KindConfig, Source{Origin: "ConfigMap", File: file, Line: k.Line, Scope: ns, Detail: "ConfigMap " + objName, Value: v.Value})
			})
		}
		// Workloads: env[].valueFrom.secretKeyRef / configMapKeyRef, anywhere in the document.
		walk(root, func(n *yaml.Node) {
			for _, ref := range []struct{ field, kind string }{{"secretKeyRef", KindSecret}, {"configMapKeyRef", KindConfig}} {
				if k, m := mapGet(n, ref.field); m != nil {
					_, refName := mapGet(m, "name")
					_, refKey := mapGet(m, "key")
					if refKey != nil {
						found = true
						detail := ref.field
						if refName != nil {
							detail += " " + refName.Value
						}
						d.add(refKey.Value, ref.kind, Source{Origin: "workload", File: file, Line: k.Line, Scope: ns, Detail: kind + " " + objName + ": " + detail})
					}
				}
			}
		})
	}
}

func walk(n *yaml.Node, fn func(*yaml.Node)) {
	if n == nil {
		return
	}
	fn(n)
	for _, c := range n.Content {
		walk(c, fn)
	}
}
