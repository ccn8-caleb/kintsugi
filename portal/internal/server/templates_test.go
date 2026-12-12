package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/ccn8-caleb/kintsugi/portal/internal/auth"
)

func roleClient(t *testing.T, env *testEnv, role string) *client {
	t.Helper()
	c := env.client()
	c.mustLogin(env.createUser(role, testTOTPSecret), testTOTPSecret)
	return c
}

// starterID returns the ID of a seeded starter block.
func starterID(t *testing.T, c *client, slug string) string {
	t.Helper()
	r := c.do("GET", "/api/v1/template-blocks", nil)
	expectStatus(t, "list blocks", r, http.StatusOK)
	for _, x := range r.Body["blocks"].([]any) {
		b := x.(map[string]any)
		if b["slug"] == slug && b["status"] == "published" {
			return b["id"].(string)
		}
	}
	t.Fatalf("starter block %s not found", slug)
	return ""
}

func uniqueSlug(prefix string) string { return prefix + "-" + strings.ToLower(auth.RandomToken()[:8]) }

func labelBlock(slug string) map[string]any {
	return map[string]any{
		"slug": slug, "name": "Owner label", "category": "kubernetes", "format": "k8s-yaml",
		"description": "adds an owner label",
		"placement":   map[string]any{"mode": "merge", "path": "metadata.labels"},
		"parametersSchema": map[string]any{
			"properties": map[string]any{"owner": map[string]any{"type": "string", "default": "platform"}},
		},
		"body": "kintsugi.io/owner: {{% .owner %}}\n",
	}
}

func TestStarterBlocksSeeded(t *testing.T) {
	env := newTestEnv(t)
	viewer := roleClient(t, env, roleViewer)
	r := viewer.do("GET", "/api/v1/template-blocks", nil)
	expectStatus(t, "list", r, http.StatusOK)
	if n := len(r.Body["blocks"].([]any)); n < 15 {
		t.Errorf("%d blocks visible, want the 15 starter blocks", n)
	}
	// Seeding is idempotent.
	if err := SeedStarterBlocks(t.Context(), env.store, env.logger); err != nil {
		t.Fatal(err)
	}
}

func TestBlockLifecycle(t *testing.T) {
	env := newTestEnv(t)
	op := roleClient(t, env, roleOperator)
	viewer := roleClient(t, env, roleViewer)
	admin := env.adminClient()
	slug := uniqueSlug("owner-label")

	expectStatus(t, "viewer create", viewer.do("POST", "/api/v1/template-blocks", labelBlock(slug)), http.StatusForbidden)

	bad := labelBlock(slug)
	bad["body"] = "x: {{% .owner"
	r := op.do("POST", "/api/v1/template-blocks", bad)
	expectStatus(t, "invalid body", r, http.StatusBadRequest)
	if !strings.Contains(r.Raw, "body: line") {
		t.Errorf("validation problems not reported: %s", r.Raw)
	}

	r = op.do("POST", "/api/v1/template-blocks", labelBlock(slug))
	expectStatus(t, "create", r, http.StatusCreated)
	id := r.Body["id"].(string)
	if r.Body["status"] != "draft" || r.Body["version"] != float64(1) {
		t.Errorf("created = %v", r.Body)
	}
	expectStatus(t, "duplicate slug", op.do("POST", "/api/v1/template-blocks", labelBlock(slug)), http.StatusConflict)

	// Drafts are hidden from viewers.
	expectStatus(t, "viewer get draft", viewer.do("GET", "/api/v1/template-blocks/"+id, nil), http.StatusNotFound)

	edited := labelBlock(slug)
	edited["name"] = "Owner label (edited)"
	expectStatus(t, "update draft", op.do("PUT", "/api/v1/template-blocks/"+id, edited), http.StatusOK)
	renamed := labelBlock("other-slug")
	expectStatus(t, "change slug", op.do("PUT", "/api/v1/template-blocks/"+id, renamed), http.StatusBadRequest)

	expectStatus(t, "publish draft directly", admin.do("POST", "/api/v1/template-blocks/"+id+"/publish", nil), http.StatusConflict)
	expectStatus(t, "submit", op.do("POST", "/api/v1/template-blocks/"+id+"/submit", nil), http.StatusOK)
	expectStatus(t, "edit while in review", op.do("PUT", "/api/v1/template-blocks/"+id, edited), http.StatusConflict)
	expectStatus(t, "operator publish", op.do("POST", "/api/v1/template-blocks/"+id+"/publish", nil), http.StatusForbidden)
	expectStatus(t, "request changes without note", admin.do("POST", "/api/v1/template-blocks/"+id+"/request-changes", nil), http.StatusBadRequest)

	r = admin.do("POST", "/api/v1/template-blocks/"+id+"/request-changes", map[string]string{"note": "use the standard label key"})
	expectStatus(t, "request changes", r, http.StatusOK)
	if r.Body["status"] != "draft" || r.Body["reviewNote"] != "use the standard label key" {
		t.Errorf("after request-changes: %v", r.Body)
	}
	expectStatus(t, "resubmit", op.do("POST", "/api/v1/template-blocks/"+id+"/submit", nil), http.StatusOK)
	r = admin.do("POST", "/api/v1/template-blocks/"+id+"/publish", nil)
	expectStatus(t, "publish", r, http.StatusOK)
	if r.Body["status"] != "published" || r.Body["publishedAt"] == nil {
		t.Errorf("after publish: %v", r.Body)
	}

	// Published versions are immutable; changes go into a new version.
	expectStatus(t, "edit published", op.do("PUT", "/api/v1/template-blocks/"+id, edited), http.StatusConflict)
	expectStatus(t, "viewer sees published", viewer.do("GET", "/api/v1/template-blocks/"+id, nil), http.StatusOK)
	r = op.do("POST", "/api/v1/template-blocks/"+id+"/new-version", nil)
	expectStatus(t, "new version", r, http.StatusCreated)
	if r.Body["version"] != float64(2) || r.Body["status"] != "draft" {
		t.Errorf("new version = %v", r.Body)
	}
	expectStatus(t, "second open version", op.do("POST", "/api/v1/template-blocks/"+id+"/new-version", nil), http.StatusConflict)

	expectStatus(t, "deprecate", admin.do("POST", "/api/v1/template-blocks/"+id+"/deprecate", nil), http.StatusOK)
	expectStatus(t, "unknown id", op.do("POST", "/api/v1/template-blocks/not-a-uuid/submit", nil), http.StatusNotFound)

	log := admin.do("GET", "/api/v1/audit/log?limit=20", nil)
	for _, action := range []string{"template.block.create", "template.block.publish", "template.block.request_changes", "template.block.new_version"} {
		if !strings.Contains(log.Raw, action) {
			t.Errorf("audit log has no %s entry", action)
		}
	}
}

func webServiceTemplate(t *testing.T, c *client, slug string) map[string]any {
	return map[string]any{
		"slug": slug, "name": "Web service", "description": "Deployment + Service",
		"parametersSchema": map[string]any{
			"properties": map[string]any{
				"app":   map[string]any{"type": "string", "pattern": "^[a-z][a-z0-9-]*$"},
				"image": map[string]any{"type": "string"},
			},
			"required": []string{"app", "image"},
		},
		"composition": map[string]any{"files": []any{
			map[string]any{"path": "gitops/apps/{{% .app %}}/deployment.yaml", "format": "k8s-yaml", "blocks": []any{
				map[string]any{"block": starterID(t, c, "k8s-deployment"), "bind": map[string]string{"name": "{{% .app %}}", "image": "{{% .image %}}"}},
				map[string]any{"block": starterID(t, c, "k8s-probes")},
			}},
			map[string]any{"path": "gitops/apps/{{% .app %}}/service.yaml", "format": "k8s-yaml", "blocks": []any{
				map[string]any{"block": starterID(t, c, "k8s-service"), "bind": map[string]string{"name": "{{% .app %}}"}},
			}},
		}},
		"exampleValues": map[string]any{"app": "demo", "image": "ghcr.io/acme/demo:1.0.0"},
	}
}

func TestTemplateLifecycleAndPreview(t *testing.T) {
	env := newTestEnv(t)
	op := roleClient(t, env, roleOperator)
	viewer := roleClient(t, env, roleViewer)
	admin := env.adminClient()
	slug := uniqueSlug("web-service")

	body := webServiceTemplate(t, op, slug)
	r := op.do("POST", "/api/v1/templates", body)
	expectStatus(t, "create", r, http.StatusCreated)
	id := r.Body["id"].(string)

	// Operators preview unsaved compositions while editing; viewers can't.
	draft := map[string]any{"composition": body["composition"], "parametersSchema": body["parametersSchema"],
		"values": map[string]any{"app": "payments", "image": "ghcr.io/acme/payments:2"}}
	r = op.do("POST", "/api/v1/templates/preview", draft)
	expectStatus(t, "operator preview", r, http.StatusOK)
	files, _ := r.Body["files"].([]any)
	if len(files) != 2 || !strings.Contains(r.Raw, "gitops/apps/payments/deployment.yaml") || !strings.Contains(r.Raw, "livenessProbe") {
		t.Errorf("preview = %s", r.Raw)
	}
	policy, _ := r.Body["policy"].(map[string]any)
	if policy == nil || policy["exitCode"] != float64(0) || len(policy["findings"].([]any)) == 0 {
		t.Errorf("policy = %v", policy)
	}
	expectStatus(t, "viewer preview draft composition", viewer.do("POST", "/api/v1/templates/preview", draft), http.StatusForbidden)

	// Parameter problems are reported, not 500s.
	r = op.do("POST", "/api/v1/templates/preview", map[string]any{"templateId": id, "values": map[string]any{"app": "Bad Name"}})
	expectStatus(t, "bad values", r, http.StatusOK)
	if !strings.Contains(r.Raw, "must match") || !strings.Contains(r.Raw, "image is required") {
		t.Errorf("problems = %s", r.Raw)
	}

	// A template referencing a draft block can't be published.
	blockSlug := uniqueSlug("owner-label")
	br := op.do("POST", "/api/v1/template-blocks", labelBlock(blockSlug))
	withDraft := webServiceTemplate(t, op, uniqueSlug("with-draft"))
	files0 := withDraft["composition"].(map[string]any)["files"].([]any)[0].(map[string]any)
	files0["blocks"] = append(files0["blocks"].([]any), map[string]any{"block": br.Body["id"]})
	r2 := op.do("POST", "/api/v1/templates", withDraft)
	expectStatus(t, "create with draft block", r2, http.StatusCreated)
	draftID := r2.Body["id"].(string)
	expectStatus(t, "submit", op.do("POST", "/api/v1/templates/"+draftID+"/submit", nil), http.StatusOK)
	r = admin.do("POST", "/api/v1/templates/"+draftID+"/publish", nil)
	expectStatus(t, "publish with draft block", r, http.StatusConflict)
	if !strings.Contains(r.Raw, "is not published yet") {
		t.Errorf("publish error = %s", r.Raw)
	}

	// Example values must render for publishing.
	broken := webServiceTemplate(t, op, uniqueSlug("broken-examples"))
	broken["exampleValues"] = map[string]any{"app": "demo"}
	r3 := op.do("POST", "/api/v1/templates", broken)
	brokenID := r3.Body["id"].(string)
	op.do("POST", "/api/v1/templates/"+brokenID+"/submit", nil)
	r = admin.do("POST", "/api/v1/templates/"+brokenID+"/publish", nil)
	expectStatus(t, "publish with failing examples", r, http.StatusConflict)
	if !strings.Contains(r.Raw, "does not render with its example values") {
		t.Errorf("publish error = %s", r.Raw)
	}

	// The valid template goes through review and becomes usable by viewers.
	expectStatus(t, "submit", op.do("POST", "/api/v1/templates/"+id+"/submit", nil), http.StatusOK)
	expectStatus(t, "publish", admin.do("POST", "/api/v1/templates/"+id+"/publish", nil), http.StatusOK)
	r = viewer.do("POST", "/api/v1/templates/preview", map[string]any{"templateId": id, "values": map[string]any{"app": "shop", "image": "ghcr.io/acme/shop:1"}})
	expectStatus(t, "viewer preview published", r, http.StatusOK)
	if !strings.Contains(r.Raw, "gitops/apps/shop/service.yaml") {
		t.Errorf("viewer preview = %s", r.Raw)
	}
	list := viewer.do("GET", "/api/v1/templates", nil)
	if strings.Contains(list.Raw, draftID) || !strings.Contains(list.Raw, id) {
		t.Error("viewers should see published templates only")
	}

	// Referencing a block that doesn't exist is rejected when saving.
	missing := webServiceTemplate(t, op, uniqueSlug("missing-block"))
	missing["composition"] = map[string]any{"files": []any{map[string]any{"path": "x.yaml", "format": "yaml",
		"blocks": []any{map[string]any{"block": "00000000-0000-0000-0000-000000000000"}}}}}
	expectStatus(t, "missing block", op.do("POST", "/api/v1/templates", missing), http.StatusBadRequest)
}

func TestPreviewInlineBlock(t *testing.T) {
	env := newTestEnv(t)
	op := roleClient(t, env, roleOperator)
	deploymentID := starterID(t, op, "k8s-deployment")
	unsaved := labelBlock("unsaved-label")
	req := map[string]any{
		"composition": map[string]any{"files": []any{map[string]any{"path": "d.yaml", "format": "k8s-yaml", "blocks": []any{
			map[string]any{"block": deploymentID, "bind": map[string]string{"name": "web", "image": "img:1"}},
			map[string]any{"block": "draft-1", "bind": map[string]string{"owner": "payments"}},
		}}}},
		"inlineBlocks": map[string]any{"draft-1": unsaved},
	}
	r := op.do("POST", "/api/v1/templates/preview", req)
	expectStatus(t, "inline preview", r, http.StatusOK)
	if !strings.Contains(r.Raw, "kintsugi.io/owner: payments") {
		t.Errorf("inline block not applied: %s", r.Raw)
	}
	unsaved["body"] = "broken: {{% .owner"
	r = op.do("POST", "/api/v1/templates/preview", req)
	if !strings.Contains(r.Raw, "body: line") {
		t.Errorf("invalid inline block not reported: %s", r.Raw)
	}
}

// The template editor works on text: versions stored as blocks are converted
// on request, and blocks are added to a file's text.
func TestTemplateText(t *testing.T) {
	env := newTestEnv(t)
	op, viewer := roleClient(t, env, roleOperator), roleClient(t, env, roleViewer)
	slug := uniqueSlug("as-text")
	body := webServiceTemplate(t, op, slug)
	r := op.do("POST", "/api/v1/templates", body)
	expectStatus(t, "create", r, http.StatusCreated)
	id := r.Body["id"].(string)

	r = op.do("GET", "/api/v1/templates/"+id+"?as=text", nil)
	expectStatus(t, "as text", r, http.StatusOK)
	file := r.Body["composition"].(map[string]any)["files"].([]any)[0].(map[string]any)
	text, _ := file["text"].(string)
	frames, _ := file["frames"].([]any)
	if !strings.Contains(text, "name: {{% .app %}}") || !strings.Contains(text, "livenessProbe:") || len(frames) != 2 || file["blocks"] != nil {
		t.Fatalf("as text = %s", r.Raw)
	}
	if stored := op.do("GET", "/api/v1/templates/"+id, nil); strings.Contains(stored.Raw, `"text"`) {
		t.Error("asking for text changed the stored version")
	}
	if list := op.do("GET", "/api/v1/templates?as=text", nil); !strings.Contains(list.Raw, "livenessProbe:") {
		t.Error("the list isn't converted")
	}

	labels := map[string]any{"file": file, "block": starterID(t, op, "k8s-extra-labels"), "bind": map[string]string{"team": "{{% .app %}}"}}
	r = op.do("POST", "/api/v1/templates/add-block", labels)
	expectStatus(t, "add block", r, http.StatusOK)
	added := r.Body["file"].(map[string]any)
	if !strings.Contains(added["text"].(string), "kintsugi.io/team: {{% .app %}}") || len(added["frames"].([]any)) != 3 {
		t.Errorf("add block = %s", r.Raw)
	}
	expectStatus(t, "viewer adds a block", viewer.do("POST", "/api/v1/templates/add-block", labels), http.StatusForbidden)
	labels["bind"] = map[string]string{}
	r = op.do("POST", "/api/v1/templates/add-block", labels)
	expectStatus(t, "missing setting", r, http.StatusUnprocessableEntity)
	if params, _ := r.Body["parameters"].(map[string]any); params["team"] != "is required" {
		t.Errorf("missing setting = %s", r.Raw)
	}
	expectStatus(t, "unknown block", op.do("POST", "/api/v1/templates/add-block", map[string]any{"file": file, "block": "nope"}), http.StatusNotFound)

	// Saved as text, it renders, and its frames come back.
	body["composition"] = map[string]any{"files": []any{added}}
	expectStatus(t, "save text", op.do("PUT", "/api/v1/templates/"+id, body), http.StatusOK)
	r = op.do("POST", "/api/v1/templates/preview", map[string]any{"templateId": id, "values": map[string]any{"app": "shop", "image": "a:1"}})
	if !strings.Contains(r.Raw, "kintsugi.io/team: shop") || strings.Contains(r.Raw, `"problems":[{`) {
		t.Errorf("preview = %s", r.Raw)
	}
	added["frames"].([]any)[0].(map[string]any)["end"] = 9999
	r = op.do("PUT", "/api/v1/templates/"+id, body)
	expectStatus(t, "frame past the end", r, http.StatusBadRequest)
}
