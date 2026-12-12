package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/config"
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
	tooMany := []string{}
	for _, d := range cardCatalog[:maxCards+1] {
		tooMany = append(tooMany, d.ID)
	}
	expectStatus(t, "too many", c.do("PUT", "/api/v1/me/dashboard", map[string]any{"cards": tooMany}), http.StatusBadRequest)

	empty := c.do("PUT", "/api/v1/me/dashboard", map[string]any{"cards": []string{}})
	if len(empty.Body["cards"].([]any)) != 0 || empty.Body["isDefault"] != false {
		t.Error("an empty layout should hide every card")
	}
	reset := c.do("PUT", "/api/v1/me/dashboard", map[string]any{"reset": true})
	if reset.Body["isDefault"] != true {
		t.Error("reset should restore the default layout")
	}
}

func TestDashboardView(t *testing.T) {
	env := newTestEnv(t)
	c := roleClient(t, env, roleViewer)
	put := func(body map[string]any) response { return c.do("PUT", "/api/v1/me/dashboard", body) }

	if v := c.do("GET", "/api/v1/dashboard", nil).Body["view"]; v != defaultView {
		t.Errorf("view = %v, want the default %s", v, defaultView)
	}
	expectStatus(t, "cards", put(map[string]any{"cards": []string{"users", "uptime"}}), http.StatusOK)
	// A view on its own keeps the cards, and the other way round.
	r := put(map[string]any{"view": "grouped"})
	if r.Body["view"] != "grouped" || len(r.Body["cards"].([]any)) != 2 {
		t.Errorf("after the view: %s", r.Raw)
	}
	r = put(map[string]any{"cards": []string{"users"}})
	if r.Body["view"] != "grouped" || len(r.Body["cards"].([]any)) != 1 {
		t.Errorf("after the cards: %s", r.Raw)
	}
	if v := env.adminClient().do("GET", "/api/v1/dashboard", nil).Body["view"]; v != defaultView {
		t.Errorf("one user's view leaked to another: %v", v)
	}
	expectStatus(t, "unknown view", put(map[string]any{"view": "nope"}), http.StatusBadRequest)
	expectStatus(t, "nothing to save", put(map[string]any{}), http.StatusBadRequest)
	if r = put(map[string]any{"reset": true}); r.Body["view"] != defaultView || r.Body["isDefault"] != true {
		t.Errorf("after reset: %s", r.Raw)
	}
}

func TestCardGroupsAndMeters(t *testing.T) {
	for _, d := range cardCatalog {
		if !slices.Contains([]string{groupHost, groupPolicy, groupDelivery, groupPortal}, d.Group) {
			t.Errorf("card %s has group %q", d.ID, d.Group)
		}
	}
	if m := countMeter(8, 2); m.Percent != 75 || m.Count != 8 || m.Bad != 2 {
		t.Errorf("countMeter = %+v", m)
	}
	if countMeter(0, 0) != nil {
		t.Error("no items, no meter")
	}
	if percentMeter(130).Percent != 100 || percentMeter(-1).Percent != 0 {
		t.Error("percentMeter must stay within 0 and 100")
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

func TestHostResourceCards(t *testing.T) {
	proc := t.TempDir()
	os.WriteFile(filepath.Join(proc, "meminfo"), []byte("MemTotal: 1000000 kB\nMemAvailable: 40000 kB\n"), 0o644)
	os.WriteFile(filepath.Join(proc, "loadavg"), []byte("0.10 0.20 0.30 1/100 1\n"), 0o644)
	disk := t.TempDir()
	env := newTestEnv(t, func(c *config.Config) {
		c.HostProcPath = proc
		c.MetricsDiskPaths = []string{disk, "/not/a/mount"}
	})
	c := env.adminClient()
	r := c.do("PUT", "/api/v1/me/dashboard", map[string]any{"cards": []string{"host_memory", "host_load", "host_storage", "container_cpu"}})
	expectStatus(t, "layout", r, http.StatusOK)
	cards := cardsByID(r)

	if m := cards["host_memory"]; m["value"] != "96%" || m["tone"] != "fail" {
		t.Errorf("host memory card = %v (960 MB of 1 GB used)", m)
	}
	if m, _ := cards["host_memory"]["meter"].(map[string]any); m["percent"] != 96.0 {
		t.Errorf("host memory meter = %v", cards["host_memory"]["meter"])
	}
	if cards["host_load"]["meter"] != nil {
		t.Errorf("host load has no limit, so no meter: %v", cards["host_load"])
	}
	if l := cards["host_load"]; l["value"] != "0.20" || l["tone"] != "ok" {
		t.Errorf("host load card = %v", l)
	}
	if d := cards["host_storage"]; d["subject"].(map[string]any)["name"] != disk || !strings.HasSuffix(d["value"].(string), "%") {
		t.Errorf("host storage card = %v", d)
	}
	// The sampler only runs under ListenAndServe; before its first sample the card says so.
	if cpu := cards["container_cpu"]; cpu["value"] != "Collecting…" {
		t.Errorf("container cpu card = %v", cpu)
	}

	missing := newTestEnv(t, func(c *config.Config) { c.HostProcPath = t.TempDir(); c.MetricsDiskPaths = []string{"/not/a/mount"} })
	r = missing.adminClient().do("GET", "/api/v1/dashboard", nil)
	cards = cardsByID(r)
	if cards["host_memory"]["value"] != "—" || cards["host_storage"]["tone"] != "warn" {
		t.Errorf("unavailable host metrics should degrade: %v %v", cards["host_memory"], cards["host_storage"])
	}
}

func TestPercentToneAndRates(t *testing.T) {
	if percentTone(79, 80, 90) != "ok" || percentTone(80, 80, 90) != "warn" || percentTone(95, 80, 90) != "fail" {
		t.Error("percentTone thresholds")
	}
	if humanRate(1536) != "1.5 KiB/s" {
		t.Errorf("humanRate = %s", humanRate(1536))
	}
}
