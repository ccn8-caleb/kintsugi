package secrets

import (
	"testing"
	"testing/fstest"
)

const compose = `name: shop
services:
  api:
    image: shop/api
    environment:
      LOG_LEVEL: info
      DB_PASSWORD: hunter2
      API_TOKEN: ${API_TOKEN}
      FEATURE_X:
    secrets: [stripe_key]
    env_file: .env
  worker:
    environment:
      - QUEUE_URL=redis://cache:6379
      - SESSION_SECRET
    command: ["run", "$${NOT_A_VAR}"]
secrets:
  stripe_key:
    file: ./stripe.txt
`

const manifests = `apiVersion: v1
kind: ConfigMap
metadata: {name: app-config, namespace: shop}
data:
  LOG_LEVEL: debug
---
apiVersion: external-secrets.io/v1beta1
kind: ExternalSecret
metadata: {name: db, namespace: shop}
spec:
  data:
    - secretKey: DB_PASSWORD
      remoteRef: {key: /shop/prod/db-password}
---
apiVersion: bitnami.com/v1alpha1
kind: SealedSecret
metadata: {name: sealed, namespace: shop}
spec:
  encryptedData:
    SMTP_PASSWORD: AgBy3i...
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: api, namespace: shop}
spec:
  template:
    spec:
      containers:
        - name: api
          env:
            - name: TOKEN
              valueFrom:
                secretKeyRef: {name: api-secrets, key: GITHUB_TOKEN}
            - name: MODE
              valueFrom:
                configMapKeyRef: {name: app-config, key: RUN_MODE}
`

const sopsFile = `apiVersion: v1
kind: Secret
metadata: {name: s}
data:
  REDIS_PASSWORD: ENC[AES256_GCM,data:abc]
sops:
  version: 3.9.0
`

func TestScanRepository(t *testing.T) {
	fsys := fstest.MapFS{
		"apps/shop/compose.yaml":       {Data: []byte(compose)},
		"apps/shop/.env.example":       {Data: []byte("# comment with = sign in it\nAPI_TOKEN=\nGRAFANA_ROOT_URL=http://grafana:3000\n# OPTIONAL_KEY=abc\n")},
		"gitops/apps/shop.yaml":        {Data: []byte(manifests)},
		"gitops/apps/secret.sops.yaml": {Data: []byte(sopsFile)},
		"gitops/helm/values.yaml":      {Data: []byte("x: {{ .Values.y }}\n")},
		"node_modules/x/compose.yaml":  {Data: []byte(compose)},
		".kintsugi/policies/r.yaml":    {Data: []byte("kind: Secret\ndata: {X: y}\n")},
	}
	d := ScanRepository(fsys)

	has := func(key, origin string) Source {
		t.Helper()
		for _, s := range d.Sources[Normalize(key)] {
			if s.Origin == origin {
				return s
			}
		}
		t.Fatalf("%s from %s not found; sources: %+v", key, origin, d.Sources[Normalize(key)])
		return Source{}
	}

	if s := has("LOG_LEVEL", "compose-environment"); s.Value != "info" || s.Scope != "shop/api" || s.Line != 6 {
		t.Errorf("LOG_LEVEL compose = %+v", s)
	}
	if s := has("LOG_LEVEL", "ConfigMap"); s.Value != "debug" || s.Scope != "shop" {
		t.Errorf("LOG_LEVEL ConfigMap = %+v", s)
	}
	if s := has("DB_PASSWORD", "compose-environment"); s.Value != "" || !s.Literal {
		t.Errorf("a secret's value must be dropped, but marked literal: %+v", s)
	}
	if s := has("DB_PASSWORD", "ExternalSecret"); s.Ref != "/shop/prod/db-password" {
		t.Errorf("ExternalSecret ref = %+v", s)
	}
	if s := has("API_TOKEN", "compose-environment"); s.Literal {
		t.Errorf("${VAR} is not a literal: %+v", s)
	}
	has("API_TOKEN", "compose-variable")
	if s := has("API_TOKEN", "env-example"); s.Scope != "shop" {
		t.Errorf("env example next to a compose file named shop: scope %q", s.Scope)
	}
	if s := has("OPTIONAL_KEY", "env-example"); s.Detail == "" || s.Value != "" {
		t.Errorf("commented-out key = %+v (secret-looking name: value dropped)", s)
	}
	if s := has("GRAFANA_ROOT_URL", "env-example"); s.Value != "http://grafana:3000" {
		t.Errorf("config value = %+v", s)
	}
	has("QUEUE_URL", "compose-environment")
	if s := has("SESSION_SECRET", "compose-environment"); s.Literal {
		t.Errorf("a name-only list entry is not a literal: %+v", s)
	}
	has("STRIPE_KEY", "compose-secret")
	has("SMTP_PASSWORD", "SealedSecret")
	has("GITHUB_TOKEN", "workload")
	has("RUN_MODE", "workload")
	if s := has("REDIS_PASSWORD", "sops"); s.Value != "" {
		t.Errorf("sops = %+v", s)
	}
	if d.Kinds["RUN_MODE"] != KindConfig || d.Kinds["SMTP_PASSWORD"] != KindSecret {
		t.Errorf("kinds = %v", d.Kinds)
	}
	for _, k := range []string{"NOT_A_VAR", "X"} {
		if _, ok := d.Sources[k]; ok {
			t.Errorf("%s should not be declared (escaped, or in a skipped directory)", k)
		}
	}
	if len(d.EnvFiles) != 1 || d.EnvFiles[0] != "apps/shop/.env" {
		t.Errorf("env files = %v", d.EnvFiles)
	}
	for name, want := range map[string]bool{".env.example": true, "prod.env.example": true, ".env.container.example": true, ".env.sample": true, "environment.example": false, ".env": false, ".env.container": false, "prod.env": false} {
		if envExampleRe.MatchString(name) != want {
			t.Errorf("env example %q: %v", name, !want)
		}
	}
	if len(d.Sources["LOG_LEVEL"]) != 2 {
		t.Errorf("node_modules must be skipped: %+v", d.Sources["LOG_LEVEL"])
	}
}

func TestNormalizeAndSecretByName(t *testing.T) {
	if Normalize("/shop/prod/db-password") != "DB_PASSWORD" || Normalize("app.api.key") != "APP_API_KEY" {
		t.Error("normalize")
	}
	for name, want := range map[string]bool{"DB_PASSWORD": true, "GITHUB_TOKEN": true, "STRIPE_KEY": true, "DATABASE_URL": true, "LOG_LEVEL": false, "MONKEYS": false, "PUBLIC_URL": false,
		"COOKIE_SECURE": false, "GF_AUTH_GENERIC_OAUTH_TOKEN_URL": false, "OIDC_MICROSOFT_CLIENT_ID": false, "SECRETS_BACKEND": false,
		"REDIS_URL": true, "OIDC_MICROSOFT_CLIENT_SECRET": true, "SESSION_IDLE_TIMEOUT": false, "ADMIN_TOTP_SECRET": true} {
		if SecretByName(name) != want {
			t.Errorf("SecretByName(%s) = %v", name, !want)
		}
	}
}
