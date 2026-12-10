package demo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckText(t *testing.T) {
	for _, ok := range []string{
		`{"actorEmail":"avery@example.com","to":"sam@ops.example.net"}`,
		`"address":"192.0.2.10","cidr":"10.0.0.0/16","bind":"0.0.0.0:80","dns":"127.0.0.53"`,
		`"v6":"2001:db8::1","lo":"::1"`,
		`"url":"https://github.com/ccn8-caleb/infra-nexus","ci":"https://ci.example.org/run/1","self":"http://localhost:9500"`,
		`"time":"12:30:45","image":"nginx:1.27-alpine","version":"1.35.8"`,
	} {
		if got := checkText(ok); len(got) > 0 {
			t.Errorf("checkText(%s) = %v, want nothing", ok, got)
		}
	}
	for in, want := range map[string]string{
		`"actorEmail":"someone@gmail.com"`:     "email someone@gmail.com",
		`"address":"8.8.8.8"`:                  "IP address 8.8.8.8",
		`"address":"2a00:1450::200e"`:          "IP address 2a00:1450::200e",
		`"url":"https://grafana.corp.net/d/x"`: "URL host grafana.corp.net",
		`"url":"http://93.184.215.14/x"`:       "IP address 93.184.215.14",
	} {
		got := checkText(in)
		if len(got) == 0 || !strings.HasPrefix(got[0], want) {
			t.Errorf("checkText(%s) = %v, want %q first", in, got, want)
		}
	}
}

func TestCheckSiteReadsDataNotCode(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := CheckSite(dir); err == nil {
		t.Error("a directory without demo-api/manifest.json passed")
	}
	write("demo-api/manifest.json", `{}`)
	write("demo-api/admin/0001.json", `{"email":"real@corp.example.co"}`)
	write("index.html", `<a href="https://tracker.invalid.io/">x</a>`)
	write("_astro/monaco.js", `"https://www.w3.org/2000/svg" "dev@microsoft.com"`)
	got, err := CheckSite(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !strings.HasPrefix(got[0], "demo-api/admin/0001.json: email") || !strings.HasPrefix(got[1], "index.html: URL host tracker.invalid.io") {
		t.Errorf("CheckSite = %q", got)
	}
}
