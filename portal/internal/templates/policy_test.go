package templates

import (
	"context"
	"strings"
	"testing"

	"github.com/ccn8-caleb/kintsugi/portal/internal/audit"
)

// The policy rules seeded by migration 002.
var seededRules = []audit.Rule{
	{ID: "tf-required-tags", Scope: audit.ScopeTerraformTag, Environment: "all", Severity: "block", RequiredKeys: []string{"env", "owner", "managed-by"}, Enabled: true},
	{ID: "k8s-workload-labels", Scope: audit.ScopeK8sLabel, Environment: "all", Severity: "warn", RequiredKeys: []string{"app.kubernetes.io/part-of", "kintsugi.tier"}, Enabled: true},
}

// TestStarterOutputMeetsPolicy: what the starter blocks generate passes the
// portal's own tagging and labelling rules.
func TestStarterOutputMeetsPolicy(t *testing.T) {
	blocks := loadStarters(t)
	files := renderOK(t, blocks, Schema{}, nil,
		file("gitops/apps/web/deployment.yaml", FormatK8sYAML,
			use("k8s-deployment", map[string]string{"name": "web", "image": "ghcr.io/acme/web:1"}), use("k8s-probes", nil)),
		file("gitops/apps/web/service.yaml", FormatK8sYAML, use("k8s-service", map[string]string{"name": "web"})),
		file("gitops/apps/web/kustomization.yaml", FormatYAML, use("k8s-kustomization", nil)),
		file("infra/envs/dev/providers.tf", FormatHCL, use("tf-aws-provider", map[string]string{"env": "development", "owner": "platform"})),
		file("infra/envs/dev/storage.tf", FormatHCL, use("tf-s3-bucket", map[string]string{"resourceName": "logs", "bucketName": "acme-logs"})),
		file("infra/envs/dev/network.tf", FormatHCL, use("tf-vpc", map[string]string{"name": "dev"})),
	)
	k8s, tf := map[string]string{}, map[string]string{}
	for path, content := range files {
		if strings.HasSuffix(path, ".tf") {
			tf[path] = content
		} else if !strings.HasSuffix(path, "kustomization.yaml") {
			k8s[path] = content
		}
	}
	report := audit.ScanFiles(context.Background(), k8s, tf, "development", seededRules)
	if report.ExitCode != 0 || len(report.Warnings) != 0 {
		t.Errorf("exit %d, warnings %q", report.ExitCode, report.Warnings)
	}
	checked := 0
	for _, f := range report.Findings {
		switch {
		case f.ResourceKind == "gitops_manifest" && f.Status != audit.StatusPass:
			t.Errorf("%s: %s missing %v", f.ResourceName, f.Status, f.MissingKeys)
		case f.Status == audit.StatusViolation:
			t.Errorf("%s: violation, missing %v", f.ResourceName, f.MissingKeys)
		case f.ResourceKind == "terraform_resource" && f.Status == audit.StatusDrift && f.Details["reason"] == nil:
			// Drift is only acceptable for resource types without tags (public access block etc.).
			t.Errorf("%s: drift on a tagged resource, missing %v", f.ResourceName, f.MissingKeys)
		}
		checked++
	}
	if checked < 10 {
		t.Errorf("only %d findings; the scan didn't see the generated files", checked)
	}
}
