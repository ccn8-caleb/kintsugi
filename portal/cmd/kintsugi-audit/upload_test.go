package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUploadBhReport(t *testing.T) {
	report := []byte(`{"schema":1,"records":[{"name":"t","future_field":{"kept":true}}]}`)
	file := filepath.Join(t.TempDir(), "bh-report.json")
	if err := os.WriteFile(file, report, 0o644); err != nil {
		t.Fatal(err)
	}
	var gotPath, gotAuth string
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.RequestURI(), r.Header.Get("Authorization")
		gotBody, _ = io.ReadAll(r.Body)
		_, _ = w.Write([]byte(`{"status":"recorded","records":1,"added":1,"skipped":0}`))
	}))
	defer srv.Close()

	t.Setenv("GITHUB_REPOSITORY", "owner/repo")
	var out, errOut bytes.Buffer
	code := uploadBhReport([]string{"-portal", srv.URL, "-token", "tok", file}, &out, &errOut)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if gotPath != "/api/v1/cli/pipeline-report?repository=owner%2Frepo" || gotAuth != "Bearer tok" {
		t.Errorf("request: %s %s", gotPath, gotAuth)
	}
	if !bytes.Equal(gotBody, report) {
		t.Errorf("body changed on the way: %s", gotBody)
	}
	if !strings.Contains(out.String(), "1 records (1 new, 0 already there)") {
		t.Errorf("output: %s", out.String())
	}
}

func TestUploadBhReportFailures(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.json")
	notJSON := filepath.Join(dir, "bad.json")
	_ = os.WriteFile(good, []byte(`{"schema":1,"records":[]}`), 0o644)
	_ = os.WriteFile(notJSON, []byte(`==> terraform test: ok`), 0o644)
	refusing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"bh report schema 2 is not supported"}`))
	}))
	defer refusing.Close()

	t.Setenv("GITHUB_REPOSITORY", "")
	t.Setenv("CI_PROJECT_PATH", "")
	t.Setenv("BH_REPORT", "")
	cases := map[string]struct {
		args []string
		want string
	}{
		"no file":        {[]string{"-repository", "o/r"}, "no report"},
		"no repository":  {[]string{good}, "no repository"},
		"missing file":   {[]string{"-repository", "o/r", filepath.Join(dir, "nope.json")}, "reading the report"},
		"not JSON":       {[]string{"-repository", "o/r", notJSON}, "not JSON"},
		"two files":      {[]string{"-repository", "o/r", good, good}, "one report file"},
		"portal refuses": {[]string{"-repository", "o/r", "-portal", refusing.URL, good}, "schema 2 is not supported"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if code := uploadBhReport(c.args, &out, &errOut); code != exitError {
				t.Errorf("exit %d, want %d", code, exitError)
			}
			if !strings.Contains(errOut.String(), c.want) {
				t.Errorf("stderr %q, want it to mention %q", errOut.String(), c.want)
			}
		})
	}
}

func TestUploadBhReportUsesBhReportVariable(t *testing.T) {
	file := filepath.Join(t.TempDir(), "r.json")
	_ = os.WriteFile(file, []byte(`{"schema":1,"records":[]}`), 0o644)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"records":0,"added":0,"skipped":0}`))
	}))
	defer srv.Close()
	t.Setenv("BH_REPORT", file)
	t.Setenv("CI_PROJECT_PATH", "group/sub/repo")
	t.Setenv("GITHUB_REPOSITORY", "")
	var out, errOut bytes.Buffer
	if code := uploadBhReport([]string{"-portal", srv.URL}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "for group/sub/repo") {
		t.Errorf("output: %s", out.String())
	}
}
