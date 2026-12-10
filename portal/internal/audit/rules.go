package audit

import (
	"path"
	"regexp"
	"strings"
)

// Rule is a policy rule. Rules live in the repository as
// .kintsugi/policies/<id>.yaml (see policies.go and docs/design/policy-studio.md);
// the portal and the kintsugi-audit CLI both read them from the checkout they scan.
type Rule struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Scope       string `json:"scope"`       // one of the Scope* constants
	Environment string `json:"environment"` // "all" or one environment slug
	Severity    string `json:"severity"`    // "info" | "warn" | "block"
	Enabled     bool   `json:"enabled"`
	Match       Match  `json:"match"`
	// Exclude skips resources that would otherwise match (every filled list
	// must match, as in Match). Empty excludes nothing.
	Exclude Match         `json:"exclude"`
	Require []Requirement `json:"require"`
	// Revision identifies this version: the first 12 hex digits of the SHA-256
	// of its file. Findings record it.
	Revision string `json:"revision,omitempty"`
	// File is the rule's repository-relative path ("" for rules not from a file).
	File string `json:"file,omitempty"`
}

// Match narrows which resources a rule checks. Empty lists match everything;
// every non-empty list must match. Entries are globs (path.Match syntax).
type Match struct {
	// Kinds: Kubernetes kind (Deployment), Terraform resource type (aws_s3_bucket),
	// or "container" for Docker.
	Kinds []string `json:"kinds,omitempty" yaml:"kinds,omitempty"`
	Names []string `json:"names,omitempty" yaml:"names,omitempty"`
	// Namespaces: Kubernetes namespace, or Docker Compose project. Terraform
	// resources have none, so a rule that lists namespaces never matches them.
	Namespaces []string `json:"namespaces,omitempty" yaml:"namespaces,omitempty"`
}

// Requirement is one key a resource must carry, optionally with a constrained value.
type Requirement struct {
	Key     string   `json:"key" yaml:"key"`
	OneOf   []string `json:"oneOf,omitempty" yaml:"oneOf,omitempty"`
	Pattern string   `json:"pattern,omitempty" yaml:"pattern,omitempty"`

	re *regexp.Regexp // compiled Pattern (anchored as written)
}

// Keys is a shorthand for requirements that only need the keys to be present.
func Keys(keys ...string) []Requirement {
	out := make([]Requirement, len(keys))
	for i, k := range keys {
		out[i] = Requirement{Key: k}
	}
	return out
}

// Rule scopes: what a rule checks.
const (
	ScopeTerraformTag   = "terraform_tag"   // tags on Terraform resources under infra/ or terraform/
	ScopeK8sLabel       = "k8s_label"       // metadata.labels on Kubernetes manifests under gitops/
	ScopeDockerLabel    = "docker_label"    // labels on local Docker containers
	ScopeFleetAlignment = "fleet_alignment" // reported by cluster integrations, not by the repo scan
)

// Finding statuses.
const (
	StatusPass      = "pass"
	StatusDrift     = "drift"     // fails a warn/info rule, or could not be verified
	StatusViolation = "violation" // fails a block rule; makes the scan exit non-zero
)

// failStatus is the status for a resource that fails rule r.
func failStatus(r Rule) string {
	if r.Severity == "block" {
		return StatusViolation
	}
	return StatusDrift
}

// appliesTo reports whether r is enabled for the scanned environment.
func (r Rule) appliesTo(env string) bool {
	return r.Enabled && (r.Environment == "all" || r.Environment == env)
}

// rulesFor returns the rules with the given scope that apply to env.
func rulesFor(rules []Rule, scope, env string) []Rule {
	var out []Rule
	for _, r := range rules {
		if r.Scope == scope && r.appliesTo(env) {
			out = append(out, r)
		}
	}
	return out
}

func globAny(patterns []string, value string) bool {
	if len(patterns) == 0 {
		return true
	}
	for _, p := range patterns {
		if ok, _ := path.Match(p, value); ok {
			return true
		}
	}
	return false
}

// matches reports whether the rule checks a resource with this kind, name and namespace.
func (r Rule) matches(kind, name, namespace string) bool {
	if !r.Match.selects(kind, name, namespace) {
		return false
	}
	return r.Exclude.empty() || !r.Exclude.selects(kind, name, namespace)
}

// selects reports whether every filled list matches the resource.
func (m Match) selects(kind, name, namespace string) bool {
	if len(m.Namespaces) > 0 && namespace == "" {
		return false
	}
	return globAny(m.Kinds, kind) && globAny(m.Names, name) && globAny(m.Namespaces, namespace)
}

func (m Match) empty() bool {
	return len(m.Kinds) == 0 && len(m.Names) == 0 && len(m.Namespaces) == 0
}

// Value is what a resource has for one key.
type Value struct {
	Present bool
	// Known is false when the value can't be read statically (a Terraform
	// variable or function call); value constraints then can't be checked.
	Known bool
	Text  string
}

// Invalid is a key whose value breaks a constraint.
type Invalid struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	Expected string `json:"expected"`
}

// expected describes a requirement's constraint for messages.
func (q Requirement) expected() string {
	var parts []string
	if len(q.OneOf) > 0 {
		parts = append(parts, "one of "+strings.Join(q.OneOf, ", "))
	}
	if q.Pattern != "" {
		parts = append(parts, "matching "+q.Pattern)
	}
	return strings.Join(parts, " and ")
}

func (q Requirement) constrained() bool { return len(q.OneOf) > 0 || q.Pattern != "" }

func (q Requirement) accepts(v string) bool {
	if len(q.OneOf) > 0 {
		found := false
		for _, o := range q.OneOf {
			if o == v {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if q.Pattern != "" {
		re := q.re
		if re == nil {
			var err error
			if re, err = regexp.Compile(q.Pattern); err != nil {
				return false
			}
		}
		if !re.MatchString(v) {
			return false
		}
	}
	return true
}

// Result is the outcome of checking one resource against one rule.
type Result struct {
	Missing []string
	Invalid []Invalid
	// Unverifiable keys are present but their value can't be read statically.
	Unverifiable []string
}

// check evaluates the rule's requirements against a resource's values.
func (r Rule) check(get func(key string) Value) Result {
	res := Result{Missing: []string{}}
	for _, q := range r.Require {
		v := get(q.Key)
		switch {
		case !v.Present:
			res.Missing = append(res.Missing, q.Key)
		case !q.constrained():
		case !v.Known:
			res.Unverifiable = append(res.Unverifiable, q.Key)
		case !q.accepts(v.Text):
			res.Invalid = append(res.Invalid, Invalid{Key: q.Key, Value: v.Text, Expected: q.expected()})
		}
	}
	return res
}

// details adds the result's invalid/unverifiable parts and the rule revision to finding details.
func (res Result) details(r Rule, d map[string]any) map[string]any {
	if len(res.Invalid) > 0 {
		d["invalid"] = res.Invalid
	}
	if len(res.Unverifiable) > 0 {
		d["unverifiable"] = res.Unverifiable
	}
	if r.Revision != "" {
		d["ruleRevision"] = r.Revision
	}
	return d
}

// labelValues adapts a label map (string values) for Rule.check.
func labelValues(labels map[string]string) func(string) Value {
	return func(k string) Value {
		v, ok := labels[k]
		return Value{Present: ok && v != "", Known: true, Text: v}
	}
}
