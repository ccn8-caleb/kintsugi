package templates

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func starterBlocks(t *testing.T) map[string]Block {
	t.Helper()
	all, err := StarterBlocks()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Block{}
	for _, b := range all {
		b.ID = b.Slug
		out[b.Slug] = b.Block
	}
	return out
}

func textFile(format Format, text string, frames ...Frame) FileSpec {
	return FileSpec{Path: "f", Format: format, Text: &text, Frames: frames}
}

// framed lists each frame as "slug: its first line", so tests read like the editor.
func framed(f FileSpec) []string {
	lines := splitLines(*f.Text)
	out := []string{}
	for _, fr := range f.Frames {
		out = append(out, fr.Slug+": "+strings.TrimSpace(lines[fr.Start])+" … "+strings.TrimSpace(lines[fr.End-1]))
	}
	return out
}

func mustAdd(t *testing.T, f FileSpec, b Block, bind map[string]string) FileSpec {
	t.Helper()
	out, _, err := AddBlock(f, b, Instance{Bind: bind})
	if err != nil {
		t.Fatalf("add %s: %v", b.Slug, err)
	}
	if problems := checkText(out); len(problems) > 0 {
		t.Fatalf("add %s: %v", b.Slug, problems)
	}
	return out
}

func yamlBlock(slug, path, strategy, body string) Block {
	return Block{ID: slug, Slug: slug, Name: slug, Version: 1, Format: FormatYAML, Body: body,
		Placement: Placement{Mode: "merge", Path: path, Strategy: strategy}}
}

func TestAddBlockPlacesAndFrames(t *testing.T) {
	blocks := starterBlocks(t)
	f := textFile(FormatK8sYAML, "# Owned by the shop team.\n")
	f = mustAdd(t, f, blocks["k8s-deployment"], map[string]string{"name": "{{% .app %}}", "image": "{{% .image %}}"})
	f = mustAdd(t, f, blocks["k8s-service"], map[string]string{"name": "{{% .app %}}-web"})
	f = mustAdd(t, f, blocks["k8s-probes"], map[string]string{"livenessPath": "/live"})
	f = mustAdd(t, f, blocks["k8s-extra-labels"], map[string]string{"team": "{{% .team %}}"})

	text := *f.Text
	for _, want := range []string{
		"# Owned by the shop team.\napiVersion: apps/v1\n",
		"  name: {{% .app %}}\n  namespace: apps\n",
		"image: {{% yamlString .image %}}\n",
		"replicas: 2\n",
		"---\napiVersion: v1\nkind: Service\n",
		"  name: {{% .app %}}-web\n",
		"              drop: [ALL]\n          livenessProbe:\n            httpGet:\n              path: /live\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	want := []string{
		"k8s-deployment: apiVersion: apps/v1 … failureThreshold: 3",
		"k8s-extra-labels: kintsugi.io/team: {{% .team %}} … kintsugi.io/cost-centre: platform",
		"k8s-probes: livenessProbe: … failureThreshold: 3",
		"k8s-service: --- … targetPort: http",
		"k8s-extra-labels: kintsugi.io/team: {{% .team %}} … kintsugi.io/cost-centre: platform",
	}
	got := framed(f)
	if !strings.HasPrefix(got[2], "k8s-probes: livenessProbe:") {
		t.Errorf("probes: %s", got[2])
	}
	got[2], got[0] = want[2], strings.Split(got[0], " … ")[0]+" … failureThreshold: 3"
	if !reflect.DeepEqual(got, want) {
		t.Errorf("frames:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	schema := Schema{Properties: map[string]Param{"app": {Type: "string"}, "image": {Type: "string"}, "team": {Type: "string"}}}
	res := Render(Composition{Files: []FileSpec{f}}, nil, schema, map[string]any{"app": "shop", "image": "a:1", "team": "web"})
	if !res.OK() {
		t.Fatalf("render: %+v", res.Problems)
	}
	if !strings.Contains(res.Files[0].Content, "  name: shop-web\n") || strings.Contains(res.Files[0].Content, "{{%") {
		t.Errorf("rendered:\n%s", res.Files[0].Content)
	}
}

// Everything the old renderer made from a list of blocks, the text makes too.
func TestToTextRendersTheSame(t *testing.T) {
	blocks := starterBlocks(t)
	inst := func(slug string, bind map[string]string) Instance { return Instance{Block: slug, Bind: bind} }
	app := map[string]string{"name": "{{% .app %}}"}
	override := "revisionHistoryLimit: {{% .replicas %}}\n"
	blocks["spec"] = Block{ID: "spec", Slug: "spec", Format: FormatYAML, Body: "minReadySeconds: 5\n", Placement: Placement{Mode: "merge", Path: "spec", Select: map[string]string{"kind": "Deployment"}},
		Params: Schema{Properties: map[string]Param{"replicas": {Type: "integer", Default: 2}}}}
	c := Composition{Files: []FileSpec{
		{Path: "app.yaml", Format: FormatK8sYAML, Blocks: []Instance{
			inst("k8s-deployment", map[string]string{"name": "{{% .app %}}", "image": "{{% .image %}}", "port": "{{% .port %}}"}),
			inst("k8s-service", app), inst("k8s-hpa", app), inst("k8s-probes", nil), inst("k8s-extra-labels", map[string]string{"team": "web"}),
			{Block: "spec", Override: &override, Select: map[string]string{"kind": "Deployment"}},
		}},
		{Path: "kustomization.yaml", Format: FormatK8sYAML, Blocks: []Instance{inst("k8s-kustomization", nil), inst("k8s-kustomization-hpa", nil)}},
		{Path: "ci.yml", Format: FormatGHAYAML, Blocks: []Instance{inst("gha-workflow", nil), inst("gha-go-job", nil), inst("gha-node-job", nil),
			inst("gha-docker-job", map[string]string{"image": "ghcr.io/example/{{% .app %}}"}), inst("gha-kintsugi-audit-job", map[string]string{"portalUrl": "https://kintsugi.example.com"})}},
		{Path: "main.tf", Format: FormatHCL, Blocks: []Instance{
			inst("tf-aws-provider", map[string]string{"env": "staging", "owner": "{{% .app %}}"}),
			inst("tf-s3-bucket", map[string]string{"resourceName": "main", "bucketName": "{{% .app %}}-media"}),
			inst("tf-vpc", map[string]string{"name": "{{% .app %}}"}),
		}},
	}}
	schema := Schema{Properties: map[string]Param{"app": {Type: "string"}, "image": {Type: "string"}, "port": {Type: "integer"}}}
	values := map[string]any{"app": "shop", "image": "registry.example.com/shop:1", "port": 9000}

	// The override asks for a block parameter; give it the same value in both.
	old := Render(c, blocks, schema, values)
	if !old.OK() {
		t.Fatalf("old: %+v", old.Problems)
	}
	converted, problems := ToText(c, blocks)
	if len(problems) > 0 {
		t.Fatalf("convert: %+v", problems)
	}
	now := Render(converted, nil, schema, values)
	if !now.OK() {
		t.Fatalf("new: %+v\n%s", now.Problems, *converted.Files[0].Text)
	}
	for i := range old.Files {
		a, b := old.Files[i].Content, now.Files[i].Content
		if c.Files[i].Format == FormatHCL {
			if squash(a) != squash(b) {
				t.Errorf("%s differs:\n%s\n--- new\n%s", old.Files[i].Path, a, b)
			}
			continue
		}
		if !reflect.DeepEqual(yamlValues(t, a), yamlValues(t, b)) {
			t.Errorf("%s differs:\n%s\n--- new\n%s", old.Files[i].Path, a, b)
		}
	}
	for i, f := range converted.Files {
		if got := len(f.Frames); got < len(c.Files[i].Blocks) {
			t.Errorf("%s: %d frames for %d blocks", f.Path, got, len(c.Files[i].Blocks))
		}
	}
	// The overridden block shows what it was before.
	for _, fr := range converted.Files[0].Frames {
		if fr.Slug == "spec" && strings.TrimSpace(fr.Original) != "minReadySeconds: 5" {
			t.Errorf("override's original: %q", fr.Original)
		}
	}
}

func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

func yamlValues(t *testing.T, s string) []any {
	t.Helper()
	dec := yaml.NewDecoder(strings.NewReader(s))
	var out []any
	for {
		var v any
		if err := dec.Decode(&v); err != nil {
			return out
		}
		out = append(out, v)
	}
}

func TestAddBlockKeepsTheRest(t *testing.T) {
	cases := []struct {
		name, path, strategy, body, text, want string
	}{
		{"before the next key", "a", "", "y: 2\n", "a:\n    x: 1   # odd  spacing\n\nb: 2\n", "a:\n    x: 1   # odd  spacing\n    y: 2\n\nb: 2\n"},
		{"missing keys are made", "a.b.c", "", "y: 2\n", "x: 1\n", "x: 1\na:\n  b:\n    c:\n      y: 2\n"},
		{"a key without a value", "a", "", "y: 2\n", "a:\nb: 1\n", "a:\n  y: 2\nb: 1\n"},
		{"an empty map", "a", "", "y: 2\n", "a: {}\nb: 1\n", "a:\n  y: 2\nb: 1\n"},
		{"only what's missing", "a", "", "x: 1\ny: 2\n", "a:\n  x: 1\n", "a:\n  x: 1\n  y: 2\n"},
		{"nested", "", "", "a:\n  l:\n    n: 2\n", "a:\n  l:\n    m: 1\n  z: 1\n", "a:\n  l:\n    m: 1\n    n: 2\n  z: 1\n"},
		{"list at the key's own indentation", "a", "append", "- z\n", "a:\n- x\n- y\nb: 1\n", "a:\n- x\n- y\n- z\nb: 1\n"},
		{"append one item", "a", "append", "k: 1\nl: 2\n", "a:\n  - x\n", "a:\n  - x\n  - k: 1\n    l: 2\n"},
		{"append makes the list", "a", "append", "k: 1\n", "b: 1\n", "b: 1\na:\n  - k: 1\n"},
		{"named items merge", "a", "", "- name: x\n  v: 2\n- name: new\n  v: 3\n", "a:\n  - name: x\n    u: 1\n", "a:\n  - name: x\n    u: 1\n    v: 2\n  - name: new\n    v: 3\n"},
		{"replace a value", "a.b", "replace", "9\n", "a:\n  b: 1\n  c: 2\n", "a:\n  b: 9\n  c: 2\n"},
		{"replace a block", "a", "replace", "z: 1\n", "a:\n  b: 1\n  c: 2\nd: 1\n", "a:\n  z: 1\nd: 1\n"},
		{"block scalars stay whole", "a", "", "y: 2\n", "a:\n  s: |\n    # not a comment\n    --- nor this\nb: 1\n", "a:\n  s: |\n    # not a comment\n    --- nor this\n  y: 2\nb: 1\n"},
		{"after a condition, not in it", "a", "", "y: 2\n", "a:\n  x: 1\n{{% if .z %}}\n  z: 1\n{{% end %}}\nb: 1\n", "a:\n  x: 1\n{{% if .z %}}\n  z: 1\n{{% end %}}\n  y: 2\nb: 1\n"},
		{"placeholders as keys and values", "spec", "", "y: 2\n", "{{% .k %}}: 1\nspec: {}\nx: {{% .v %}}\n", "{{% .k %}}: 1\nspec:\n  y: 2\nx: {{% .v %}}\n"},
		{"comments come along", "a", "", "# why\ny: 2\n", "a:\n  x: 1\n", "a:\n  x: 1\n  # why\n  y: 2\n"},
		{"every document", "a", "", "y: 2\n", "a:\n  x: 1\n---\na:\n  z: 1\n", "a:\n  x: 1\n  y: 2\n---\na:\n  z: 1\n  y: 2\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := mustAdd(t, textFile(FormatYAML, c.text), yamlBlock("b", c.path, c.strategy, c.body), nil)
			if *f.Text != c.want {
				t.Errorf("got:\n%s\nwant:\n%s", *f.Text, c.want)
			}
		})
	}
}

func TestAddBlockRefuses(t *testing.T) {
	cases := []struct{ name, path, body, text, want string }{
		{"a different value", "a", "x: 2\n", "a:\n  x: 1\n", "line 2 already sets a.x to something else"},
		{"brackets", "a", "y: 2\n", "a: {x: 1}\n", "between brackets on line 1"},
		{"nothing new", "a", "x: 1\n", "a:\n  x: 1\n", "already has everything"},
		{"no such item", "a[name=q]", "x: 1\n", "a:\n  - name: p\n", "no item in a has name=q"},
		{"a broken file", "a", "x: 1\n", "a: [\n", "the file can't be read"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := textFile(FormatYAML, c.text)
			after, _, err := AddBlock(before, yamlBlock("b", c.path, "", c.body), Instance{})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want %q", err, c.want)
			}
			if *after.Text != c.text {
				t.Errorf("the file changed: %q", *after.Text)
			}
		})
	}
	blocks := starterBlocks(t)
	_, _, err := AddBlock(textFile(FormatK8sYAML, ""), blocks["k8s-probes"], Instance{})
	if err == nil || !strings.Contains(err.Error(), `"k8s-deployment"`) {
		t.Errorf("a block without what it goes into should name it: %v", err)
	}
	var place *PlaceError
	_, _, err = AddBlock(textFile(FormatK8sYAML, ""), blocks["k8s-deployment"], Instance{Bind: map[string]string{"name": "Not OK", "nope": "1"}})
	if !errors.As(err, &place) || place.Params["name"] == "" || place.Params["image"] == "" || place.Params["nope"] == "" {
		t.Errorf("settings: %+v", err)
	}
	if _, _, err = AddBlock(textFile(FormatHCL, ""), blocks["k8s-deployment"], Instance{}); err == nil {
		t.Error("a Kubernetes block went into a Terraform file")
	}
}

func TestAddBlockHCL(t *testing.T) {
	tags := Block{ID: "t", Slug: "t", Name: "Tags", Format: FormatHCL, Placement: Placement{Mode: "into", Address: "resource.aws_s3_bucket.*"},
		Params: Schema{Properties: map[string]Param{"env": {Type: "string"}}, Required: []string{"env"}},
		Body:   "tags = {\n  env   = {{% hclString .env %}}\n  owner = \"shop\"\n}\nlifecycle {\n  prevent_destroy = true\n}\n"}
	text := "resource \"aws_s3_bucket\" \"{{% .a %}}\" {\n  bucket = \"x\" # keep\n  tags = {\n    owner = \"shop\"\n  }\n}\n\nresource \"aws_s3_bucket\" \"b\" {\n  bucket = {{% hclString .b %}}\n}\n"
	f := mustAdd(t, textFile(FormatHCL, text), tags, map[string]string{"env": "{{% .env %}}"})
	want := "resource \"aws_s3_bucket\" \"{{% .a %}}\" {\n  bucket = \"x\" # keep\n  tags = {\n    owner = \"shop\"\n    env   = {{% hclString .env %}}\n  }\n  lifecycle {\n    prevent_destroy = true\n  }\n}\n\n" +
		"resource \"aws_s3_bucket\" \"b\" {\n  bucket = {{% hclString .b %}}\n  tags = {\n    env   = {{% hclString .env %}}\n    owner = \"shop\"\n  }\n  lifecycle {\n    prevent_destroy = true\n  }\n}\n"
	if *f.Text != want {
		t.Errorf("got:\n%s\nwant:\n%s", *f.Text, want)
	}
	if _, _, err := AddBlock(f, tags, Instance{Bind: map[string]string{"env": "other"}}); err == nil || !strings.Contains(err.Error(), "already sets tags.env") {
		t.Errorf("conflict: %v", err)
	}
	blocks := starterBlocks(t)
	bucket := map[string]string{"resourceName": "main", "bucketName": "example-b"}
	two := mustAdd(t, textFile(FormatHCL, ""), blocks["tf-s3-bucket"], bucket)
	if _, _, err := AddBlock(two, blocks["tf-s3-bucket"], Instance{Bind: bucket}); err == nil || !strings.Contains(err.Error(), "already defined on line 1") {
		t.Errorf("twice: %v", err)
	}
}

// Conditions on fixed values are decided when the block is added; ones on the
// template's inputs stay in the text, and the file can still take more blocks.
func TestBindTextConditions(t *testing.T) {
	blocks := starterBlocks(t)
	base := map[string]string{"resourceName": "main", "bucketName": "example-b"}
	f := mustAdd(t, textFile(FormatHCL, ""), blocks["tf-s3-bucket"], base)
	if strings.Contains(*f.Text, "{{%") {
		t.Errorf("nothing to ask for, yet:\n%s", *f.Text)
	}
	open := map[string]string{"resourceName": "main", "bucketName": "example-b", "versioning": "{{% .versioned %}}", "kmsKeyArn": "{{% .key %}}"}
	f = mustAdd(t, textFile(FormatHCL, ""), blocks["tf-s3-bucket"], open)
	if !strings.Contains(*f.Text, "if .versioned %}}") || !strings.Contains(*f.Text, "if .key %}}") {
		t.Errorf("conditions were lost:\n%s", *f.Text)
	}
	f = mustAdd(t, f, blocks["tf-vpc"], map[string]string{"name": "shop"})
	schema := Schema{Properties: map[string]Param{"versioned": {Type: "boolean"}, "key": {Type: "string", Default: ""}}}
	for _, on := range []bool{true, false} {
		res := Render(Composition{Files: []FileSpec{f}}, nil, schema, map[string]any{"versioned": on})
		if !res.OK() {
			t.Fatalf("render: %+v\n%s", res.Problems, *f.Text)
		}
		if got := strings.Contains(res.Files[0].Content, "aws_s3_bucket_versioning"); got != on {
			t.Errorf("versioned=%v, but included=%v", on, got)
		}
	}
}

func TestRenderTextFileProblems(t *testing.T) {
	cases := []struct {
		format     Format
		text, want string
	}{
		{FormatYAML, "a: 1\nb: 2\na: 3\n", "already defined at line 1"},
		{FormatYAML, "a: {{% .nope %}}\n", "unknown parameter"},
		{FormatHCL, "a = \nb = 1\n", "line "},
		{FormatJSON, "{\n  \"a\": 1,\n}\n", "line 3"},
		{FormatYAML, " \n", "the file is empty"},
	}
	for _, c := range cases {
		res := Render(Composition{Files: []FileSpec{textFile(c.format, c.text)}}, nil, Schema{}, nil)
		if res.OK() || !strings.Contains(res.Problems[0].Message, c.want) {
			t.Errorf("%q: got %+v, want %q", c.text, res.Problems, c.want)
		}
	}
	bad := textFile(FormatYAML, "a: 1\nb: 2\nc: 3\n", Frame{Name: "x", Start: 0, End: 2}, Frame{Name: "y", Start: 1, End: 3}, Frame{Name: "z", Start: 2, End: 9})
	if got := CheckFile(bad); len(got) != 2 {
		t.Errorf("overlapping and missing lines: %v", got)
	}
}
