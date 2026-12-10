package demo

import (
	"context"
	"testing"

	"github.com/ccn8-caleb/kintsugi/portal/internal/audit"
)

// TestExampleRepoFindings: the example shows each kind of finding it promises.
func TestExampleRepoFindings(t *testing.T) {
	dir := t.TempDir()
	if err := WriteExampleRepo(dir, "../../../.kintsugi/policies"); err != nil {
		t.Fatal(err)
	}
	rules := audit.LoadPolicies(osDirFS(dir), audit.PoliciesDir)
	if len(rules.Problems) > 0 {
		t.Fatalf("rules: %q", rules.Problems)
	}
	r := audit.RunScan(context.Background(), audit.Options{RepoRoot: dir, Environment: "production", Rules: rules.Rules})
	got := map[string]string{}
	for _, f := range r.Findings {
		got[f.ResourceName] = f.Status
	}
	want := map[string]string{
		"infra/envs/production/main.tf#aws_s3_bucket.assets":   audit.StatusPass,
		"infra/envs/production/main.tf#aws_s3_bucket.logs":     audit.StatusViolation,
		"infra/envs/production/main.tf#aws_db_instance.orders": audit.StatusDrift,
		"gitops/apps/shop/api.yaml#Deployment/api":             audit.StatusPass,
		"gitops/apps/shop/api.yaml#Service/api":                audit.StatusPass,
		"gitops/apps/shop/worker.yaml#Deployment/worker":       audit.StatusDrift,
	}
	for name, status := range want {
		if got[name] != status {
			t.Errorf("%s: %q, want %q", name, got[name], status)
		}
	}
	if len(r.Findings) != len(want) || r.ExitCode != 1 {
		t.Errorf("findings %v, exit %d (want %d findings, exit 1)", got, r.ExitCode, len(want))
	}
}
