package demo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// seedTemplates builds the shop's template catalog from the starter blocks:
// one published template with a generation made from it and its next version
// waiting for review, one sent back by review, and one draft.
func seedTemplates(admin, operator, viewer *Client) error {
	var blocks struct {
		Blocks []struct{ ID, Slug, Status string }
	}
	if err := operator.Expect("GET", "/api/v1/template-blocks", nil, http.StatusOK, &blocks); err != nil {
		return err
	}
	starter := map[string]string{}
	for _, b := range blocks.Blocks {
		if b.Status == "published" {
			starter[b.Slug] = b.ID
		}
	}
	block := func(slug string, bind map[string]string) map[string]any {
		b := map[string]any{"block": starter[slug]}
		if bind != nil {
			b["bind"] = bind
		}
		return b
	}
	for _, slug := range []string{"k8s-deployment", "k8s-probes", "k8s-service", "tf-aws-provider", "tf-s3-bucket"} {
		if starter[slug] == "" {
			return fmt.Errorf("starter block %s is missing", slug)
		}
	}

	type created struct{ ID string }
	create := func(body map[string]any) (string, error) {
		var c created
		err := operator.Expect("POST", "/api/v1/templates", body, http.StatusCreated, &c)
		return c.ID, err
	}

	// The builder works on text: save what the list of blocks becomes as text.
	asText := func(body map[string]any, id string, edit func(string) string) error {
		var t struct{ Composition json.RawMessage }
		if err := operator.Expect("GET", "/api/v1/templates/"+id+"?as=text", nil, http.StatusOK, &t); err != nil {
			return err
		}
		body["composition"] = json.RawMessage(edit(string(t.Composition)))
		return operator.Expect("PUT", "/api/v1/templates/"+id, body, http.StatusOK, nil)
	}
	same := func(s string) string { return s }
	createText := func(body map[string]any) (string, error) {
		id, err := create(body)
		if err == nil {
			err = asText(body, id, same)
		}
		return id, err
	}

	service := map[string]any{
		"slug": "web-service", "name": "Web service", "description": "A Deployment with health probes and its Service, labelled for the workload policy.",
		"parametersSchema": map[string]any{
			"properties": map[string]any{
				"app":   map[string]any{"type": "string", "title": "App name", "pattern": "^[a-z][a-z0-9-]*$"},
				"image": map[string]any{"type": "string", "title": "Image"},
			},
			"required": []string{"app", "image"},
		},
		"composition": map[string]any{"files": []any{
			map[string]any{"path": "gitops/apps/{{% .app %}}/deployment.yaml", "format": "k8s-yaml", "blocks": []any{
				block("k8s-deployment", map[string]string{"name": "{{% .app %}}", "image": "{{% .image %}}"}),
				block("k8s-probes", nil),
			}},
			map[string]any{"path": "gitops/apps/{{% .app %}}/service.yaml", "format": "k8s-yaml", "blocks": []any{
				block("k8s-service", map[string]string{"name": "{{% .app %}}"}),
			}},
		}},
		"exampleValues": map[string]any{"app": "storefront", "image": "registry.example.com/shop/storefront:2.0.1"},
	}
	webService, err := createText(service)
	if err != nil {
		return err
	}
	if err := operator.Expect("POST", "/api/v1/templates/"+webService+"/submit", nil, http.StatusOK, nil); err != nil {
		return err
	}
	if err := admin.Expect("POST", "/api/v1/templates/"+webService+"/publish", nil, http.StatusOK, nil); err != nil {
		return err
	}
	if err := viewer.Expect("POST", "/api/v1/templates/"+webService+"/generate",
		map[string]any{"values": map[string]any{"app": "reviews", "image": "registry.example.com/shop/reviews:0.3.0"}}, http.StatusCreated, nil); err != nil {
		return err
	}
	// Its next version asks for the number of replicas, so History has a change to show.
	var next created
	if err := operator.Expect("POST", "/api/v1/templates/"+webService+"/new-version", nil, http.StatusCreated, &next); err != nil {
		return err
	}
	service["description"] = "A Deployment with health probes and its Service, labelled for the workload policy. You choose how many replicas run."
	service["parametersSchema"].(map[string]any)["properties"].(map[string]any)["replicas"] = map[string]any{
		"type": "integer", "title": "Replicas", "default": 2, "minimum": 1, "maximum": 10}
	service["exampleValues"].(map[string]any)["replicas"] = 3
	// Edited inside the Deployment block's frame, which says so.
	replicas := func(s string) string { return strings.Replace(s, "replicas: 2", "replicas: {{% .replicas %}}", 1) }
	if err := asText(service, next.ID, replicas); err != nil {
		return err
	}
	if err := operator.Expect("POST", "/api/v1/templates/"+next.ID+"/submit", nil, http.StatusOK, nil); err != nil {
		return err
	}

	bucket, err := createText(map[string]any{
		"slug": "private-bucket", "name": "Private bucket", "description": "An encrypted, versioned S3 bucket with the provider's default tags.",
		"parametersSchema": map[string]any{
			"properties": map[string]any{
				"env":    map[string]any{"type": "string", "title": "Environment", "enum": []string{"development", "staging", "production"}},
				"owner":  map[string]any{"type": "string", "title": "Owning team", "pattern": "^[a-z][a-z0-9-]{0,62}$"},
				"bucket": map[string]any{"type": "string", "title": "Bucket name", "pattern": "^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$"},
			},
			"required": []string{"env", "owner", "bucket"},
		},
		"composition": map[string]any{"files": []any{
			map[string]any{"path": "infra/envs/{{% .env %}}/providers.tf", "format": "hcl", "blocks": []any{
				block("tf-aws-provider", map[string]string{"env": "{{% .env %}}", "owner": "{{% .owner %}}", "region": "eu-west-1"}),
			}},
			map[string]any{"path": "infra/envs/{{% .env %}}/storage.tf", "format": "hcl", "blocks": []any{
				block("tf-s3-bucket", map[string]string{"resourceName": "main", "bucketName": "{{% .bucket %}}"}),
			}},
		}},
		"exampleValues": map[string]any{"env": "staging", "owner": "storefront", "bucket": "example-shop-staging-media"},
	})
	if err != nil {
		return err
	}
	if err := operator.Expect("POST", "/api/v1/templates/"+bucket+"/submit", nil, http.StatusOK, nil); err != nil {
		return err
	}
	if err := admin.Expect("POST", "/api/v1/templates/"+bucket+"/request-changes",
		map[string]string{"note": "Add a lifecycle rule so old object versions expire."}, http.StatusOK, nil); err != nil {
		return err
	}

	_, err = createText(map[string]any{
		"slug": "queue-worker", "name": "Queue worker", "description": "Work in progress: a Deployment without a Service.",
		"parametersSchema": map[string]any{
			"properties": map[string]any{"app": map[string]any{"type": "string", "pattern": "^[a-z][a-z0-9-]*$"}, "image": map[string]any{"type": "string"}},
			"required":   []string{"app", "image"},
		},
		"composition": map[string]any{"files": []any{
			map[string]any{"path": "gitops/apps/{{% .app %}}/deployment.yaml", "format": "k8s-yaml", "blocks": []any{
				block("k8s-deployment", map[string]string{"name": "{{% .app %}}", "image": "{{% .image %}}"}),
			}},
		}},
		"exampleValues": map[string]any{"app": "mailer", "image": "registry.example.com/shop/mailer:0.1.0"},
	})
	return err
}

// spreadHistory moves what the seed just did back in time, so the demo reads
// like a few weeks of use rather than one minute: audit entries spread over
// the last three weeks in the order they happened, scans a few hours ago.
// Pipeline records keep the times in their reports.
func spreadHistory(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	const span = 21 * 24 * time.Hour
	stmts := []struct {
		sql  string
		args []any
	}{
		// Oldest entry three weeks ago, newest an hour ago, order kept.
		{`WITH ordered AS (
			SELECT id, ROW_NUMBER() OVER (ORDER BY created_at, id) - 1 AS n, COUNT(*) OVER () AS total FROM audit_logs
		)
		UPDATE audit_logs a SET created_at = $1::timestamptz - make_interval(secs => $2::float8 * (1 - o.n::float8 / GREATEST(o.total - 1, 1)) + 3600)
		FROM ordered o WHERE a.id = o.id`, []any{now, span.Seconds()}},
		{`UPDATE audit_runs SET created_at = $1::timestamptz - interval '3 hours' WHERE source <> 'portal-scan'`, []any{now}},
		{`UPDATE audit_runs SET created_at = $1::timestamptz - interval '40 minutes' WHERE source = 'portal-scan'`, []any{now}},
		{`UPDATE policy_findings f SET observed_at = r.created_at FROM audit_runs r WHERE f.run_id = r.id`, nil},
	}
	for _, st := range stmts {
		if _, err := pool.Exec(ctx, st.sql, st.args...); err != nil {
			return fmt.Errorf("%s: %w", firstLine(st.sql), err)
		}
	}
	return nil
}

func firstLine(s string) string {
	for i, c := range s {
		if c == '\n' {
			return s[:i]
		}
	}
	return s
}
