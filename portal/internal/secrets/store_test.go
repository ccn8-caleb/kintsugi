package secrets

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSSMListsMetadataOnly(t *testing.T) {
	var mu sync.Mutex
	var targets []string
	var filters []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		targets = append(targets, r.Header.Get("X-Amz-Target"))
		filters = append(filters, string(body))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/x-amz-json-1.1")
		if strings.Contains(string(body), `"NextToken"`) {
			_, _ = w.Write([]byte(`{"Parameters":[{"Name":"/kintsugi/portal/LOG_LEVEL","Type":"String","Version":1,"LastModifiedDate":1.7e9}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"Parameters":[{"Name":"/kintsugi/portal/DATABASE_URL","Type":"SecureString","Version":4,
			"LastModifiedDate":1700000000,"LastModifiedUser":"arn:aws:iam::1:user/ops","Description":"portal db"}],"NextToken":"page2"}`))
	}))
	defer srv.Close()
	t.Setenv("AWS_REGION", "ap-northeast-1")
	t.Setenv("AWS_ACCESS_KEY_ID", "AKIDEXAMPLE")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "secret")
	t.Setenv("AWS_CONFIG_FILE", "/nonexistent")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", "/nonexistent")

	s, err := NewSSM(context.Background(), "/kintsugi/", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	entries, warnings, err := s.List(context.Background())
	if err != nil || len(warnings) != 0 {
		t.Fatalf("list: %v %v", err, warnings)
	}
	if len(entries) != 2 || entries[0].Path != "/kintsugi/portal/DATABASE_URL" || entries[0].Version != 4 ||
		!entries[0].Secret() || entries[1].Secret() || entries[0].ModifiedBy == "" ||
		!entries[0].LastModified.Equal(time.Unix(1700000000, 0)) {
		t.Errorf("entries = %+v", entries)
	}
	for _, target := range targets {
		if target != "AmazonSSM.DescribeParameters" {
			t.Errorf("called %s: only DescribeParameters is allowed", target)
		}
	}
	if !strings.Contains(filters[0], `"Values":["/kintsugi"]`) || !strings.Contains(filters[0], `"Recursive"`) {
		t.Errorf("path filter = %s", filters[0])
	}
	cmd := s.RotateCommand(entries[0])
	if !strings.Contains(cmd, "--name '/kintsugi/portal/DATABASE_URL' --type SecureString --overwrite") || !strings.Contains(cmd, "read -rs") {
		t.Errorf("rotate command = %s", cmd)
	}
}

func TestOpenBaoListsMetadataOnly(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.Method+" "+r.URL.Path)
		mu.Unlock()
		if r.Header.Get("X-Vault-Token") != "s.test" || r.Header.Get("X-Vault-Namespace") != "team" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		write := func(v any) { _ = json.NewEncoder(w).Encode(map[string]any{"data": v}) }
		switch r.Method + " " + r.URL.Path {
		case "LIST /v1/kv/metadata/apps":
			write(map[string]any{"keys": []string{"db", "shop/"}})
		case "LIST /v1/kv/metadata/apps/shop":
			write(map[string]any{"keys": []string{"stripe-key"}})
		case "GET /v1/kv/metadata/apps/db":
			write(map[string]any{"current_version": 3, "updated_time": "2026-01-02T03:04:05Z", "custom_metadata": map[string]string{"owner": "data"}})
		case "GET /v1/kv/metadata/apps/shop/stripe-key":
			write(map[string]any{"current_version": 1, "updated_time": "2026-11-01T00:00:00Z"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	o, err := NewOpenBao(srv.URL, "s.test", "kv", "apps/", "team")
	if err != nil {
		t.Fatal(err)
	}
	entries, warnings, err := o.List(context.Background())
	if err != nil || len(warnings) != 0 {
		t.Fatalf("list: %v %v", err, warnings)
	}
	if len(entries) != 2 || entries[0].Path != "apps/db" || entries[0].Version != 3 || entries[0].Metadata["owner"] != "data" ||
		entries[1].Path != "apps/shop/stripe-key" || !entries[1].Secret() || entries[0].LastModified.Year() != 2026 {
		t.Errorf("entries = %+v", entries)
	}
	for _, p := range paths {
		if strings.Contains(p, "/data/") {
			t.Errorf("read a value path: %s", p)
		}
	}
	if !strings.Contains(o.RotateCommand(entries[0]), "bao kv patch -mount='kv' 'apps/db' FIELD=-") {
		t.Errorf("rotate = %s", o.RotateCommand(entries[0]))
	}

	// A wrong token is an error, not an empty store.
	bad, _ := NewOpenBao(srv.URL, "wrong", "kv", "apps", "team")
	if _, _, err := bad.List(context.Background()); err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("wrong token: %v", err)
	}
	if _, err := NewOpenBao("ftp://x", "t", "", "", ""); err == nil {
		t.Error("bad address accepted")
	}
}
