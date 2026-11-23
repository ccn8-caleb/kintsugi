package templates

import (
	"strings"
	"testing"
)

func loadStarters(t *testing.T) map[string]Block {
	t.Helper()
	starters, err := StarterBlocks()
	if err != nil {
		t.Fatal(err)
	}
	if len(starters) < 10 {
		t.Fatalf("only %d starter blocks loaded", len(starters))
	}
	blocks := map[string]Block{}
	for _, s := range starters {
		s.Block.ID = s.Slug
		blocks[s.Slug] = s.Block
	}
	return blocks
}

func file(path string, format Format, insts ...Instance) FileSpec {
	return FileSpec{Path: path, Format: format, Blocks: insts}
}

func renderOK(t *testing.T, blocks map[string]Block, schema Schema, values map[string]any, files ...FileSpec) map[string]string {
	t.Helper()
	res := Render(Composition{Files: files}, blocks, schema, values)
	if !res.OK() {
		t.Fatalf("problems: %+v", res.Problems)
	}
	out := map[string]string{}
	for _, f := range res.Files {
		out[f.Path] = f.Content
	}
	return out
}

func TestStarterWebService(t *testing.T) {
	blocks := loadStarters(t)
	schema := Schema{
		Properties: map[string]Param{
			"app":   {Type: "string", Pattern: "^[a-z][a-z0-9-]{0,40}$"},
			"image": {Type: "string"},
			"team":  {Type: "string"},
		},
		Required: []string{"app", "image", "team"},
	}
	app := map[string]string{"name": "{{% .app %}}"}
	out := renderOK(t, blocks, schema, map[string]any{"app": "payments-api", "image": "ghcr.io/acme/payments:1.4.0", "team": "payments"},
		file("gitops/apps/{{% .app %}}/deployment.yaml", FormatK8sYAML,
			use("k8s-deployment", map[string]string{"name": "{{% .app %}}", "image": "{{% .image %}}"}),
			use("k8s-probes", nil),
			use("k8s-extra-labels", map[string]string{"team": "{{% .team %}}"}),
		),
		file("gitops/apps/{{% .app %}}/service.yaml", FormatK8sYAML, use("k8s-service", app)),
		file("gitops/apps/{{% .app %}}/hpa.yaml", FormatK8sYAML, use("k8s-deployment", map[string]string{"name": "{{% .app %}}", "image": "{{% .image %}}"}), use("k8s-hpa", app)),
		file("gitops/apps/{{% .app %}}/kustomization.yaml", FormatYAML, use("k8s-kustomization", nil), use("k8s-kustomization-hpa", nil)),
	)
	deploy := out["gitops/apps/payments-api/deployment.yaml"]
	expectContains(t, deploy, "image: ghcr.io/acme/payments:1.4.0", "runAsNonRoot: true", "livenessProbe:", "readinessProbe:",
		"kintsugi.io/team: payments", "app.kubernetes.io/part-of: kintsugi")
	expectContains(t, out["gitops/apps/payments-api/kustomization.yaml"], "- deployment.yaml", "- service.yaml", "- hpa.yaml")
	expectContains(t, out["gitops/apps/payments-api/service.yaml"], "targetPort: http")
}

func TestStarterTerraform(t *testing.T) {
	blocks := loadStarters(t)
	out := renderOK(t, blocks, Schema{}, nil,
		file("infra/envs/dev/providers.tf", FormatHCL, use("tf-aws-provider", map[string]string{"env": "development", "owner": "platform"})),
		file("infra/envs/dev/storage.tf", FormatHCL,
			use("tf-s3-bucket", map[string]string{"resourceName": "logs", "bucketName": "acme-dev-logs"}),
			use("tf-s3-bucket", map[string]string{"resourceName": "assets", "bucketName": "acme-dev-assets", "versioning": "false", "kmsKeyArn": "arn:aws:kms:ap-northeast-1:123:key/abc"}),
		),
		file("infra/envs/dev/network.tf", FormatHCL, use("tf-vpc", map[string]string{"name": "dev"})),
	)
	expectContains(t, out["infra/envs/dev/providers.tf"], `"managed-by" = "terraform"`, `env          = "development"`, `version = "~> 6.0"`)
	storage := out["infra/envs/dev/storage.tf"]
	if strings.Count(storage, `resource "aws_s3_bucket_versioning"`) != 1 {
		t.Errorf("versioning should only be generated for the bucket that enables it:\n%s", storage)
	}
	expectContains(t, storage, `sse_algorithm     = "aws:kms"`, `sse_algorithm = "AES256"`, "block_public_policy     = true")
	expectContains(t, out["infra/envs/dev/network.tf"], `cidr_block           = "10.0.0.0/16"`, `Name = "dev-private-b"`)
}

func TestStarterWorkflow(t *testing.T) {
	blocks := loadStarters(t)
	out := renderOK(t, blocks, Schema{}, nil,
		file(".github/workflows/ci.yml", FormatGHAYAML,
			use("gha-workflow", nil),
			use("gha-go-job", map[string]string{"workingDirectory": "portal"}),
			use("gha-node-job", map[string]string{"workingDirectory": "portal/ui"}),
			use("gha-docker-job", map[string]string{"image": "ghcr.io/acme/portal", "dockerfile": "portal/Dockerfile"}),
			use("gha-kintsugi-audit-job", map[string]string{"portalUrl": "https://portal.example.com"}),
		),
	)
	wf := out[".github/workflows/ci.yml"]
	expectContains(t, wf,
		"group: ${{ github.workflow }}-${{ github.ref }}",
		"go-version-file: portal/go.mod",
		"cache-dependency-path: portal/ui/package-lock.json",
		"tags: ghcr.io/acme/portal:${{ github.sha }}",
		"KINTSUGI_CLI_TOKEN: ${{ secrets.KINTSUGI_CLI_TOKEN }}",
		"go:", "node:", "image:", "policy:",
	)
}

func TestStarterBlocksRenderAlone(t *testing.T) {
	blocks := loadStarters(t)
	// Minimal values for required parameters, by name.
	samples := map[string]string{
		"name": "demo", "image": "ghcr.io/acme/demo:1.0.0", "team": "platform", "env": "development",
		"owner": "platform", "resourceName": "demo", "bucketName": "acme-demo", "portalUrl": "https://portal.example.com",
	}
	for slug, b := range blocks {
		if len(b.Requires) > 0 || (b.Placement.Mode != "document" && b.Placement.Mode != "append") {
			continue // fragments are covered by the composition tests above
		}
		bind := map[string]string{}
		for _, req := range b.Params.Required {
			v, ok := samples[req]
			if !ok {
				t.Fatalf("%s: no sample value for required parameter %q", slug, req)
			}
			bind[req] = v
		}
		res := Render(Composition{Files: []FileSpec{file("out/"+slug, b.Format, use(slug, bind))}}, blocks, Schema{}, nil)
		if !res.OK() {
			t.Errorf("%s: %+v", slug, res.Problems)
		}
	}
}
