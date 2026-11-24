package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ccn8-caleb/kintsugi/portal/internal/config"
)

func TestSecretsInventoryAPI(t *testing.T) {
	bao := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/data/") {
			t.Errorf("the portal read a value path: %s", r.URL.Path)
		}
		write := func(v any) { _ = json.NewEncoder(w).Encode(map[string]any{"data": v}) }
		switch r.Method + " " + r.URL.Path {
		case "LIST /v1/secret/metadata/apps":
			write(map[string]any{"keys": []string{"api-token", "orphan"}})
		case "GET /v1/secret/metadata/apps/api-token", "GET /v1/secret/metadata/apps/orphan":
			write(map[string]any{"current_version": 2, "updated_time": "2020-01-01T00:00:00Z"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer bao.Close()

	env := newTestEnv(t, func(c *config.Config) {
		c.SecretsBackend, c.SecretsPrefix, c.SecretsMaxAgeDays = "openbao", "apps", 90
		c.OpenBaoAddr, c.OpenBaoToken, c.OpenBaoMount = bao.URL, "s.test", "secret"
	})
	compose := "services:\n  api:\n    environment:\n      API_TOKEN: ${API_TOKEN}\n      DB_PASSWORD: hunter2\n      LOG_LEVEL: info\n"
	if err := os.WriteFile(filepath.Join(env.cfg.RepoRoot, "compose.yaml"), []byte(compose), 0o644); err != nil {
		t.Fatal(err)
	}

	viewer := roleClient(t, env, roleViewer)
	r := viewer.do("GET", "/api/v1/secrets?refresh=1", nil)
	expectStatus(t, "inventory", r, http.StatusOK)
	if strings.Contains(r.Raw, "hunter2") {
		t.Fatalf("a secret value reached the API: %s", r.Raw)
	}
	store := r.Body["store"].(map[string]any)
	if store["state"] != "ok" || store["backend"] != "openbao" || store["entries"] != float64(2) {
		t.Errorf("store = %v", store)
	}
	items := map[string]map[string]any{}
	for _, x := range r.Body["items"].([]any) {
		it := x.(map[string]any)
		items[it["id"].(string)] = it
	}
	findings := func(id string) string {
		var out []string
		for _, f := range items[id]["findings"].([]any) {
			out = append(out, f.(string))
		}
		return strings.Join(out, ",")
	}
	if findings("API_TOKEN") != "rotation-due" || !strings.Contains(items["API_TOKEN"]["rotateCommand"].(string), "bao kv patch") {
		t.Errorf("api token = %v", items["API_TOKEN"])
	}
	if findings("DB_PASSWORD") != "hardcoded,missing-in-store" {
		t.Errorf("db password findings = %s", findings("DB_PASSWORD"))
	}
	if findings("store:apps/orphan") != "rotation-due,not-declared" {
		t.Errorf("orphan findings = %s", findings("store:apps/orphan"))
	}
	if items["LOG_LEVEL"]["value"] != "info" || items["LOG_LEVEL"]["kind"] != "config" {
		t.Errorf("log level = %v", items["LOG_LEVEL"])
	}

	// Integrations reports the store without its token.
	op := roleClient(t, env, roleOperator)
	in := op.do("GET", "/api/v1/settings/integrations", nil)
	if in.Body["secrets"].(map[string]any)["state"] != "ok" || strings.Contains(in.Raw, "s.test") {
		t.Errorf("integrations = %s", in.Raw)
	}
	expectStatus(t, "anonymous", env.client().do("GET", "/api/v1/secrets", nil), http.StatusUnauthorized)
}
