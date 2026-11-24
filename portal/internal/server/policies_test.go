package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ccn8-caleb/kintsugi/portal/internal/audit"
)

func policyEntries(t *testing.T, c *client) map[string]map[string]any {
	t.Helper()
	r := c.do("GET", "/api/v1/policies", nil)
	expectStatus(t, "list policies", r, http.StatusOK)
	out := map[string]map[string]any{}
	for _, x := range r.Body["rules"].([]any) {
		e := x.(map[string]any)
		out[e["id"].(string)] = e
	}
	return out
}

func TestPolicyStudioLifecycle(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	_, _ = env.pool.Exec(ctx, `DELETE FROM policy_rule_changes`)
	t.Cleanup(func() { _, _ = env.pool.Exec(ctx, `DELETE FROM policy_rule_changes`) })
	viewer := roleClient(t, env, roleViewer)
	author := roleClient(t, env, roleOperator)
	other := roleClient(t, env, roleOperator)
	admin := env.adminClient()

	entries := policyEntries(t, viewer)
	if len(entries) < 4 || entries["k8s-workload-labels"]["state"] != "active" {
		t.Fatalf("entries = %v", entries)
	}

	def := map[string]any{
		"id": "k8s-workload-labels", "description": "Workloads declare product and tier", "scope": "k8s_label",
		"environment": "all", "severity": "block", "enabled": true,
		"match":   map[string]any{"kinds": []string{"Deployment"}},
		"require": []map[string]any{{"key": "app.kubernetes.io/part-of"}, {"key": "kintsugi.tier", "oneOf": []string{"app", "data"}}},
	}
	create := map[string]any{"action": "upsert", "definition": def}
	expectStatus(t, "viewer creates", viewer.do("POST", "/api/v1/policy-changes", create), http.StatusForbidden)

	bad := map[string]any{"action": "upsert", "definition": map[string]any{"id": "x", "scope": "nope", "environment": "mars", "severity": "block", "description": "d", "require": []any{}}}
	r := author.do("POST", "/api/v1/policy-changes", bad)
	expectStatus(t, "invalid definition", r, http.StatusBadRequest)
	if !strings.Contains(r.Raw, "scope") || !strings.Contains(r.Raw, "not defined in Settings") {
		t.Errorf("problems = %s", r.Raw)
	}

	r = author.do("POST", "/api/v1/policy-changes", create)
	expectStatus(t, "create", r, http.StatusCreated)
	id := r.Body["id"].(string)
	expectStatus(t, "second open change", author.do("POST", "/api/v1/policy-changes", create), http.StatusConflict)
	if e := policyEntries(t, viewer)["k8s-workload-labels"]; e["state"] != "draft" || e["stale"] != false {
		t.Errorf("after create = %v", e)
	}

	// Only the author (or an admin) edits; only admins review.
	def["description"] = "Workloads must declare product and tier"
	expectStatus(t, "other operator edits", other.do("PUT", "/api/v1/policy-changes/"+id, map[string]any{"definition": def}), http.StatusForbidden)
	expectStatus(t, "author edits", author.do("PUT", "/api/v1/policy-changes/"+id, map[string]any{"definition": def}), http.StatusOK)
	expectStatus(t, "submit", author.do("POST", "/api/v1/policy-changes/"+id+"/submit", nil), http.StatusOK)
	expectStatus(t, "edit in review", author.do("PUT", "/api/v1/policy-changes/"+id, map[string]any{"definition": def}), http.StatusConflict)
	expectStatus(t, "operator approves", author.do("POST", "/api/v1/policy-changes/"+id+"/approve", nil), http.StatusForbidden)
	expectStatus(t, "request changes without note", admin.do("POST", "/api/v1/policy-changes/"+id+"/request-changes", nil), http.StatusBadRequest)
	expectStatus(t, "request changes", admin.do("POST", "/api/v1/policy-changes/"+id+"/request-changes", map[string]string{"note": "add data tier docs"}), http.StatusOK)

	// Someone edits the rule directly in the repository: the draft is stale and can't be approved until rebased.
	file := filepath.Join(env.cfg.RepoRoot, audit.PoliciesDir, "k8s-workload-labels.yaml")
	orig, _ := os.ReadFile(file)
	if err := os.WriteFile(file, append(orig, []byte("# edited in the repo\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if e := policyEntries(t, viewer)["k8s-workload-labels"]; e["stale"] != true {
		t.Errorf("should be stale: %v", e)
	}
	expectStatus(t, "resubmit", author.do("POST", "/api/v1/policy-changes/"+id+"/submit", nil), http.StatusOK)
	expectStatus(t, "approve stale", admin.do("POST", "/api/v1/policy-changes/"+id+"/approve", nil), http.StatusConflict)
	expectStatus(t, "back to draft", admin.do("POST", "/api/v1/policy-changes/"+id+"/request-changes", map[string]string{"note": "rebase"}), http.StatusOK)
	expectStatus(t, "rebase", author.do("PUT", "/api/v1/policy-changes/"+id, map[string]any{"rebase": true}), http.StatusOK)
	expectStatus(t, "submit rebased", author.do("POST", "/api/v1/policy-changes/"+id+"/submit", nil), http.StatusOK)
	r = admin.do("POST", "/api/v1/policy-changes/"+id+"/approve", nil)
	expectStatus(t, "approve", r, http.StatusOK)
	if r.Body["reviewedBy"] != testAdminEmail {
		t.Errorf("approved = %s", r.Raw)
	}
	e := policyEntries(t, viewer)["k8s-workload-labels"]
	if e["state"] != "approved" || e["proposedRevision"] == "" {
		t.Fatalf("approved entry = %v", e)
	}

	// The approved YAML lands in the repository: the change closes itself.
	var rule audit.Rule
	raw, _ := json.Marshal(def)
	_ = json.Unmarshal(raw, &rule)
	yml, err := audit.MarshalRule(rule)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, yml, 0o644); err != nil {
		t.Fatal(err)
	}
	e = policyEntries(t, viewer)["k8s-workload-labels"]
	if e["state"] != "active" || e["change"] != nil || e["rule"].(map[string]any)["severity"] != "block" {
		t.Errorf("after landing = %v", e)
	}
	list := viewer.do("GET", "/api/v1/policies", nil)
	if !strings.Contains(list.Raw, `"status":"landed"`) {
		t.Errorf("recent should include the landed change: %s", list.Raw)
	}

	// Retiring a rule: a delete change, landed by removing the file.
	r = author.do("POST", "/api/v1/policy-changes", map[string]any{"action": "delete", "ruleId": "gitops-revision-alignment"})
	expectStatus(t, "create delete", r, http.StatusCreated)
	del := r.Body["id"].(string)
	expectStatus(t, "submit delete", author.do("POST", "/api/v1/policy-changes/"+del+"/submit", nil), http.StatusOK)
	expectStatus(t, "approve delete", admin.do("POST", "/api/v1/policy-changes/"+del+"/approve", nil), http.StatusOK)
	removePolicy(t, env, "gitops-revision-alignment")
	if _, still := policyEntries(t, viewer)["gitops-revision-alignment"]; still {
		t.Error("a landed delete should leave no entry")
	}
	expectStatus(t, "delete of a missing rule", author.do("POST", "/api/v1/policy-changes", map[string]any{"action": "delete", "ruleId": "nope"}), http.StatusBadRequest)
	expectStatus(t, "unknown change", author.do("POST", "/api/v1/policy-changes/not-a-uuid/submit", nil), http.StatusNotFound)
}

func TestPolicyDryRun(t *testing.T) {
	env := newTestEnv(t)
	viewer := roleClient(t, env, roleViewer)
	// A manifest in the test repository: one Deployment with a tier outside the allowed list.
	dir := filepath.Join(env.cfg.RepoRoot, "gitops", "apps")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: api\n  labels:\n    app.kubernetes.io/part-of: shop\n    kintsugi.tier: edge\n"
	if err := os.WriteFile(filepath.Join(dir, "api.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	def := map[string]any{
		"id": "k8s-workload-labels", "description": "d", "scope": "k8s_label", "environment": "all", "severity": "block", "enabled": true,
		"require": []map[string]any{{"key": "app.kubernetes.io/part-of"}, {"key": "kintsugi.tier", "oneOf": []string{"app", "data"}}},
	}
	r := viewer.do("POST", "/api/v1/policies/dry-run", map[string]any{"definition": def})
	expectStatus(t, "dry run", r, http.StatusOK)
	proposed := r.Body["proposed"].(map[string]any)
	if proposed["counts"].(map[string]any)["violation"] != float64(1) {
		t.Errorf("proposed = %v", proposed)
	}
	// The repository's version only requires the keys, so the Deployment passed before.
	if failing, _ := r.Body["newlyFailing"].([]any); len(failing) != 1 || !strings.Contains(failing[0].(string), "api") {
		t.Errorf("newlyFailing = %v (%s)", r.Body["newlyFailing"], r.Raw)
	}
	var n int
	_ = env.pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_runs WHERE source = 'dry-run'`).Scan(&n)
	if n != 0 {
		t.Error("a dry run must not record a run")
	}
}

func TestPolicyChangeLanding(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	_, _ = env.pool.Exec(ctx, `DELETE FROM policy_rule_changes`)
	t.Cleanup(func() { _, _ = env.pool.Exec(ctx, `DELETE FROM policy_rule_changes`) })
	author := roleClient(t, env, roleOperator)
	admin := env.adminClient()

	approve := func(body map[string]any) string {
		r := author.do("POST", "/api/v1/policy-changes", body)
		expectStatus(t, "create", r, http.StatusCreated)
		id := r.Body["id"].(string)
		expectStatus(t, "submit", author.do("POST", "/api/v1/policy-changes/"+id+"/submit", nil), http.StatusOK)
		expectStatus(t, "approve", admin.do("POST", "/api/v1/policy-changes/"+id+"/approve", nil), http.StatusOK)
		return id
	}
	def := map[string]any{"id": "new-rule", "description": "d", "scope": "docker_label", "environment": "all", "severity": "warn",
		"require": []map[string]any{{"key": "kintsugi.tier", "oneOf": []string{"app"}}}}
	id := approve(map[string]any{"action": "upsert", "definition": def})

	r := author.do("POST", "/api/v1/policy-changes/"+id+"/land", nil)
	expectStatus(t, "land", r, http.StatusCreated)
	link := r.Body["applyLink"].(string)
	if !strings.HasPrefix(link, "vscode://concatn8.kintsugi-bridge/apply?generation=") || r.Body["path"] != ".kintsugi/policies/new-rule.yaml" {
		t.Errorf("land = %s", r.Raw)
	}
	gen := r.Body["generation"].(map[string]any)
	if gen["kind"] != "policy" || gen["title"] != "Policy change: new-rule" {
		t.Errorf("generation = %v", gen)
	}

	// The extension's side: fetch with the one-time token, then report.
	token := link[strings.Index(link, "token=")+len("token="):]
	ext := env.client()
	files := ext.do("GET", "/api/v1/generations/"+gen["id"].(string)+"/files", nil, "Authorization", "Bearer "+token)
	expectStatus(t, "fetch", files, http.StatusOK)
	got := files.Body["files"].([]any)[0].(map[string]any)
	if rule, problems := audit.ParseRule("new-rule.yaml", []byte(got["content"].(string))); len(problems) > 0 || rule.Require[0].OneOf[0] != "app" {
		t.Errorf("landed YAML does not parse back: %v\n%s", problems, got["content"])
	}
	expectStatus(t, "applied", ext.do("POST", "/api/v1/generations/"+gen["id"].(string)+"/applied",
		map[string]any{"written": []string{".kintsugi/policies/new-rule.yaml"}}, "Authorization", "Bearer "+token), http.StatusOK)

	// Once committed (here: written) into the scanned repository, the change has landed.
	if err := os.WriteFile(filepath.Join(env.cfg.RepoRoot, audit.PoliciesDir, "new-rule.yaml"), []byte(got["content"].(string)), 0o644); err != nil {
		t.Fatal(err)
	}
	if e := policyEntries(t, author)["new-rule"]; e["state"] != "active" {
		t.Errorf("after landing = %v", e)
	}

	// A retirement lands as a deletion.
	del := approve(map[string]any{"action": "delete", "ruleId": "docker-watch-labels"})
	r = author.do("POST", "/api/v1/policy-changes/"+del+"/land", nil)
	expectStatus(t, "land delete", r, http.StatusCreated)
	if r.Body["delete"] != true || r.Body["generation"].(map[string]any)["files"].([]any)[0].(map[string]any)["delete"] != true {
		t.Errorf("delete land = %s", r.Raw)
	}

	// Drafts can't be landed; template generation lists don't show policy changes.
	draft := author.do("POST", "/api/v1/policy-changes", map[string]any{"action": "delete", "ruleId": "tf-required-tags"})
	expectStatus(t, "land a draft", author.do("POST", "/api/v1/policy-changes/"+draft.Body["id"].(string)+"/land", nil), http.StatusConflict)
	if list := author.do("GET", "/api/v1/generations", nil); strings.Contains(list.Raw, `"kind":"policy"`) {
		t.Errorf("template generations list shows policy changes: %s", list.Raw)
	}
}

func TestPolicyCheckFile(t *testing.T) {
	env := newTestEnv(t)
	viewer := roleClient(t, env, roleViewer)
	manifest := "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: api\n  labels:\n    app.kubernetes.io/part-of: shop\n"
	r := viewer.do("POST", "/api/v1/policies/check", map[string]any{"path": "gitops/apps/api.yaml", "content": manifest})
	expectStatus(t, "check", r, http.StatusOK)
	findings := r.Body["findings"].([]any)
	if len(findings) != 1 {
		t.Fatalf("findings = %s", r.Raw)
	}
	f := findings[0].(map[string]any)
	if f["ruleId"] != "k8s-workload-labels" || f["details"].(map[string]any)["line"] != float64(5) || r.Body["severity"].(map[string]any)["k8s-workload-labels"] != "warn" {
		t.Errorf("finding = %v", f)
	}
	ok := viewer.do("POST", "/api/v1/policies/check", map[string]any{"path": "README.md", "content": "# hi"})
	if n := len(ok.Body["findings"].([]any)); n != 0 || ok.Body["checked"] != false {
		t.Errorf("non-policy file = %s", ok.Raw)
	}
	expectStatus(t, "bad path", viewer.do("POST", "/api/v1/policies/check", map[string]any{"path": "../etc/passwd", "content": ""}), http.StatusBadRequest)
}

func TestPolicyChangeFromYAML(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	_, _ = env.pool.Exec(ctx, `DELETE FROM policy_rule_changes`)
	t.Cleanup(func() { _, _ = env.pool.Exec(ctx, `DELETE FROM policy_rule_changes`) })
	op := roleClient(t, env, roleOperator)
	file := filepath.Join(env.cfg.RepoRoot, audit.PoliciesDir, "tf-required-tags.yaml")
	orig, _ := os.ReadFile(file)
	edited := strings.Replace(string(orig), "  - key: managed-by", "  - key: managed-by\n  - key: cost-centre\n    pattern: '^[0-9]{4}$'", 1)

	r := op.do("POST", "/api/v1/policy-changes", map[string]any{"action": "upsert", "path": ".kintsugi/policies/tf-required-tags.yaml", "yaml": edited})
	expectStatus(t, "create from yaml", r, http.StatusCreated)
	if !strings.Contains(r.Raw, `"pattern":"^[0-9]{4}$"`) || r.Body["ruleId"] != "tf-required-tags" {
		t.Errorf("change = %s", r.Raw)
	}
	id := r.Body["id"].(string)
	// A typo in a field name is refused with the parser's reason, not ignored.
	bad := strings.Replace(edited, "severity:", "severty:", 1)
	r = op.do("PUT", "/api/v1/policy-changes/"+id, map[string]any{"path": ".kintsugi/policies/tf-required-tags.yaml", "yaml": bad})
	expectStatus(t, "typo", r, http.StatusBadRequest)
	if !strings.Contains(r.Raw, "severty") {
		t.Errorf("problems = %s", r.Raw)
	}
	expectStatus(t, "update from yaml", op.do("PUT", "/api/v1/policy-changes/"+id,
		map[string]any{"path": ".kintsugi/policies/tf-required-tags.yaml", "yaml": strings.Replace(edited, "severity: block", "severity: warn", 1)}), http.StatusOK)
	// The file name must match the id inside it.
	expectStatus(t, "renamed file", op.do("POST", "/api/v1/policy-changes",
		map[string]any{"action": "upsert", "path": ".kintsugi/policies/other.yaml", "yaml": edited}), http.StatusBadRequest)
}
