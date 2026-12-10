package audit

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

// PoliciesDir is where rules live in a repository.
const PoliciesDir = ".kintsugi/policies"

const (
	policyAPIVersion = "kintsugi/v1"
	policyKind       = "PolicyRule"
)

var (
	ruleIDPattern  = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,62}[a-z0-9])?$`)
	envSlugPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,30}[a-z0-9])?$`)
	validScopes    = map[string]bool{ScopeTerraformTag: true, ScopeK8sLabel: true, ScopeDockerLabel: true, ScopeFleetAlignment: true}
	validSeverity  = map[string]bool{"info": true, "warn": true, "block": true}
)

// RuleFile is the YAML form of a rule (.kintsugi/policies/<id>.yaml).
type RuleFile struct {
	APIVersion  string        `yaml:"apiVersion" json:"apiVersion"`
	Kind        string        `yaml:"kind" json:"kind"`
	ID          string        `yaml:"id" json:"id"`
	Description string        `yaml:"description" json:"description"`
	Scope       string        `yaml:"scope" json:"scope"`
	Environment string        `yaml:"environment" json:"environment"`
	Severity    string        `yaml:"severity" json:"severity"`
	Enabled     *bool         `yaml:"enabled,omitempty" json:"enabled,omitempty"` // default true
	Match       Match         `yaml:"match,omitempty" json:"match"`
	Exclude     Match         `yaml:"exclude,omitempty" json:"exclude"`
	Require     []Requirement `yaml:"require" json:"require"`
}

// Validate checks a rule and returns every problem found (empty = valid).
// It compiles value patterns, so call it before evaluating a rule.
func (r *Rule) Validate() []string {
	var p []string
	if !ruleIDPattern.MatchString(r.ID) {
		p = append(p, fmt.Sprintf("id %q: use 1–64 lowercase letters, digits and inner hyphens", r.ID))
	}
	if strings.TrimSpace(r.Description) == "" {
		p = append(p, "description is required")
	}
	if !validScopes[r.Scope] {
		p = append(p, fmt.Sprintf("scope %q: use terraform_tag, k8s_label, docker_label or fleet_alignment", r.Scope))
	}
	if r.Environment != "all" && !envSlugPattern.MatchString(r.Environment) {
		p = append(p, fmt.Sprintf("environment %q: use \"all\" or an environment slug", r.Environment))
	}
	if !validSeverity[r.Severity] {
		p = append(p, fmt.Sprintf("severity %q: use info, warn or block", r.Severity))
	}
	if len(r.Require) == 0 {
		p = append(p, "require needs at least one key")
	}
	seen := map[string]bool{}
	for i := range r.Require {
		q := &r.Require[i]
		q.Key = strings.TrimSpace(q.Key)
		if q.Key == "" {
			p = append(p, fmt.Sprintf("require[%d]: key is required", i))
			continue
		}
		if seen[q.Key] {
			p = append(p, fmt.Sprintf("require: key %q is listed twice", q.Key))
		}
		seen[q.Key] = true
		if q.Pattern != "" {
			re, err := regexp.Compile(q.Pattern)
			if err != nil {
				p = append(p, fmt.Sprintf("require %q: pattern does not compile: %v", q.Key, err))
			}
			q.re = re
		}
	}
	for _, m := range []struct {
		field string
		match Match
	}{{"match", r.Match}, {"exclude", r.Exclude}} {
		for _, list := range [][]string{m.match.Kinds, m.match.Names, m.match.Namespaces} {
			for _, g := range list {
				if _, err := path.Match(g, ""); err != nil {
					p = append(p, fmt.Sprintf("%s: %q is not a valid glob", m.field, g))
				}
			}
		}
	}
	return p
}

// ParseRule reads one rule file. name is its file name (the id must match it).
func ParseRule(name string, raw []byte) (Rule, []string) {
	var f RuleFile
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true) // a misspelt field is an error, not silently ignored
	if err := dec.Decode(&f); err != nil {
		return Rule{}, []string{fmt.Sprintf("not a valid rule file: %v", err)}
	}
	var p []string
	if f.APIVersion != policyAPIVersion || f.Kind != policyKind {
		p = append(p, fmt.Sprintf("must start with apiVersion: %s and kind: %s", policyAPIVersion, policyKind))
	}
	r := f.Rule()
	if want := strings.TrimSuffix(strings.TrimSuffix(path.Base(name), ".yaml"), ".yml"); r.ID != want {
		p = append(p, fmt.Sprintf("id %q must match the file name (%s)", r.ID, want))
	}
	p = append(p, r.Validate()...)
	r.Revision = RevisionOf(raw)
	return r, p
}

// Rule converts the file form (applying defaults).
func (f RuleFile) Rule() Rule {
	enabled := f.Enabled == nil || *f.Enabled
	req := f.Require
	if req == nil {
		req = []Requirement{}
	}
	return Rule{
		ID: f.ID, Description: strings.TrimSpace(f.Description), Scope: f.Scope, Environment: f.Environment,
		Severity: f.Severity, Enabled: enabled, Match: f.Match, Exclude: f.Exclude, Require: req,
	}
}

// FileForm converts a rule to its YAML form.
func (r Rule) FileForm() RuleFile {
	f := RuleFile{
		APIVersion: policyAPIVersion, Kind: policyKind, ID: r.ID, Description: r.Description, Scope: r.Scope,
		Environment: r.Environment, Severity: r.Severity, Match: r.Match, Exclude: r.Exclude, Require: r.Require,
	}
	if !r.Enabled {
		disabled := false
		f.Enabled = &disabled
	}
	return f
}

// MarshalRule renders a rule as the YAML stored in the repository.
func MarshalRule(r Rule) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("# yaml-language-server: $schema=./schema.json\n")
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(r.FileForm()); err != nil {
		return nil, err
	}
	return buf.Bytes(), enc.Close()
}

// LoadedRules is the result of reading a policies directory.
type LoadedRules struct {
	Rules []Rule
	// Problems name files that were skipped and why (shown as scan warnings).
	Problems []string
	// Found is false when the directory does not exist.
	Found bool
}

// LoadPolicies reads every rule file in dir of fsys. Invalid files are skipped
// and reported; the rest load. Rules are sorted by id.
func LoadPolicies(fsys fs.FS, dir string) LoadedRules {
	out := LoadedRules{Rules: []Rule{}, Problems: []string{}}
	entries, err := fs.ReadDir(fsys, dir)
	if errors.Is(err, fs.ErrNotExist) {
		out.Problems = append(out.Problems, fmt.Sprintf("no policy rules: %s does not exist", dir))
		return out
	}
	if err != nil {
		out.Problems = append(out.Problems, fmt.Sprintf("could not read %s: %v", dir, err))
		return out
	}
	out.Found = true
	ids := map[string]string{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !(strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml")) {
			continue
		}
		file := path.Join(dir, name)
		raw, err := fs.ReadFile(fsys, file)
		if err != nil {
			out.Problems = append(out.Problems, fmt.Sprintf("%s: %v", file, err))
			continue
		}
		r, problems := ParseRule(name, raw)
		if len(problems) > 0 {
			out.Problems = append(out.Problems, fmt.Sprintf("%s skipped: %s", file, strings.Join(problems, "; ")))
			continue
		}
		if other, dup := ids[r.ID]; dup {
			out.Problems = append(out.Problems, fmt.Sprintf("%s skipped: id %q is also used by %s", file, r.ID, other))
			continue
		}
		ids[r.ID] = file
		r.File = file
		out.Rules = append(out.Rules, r)
	}
	sort.Slice(out.Rules, func(i, j int) bool { return out.Rules[i].ID < out.Rules[j].ID })
	return out
}

// ValidRuleID reports whether id is a well-formed rule id.
func ValidRuleID(id string) bool { return ruleIDPattern.MatchString(id) }

// RevisionOf is the revision a rule file with this content has.
func RevisionOf(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])[:12]
}
