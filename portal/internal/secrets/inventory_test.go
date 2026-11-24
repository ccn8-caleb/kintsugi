package secrets

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

type fakeStore struct{}

func (fakeStore) Name() string     { return "aws-ssm" }
func (fakeStore) Location() string { return "test /shop" }
func (fakeStore) List(context.Context) ([]StoreEntry, []string, error) {
	return nil, nil, nil
}
func (fakeStore) RotateCommand(e StoreEntry) string { return "rotate " + e.Path }

func TestBuildInventory(t *testing.T) {
	now := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	d := ScanRepository(fstest.MapFS{
		"shop/compose.yaml": {Data: []byte(compose)},
		"shop/.env.example": {Data: []byte("API_TOKEN=\n# OPTIONAL_SECRET=\n")},
		"gitops/shop.yaml":  {Data: []byte(manifests)},
	})
	runtime := []RuntimeContainer{
		{Name: "shop-api-1", Project: "shop", Service: "api", Env: []string{"LOG_LEVEL", "API_TOKEN", "PATH"}},
		// Another project using the same names: not this repository's variables.
		{Name: "other-db-1", Project: "other", Service: "db", Env: []string{"DB_PASSWORD", "API_TOKEN"}, Secrets: []string{"stripe_key"}},
	}
	entries := []StoreEntry{
		{Path: "/shop/prod/db-password", Type: "SecureString", LastModified: now.AddDate(0, 0, -200)}, // via ExternalSecret ref; old
		{Path: "/shop/api-token", Type: "SecureString", LastModified: now.AddDate(0, 0, -5)},          // by name
		{Path: "/shop/legacy-key", Type: "SecureString", LastModified: now},                           // declared nowhere
		{Path: "/shop/LOG_LEVEL", Type: "String", LastModified: now.AddDate(-2, 0, 0)},                // config: never "rotation due"
	}
	inv := Build(Input{Declared: d, Runtime: runtime, Store: fakeStore{}, Entries: entries, Now: now, MaxAge: 90 * 24 * time.Hour})
	byID := map[string]Item{}
	for _, it := range inv.Items {
		byID[it.ID] = it
	}
	expect := func(id string, findings ...string) Item {
		t.Helper()
		it, ok := byID[id]
		if !ok {
			t.Fatalf("no item %s", id)
		}
		if strings.Join(it.Findings, ",") != strings.Join(findings, ",") {
			t.Errorf("%s findings = %v, want %v", id, it.Findings, findings)
		}
		return it
	}

	db := expect("DB_PASSWORD", FindingHardcoded, FindingNotInRuntime, FindingRotationDue)
	if len(db.Store) != 1 || db.Kind != KindSecret || db.RotateCommand != "rotate /shop/prod/db-password" {
		t.Errorf("db = %+v", db)
	}
	for _, s := range db.Declared {
		if s.Value != "" {
			t.Errorf("secret value leaked: %+v", s)
		}
	}
	tok := expect("API_TOKEN")
	if len(tok.Store) != 1 || len(tok.Runtime) != 1 {
		t.Errorf("api token = %+v", tok)
	}
	expect("store:/shop/legacy-key", FindingNotDeclared)
	logLevel := expect("LOG_LEVEL")
	if logLevel.Kind != KindConfig || logLevel.Value == "" || logLevel.RotateCommand != "" {
		t.Errorf("log level = %+v", logLevel)
	}
	expect("SESSION_SECRET", FindingMissingInStore) // worker service isn't running: no runtime finding
	expect("OPTIONAL_SECRET")                       // only a commented-out example: not required
	expect("STRIPE_KEY", FindingNotInRuntime)       // a Compose file secret: not expected in the store
	expect("SMTP_PASSWORD")                         // SealedSecret: value is in the repo, encrypted
	if len(byID["STRIPE_KEY"].Runtime) != 0 || len(byID["DB_PASSWORD"].Runtime) != 0 {
		t.Errorf("a container of another project counted: %+v / %+v", byID["STRIPE_KEY"].Runtime, byID["DB_PASSWORD"].Runtime)
	}
	if _, ok := byID["PATH"]; ok {
		t.Error("runtime-only variables must not create items")
	}
	if inv.Items[0].Findings[0] != FindingHardcoded || inv.Store.State != "ok" || inv.Counts[FindingRotationDue] != 1 || inv.MaxAgeDays != 90 {
		t.Errorf("ordering/status/counts: first=%+v store=%+v counts=%v", inv.Items[0], inv.Store, inv.Counts)
	}

	// No store: no store-based findings at all.
	off := Build(Input{Declared: d, Runtime: runtime, Now: now, MaxAge: time.Hour})
	if off.Store.State != "off" || off.Counts[FindingMissingInStore] != 0 || off.Counts[FindingNotDeclared] != 0 {
		t.Errorf("no store: %+v %v", off.Store, off.Counts)
	}
	failed := Build(Input{Declared: d, Store: fakeStore{}, StoreErr: errors.New("AccessDenied"), Now: now})
	if failed.Store.State != "error" || !strings.Contains(failed.Store.Message, "AccessDenied") || failed.Counts[FindingMissingInStore] != 0 {
		t.Errorf("store error: %+v %v", failed.Store, failed.Counts)
	}
}
