package demo

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// exampleRepo is the findings example: a small repository of an invented
// shop, written to show what the scanner finds. Unlike infra-nexus, whose
// scan the demo shows as it is, its problems are deliberate:
//
//   - infra: a bucket missing the owner tag (a violation of the block rule),
//     a database whose tags come from a variable (drift: can't be checked
//     statically), and an IAM attachment, a type that takes no tags (skipped);
//   - gitops: the worker lacks kintsugi.tier (drift); the api and its Service
//     pass, with part-of set by the kustomization;
//   - .env.example and the Compose file declare the settings and secrets the
//     Configs & Secrets page compares with the seeded store.
//
// It lives here as Go strings, not as files, so the portal's own scans of
// this repository (policy scan, Configs & Secrets) never pick it up.
var exampleRepo = map[string]string{
	"README.md": `# Example Shop

An invented shop: the Kintsugi demo's findings example. Its problems are deliberate.
`,

	".env.example": `# Settings for the shop's API and worker.
PUBLIC_URL=https://shop.example.com
LOG_LEVEL=info
DATABASE_URL=
SESSION_SECRET=
PAYMENTS_API_KEY=
`,

	"docker-compose.yml": `name: shop
services:
  api:
    image: registry.example.com/shop/api:1.4.2
    environment:
      PUBLIC_URL: ${PUBLIC_URL}
      LOG_LEVEL: ${LOG_LEVEL}
      DATABASE_URL: ${DATABASE_URL}
      SESSION_SECRET: ${SESSION_SECRET}
      PAYMENTS_API_KEY: ${PAYMENTS_API_KEY}
    labels:
      kintsugi.watch: "true"
      kintsugi.tier: app
  worker:
    image: registry.example.com/shop/worker:1.4.2
    environment:
      DATABASE_URL: ${DATABASE_URL}
    labels:
      kintsugi.watch: "true"
  db:
    image: postgres:17
    labels:
      kintsugi.watch: "true"
      kintsugi.tier: data
`,

	"infra/envs/production/providers.tf": `provider "aws" {
  region = "eu-west-1"
  default_tags {
    tags = {
      env          = "production"
      "managed-by" = "terraform"
    }
  }
}
`,

	"infra/envs/production/main.tf": `variable "database_tags" {
  type    = map(string)
  default = {}
}

resource "aws_s3_bucket" "assets" {
  bucket = "example-shop-assets"
  tags   = { owner = "storefront" }
}

# Missing the owner tag: the block rule fails the scan.
resource "aws_s3_bucket" "logs" {
  bucket = "example-shop-logs"
  tags   = { Name = "logs" }
}

# Tags from a variable can't be checked statically: reported as drift.
resource "aws_db_instance" "orders" {
  identifier     = "orders"
  engine         = "postgres"
  instance_class = "db.t4g.small"
  tags           = var.database_tags
}

# Takes no tags at all, so no rule applies to it.
resource "aws_iam_role_policy_attachment" "worker" {
  role       = "shop-worker"
  policy_arn = "arn:aws:iam::aws:policy/AmazonSQSReadOnlyAccess"
}
`,

	"gitops/apps/shop/kustomization.yaml": `apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
namespace: shop
labels:
  - pairs:
      app.kubernetes.io/part-of: shop
    includeSelectors: false
resources:
  - api.yaml
  - worker.yaml
`,

	"gitops/apps/shop/api.yaml": `apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
  labels:
    kintsugi.tier: app
spec:
  replicas: 2
  selector:
    matchLabels:
      app.kubernetes.io/name: api
  template:
    metadata:
      labels:
        app.kubernetes.io/name: api
    spec:
      containers:
        - name: api
          image: registry.example.com/shop/api:1.4.2
          envFrom:
            - secretRef:
                name: shop-api
---
apiVersion: v1
kind: Service
metadata:
  name: api
  labels:
    kintsugi.tier: app
spec:
  selector:
    app.kubernetes.io/name: api
  ports:
    - port: 80
      targetPort: 8080
`,

	// No kintsugi.tier: drift.
	"gitops/apps/shop/worker.yaml": `apiVersion: apps/v1
kind: Deployment
metadata:
  name: worker
spec:
  selector:
    matchLabels:
      app.kubernetes.io/name: worker
  template:
    metadata:
      labels:
        app.kubernetes.io/name: worker
    spec:
      containers:
        - name: worker
          image: registry.example.com/shop/worker:1.4.2
`,
}

// WriteExampleRepo writes the findings example into dir, with the policy
// rules from policiesDir (Kintsugi's own .kintsugi/policies) as its rules.
func WriteExampleRepo(dir, policiesDir string) error {
	names := make([]string, 0, len(exampleRepo))
	for name := range exampleRepo {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := writeFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(exampleRepo[name])); err != nil {
			return err
		}
	}
	entries, err := os.ReadDir(policiesDir)
	if err != nil {
		return fmt.Errorf("reading the policy rules: %w", err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(policiesDir, e.Name()))
		if err != nil {
			return err
		}
		if err := writeFile(filepath.Join(dir, ".kintsugi", "policies", e.Name()), raw); err != nil {
			return err
		}
	}
	return nil
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func osDirFS(dir string) fs.FS { return os.DirFS(dir) }
