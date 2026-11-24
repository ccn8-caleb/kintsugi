package server

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
)

// publishedWebService creates and publishes the web-service test template.
func publishedWebService(t *testing.T, env *testEnv) string {
	t.Helper()
	op := roleClient(t, env, roleOperator)
	r := op.do("POST", "/api/v1/templates", webServiceTemplate(t, op, uniqueSlug("gen-web")))
	expectStatus(t, "create template", r, http.StatusCreated)
	id := r.Body["id"].(string)
	expectStatus(t, "submit", op.do("POST", "/api/v1/templates/"+id+"/submit", nil), http.StatusOK)
	expectStatus(t, "publish", env.adminClient().do("POST", "/api/v1/templates/"+id+"/publish", nil), http.StatusOK)
	return id
}

var shopValues = map[string]any{"values": map[string]any{"app": "shop", "image": "ghcr.io/acme/shop:1"}}

// applyLinkParts checks the vscode:// link and returns its generation ID and token.
func applyLinkParts(t *testing.T, r response) (string, string) {
	t.Helper()
	link, _ := r.Body["applyLink"].(string)
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "vscode" || u.Host != "concatn8.kintsugi-bridge" || u.Path != "/apply" {
		t.Fatalf("applyLink = %q", link)
	}
	id, token := u.Query().Get("generation"), u.Query().Get("token")
	if id == "" || len(token) < 32 {
		t.Fatalf("applyLink is missing the generation or token: %q", link)
	}
	if strings.Contains(link, "localhost") || strings.Contains(link, "http") {
		t.Errorf("applyLink must not carry a portal address (the extension uses its own setting): %q", link)
	}
	return id, token
}

func TestGenerateFetchAndApply(t *testing.T) {
	env := newTestEnv(t)
	templateID := publishedWebService(t, env)
	viewer := roleClient(t, env, roleViewer)

	// Errors: bad values are reported per field; drafts can't generate.
	r := viewer.do("POST", "/api/v1/templates/"+templateID+"/generate", map[string]any{"values": map[string]any{"app": "Bad Name"}})
	expectStatus(t, "bad values", r, http.StatusUnprocessableEntity)
	if !strings.Contains(r.Raw, "must match") {
		t.Errorf("problems = %s", r.Raw)
	}
	op := roleClient(t, env, roleOperator)
	draft := op.do("POST", "/api/v1/templates", webServiceTemplate(t, op, uniqueSlug("gen-draft")))
	expectStatus(t, "draft generate", op.do("POST", "/api/v1/templates/"+draft.Body["id"].(string)+"/generate", shopValues), http.StatusConflict)

	// A viewer generates from the published template.
	r = viewer.do("POST", "/api/v1/templates/"+templateID+"/generate", shopValues)
	expectStatus(t, "generate", r, http.StatusCreated)
	genID, token := applyLinkParts(t, r)
	gen := r.Body["generation"].(map[string]any)
	if gen["id"] != genID || gen["contentsAvailable"] != true || len(gen["files"].([]any)) != 2 {
		t.Fatalf("generation = %v", gen)
	}
	if r.Body["zipUrl"] != "/api/v1/generations/"+genID+"/zip" || r.Body["policy"] == nil {
		t.Errorf("response = %s", r.Raw)
	}
	if strings.Contains(r.Raw, "livenessProbe") {
		t.Error("generate must not return file contents; the extension or zip fetch them")
	}

	// The extension fetches the files with the token, once. No session needed.
	ext := env.client()
	auth := func(tok string) []string { return []string{"Authorization", "Bearer " + tok} }
	expectStatus(t, "wrong token", ext.do("GET", "/api/v1/generations/"+genID+"/files", nil, auth(strings.Repeat("0", 48))...), http.StatusUnauthorized)
	expectStatus(t, "no token", ext.do("GET", "/api/v1/generations/"+genID+"/files", nil), http.StatusUnauthorized)
	f := ext.do("GET", "/api/v1/generations/"+genID+"/files", nil, auth(token)...)
	expectStatus(t, "fetch", f, http.StatusOK)
	files := f.Body["files"].([]any)
	if len(files) != 2 {
		t.Fatalf("files = %s", f.Raw)
	}
	var deployment string
	for _, x := range files {
		file := x.(map[string]any)
		sum := sha256.Sum256([]byte(file["content"].(string)))
		if file["sha256"] != hex.EncodeToString(sum[:]) {
			t.Errorf("%s: sha256 does not match its content", file["path"])
		}
		if strings.HasSuffix(file["path"].(string), "deployment.yaml") {
			deployment = file["path"].(string)
		}
	}
	if deployment != "gitops/apps/shop/deployment.yaml" {
		t.Errorf("paths = %s", f.Raw)
	}
	expectStatus(t, "second fetch", ext.do("GET", "/api/v1/generations/"+genID+"/files", nil, auth(token)...), http.StatusUnauthorized)

	// It reports what it wrote; only generated paths, once, with the token.
	expectStatus(t, "unknown path", ext.do("POST", "/api/v1/generations/"+genID+"/applied",
		map[string]any{"written": []string{"../etc/passwd"}}, auth(token)...), http.StatusBadRequest)
	expectStatus(t, "duplicate path", ext.do("POST", "/api/v1/generations/"+genID+"/applied",
		map[string]any{"written": []string{deployment}, "skipped": []string{deployment}}, auth(token)...), http.StatusBadRequest)
	applied := map[string]any{"written": []string{deployment}, "skipped": []string{"gitops/apps/shop/service.yaml"}}
	expectStatus(t, "applied", ext.do("POST", "/api/v1/generations/"+genID+"/applied", applied, auth(token)...), http.StatusOK)
	expectStatus(t, "applied twice", ext.do("POST", "/api/v1/generations/"+genID+"/applied", applied, auth(token)...), http.StatusUnauthorized)

	// The record shows it; only its creator and admins can see it.
	g := viewer.do("GET", "/api/v1/generations/"+genID, nil)
	expectStatus(t, "get generation", g, http.StatusOK)
	if g.Body["fetchedAt"] == nil || g.Body["appliedAt"] == nil || !strings.Contains(g.Raw, `"written":["gitops/apps/shop/deployment.yaml"]`) {
		t.Errorf("generation = %s", g.Raw)
	}
	other := roleClient(t, env, roleViewer)
	expectStatus(t, "other viewer", other.do("GET", "/api/v1/generations/"+genID, nil), http.StatusNotFound)
	expectStatus(t, "admin", env.adminClient().do("GET", "/api/v1/generations/"+genID, nil), http.StatusOK)
	if l := viewer.do("GET", "/api/v1/generations", nil); !strings.Contains(l.Raw, genID) {
		t.Errorf("own list = %s", l.Raw)
	}
	if l := other.do("GET", "/api/v1/generations", nil); strings.Contains(l.Raw, genID) {
		t.Error("another user's list shows this generation")
	}
	if l := env.adminClient().do("GET", "/api/v1/generations?all=1", nil); !strings.Contains(l.Raw, genID) {
		t.Error("admin ?all=1 list misses the generation")
	}

	var n int
	if err := env.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM audit_logs WHERE metadata->>'generation' = $1 AND action IN ('template.generate', 'template.applied')`,
		genID).Scan(&n); err != nil || n != 2 {
		t.Errorf("audit entries = %d (%v), want generate + applied", n, err)
	}
}

func TestGenerationZipRegenerateAndExpiry(t *testing.T) {
	env := newTestEnv(t)
	templateID := publishedWebService(t, env)
	viewer := roleClient(t, env, roleViewer)
	r := viewer.do("POST", "/api/v1/templates/"+templateID+"/generate", shopValues)
	expectStatus(t, "generate", r, http.StatusCreated)
	genID, token := applyLinkParts(t, r)

	// .zip download with the files at their repository paths.
	z := viewer.do("GET", "/api/v1/generations/"+genID+"/zip", nil)
	expectStatus(t, "zip", z, http.StatusOK)
	if z.Header.Get("Content-Type") != "application/zip" || !strings.Contains(z.Header.Get("Content-Disposition"), ".zip") {
		t.Errorf("zip headers = %v", z.Header)
	}
	zr, err := zip.NewReader(bytes.NewReader([]byte(z.Raw)), int64(len(z.Raw)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
		rc, _ := f.Open()
		body, _ := io.ReadAll(rc)
		rc.Close()
		if f.Name == "gitops/apps/shop/deployment.yaml" && !strings.Contains(string(body), "livenessProbe") {
			t.Errorf("deployment in zip = %s", body)
		}
	}
	if strings.Join(names, ",") != "gitops/apps/shop/deployment.yaml,gitops/apps/shop/service.yaml" {
		t.Errorf("zip entries = %v", names)
	}

	// Generate again: same version + parameters give identical files.
	again := viewer.do("POST", "/api/v1/generations/"+genID+"/regenerate", nil)
	expectStatus(t, "regenerate", again, http.StatusCreated)
	if again.Body["identical"] != true || again.Body["generation"].(map[string]any)["regeneratedFrom"] != genID {
		t.Errorf("regenerate = %s", again.Raw)
	}

	// After 24 h the contents go; the record stays, and Generate again still works.
	if _, err := env.pool.Exec(context.Background(),
		`UPDATE template_generations SET contents_expires_at = NOW() - interval '1 second' WHERE id = $1`, genID); err != nil {
		t.Fatal(err)
	}
	if n, err := env.store.ExpireGenerationContents(context.Background()); err != nil || n < 1 {
		t.Fatalf("expired %d (%v)", n, err)
	}
	expectStatus(t, "zip after expiry", viewer.do("GET", "/api/v1/generations/"+genID+"/zip", nil), http.StatusGone)
	expectStatus(t, "extension fetch after expiry", env.client().do("GET", "/api/v1/generations/"+genID+"/files", nil,
		"Authorization", "Bearer "+token), http.StatusUnauthorized)
	g := viewer.do("GET", "/api/v1/generations/"+genID, nil)
	if g.Body["contentsAvailable"] != false || len(g.Body["files"].([]any)) != 2 || g.Body["parameters"] == nil {
		t.Errorf("record after expiry = %s", g.Raw)
	}
	again = viewer.do("POST", "/api/v1/generations/"+genID+"/regenerate", nil)
	expectStatus(t, "regenerate after expiry", again, http.StatusCreated)
	if again.Body["identical"] != true {
		t.Errorf("regenerate after expiry = %s", again.Raw)
	}
	newID := again.Body["generation"].(map[string]any)["id"].(string)
	expectStatus(t, "zip of the regenerated files", viewer.do("GET", "/api/v1/generations/"+newID+"/zip", nil), http.StatusOK)

	expectStatus(t, "unknown generation", viewer.do("GET", "/api/v1/generations/00000000-0000-0000-0000-000000000000", nil), http.StatusNotFound)
	expectStatus(t, "malformed id", viewer.do("GET", "/api/v1/generations/not-a-uuid/zip", nil), http.StatusNotFound)
}

func TestCompareManifests(t *testing.T) {
	type f = struct{ path, sum string }
	mk := func(fs ...f) (out []db.GeneratedFile) {
		for _, x := range fs {
			out = append(out, db.GeneratedFile{Path: x.path, SHA256: x.sum})
		}
		return out
	}
	got := compareManifests(mk(f{"a", "1"}, f{"b", "2"}, f{"c", "3"}), mk(f{"a", "1"}, f{"b", "9"}, f{"d", "4"}))
	if strings.Join(got, ",") != "b,c,d" {
		t.Errorf("differences = %v, want changed b, removed c, added d", got)
	}
	if got := compareManifests(mk(f{"a", "1"}), mk(f{"a", "1"})); len(got) != 0 {
		t.Errorf("identical manifests differ: %v", got)
	}
}

// Two extension windows racing with one link: only one gets the files.
func TestGenerationTokenSingleUseUnderConcurrency(t *testing.T) {
	env := newTestEnv(t)
	viewer := roleClient(t, env, roleViewer)
	r := viewer.do("POST", "/api/v1/templates/"+publishedWebService(t, env)+"/generate", shopValues)
	expectStatus(t, "generate", r, http.StatusCreated)
	genID, token := applyLinkParts(t, r)

	var ok atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := env.store.FetchGenerationByToken(context.Background(), genID, token)
			if err == nil {
				ok.Add(1)
			} else if err != db.ErrTokenInvalid {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 1 {
		t.Errorf("%d concurrent fetches succeeded, want exactly 1", ok.Load())
	}
}
