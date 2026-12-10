package audit

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

const goodRule = `apiVersion: kintsugi/v1
kind: PolicyRule
id: k8s-tier
description: Workloads declare a known tier
scope: k8s_label
environment: all
severity: block
match:
  kinds: [Deployment, StatefulSet]
  names: ["api-*"]
require:
  - key: app.kubernetes.io/part-of
  - key: kintsugi.tier
    oneOf: [app, data]
  - key: app.kubernetes.io/version
    pattern: '^v\d+\.\d+\.\d+$'
`

func TestParseRule(t *testing.T) {
	r, p := ParseRule("k8s-tier.yaml", []byte(goodRule))
	if len(p) > 0 {
		t.Fatalf("problems: %v", p)
	}
	if !r.Enabled || r.Severity != "block" || len(r.Require) != 3 || r.Match.Kinds[1] != "StatefulSet" || len(r.Revision) != 12 {
		t.Errorf("rule = %+v", r)
	}

	cases := map[string]string{
		"wrong file name":  "id \"k8s-tier\" must match the file name (other)",
		"misspelt field":   "field requires not found",
		"bad pattern":      "pattern does not compile",
		"bad header":       "must start with apiVersion: kintsugi/v1",
		"no requirements":  "require needs at least one key",
		"unknown severity": "severity \"fatal\"",
	}
	inputs := map[string]struct{ name, body string }{
		"wrong file name":  {"other.yaml", goodRule},
		"misspelt field":   {"k8s-tier.yaml", strings.Replace(goodRule, "require:", "requires:", 1)},
		"bad pattern":      {"k8s-tier.yaml", strings.Replace(goodRule, `'^v\d+\.\d+\.\d+$'`, `'^v(\d+'`, 1)},
		"bad header":       {"k8s-tier.yaml", strings.Replace(goodRule, "kintsugi/v1", "v2", 1)},
		"no requirements":  {"k8s-tier.yaml", goodRule[:strings.Index(goodRule, "require:")] + "require: []\n"},
		"unknown severity": {"k8s-tier.yaml", strings.Replace(goodRule, "severity: block", "severity: fatal", 1)},
	}
	for name, want := range cases {
		in := inputs[name]
		_, p := ParseRule(in.name, []byte(in.body))
		if !strings.Contains(strings.Join(p, "\n"), want) {
			t.Errorf("%s: problems %v, want one containing %q", name, p, want)
		}
	}
}

func TestMarshalRuleRoundTrip(t *testing.T) {
	r, _ := ParseRule("k8s-tier.yaml", []byte(goodRule))
	r.Enabled = false
	raw, err := MarshalRule(r)
	if err != nil {
		t.Fatal(err)
	}
	back, p := ParseRule("k8s-tier.yaml", raw)
	if len(p) > 0 || back.Enabled || back.Require[1].OneOf[1] != "data" || back.Require[2].Pattern != r.Require[2].Pattern {
		t.Errorf("round trip = %+v, %v\n%s", back, p, raw)
	}
	if !strings.HasPrefix(string(raw), "# yaml-language-server: $schema=./schema.json\napiVersion: kintsugi/v1\n") {
		t.Errorf("header:\n%s", raw)
	}
}

func TestLoadPolicies(t *testing.T) {
	fsys := fstest.MapFS{
		PoliciesDir + "/k8s-tier.yaml": {Data: []byte(goodRule)},
		PoliciesDir + "/broken.yaml":   {Data: []byte("apiVersion: kintsugi/v1\nkind: PolicyRule\nid: broken\n")},
		PoliciesDir + "/schema.json":   {Data: []byte("{}")},
		PoliciesDir + "/dup.yml":       {Data: []byte(strings.Replace(goodRule, "id: k8s-tier", "id: dup", 1))},
		PoliciesDir + "/README.md":     {Data: []byte("notes")},
		PoliciesDir + "/nested/x.yaml": {Data: []byte(goodRule)},
	}
	got := LoadPolicies(fsys, PoliciesDir)
	if !got.Found || len(got.Rules) != 2 || got.Rules[0].ID != "dup" || got.Rules[1].File != PoliciesDir+"/k8s-tier.yaml" {
		t.Errorf("rules = %+v", got.Rules)
	}
	if len(got.Problems) != 1 || !strings.Contains(got.Problems[0], "broken.yaml skipped") {
		t.Errorf("problems = %v", got.Problems)
	}
	missing := LoadPolicies(fstest.MapFS{}, PoliciesDir)
	if missing.Found || len(missing.Problems) != 1 {
		t.Errorf("missing dir = %+v", missing)
	}
}

func TestRuleMatchAndValues(t *testing.T) {
	r, _ := ParseRule("k8s-tier.yaml", []byte(goodRule))
	manifest := func(kind, name, tier, version string) string {
		return "apiVersion: apps/v1\nkind: " + kind + "\nmetadata:\n  name: " + name +
			"\n  labels:\n    app.kubernetes.io/part-of: shop\n    kintsugi.tier: " + tier +
			"\n    app.kubernetes.io/version: " + version + "\n"
	}
	files := map[string]string{
		"gitops/a.yaml": manifest("Deployment", "api-orders", "app", "v1.2.3"),   // pass
		"gitops/b.yaml": manifest("Deployment", "api-billing", "edge", "latest"), // two invalid values
		"gitops/c.yaml": manifest("Deployment", "worker", "edge", "latest"),      // name not matched
		"gitops/d.yaml": manifest("Service", "api-orders", "edge", "latest"),     // kind not matched
	}
	report := ScanFiles(context.Background(), files, nil, "development", []Rule{r})
	if len(report.Findings) != 2 {
		t.Fatalf("findings = %+v", report.Findings)
	}
	byName := map[string]string{}
	for _, f := range report.Findings {
		byName[f.ResourceName] = f.Status
	}
	if byName["gitops/a.yaml#Deployment/api-orders"] != StatusPass || byName["gitops/b.yaml#Deployment/api-billing"] != StatusViolation {
		t.Errorf("statuses = %v", byName)
	}
	for _, f := range report.Findings {
		if f.Status == StatusViolation {
			invalid, _ := f.Details["invalid"].([]Invalid)
			if len(invalid) != 2 || invalid[0].Key != "kintsugi.tier" || invalid[0].Expected != "one of app, data" || f.Details["ruleRevision"] != r.Revision {
				t.Errorf("details = %v", f.Details)
			}
		}
	}
}

func TestTerraformTagValues(t *testing.T) {
	rule := Rule{ID: "tf-env", Scope: ScopeTerraformTag, Environment: "all", Severity: "block", Enabled: true,
		Match:   Match{Kinds: []string{"aws_s3_*"}},
		Require: []Requirement{{Key: "env", OneOf: []string{"prod", "dev"}}}}
	tf := `
resource "aws_s3_bucket" "ok" { tags = { env = "prod" } }
resource "aws_s3_bucket" "bad" { tags = { env = "test" } }
resource "aws_s3_bucket" "dynamic" { tags = { env = var.env } }
resource "aws_instance" "skipped" { tags = { env = "test" } }
`
	report := ScanFiles(context.Background(), nil, map[string]string{"infra/main.tf": tf}, "development", []Rule{rule})
	got := map[string]string{}
	for _, f := range report.Findings {
		got[f.ResourceName[strings.Index(f.ResourceName, "#")+1:]] = f.Status
	}
	want := map[string]string{"aws_s3_bucket.ok": StatusPass, "aws_s3_bucket.bad": StatusViolation, "aws_s3_bucket.dynamic": StatusDrift}
	if len(got) != len(want) {
		t.Fatalf("findings = %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %s, want %s", k, got[k], v)
		}
	}
}

// The repository's own rules must always load cleanly (CI catches a bad edit).
func TestRepositoryPolicies(t *testing.T) {
	got := LoadPolicies(os.DirFS("../../.."), PoliciesDir)
	if !got.Found || len(got.Problems) > 0 || len(got.Rules) < 4 {
		t.Fatalf("repository policies: %d rules, problems %v", len(got.Rules), got.Problems)
	}
	raw, err := os.ReadFile("../../../" + PoliciesDir + "/schema.json")
	if err != nil || !json.Valid(raw) {
		t.Fatalf("schema.json: %v", err)
	}
}

func TestFindingLines(t *testing.T) {
	k8s := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: a\n---\napiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: b\n  labels:\n    x: y\n"
	tf := "resource \"aws_s3_bucket\" \"a\" {\n  bucket = \"a\"\n}\n\nresource \"aws_s3_bucket\" \"b\" {\n  bucket = \"b\"\n  tags = { env = \"prod\" }\n}\n"
	rules := []Rule{
		{ID: "k", Scope: ScopeK8sLabel, Environment: "all", Severity: "warn", Enabled: true, Require: Keys("team")},
		{ID: "t", Scope: ScopeTerraformTag, Environment: "all", Severity: "warn", Enabled: true, Require: Keys("owner")},
	}
	report := ScanFiles(context.Background(), map[string]string{"m.yaml": k8s}, map[string]string{"main.tf": tf}, "development", rules)
	lines := map[string]any{}
	for _, f := range report.Findings {
		lines[f.ResourceName] = f.Details["line"]
	}
	want := map[string]int{"m.yaml#ConfigMap/a": 3, "m.yaml#Deployment/b": 10, "main.tf#aws_s3_bucket.a": 1, "main.tf#aws_s3_bucket.b": 7}
	for name, line := range want {
		if lines[name] != line {
			t.Errorf("%s: line %v, want %d (all: %v)", name, lines[name], line, lines)
		}
	}
}

func TestRuleExcludeInFiles(t *testing.T) {
	raw := []byte("apiVersion: kintsugi/v1\nkind: PolicyRule\nid: labels\ndescription: d\nscope: k8s_label\nenvironment: all\nseverity: warn\n" +
		"exclude:\n  kinds: [Kustomization]\n  namespaces: [\"[\"]\nrequire:\n  - key: a\n")
	_, problems := ParseRule("labels.yaml", raw)
	if len(problems) != 1 || !strings.Contains(problems[0], `exclude: "[" is not a valid glob`) {
		t.Errorf("problems = %q", problems)
	}

	r, problems := ParseRule("labels.yaml", []byte(strings.Replace(string(raw), "  namespaces: [\"[\"]\n", "", 1)))
	if len(problems) > 0 || !slices.Equal(r.Exclude.Kinds, []string{"Kustomization"}) {
		t.Fatalf("rule %+v, problems %q", r, problems)
	}
	out, err := MarshalRule(r)
	if err != nil || !strings.Contains(string(out), "exclude:\n  kinds:\n    - Kustomization\n") {
		t.Errorf("marshalled:\n%s (%v)", out, err)
	}
	r.Exclude = Match{}
	if out, _ := MarshalRule(r); strings.Contains(string(out), "exclude") {
		t.Errorf("an empty exclude is written:\n%s", out)
	}
}
