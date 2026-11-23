package templates

import (
	"strings"
	"testing"
)

// harness builds a composition from blocks keyed by slug (IDs = slugs for readability).
type harness struct {
	t      *testing.T
	blocks map[string]Block
}

func newHarness(t *testing.T, blocks ...Block) *harness {
	h := &harness{t: t, blocks: map[string]Block{}}
	for _, b := range blocks {
		if b.ID == "" {
			b.ID = b.Slug
		}
		h.blocks[b.ID] = b
	}
	return h
}

func (h *harness) render(schema Schema, values map[string]any, files ...FileSpec) Result {
	h.t.Helper()
	return Render(Composition{Files: files}, h.blocks, schema, values)
}

// one renders a single file and fails on problems.
func (h *harness) one(format Format, values map[string]any, schema Schema, insts ...Instance) string {
	h.t.Helper()
	res := h.render(schema, values, FileSpec{Path: "out/file", Format: format, Blocks: insts})
	if !res.OK() {
		h.t.Fatalf("unexpected problems: %+v", res.Problems)
	}
	return res.Files[0].Content
}

func (h *harness) problems(format Format, values map[string]any, schema Schema, insts ...Instance) []Problem {
	h.t.Helper()
	res := h.render(schema, values, FileSpec{Path: "out/file", Format: format, Blocks: insts})
	if res.OK() {
		h.t.Fatalf("expected problems, got output:\n%s", res.Files[0].Content)
	}
	return res.Problems
}

func use(slug string, bind map[string]string) Instance { return Instance{Block: slug, Bind: bind} }

func expectContains(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("output missing %q:\n%s", w, got)
		}
	}
}

func expectProblem(t *testing.T, problems []Problem, substr string) {
	t.Helper()
	for _, p := range problems {
		if strings.Contains(p.Message, substr) {
			return
		}
	}
	t.Errorf("no problem containing %q in %+v", substr, problems)
}

func strParam(def string) Param { return Param{Type: "string", Default: def} }

var deployment = Block{
	Slug: "deployment", Format: FormatK8sYAML, Placement: Placement{Mode: "document"},
	Params: Schema{Properties: map[string]Param{"name": {Type: "string"}, "replicas": {Type: "integer", Default: 1}}, Required: []string{"name"}},
	Body: `apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{% .name %}} # the app name
spec:
  replicas: {{% .replicas %}}
  template:
    spec:
      containers:
        - name: {{% .name %}}
          image: example/{{% .name %}}:latest
          ports:
            - name: http
              containerPort: 8080
`,
}

var probes = Block{
	Slug: "probes", Format: FormatK8sYAML, Requires: []string{"deployment"},
	Placement: Placement{Mode: "merge", Select: map[string]string{"kind": "Deployment"}, Path: "spec.template.spec.containers[*]"},
	Params:    Schema{Properties: map[string]Param{"path": strParam("/healthz")}},
	Body: `livenessProbe:
  httpGet:
    path: {{% .path %}}
    port: http
`,
}

var labels = Block{
	Slug: "labels", Format: FormatK8sYAML,
	Placement: Placement{Mode: "merge", Path: "metadata.labels"},
	Params:    Schema{Properties: map[string]Param{"tier": strParam("app")}},
	Body:      "app.kubernetes.io/part-of: kintsugi\nkintsugi.tier: {{% .tier %}}\n",
}

func TestKubernetesComposition(t *testing.T) {
	h := newHarness(t, deployment, probes, labels)
	schema := Schema{Properties: map[string]Param{"app": {Type: "string", Pattern: "^[a-z][a-z0-9-]*$"}}, Required: []string{"app"}}
	out := h.one(FormatK8sYAML, map[string]any{"app": "web"}, schema,
		use("deployment", map[string]string{"name": "{{% .app %}}", "replicas": "3"}),
		use("probes", nil),
		use("labels", nil),
	)
	expectContains(t, out,
		"name: web # the app name", // comments survive the merge
		"replicas: 3",
		"livenessProbe:", "path: /healthz",
		"app.kubernetes.io/part-of: kintsugi", "kintsugi.tier: app",
	)
}

func TestMergeListsByName(t *testing.T) {
	ports := Block{Slug: "ports", Format: FormatK8sYAML,
		Placement: Placement{Mode: "merge", Path: "spec.template.spec.containers[name=web]"},
		Body:      "ports:\n  - name: http\n    containerPort: 8080\n  - name: metrics\n    containerPort: 9090\n"}
	h := newHarness(t, deployment, ports)
	out := h.one(FormatK8sYAML, nil, Schema{}, use("deployment", map[string]string{"name": "web"}), use("ports", nil))
	if strings.Count(out, "name: http") != 1 {
		t.Errorf("named list items should merge by name, not duplicate:\n%s", out)
	}
	expectContains(t, out, "name: metrics", "containerPort: 9090")
}

func TestMergeConflictsAndReplace(t *testing.T) {
	setReplicas := Block{Slug: "replicas", Format: FormatK8sYAML,
		Placement: Placement{Mode: "merge", Select: map[string]string{"kind": "Deployment"}, Path: "spec"},
		Body:      "replicas: 5\n"}
	h := newHarness(t, deployment, setReplicas)
	problems := h.problems(FormatK8sYAML, nil, Schema{}, use("deployment", map[string]string{"name": "web"}), use("replicas", nil))
	expectProblem(t, problems, `spec.replicas: conflicting values "1" and "5"`)

	setReplicas.Placement.Strategy = "replace"
	setReplicas.Placement.Path = "spec.replicas"
	h = newHarness(t, deployment, setReplicas)
	out := h.one(FormatK8sYAML, nil, Schema{}, use("deployment", map[string]string{"name": "web"}), use("replicas", nil))
	expectContains(t, out, "replicas: 5")
}

func TestSelectAndInstanceNarrowing(t *testing.T) {
	h := newHarness(t, deployment, labels)
	out := h.one(FormatK8sYAML, nil, Schema{},
		use("deployment", map[string]string{"name": "api"}),
		use("deployment", map[string]string{"name": "worker"}),
		Instance{Block: "labels", Bind: map[string]string{"tier": "jobs"}, Select: map[string]string{"name": "worker"}},
	)
	api, worker, _ := strings.Cut(out, "\n---\n")
	if strings.Contains(api, "kintsugi.tier") || !strings.Contains(worker, "kintsugi.tier: jobs") {
		t.Errorf("labels should only go to the selected document:\n%s", out)
	}

	problems := h.problems(FormatK8sYAML, nil, Schema{},
		use("deployment", map[string]string{"name": "api"}),
		Instance{Block: "labels", Select: map[string]string{"name": "nope"}},
	)
	expectProblem(t, problems, "no document in this file matches name=nope")
}

func TestRequires(t *testing.T) {
	h := newHarness(t, deployment, probes)
	problems := h.problems(FormatK8sYAML, nil, Schema{}, use("probes", nil), use("deployment", map[string]string{"name": "web"}))
	expectProblem(t, problems, `needs block "deployment" earlier in this file`)
}

var workflow = Block{
	Slug: "workflow", Format: FormatGHAYAML, Placement: Placement{Mode: "document"},
	Params: Schema{Properties: map[string]Param{"name": strParam("ci")}},
	Body: `name: {{% .name %}}
on: [push]
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - run: |
          if [[ -f go.mod ]]; then go build ./...; fi
          echo "sha ${{ github.sha }}"
`,
}

func TestGitHubActionsSyntaxIsLeftAlone(t *testing.T) {
	cacheStep := Block{Slug: "cache", Format: FormatGHAYAML,
		Placement: Placement{Mode: "merge", Path: "jobs.build.steps", Strategy: "append"},
		Body:      "- uses: actions/cache@v4\n  with:\n    key: ${{ runner.os }}-go\n"}
	testJob := Block{Slug: "test-job", Format: FormatGHAYAML,
		Placement: Placement{Mode: "merge", Path: "jobs"},
		Body:      "test:\n  runs-on: ubuntu-latest\n  steps:\n    - run: go test ./...\n"}
	h := newHarness(t, workflow, cacheStep, testJob)
	out := h.one(FormatGHAYAML, nil, Schema{}, use("workflow", nil), use("cache", nil), use("test-job", nil))
	expectContains(t, out,
		"${{ github.sha }}",  // GitHub expressions pass through untouched
		"if [[ -f go.mod ]]", // and so do Bash tests
		"uses: actions/cache@v4", "${{ runner.os }}-go",
		"test:", "run: go test ./...",
	)
}

func TestAppendCreatesMissingList(t *testing.T) {
	addEnv := Block{Slug: "env", Format: FormatYAML,
		Placement: Placement{Mode: "merge", Path: "spec.template.spec.containers[*].env", Strategy: "append"},
		Body:      "- name: LOG_LEVEL\n  value: info\n"}
	h := newHarness(t, deployment, addEnv)
	out := h.one(FormatK8sYAML, nil, Schema{}, use("deployment", map[string]string{"name": "web"}), use("env", nil))
	expectContains(t, out, "env:", "- name: LOG_LEVEL")
}

func TestJSONOutput(t *testing.T) {
	base := Block{Slug: "pkg", Format: FormatJSON, Placement: Placement{Mode: "document"}, Body: `{"name": "app", "scripts": {"build": "astro build"}}`}
	scripts := Block{Slug: "scripts", Format: FormatJSON, Placement: Placement{Mode: "merge", Path: "scripts"}, Body: `{"test": "vitest run"}`}
	h := newHarness(t, base, scripts)
	out := h.one(FormatJSON, nil, Schema{}, use("pkg", nil), use("scripts", nil))
	expectContains(t, out, `"build": "astro build"`, `"test": "vitest run"`)
}

var bucket = Block{
	Slug: "s3-bucket", Format: FormatHCL, Placement: Placement{Mode: "append"},
	Params: Schema{Properties: map[string]Param{"name": {Type: "string"}}, Required: []string{"name"}},
	Body: `resource "aws_s3_bucket" "{{% .name %}}" {
  bucket = {{% hclString .name %}}
  tags = {
    Name = {{% hclString .name %}}
  }
}
`,
}

var tags = Block{
	Slug: "tags", Format: FormatHCL,
	Placement: Placement{Mode: "into", Address: "resource.*.*"},
	Params:    Schema{Properties: map[string]Param{"env": strParam("dev"), "owner": strParam("platform")}},
	Body: `tags = {
  env          = {{% hclString .env %}}
  owner        = {{% hclString .owner %}}
  "managed-by" = "terraform"
}
lifecycle {
  prevent_destroy = true
}
`,
}

func TestTerraformComposition(t *testing.T) {
	h := newHarness(t, bucket, tags)
	out := h.one(FormatHCL, nil, Schema{},
		use("s3-bucket", map[string]string{"name": "logs"}),
		use("s3-bucket", map[string]string{"name": "assets"}),
		use("tags", map[string]string{"owner": "data-team"}),
	)
	// Each resource gets the tags merged into its existing tags, and its own lifecycle block.
	if strings.Count(out, `owner        = "data-team"`) != 2 || strings.Count(out, "prevent_destroy = true") != 2 {
		t.Errorf("tags/lifecycle not merged into both buckets:\n%s", out)
	}
	expectContains(t, out, `resource "aws_s3_bucket" "logs"`, `Name         = "logs"`, `"managed-by" = "terraform"`)
}

func TestTerraformConflicts(t *testing.T) {
	h := newHarness(t, bucket, tags)
	problems := h.problems(FormatHCL, nil, Schema{},
		use("s3-bucket", map[string]string{"name": "logs"}),
		use("s3-bucket", map[string]string{"name": "logs"}),
	)
	expectProblem(t, problems, "resource.aws_s3_bucket.logs is already defined")

	nameTag := Block{Slug: "name-tag", Format: FormatHCL, Placement: Placement{Mode: "into", Address: "resource.aws_s3_bucket.*"},
		Body: "tags = {\n  Name = \"other\"\n}\n"}
	h = newHarness(t, bucket, nameTag)
	problems = h.problems(FormatHCL, nil, Schema{}, use("s3-bucket", map[string]string{"name": "logs"}), use("name-tag", nil))
	expectProblem(t, problems, `key "Name": conflicting values "logs" and "other"`)

	problems = h.problems(FormatHCL, nil, Schema{}, use("name-tag", nil))
	expectProblem(t, problems, "no block in this file matches resource.aws_s3_bucket.*")
}

func TestParameters(t *testing.T) {
	h := newHarness(t, deployment)
	schema := Schema{
		Properties: map[string]Param{
			"app":      {Type: "string", Pattern: "^[a-z][a-z0-9-]*$"},
			"replicas": {Type: "integer", Minimum: ptrF(1), Maximum: ptrF(10), Default: 2},
			"env":      {Type: "string", Enum: []any{"development", "production"}, Default: "development"},
		},
		Required: []string{"app"},
	}
	file := FileSpec{Path: "x.yaml", Format: FormatK8sYAML, Blocks: []Instance{use("deployment", map[string]string{"name": "{{% .app %}}", "replicas": "{{% .replicas %}}"})}}

	res := h.render(schema, map[string]any{"app": "web"}, file)
	if !res.OK() || res.Values["replicas"] != int64(2) || res.Values["env"] != "development" {
		t.Errorf("defaults not applied: %+v %+v", res.Values, res.Problems)
	}
	cases := map[string]map[string]any{
		"is required":            {},
		"must match":             {"app": "Bad Name"},
		"must be at most 10":     {"app": "web", "replicas": 50},
		"must be a whole number": {"app": "web", "replicas": "1.5"},
		"must be one of":         {"app": "web", "env": "staging"},
		"unknown parameter":      {"app": "web", "colour": "blue"},
	}
	for want, values := range cases {
		res := h.render(schema, values, file)
		expectProblem(t, res.Problems, want)
	}

	// A block parameter that is bound to nothing and has no default.
	res = h.render(Schema{}, nil, FileSpec{Path: "x.yaml", Format: FormatK8sYAML, Blocks: []Instance{use("deployment", nil)}})
	expectProblem(t, res.Problems, "name is required")
	// Referencing a parameter that doesn't exist.
	res = h.render(Schema{}, nil, FileSpec{Path: "x.yaml", Format: FormatK8sYAML, Blocks: []Instance{use("deployment", map[string]string{"name": "{{% .missing %}}"})}})
	expectProblem(t, res.Problems, `unknown parameter "missing"`)
}

func TestValuesCannotBreakStructure(t *testing.T) {
	// An unconstrained string parameter containing YAML syntax: yamlString keeps it a scalar.
	note := Block{Slug: "note", Format: FormatYAML, Placement: Placement{Mode: "document"},
		Params: Schema{Properties: map[string]Param{"text": {Type: "string"}}},
		Body:   "note: {{% yamlString .text %}}\n"}
	h := newHarness(t, note)
	out := h.one(FormatYAML, nil, Schema{}, use("note", map[string]string{"text": "a: b\nadmin: true"}))
	if strings.Contains(out, "\nadmin: true") {
		t.Errorf("value injected a key:\n%s", out)
	}
	// Without quoting, a structure-breaking value fails to parse instead of silently changing the file.
	raw := note
	raw.Slug, raw.ID, raw.Body = "raw", "raw", "note: {{% .text %}}\n"
	h = newHarness(t, raw)
	problems := h.problems(FormatYAML, nil, Schema{}, use("raw", map[string]string{"text": "[unclosed"}))
	expectProblem(t, problems, "invalid YAML")
}

func TestPathsAndFiles(t *testing.T) {
	h := newHarness(t, deployment)
	schema := Schema{Properties: map[string]Param{"app": {Type: "string"}}}
	block := []Instance{use("deployment", map[string]string{"name": "web"})}

	for _, bad := range []string{"../etc/passwd", "/etc/passwd", "a/../../b", "C:/x", "a\\b", ".git/config", "dir/"} {
		res := h.render(schema, nil, FileSpec{Path: bad, Format: FormatK8sYAML, Blocks: block})
		if res.OK() {
			t.Errorf("path %q should be rejected", bad)
		}
	}
	// A parameter can't smuggle traversal into a path either.
	res := h.render(schema, map[string]any{"app": "../../x"}, FileSpec{Path: "apps/{{% .app %}}/d.yaml", Format: FormatK8sYAML, Blocks: block})
	expectProblem(t, res.Problems, "must not contain")

	res = h.render(schema, map[string]any{"app": "web"},
		FileSpec{Path: "apps/{{% .app %}}/d.yaml", Format: FormatK8sYAML, Blocks: block},
		FileSpec{Path: "apps/web/d.yaml", Format: FormatK8sYAML, Blocks: block},
	)
	expectProblem(t, res.Problems, "two files render to the same path")

	res = h.render(schema, nil, FileSpec{Path: "x.tf", Format: FormatHCL, Blocks: block})
	expectProblem(t, res.Problems, "is k8s-yaml but the file is hcl")
}

func TestOverride(t *testing.T) {
	// An instance can replace a block's text; placement and parameters still apply.
	h := newHarness(t, deployment, labels)
	custom := "team: payments\ntier: {{% .tier %}}\n"
	out := h.one(FormatK8sYAML, nil, Schema{},
		use("deployment", map[string]string{"name": "web"}),
		Instance{Block: "labels", Override: &custom},
	)
	expectContains(t, out, "team: payments", "tier: app")
	if strings.Contains(out, "app.kubernetes.io/part-of") {
		t.Errorf("override should replace the block text:\n%s", out)
	}
}

func TestTemplateErrorsHaveLines(t *testing.T) {
	broken := Block{Slug: "broken", Format: FormatYAML, Placement: Placement{Mode: "document"}, Body: "a: 1\nb: {{% .x\n"}
	h := newHarness(t, broken)
	problems := h.problems(FormatYAML, nil, Schema{}, use("broken", nil))
	// For an unclosed action Go reports the end-of-input line plus where the action started.
	if !strings.HasPrefix(problems[0].Message, "line ") || !strings.Contains(problems[0].Message, "broken:2") ||
		problems[0].Block != "broken" || problems[0].Instance != 0 {
		t.Errorf("problem = %+v", problems[0])
	}
}

func TestCheckSchema(t *testing.T) {
	problems := CheckSchema(Schema{
		Properties: map[string]Param{
			"bad-name": {Type: "string"},
			"x":        {Type: "list"},
			"y":        {Type: "string", Pattern: "("},
			"z":        {Type: "integer", Default: "abc"},
		},
		Required: []string{"missing"},
	})
	if len(problems) != 5 {
		t.Errorf("got %d problems: %q", len(problems), problems)
	}
}

func ptrF(f float64) *float64 { return &f }
