package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func cardsByID(r response) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, c := range r.Body["cards"].([]any) {
		card := c.(map[string]any)
		out[card["id"].(string)] = card
	}
	return out
}

func TestDashboardDefaultsAndLayout(t *testing.T) {
	env := newTestEnv(t)
	c := roleClient(t, env, roleViewer)

	r := c.do("GET", "/api/v1/dashboard", nil)
	expectStatus(t, "dashboard", r, http.StatusOK)
	if r.Body["isDefault"] != true || len(r.Body["cards"].([]any)) != len(defaultCards) {
		t.Fatalf("default dashboard = %s", r.Raw)
	}
	if len(r.Body["catalog"].([]any)) != len(cardCatalog) {
		t.Error("catalog missing from response")
	}

	r = c.do("PUT", "/api/v1/me/dashboard", map[string]any{"cards": []string{"users", "uptime", "users", "templates"}})
	expectStatus(t, "save layout", r, http.StatusOK)
	layout := r.Body["layout"].([]any)
	if len(layout) != 3 || layout[0] != "users" || layout[1] != "uptime" || r.Body["isDefault"] != false {
		t.Errorf("layout = %v (duplicates removed, order kept)", layout)
	}
	// The layout is per user and persists.
	again := c.do("GET", "/api/v1/dashboard", nil)
	if len(again.Body["cards"].([]any)) != 3 {
		t.Error("layout not persisted")
	}
	if other := env.adminClient().do("GET", "/api/v1/dashboard", nil); other.Body["isDefault"] != true {
		t.Error("one user's layout leaked to another")
	}

	expectStatus(t, "unknown card", c.do("PUT", "/api/v1/me/dashboard", map[string]any{"cards": []string{"nope"}}), http.StatusBadRequest)
	nine := []string{"containers", "host_capacity", "docker_disk", "policy_violations", "compliance", "last_scan", "audit_events", "sign_ins", "users"}
	expectStatus(t, "too many", c.do("PUT", "/api/v1/me/dashboard", map[string]any{"cards": nine}), http.StatusBadRequest)

	empty := c.do("PUT", "/api/v1/me/dashboard", map[string]any{"cards": []string{}})
	if len(empty.Body["cards"].([]any)) != 0 || empty.Body["isDefault"] != false {
		t.Error("an empty layout should hide every card")
	}
	reset := c.do("PUT", "/api/v1/me/dashboard", map[string]any{"reset": true})
	if reset.Body["isDefault"] != true {
		t.Error("reset should restore the default layout")
	}
}

func TestDashboardCardValues(t *testing.T) {
	env := newTestEnv(t)
	admin := env.adminClient()
	all := []string{}
	for _, d := range cardCatalog[:maxCards] {
		all = append(all, d.ID)
	}
	expectStatus(t, "layout", admin.do("PUT", "/api/v1/me/dashboard", map[string]any{"cards": all}), http.StatusOK)

	// A failing CLI upload makes the last scan and violations real numbers.
	cli := env.client()
	expectStatus(t, "upload", cli.upload(cliReport("card-test", "development", 1,
		finding("tf-required-tags", "infra/x.tf#aws_vpc.x", "violation", "owner"))), http.StatusOK)

	cards := cardsByID(admin.do("GET", "/api/v1/dashboard", nil))
	for _, id := range all {
		card := cards[id]
		if card == nil || card["title"] == "" || card["value"] == "" {
			t.Errorf("card %s = %v", id, card)
		}
	}
	if cards["policy_violations"]["tone"] != "fail" {
		t.Errorf("violations card = %v", cards["policy_violations"])
	}
	if v := cards["last_scan"]["value"]; v != "just now" || !strings.Contains(cards["last_scan"]["detail"].(string), "found violations") {
		t.Errorf("last scan card = %v", cards["last_scan"])
	}
	if cards["users"]["value"] == "0" {
		t.Error("users card should count the admin")
	}
}

func TestHostingCost(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	_, _ = env.pool.Exec(ctx, `DELETE FROM portal_settings WHERE key = 'hosting_cost'`)
	viewer := roleClient(t, env, roleViewer)
	admin := env.adminClient()
	expectStatus(t, "layout", viewer.do("PUT", "/api/v1/me/dashboard", map[string]any{"cards": []string{"monthly_cost"}}), http.StatusOK)

	if card := cardsByID(viewer.do("GET", "/api/v1/dashboard", nil))["monthly_cost"]; card["value"] != "Not set" {
		t.Errorf("unconfigured cost card = %v", card)
	}

	cost := map[string]any{"powerWatts": 120, "pricePerKwh": 0.25, "currency": "usd", "fixedMonthly": 45, "fixedNote": "fibre"}
	expectStatus(t, "viewer sets cost", viewer.do("PUT", "/api/v1/settings/hosting-cost", cost), http.StatusForbidden)
	r := admin.do("PUT", "/api/v1/settings/hosting-cost", cost)
	expectStatus(t, "admin sets cost", r, http.StatusOK)
	// 120 W × 730 h = 87.6 kWh × 0.25 = 21.90, + 45 fixed = 66.90
	if r.Body["monthly"] != 66.9 {
		t.Errorf("monthly = %v", r.Body["monthly"])
	}

	card := cardsByID(viewer.do("GET", "/api/v1/dashboard", nil))["monthly_cost"]
	if card["value"] != "66.90 USD" || !strings.Contains(card["detail"].(string), "88 kWh") {
		t.Errorf("cost card = %v", card)
	}

	bad := map[string]any{"powerWatts": -5, "pricePerKwh": 0.2, "currency": "dollars", "fixedMonthly": 0}
	r = admin.do("PUT", "/api/v1/settings/hosting-cost", bad)
	expectStatus(t, "invalid cost", r, http.StatusBadRequest)
	if !strings.Contains(r.Raw, "powerWatts") || !strings.Contains(r.Raw, "currency") {
		t.Errorf("problems = %s", r.Raw)
	}
	got := viewer.do("GET", "/api/v1/settings/hosting-cost", nil)
	if got.Body["configured"] != true {
		t.Errorf("hosting cost = %s", got.Raw)
	}
}

func TestFormatting(t *testing.T) {
	cases := map[string]string{
		humanBytes(512):                              "512 B",
		humanBytes(1536):                             "1.5 KiB",
		humanBytes(16 << 30):                         "16.0 GiB",
		formatMoney(1234567.5):                       "1,234,567.50",
		formatMoney(0.25):                            "0.25",
		humanAge(90 * time.Minute):                   "1h ago",
		humanAge(3 * 24 * time.Hour):                 "3d ago",
		humanDuration(26*time.Hour + 61*time.Minute): "27h 1m",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
