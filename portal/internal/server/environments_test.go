package server

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/ccn8-caleb/kintsugi/portal/internal/docker"
)

func TestEnvironmentValidation(t *testing.T) {
	e := EnvironmentSettings{
		Environments: []Environment{
			{Slug: " dev ", Name: " Dev ", Colour: "#ABCDEF"},
			{Slug: "dev", Name: "Again", Colour: "#000000"},
			{Slug: "all", Name: "All", Colour: "#000000"},
			{Slug: "Bad_Slug", Name: "", Colour: "blue"},
		},
		ComposeProjects: map[string]string{" media ": "dev", "x": "nope"},
		HostDefault:     "missing",
	}
	problems := strings.Join(e.normalize(), "\n")
	for _, want := range []string{`"dev" is used twice`, `"all" is reserved`, `slug "Bad_Slug"`, "Bad_Slug: the name", "Bad_Slug: the colour", `unknown environment "nope"`, `host default "missing"`} {
		if !strings.Contains(problems, want) {
			t.Errorf("problems missing %q:\n%s", want, problems)
		}
	}
	if e.Environments[0].Slug != "dev" || e.Environments[0].Name != "Dev" || e.Environments[0].Colour != "#abcdef" {
		t.Errorf("not trimmed/lowercased: %+v", e.Environments[0])
	}
	if e.ComposeProjects["media"] != "dev" {
		t.Errorf("compose project not trimmed: %v", e.ComposeProjects)
	}

	ok := defaultEnvironments()
	if p := ok.normalize(); len(p) > 0 {
		t.Errorf("defaults invalid: %v", p)
	}
	empty := EnvironmentSettings{}
	if p := empty.normalize(); len(p) == 0 {
		t.Error("an empty list should be rejected")
	}
}

func TestContainerEnvironment(t *testing.T) {
	e := defaultEnvironments()
	e.ComposeProjects = map[string]string{"shop": "production"}
	cases := []struct {
		name string
		c    docker.WatchedContainer
		want string
	}{
		{"label wins", docker.WatchedContainer{ComposeProject: "shop", Labels: map[string]string{envLabel: "staging"}}, "staging"},
		{"unknown label falls through", docker.WatchedContainer{ComposeProject: "shop", Labels: map[string]string{envLabel: "qa"}}, "production"},
		{"compose mapping", docker.WatchedContainer{ComposeProject: "shop"}, "production"},
		{"host default", docker.WatchedContainer{ComposeProject: "other"}, "development"},
	}
	for _, tc := range cases {
		if got := e.containerEnvironment(tc.c); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	e.HostDefault = ""
	if got := e.containerEnvironment(docker.WatchedContainer{}); got != "" {
		t.Errorf("no default: got %q", got)
	}
}

func TestPreviewEnvironment(t *testing.T) {
	e := defaultEnvironments()
	if got := previewEnvironment(map[string]any{"env": "staging"}, e); got != "staging" {
		t.Errorf("known env: %q", got)
	}
	if got := previewEnvironment(map[string]any{"env": "qa"}, e); got != "development" {
		t.Errorf("unknown env falls back to the first: %q", got)
	}
}

func TestEnvironmentSettingsAPI(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	reset := func() {
		_, _ = env.pool.Exec(ctx, `DELETE FROM portal_settings WHERE key = 'environments'`)
		_, _ = env.pool.Exec(ctx, `DELETE FROM audit_runs WHERE source = 'env-test'`)
	}
	reset()
	t.Cleanup(reset)
	viewer := roleClient(t, env, roleViewer)
	admin := env.adminClient()

	got := viewer.do("GET", "/api/v1/environments", nil)
	expectStatus(t, "viewer reads defaults", got, http.StatusOK)
	if !strings.Contains(got.Raw, `"slug":"production"`) || got.Body["hostDefault"] != "development" {
		t.Errorf("defaults = %s", got.Raw)
	}

	envList := func(extra ...map[string]any) []map[string]any {
		return append([]map[string]any{
			{"slug": "development", "name": "Development", "colour": "#4f9cf0"},
			{"slug": "staging", "name": "Staging", "colour": "#e4ba6a"},
			{"slug": "production", "name": "Prod", "colour": "#e0626b"},
		}, extra...)
	}
	// Add a scratch environment (only this test uses it, so only its data moves).
	withScratch := map[string]any{
		"environments":    envList(map[string]any{"slug": "scratch", "name": "Scratch", "colour": "#123456"}),
		"composeProjects": map[string]string{"shop": "production"},
		"hostDefault":     "scratch",
	}
	expectStatus(t, "viewer saves", viewer.do("PUT", "/api/v1/settings/environments", withScratch), http.StatusForbidden)
	expectStatus(t, "add scratch", admin.do("PUT", "/api/v1/settings/environments", withScratch), http.StatusOK)
	got = viewer.do("GET", "/api/v1/environments", nil)
	if !strings.Contains(got.Raw, `"name":"Prod"`) || got.Body["hostDefault"] != "scratch" {
		t.Errorf("saved = %s", got.Raw)
	}

	// A repository rule targets scratch, and an audit run was recorded there.
	writePolicy(t, env, "scratch-labels", "scratch")
	if _, err := env.pool.Exec(ctx, `INSERT INTO audit_runs (source, environment, actor, command, exit_code) VALUES ('env-test', 'scratch', 'x', 'x', 0)`); err != nil {
		t.Fatal(err)
	}
	without := map[string]any{"environments": envList(), "composeProjects": map[string]string{}, "hostDefault": "development",
		"reassign": map[string]string{"scratch": "production"}}

	// The rule blocks removal even with a reassignment: the portal can't edit the repo.
	r := admin.do("PUT", "/api/v1/settings/environments", without)
	expectStatus(t, "removing an environment a rule targets", r, http.StatusConflict)
	if !strings.Contains(r.Raw, `"rules":{"scratch":["scratch-labels"]}`) {
		t.Errorf("conflict body = %s", r.Raw)
	}
	removePolicy(t, env, "scratch-labels")

	// Without the rule: the run blocks removal until it is reassigned.
	delete(without, "reassign")
	r = admin.do("PUT", "/api/v1/settings/environments", without)
	expectStatus(t, "removing an in-use environment", r, http.StatusConflict)
	if !strings.Contains(r.Raw, `"scratch":{"findings":0,"fleetSnapshots":0,"auditRuns":1}`) {
		t.Errorf("conflict body = %s", r.Raw)
	}
	without["reassign"] = map[string]string{"scratch": "production"}
	expectStatus(t, "removing with reassignment", admin.do("PUT", "/api/v1/settings/environments", without), http.StatusOK)
	var runEnv string
	if err := env.pool.QueryRow(ctx, `SELECT environment FROM audit_runs WHERE source = 'env-test'`).Scan(&runEnv); err != nil || runEnv != "production" {
		t.Errorf("run environment = %q, %v", runEnv, err)
	}

	without["reassign"] = map[string]string{"staging": "development"} // staging is kept, so this is invalid
	expectStatus(t, "reassigning a kept environment", admin.do("PUT", "/api/v1/settings/environments", without), http.StatusBadRequest)
	delete(without, "reassign")
	without["hostDefault"] = "nowhere"
	expectStatus(t, "invalid settings", admin.do("PUT", "/api/v1/settings/environments", without), http.StatusBadRequest)

	var n int
	_ = env.pool.QueryRow(ctx, `SELECT COUNT(*) FROM audit_logs WHERE action = 'settings.environments'`).Scan(&n)
	if n == 0 {
		t.Error("saving environments should write an audit log entry")
	}
}

func TestIntegrationsStatus(t *testing.T) {
	env := newTestEnv(t)
	expectStatus(t, "viewer", roleClient(t, env, roleViewer).do("GET", "/api/v1/settings/integrations", nil), http.StatusForbidden)
	r := roleClient(t, env, roleOperator).do("GET", "/api/v1/settings/integrations", nil)
	expectStatus(t, "operator", r, http.StatusOK)
	grafana, _ := r.Body["grafana"].(map[string]any)
	if grafana["url"] != "http://grafana.test" || grafana["reachable"] != false {
		t.Errorf("grafana = %v", grafana)
	}
	if strings.Contains(r.Raw, testCLIToken) || !strings.Contains(r.Raw, `"tokenConfigured":true`) {
		t.Errorf("CLI token should be reported as set, never shown: %s", r.Raw)
	}
}
