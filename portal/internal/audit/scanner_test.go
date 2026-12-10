package audit

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
	"github.com/ccn8-caleb/kintsugi/portal/internal/docker"
)

// The rules seeded by migration 002, as the portal loads them.
var seededRules = []Rule{
	{ID: "tf-required-tags", Scope: ScopeTerraformTag, Environment: "all", Severity: "block", Require: Keys("env", "owner", "managed-by"), Enabled: true},
	{ID: "k8s-workload-labels", Scope: ScopeK8sLabel, Environment: "all", Severity: "warn", Require: Keys("app.kubernetes.io/part-of", "kintsugi.tier"), Enabled: true},
	{ID: "docker-watch-labels", Scope: ScopeDockerLabel, Environment: "development", Severity: "info", Require: Keys("kintsugi.watch", "kintsugi.tier"), Enabled: true},
	{ID: "gitops-revision-alignment", Scope: ScopeFleetAlignment, Environment: "all", Severity: "block", Require: Keys("desired_revision", "observed_revision"), Enabled: true},
}

var testContainers = []docker.Container{
	{Name: "api", Image: "api:1", State: "running", Labels: map[string]string{"kintsugi.watch": "true", "kintsugi.tier": ""}},
	{Name: "db", Image: "postgres:17", State: "running", Labels: map[string]string{"kintsugi.watch": "true", "kintsugi.tier": "data"}},
	{Name: "worker", Image: "worker:1", State: "exited", ComposeProject: "portal", Labels: map[string]string{"com.docker.compose.project": "portal"}},
	{Name: "unrelated", Image: "nginx", State: "running", ComposeProject: "other", Labels: map[string]string{}},
}

// fixtureRepo copies testdata/repo to a temp dir and adds files that can't be
// committed (.terraform/ is git-ignored).
func fixtureRepo(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.WalkDir("testdata/repo", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel("testdata/repo", path)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, raw, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	cached := filepath.Join(dst, "infra", ".terraform", "modules")
	if err := os.MkdirAll(cached, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cached, "cached.tf"), []byte(`resource "aws_vpc" "cached" {}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return dst
}

func scan(t *testing.T, env string, lister ContainerLister) ReportPayload {
	t.Helper()
	return RunScan(context.Background(), Options{
		RepoRoot:        fixtureRepo(t),
		Environment:     env,
		Rules:           seededRules,
		Containers:      lister,
		ComposeProjects: []string{"portal"},
		Source:          "test",
	})
}

func staticLister(cs []docker.Container) ContainerLister {
	return func(context.Context) ([]docker.Container, error) { return cs, nil }
}

func findingsByName(r ReportPayload) map[string]db.PolicyFindingInput {
	out := map[string]db.PolicyFindingInput{}
	for _, f := range r.Findings {
		out[f.ResourceName] = f
	}
	return out
}

func expectFinding(t *testing.T, found map[string]db.PolicyFindingInput, name, status string, missing ...string) {
	t.Helper()
	f, ok := found[name]
	if !ok {
		t.Errorf("no finding for %s", name)
		return
	}
	if missing == nil {
		missing = []string{}
	}
	if f.Status != status || !slices.Equal(f.MissingKeys, missing) {
		t.Errorf("%s: status %s missing %v, want %s missing %v (details %v)", name, f.Status, f.MissingKeys, status, missing, f.Details)
	}
}

func TestKubernetesLabels(t *testing.T) {
	found := findingsByName(scan(t, "development", nil))
	expectFinding(t, found, "gitops/apps/web/deployment.yaml#Deployment/apps/web", StatusPass)
	// A comment mentioning the labels no longer counts; warn severity → drift.
	expectFinding(t, found, "gitops/apps/web/deployment.yaml#Service/apps/web", StatusDrift, "kintsugi.tier")

	for name := range found {
		for _, skipped := range []string{"kustomization.yaml", "patch-replicas.yaml", "patch-env.yaml", "templates/deploy.yaml", "broken.yaml"} {
			if strings.Contains(name, skipped) {
				t.Errorf("%s should not produce findings", name)
			}
		}
	}
}

func TestTerraformTags(t *testing.T) {
	r := scan(t, "development", nil)
	found := findingsByName(r)
	const file = "infra/modules/net/main.tf#"

	// Literal tags + provider default_tags still lack "owner": block severity → violation.
	expectFinding(t, found, file+"aws_vpc.main", StatusViolation, "owner")
	// merge(local.all_tags, {...}) where all_tags = merge(local.owner_tags, ...) resolves fully.
	expectFinding(t, found, file+"aws_subnet.a", StatusPass)
	// var.tags can't be checked statically: drift, not a CI-breaking violation.
	expectFinding(t, found, file+"aws_s3_bucket.logs", StatusDrift, "owner")
	if reason, _ := found[file+"aws_s3_bucket.logs"].Details["reason"].(string); !strings.Contains(reason, "variables") {
		t.Errorf("unverifiable tags reason = %q", reason)
	}
	// A type that takes no tags (from the providers' schemas) isn't checked.
	if f, ok := found[file+"aws_iam_role_policy_attachment.x"]; ok {
		t.Errorf("untaggable resource type produced a finding: %+v", f)
	}
	// No tags argument on a type the list doesn't know: drift even with a block rule.
	expectFinding(t, found, file+"acme_widget.w", StatusDrift, "env", "owner", "managed-by")
	// Google resources use "labels".
	expectFinding(t, found, file+"google_storage_bucket.g", StatusPass)

	for name := range found {
		if strings.Contains(name, ".terraform") || strings.Contains(name, "bad.tf") {
			t.Errorf("%s should not produce findings", name)
		}
	}
	if r.ExitCode != 1 {
		t.Errorf("exit code %d, want 1 (one violation)", r.ExitCode)
	}
}

func TestTagSupport(t *testing.T) {
	for typ, want := range map[string]string{
		"aws_vpc": "tags", "azurerm_resource_group": "tags", "google_storage_bucket": "labels",
		"aws_iam_role_policy_attachment": "", "azurerm_role_assignment": "", "random_string": "",
		// azuread's tags are a set of strings, not keys and values.
		"azuread_application": "",
		// Unknown types are assumed to take tags, so they're still checked.
		"acme_widget": "tags", "google_future_thing": "labels",
	} {
		attr, taggable := tagSupport(typ)
		if attr != want || taggable != (want != "") {
			t.Errorf("tagSupport(%s) = %q, %v; want %q", typ, attr, taggable, want)
		}
	}
}

func TestDockerLabels(t *testing.T) {
	found := findingsByName(scan(t, "development", staticLister(testContainers)))
	// Empty label values count as missing; info severity → drift.
	expectFinding(t, found, "api", StatusDrift, "kintsugi.tier")
	expectFinding(t, found, "db", StatusPass)
	// In a configured Compose project but unlabelled: checked (previously invisible).
	expectFinding(t, found, "worker", StatusDrift, "kintsugi.watch", "kintsugi.tier")
	if _, ok := found["unrelated"]; ok {
		t.Error("containers outside the platform should not be checked")
	}
}

func TestRulesFilteredByEnvironmentAndEnabled(t *testing.T) {
	called := false
	lister := func(context.Context) ([]docker.Container, error) { called = true; return testContainers, nil }
	r := scan(t, "production", lister)
	if called {
		t.Error("docker rule is development-only; the daemon should not be queried for production")
	}
	for _, f := range r.Findings {
		if f.RuleID == "docker-watch-labels" {
			t.Error("development-only rule produced a production finding")
		}
		if f.Environment != "production" {
			t.Errorf("finding environment %q, want production", f.Environment)
		}
	}

	disabled := slices.Clone(seededRules)
	for i := range disabled {
		disabled[i].Enabled = false
	}
	r = RunScan(context.Background(), Options{RepoRoot: fixtureRepo(t), Environment: "development", Rules: disabled})
	if len(r.Findings) != 0 || r.ExitCode != 0 {
		t.Errorf("disabled rules produced %d findings, exit %d", len(r.Findings), r.ExitCode)
	}
}

func TestWarningsForSkippedChecks(t *testing.T) {
	failing := func(context.Context) ([]docker.Container, error) {
		return nil, errors.New("dial unix: connection refused")
	}
	r := scan(t, "development", failing)
	want := []string{
		"Docker checks skipped",
		"gitops/charts/x/templates/deploy.yaml: looks like a template",
		"could not parse gitops/broken.yaml",
		"could not parse infra/bad.tf: line 2: Invalid expression",
	}
	for _, w := range want {
		if !slices.ContainsFunc(r.Warnings, func(got string) bool { return strings.Contains(got, w) }) {
			t.Errorf("missing warning containing %q; got %q", w, r.Warnings)
		}
	}

	r = RunScan(context.Background(), Options{RepoRoot: "/does/not/exist", Environment: "development", Rules: seededRules})
	if len(r.Warnings) == 0 || !strings.Contains(r.Warnings[0], "not a readable directory") {
		t.Errorf("missing repo root warning: %q", r.Warnings)
	}
}

func TestReportSummary(t *testing.T) {
	r := scan(t, "development", staticLister(testContainers))
	if !strings.Contains(r.OutputTail, "Checked 2 Kubernetes objects, 5 Terraform resources (and skipped 1 whose types take no tags), 3 containers") {
		t.Errorf("summary = %q", r.OutputTail)
	}
	if len(r.FleetSnapshots) != 0 {
		t.Error("the repository scan must not invent fleet snapshots")
	}
}

func TestScanFilesInMemory(t *testing.T) {
	// Generated files are checked wherever their path is (not only under gitops/ or infra/).
	r := ScanFiles(context.Background(),
		map[string]string{"apps/web/deployment.yaml": "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: web\n  labels:\n    app.kubernetes.io/part-of: kintsugi\n"},
		map[string]string{"storage/main.tf": "resource \"aws_s3_bucket\" \"b\" {\n  tags = { env = \"dev\", owner = \"x\", \"managed-by\" = \"tf\" }\n}\n"},
		"development", seededRules)
	found := findingsByName(r)
	expectFinding(t, found, "apps/web/deployment.yaml#Deployment/web", StatusDrift, "kintsugi.tier")
	expectFinding(t, found, "storage/main.tf#aws_s3_bucket.b", StatusPass)

	empty := ScanFiles(context.Background(), nil, nil, "development", seededRules)
	if empty.Findings == nil || empty.Warnings == nil {
		t.Error("findings and warnings must be empty lists, not nil (they are sent as JSON)")
	}
	if r.Repo != nil || len(r.Warnings) != 0 {
		t.Errorf("in-memory scan: repo %+v, warnings %q", r.Repo, r.Warnings)
	}
}

func TestCustomScanRoots(t *testing.T) {
	// A repository that keeps its Terraform and manifests outside infra/ and gitops/.
	root := t.TempDir()
	files := map[string]string{
		"testenv/aws/main.tf": "resource \"aws_vpc\" \"v\" {\n  tags = { env = \"e2e\", owner = \"x\", \"managed-by\" = \"tf\" }\n}\n",
		"deploy/app.yaml":     "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: web\n",
	}
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(k8sRoot string, tfRoots []string) map[string]db.PolicyFindingInput {
		return findingsByName(RunScan(context.Background(), Options{
			RepoRoot: root, Environment: "development", Rules: seededRules, Source: "test",
			K8sRoot: k8sRoot, TerraformRoots: tfRoots,
		}))
	}

	if found := run("", nil); len(found) != 0 {
		t.Errorf("default roots (gitops/, infra/, terraform/) should find nothing here, got %v", slices.Collect(maps.Keys(found)))
	}
	found := run("deploy", []string{"testenv"})
	expectFinding(t, found, "testenv/aws/main.tf#aws_vpc.v", StatusPass)
	expectFinding(t, found, "deploy/app.yaml#Deployment/web", StatusDrift, "app.kubernetes.io/part-of", "kintsugi.tier")
}
