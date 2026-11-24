package server

import (
	"net/http"
	"strings"
	"testing"
)

func listedIDs(t *testing.T, c *client, path, key string) map[string]bool {
	t.Helper()
	r := c.do("GET", path, nil)
	expectStatus(t, "list "+path, r, http.StatusOK)
	ids := map[string]bool{}
	for _, x := range r.Body[key].([]any) {
		ids[x.(map[string]any)["id"].(string)] = true
	}
	return ids
}

func TestCatalogDeleteAndHide(t *testing.T) {
	env := newTestEnv(t)
	author := roleClient(t, env, roleOperator)
	other := roleClient(t, env, roleOperator)
	admin := env.adminClient()

	// A draft block: its author (or an admin) may delete it; other operators may not.
	r := author.do("POST", "/api/v1/template-blocks", labelBlock(uniqueSlug("del")))
	expectStatus(t, "create draft", r, http.StatusCreated)
	draft := r.Body["id"].(string)
	expectStatus(t, "other operator deletes", other.do("DELETE", "/api/v1/template-blocks/"+draft, nil), http.StatusForbidden)
	expectStatus(t, "hide a draft", admin.do("POST", "/api/v1/template-blocks/"+draft+"/hide", nil), http.StatusConflict)
	expectStatus(t, "author deletes", author.do("DELETE", "/api/v1/template-blocks/"+draft, nil), http.StatusOK)
	expectStatus(t, "gone", author.do("GET", "/api/v1/template-blocks/"+draft, nil), http.StatusNotFound)

	// A published template that generations used: can't be deleted, can be hidden.
	tmpl := publishedWebService(t, env)
	expectStatus(t, "generate", admin.do("POST", "/api/v1/templates/"+tmpl+"/generate", shopValues), http.StatusCreated)
	expectStatus(t, "operator deletes published", author.do("DELETE", "/api/v1/templates/"+tmpl, nil), http.StatusForbidden)
	r = admin.do("DELETE", "/api/v1/templates/"+tmpl, nil)
	expectStatus(t, "delete a used template", r, http.StatusConflict)
	if !strings.Contains(r.Raw, "Hide it instead") {
		t.Errorf("conflict = %s", r.Raw)
	}
	if got := author.do("GET", "/api/v1/templates/"+tmpl, nil); got.Body["usage"].(map[string]any)["generations"] != float64(1) {
		t.Errorf("usage = %s", got.Raw)
	}

	expectStatus(t, "operator hides", author.do("POST", "/api/v1/templates/"+tmpl+"/hide", nil), http.StatusForbidden)
	r = admin.do("POST", "/api/v1/templates/"+tmpl+"/hide", nil)
	expectStatus(t, "hide", r, http.StatusOK)
	if r.Body["hiddenAt"] == nil {
		t.Errorf("hide = %s", r.Raw)
	}
	if listedIDs(t, author, "/api/v1/templates", "templates")[tmpl] {
		t.Error("a hidden template should leave the library")
	}
	if !listedIDs(t, admin, "/api/v1/templates?hidden=1", "templates")[tmpl] {
		t.Error("admins can list hidden templates")
	}
	if listedIDs(t, author, "/api/v1/templates?hidden=1", "templates")[tmpl] {
		t.Error("?hidden=1 is for admins only")
	}
	expectStatus(t, "hidden still readable by id", author.do("GET", "/api/v1/templates/"+tmpl, nil), http.StatusOK)
	expectStatus(t, "unhide", admin.do("POST", "/api/v1/templates/"+tmpl+"/unhide", nil), http.StatusOK)
	if !listedIDs(t, author, "/api/v1/templates", "templates")[tmpl] {
		t.Error("unhidden template should be back in the library")
	}

	// A block that a template pins can't be deleted either.
	got := author.do("GET", "/api/v1/templates/"+tmpl, nil)
	files := got.Body["composition"].(map[string]any)["files"].([]any)
	pinned := files[0].(map[string]any)["blocks"].([]any)[0].(map[string]any)["block"].(string)
	r = admin.do("DELETE", "/api/v1/template-blocks/"+pinned, nil)
	expectStatus(t, "delete a pinned block", r, http.StatusConflict)
	if !strings.Contains(r.Raw, "template version(s) use it") {
		t.Errorf("conflict = %s", r.Raw)
	}
}

func TestRenderBlock(t *testing.T) {
	env := newTestEnv(t)
	viewer := roleClient(t, env, roleViewer)
	op := roleClient(t, env, roleOperator)
	// A published starter block, and a draft only operators can see.
	id := starterID(t, viewer, "k8s-extra-labels")
	r := viewer.do("POST", "/api/v1/template-blocks/"+id+"/render", map[string]any{"values": map[string]any{"team": "payments"}})
	expectStatus(t, "render", r, http.StatusOK)
	if r.Body["text"] != "kintsugi.io/team: payments\nkintsugi.io/cost-centre: platform\n" || r.Body["placement"].(map[string]any)["path"] != "metadata.labels" {
		t.Errorf("render = %s", r.Raw)
	}
	expectStatus(t, "pattern violated", viewer.do("POST", "/api/v1/template-blocks/"+id+"/render",
		map[string]any{"values": map[string]any{"team": "Payments!"}}), http.StatusUnprocessableEntity)
	bad := viewer.do("POST", "/api/v1/template-blocks/"+id+"/render", map[string]any{"values": map[string]any{"nope": 1}})
	expectStatus(t, "unknown parameter", bad, http.StatusUnprocessableEntity)
	if !strings.Contains(bad.Raw, `"nope":"unknown parameter"`) {
		t.Errorf("problems = %s", bad.Raw)
	}
	draft := op.do("POST", "/api/v1/template-blocks", labelBlock(uniqueSlug("render"))).Body["id"].(string)
	expectStatus(t, "viewer renders a draft", viewer.do("POST", "/api/v1/template-blocks/"+draft+"/render", map[string]any{}), http.StatusNotFound)
	r = op.do("POST", "/api/v1/template-blocks/"+draft+"/render", map[string]any{"values": map[string]any{}})
	expectStatus(t, "operator renders a draft with defaults", r, http.StatusOK)
	if r.Body["text"] != "kintsugi.io/owner: platform\n" {
		t.Errorf("text = %q", r.Body["text"])
	}
}
