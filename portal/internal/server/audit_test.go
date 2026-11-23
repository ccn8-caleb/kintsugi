package server

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/auth"
)

func finding(rule, name, status string, missing ...string) map[string]any {
	if missing == nil {
		missing = []string{}
	}
	return map[string]any{"ruleId": rule, "resourceKind": "terraform_resource", "resourceName": name, "status": status, "missingKeys": missing}
}

func cliReport(source, env string, exitCode int, findings ...map[string]any) map[string]any {
	return map[string]any{
		"command": "kintsugi-audit -env=" + env, "environment": env, "source": source, "exitCode": exitCode,
		"outputTail": "test run", "warnings": []string{"docker skipped"}, "findings": findings,
		"repo": map[string]any{"revision": "abc1234", "branch": "main", "dirty": false},
	}
}

func (c *client) upload(report map[string]any) response {
	c.t.Helper()
	return c.do("POST", "/api/v1/cli/report", report, "Authorization", "Bearer "+testCLIToken)
}

// currentFor returns the latest run and current findings for one source.
func currentFor(t *testing.T, c *client, source string) (map[string]any, []map[string]any) {
	t.Helper()
	r := c.do("GET", "/api/v1/audit/findings", nil)
	expectStatus(t, "findings", r, http.StatusOK)
	var run map[string]any
	for _, x := range r.Body["runs"].([]any) {
		if m := x.(map[string]any); m["source"] == source {
			run = m
		}
	}
	var findings []map[string]any
	for _, x := range r.Body["findings"].([]any) {
		if m := x.(map[string]any); m["source"] == source {
			findings = append(findings, m)
		}
	}
	return run, findings
}

func TestLatestRunReplacesFindings(t *testing.T) {
	env := newTestEnv(t)
	cli := env.client()
	viewer := env.client()
	viewer.mustLogin(env.createUser(roleViewer, testTOTPSecret), testTOTPSecret)
	source := "test-" + auth.RandomToken()[:8]

	expectStatus(t, "run 1", cli.upload(cliReport(source, "staging", 1,
		finding("tf-required-tags", "infra/a.tf#aws_vpc.a", "violation", "owner"),
		finding("tf-required-tags", "infra/b.tf#aws_vpc.b", "pass"),
	)), http.StatusOK)
	run, findings := currentFor(t, viewer, source)
	if len(findings) != 2 || findings[0]["status"] != "violation" {
		t.Fatalf("after run 1: %v (violations should sort first)", findings)
	}
	counts := run["counts"].(map[string]any)
	if counts["violations"] != float64(1) || counts["passing"] != float64(1) {
		t.Errorf("run counts = %v", counts)
	}
	if run["repoRevision"] != "abc1234" || len(run["warnings"].([]any)) != 1 {
		t.Errorf("run metadata = %v", run)
	}

	// The file with the violation was deleted: the next run no longer reports it.
	expectStatus(t, "run 2", cli.upload(cliReport(source, "staging", 0,
		finding("tf-required-tags", "infra/b.tf#aws_vpc.b", "pass"),
	)), http.StatusOK)
	_, findings = currentFor(t, viewer, source)
	if len(findings) != 1 || findings[0]["resourceName"] != "infra/b.tf#aws_vpc.b" {
		t.Errorf("after run 2: %v (stale finding should be gone)", findings)
	}

	// Each environment keeps its own latest run.
	expectStatus(t, "prod run", cli.upload(cliReport(source, "production", 0,
		finding("tf-required-tags", "infra/c.tf#aws_vpc.c", "pass"),
	)), http.StatusOK)
	_, findings = currentFor(t, viewer, source)
	if len(findings) != 2 {
		t.Errorf("staging + production findings = %d, want 2", len(findings))
	}

	// The upload wrote an audit log entry in the same transaction.
	log := viewer.do("GET", "/api/v1/audit/log?limit=5", nil)
	if !strings.Contains(log.Raw, source) {
		t.Error("audit log has no entry for the upload")
	}
}

func TestCLIReportValidation(t *testing.T) {
	env := newTestEnv(t)
	cli := env.client()
	source := "invalid-" + auth.RandomToken()[:8]
	cases := map[string]map[string]any{
		"unknown rule":   cliReport(source, "dev", 0, finding("no-such-rule", "x", "pass")),
		"bad status":     cliReport(source, "dev", 0, finding("tf-required-tags", "x", "maybe")),
		"missing name":   cliReport(source, "dev", 0, finding("tf-required-tags", "", "pass")),
		"no command":     {"source": source, "findings": []any{}},
		"bad snapshot":   {"command": "c", "source": source, "fleetSnapshots": []any{map[string]any{"clusterName": "c", "alignmentState": "great"}}},
		"malformed JSON": nil,
	}
	for name, report := range cases {
		var r response
		if report == nil {
			r = cli.do("POST", "/api/v1/cli/report", "not an object", "Authorization", "Bearer "+testCLIToken)
		} else {
			r = cli.upload(report)
		}
		expectStatus(t, name, r, http.StatusBadRequest)
	}
	if run, _ := currentFor(t, env.adminClient(), source); run != nil {
		t.Error("rejected reports must not create runs")
	}
}

func TestCLIPolicyRules(t *testing.T) {
	env := newTestEnv(t)
	c := env.client()
	expectStatus(t, "no token", c.do("GET", "/api/v1/cli/policy-rules", nil), http.StatusUnauthorized)
	r := c.do("GET", "/api/v1/cli/policy-rules", nil, "Authorization", "Bearer "+testCLIToken)
	expectStatus(t, "rules", r, http.StatusOK)
	rules, _ := r.Body["rules"].([]any)
	ids := map[string]bool{}
	for _, x := range rules {
		ids[x.(map[string]any)["id"].(string)] = true
	}
	for _, want := range []string{"tf-required-tags", "k8s-workload-labels", "docker-watch-labels"} {
		if !ids[want] {
			t.Errorf("seeded rule %s missing from %v", want, ids)
		}
	}
}

func TestAuditLogPagination(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	marker := "page-" + auth.RandomToken()[:8]
	for i := 0; i < 7; i++ {
		e := "staging"
		if i%2 == 1 {
			e = "production"
		}
		if err := env.store.RecordAudit(ctx, "tester@test.local", "test.event", fmt.Sprintf("%s-%d", marker, i), e, nil); err != nil {
			t.Fatal(err)
		}
	}
	c := env.adminClient()

	// Walk staging-only pages of 2 and collect our entries.
	seen := map[string]bool{}
	next := ""
	for page := 0; page < 50; page++ {
		path := "/api/v1/audit/log?limit=2&env=staging"
		if next != "" {
			path += "&before=" + url.QueryEscape(next)
		}
		r := c.do("GET", path, nil)
		expectStatus(t, "page", r, http.StatusOK)
		entries := r.Body["entries"].([]any)
		if len(entries) > 2 {
			t.Fatalf("page has %d entries, limit 2", len(entries))
		}
		for _, x := range entries {
			e := x.(map[string]any)
			if env := e["environment"]; env != "staging" && env != "all" {
				t.Errorf("env filter leaked %v", env)
			}
			if target := e["target"].(string); strings.HasPrefix(target, marker) {
				if seen[target] {
					t.Errorf("entry %s returned twice", target)
				}
				seen[target] = true
			}
		}
		n, _ := r.Body["next"].(string)
		if n == "" {
			break
		}
		next = n
	}
	if len(seen) != 4 { // entries 0, 2, 4, 6
		t.Errorf("found %d of our 4 staging entries: %v", len(seen), seen)
	}

	for _, bad := range []string{"limit=0", "limit=500", "before=%21%21", "before=" + url.QueryEscape("MTIzX25vdC1hLXV1aWQ")} {
		expectStatus(t, bad, c.do("GET", "/api/v1/audit/log?"+bad, nil), http.StatusBadRequest)
	}
}

func TestPruneKeepsLatestRun(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	cli := env.client()
	source := "prune-" + auth.RandomToken()[:8]
	for i := 0; i < 3; i++ {
		expectStatus(t, "upload", cli.upload(cliReport(source, "dev", 0, finding("tf-required-tags", fmt.Sprintf("r%d", i), "pass"))), http.StatusOK)
	}
	if _, err := env.pool.Exec(ctx, `UPDATE audit_runs SET created_at = created_at - INTERVAL '200 days' WHERE source = $1`, source); err != nil {
		t.Fatal(err)
	}
	if _, _, err := env.store.PruneAuditHistory(ctx, 90*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	var runs int
	if err := env.pool.QueryRow(ctx, `SELECT COUNT(*) FROM audit_runs WHERE source = $1`, source).Scan(&runs); err != nil {
		t.Fatal(err)
	}
	if runs != 1 {
		t.Errorf("%d runs left, want only the latest", runs)
	}
	if _, findings := currentFor(t, env.adminClient(), source); len(findings) != 1 || findings[0]["resourceName"] != "r2" {
		t.Errorf("current findings after prune = %v", findings)
	}
}

func TestPortalScanAndContainers(t *testing.T) {
	env := newTestEnv(t)
	op := env.client()
	op.mustLogin(env.createUser(roleOperator, testTOTPSecret), testTOTPSecret)

	r := op.do("POST", "/api/v1/audit/run", nil)
	expectStatus(t, "run scan", r, http.StatusOK)
	if r.Body["runId"] == "" {
		t.Error("scan did not return a run ID")
	}
	report, _ := r.Body["report"].(map[string]any)
	// The test repo root is an empty temp dir; the scan still completes and says what it checked.
	if !strings.Contains(fmt.Sprint(report["outputTail"]), "Checked") {
		t.Errorf("report = %v", report)
	}

	c := op.do("GET", "/api/v1/containers", nil)
	expectStatus(t, "containers", c, http.StatusOK)
	daemon, _ := c.Body["daemon"].(map[string]any)
	if daemon["state"] == "" || c.Body["containers"] == nil {
		t.Errorf("containers response = %s", c.Raw)
	}
	if got := c.Body["grafanaDashboardUrl"]; got != "http://grafana.test/d/kintsugi-containers" {
		t.Errorf("grafanaDashboardUrl = %v", got)
	}
	expectStatus(t, "containers unauthenticated", env.client().do("GET", "/api/v1/containers", nil), http.StatusUnauthorized)

	ov := op.do("GET", "/api/v1/overview", nil)
	if errs, _ := ov.Body["errors"].([]any); len(errs) != 0 {
		t.Errorf("overview errors = %v", errs)
	}
}
