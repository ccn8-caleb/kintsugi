package pipeline

import (
	"os"
	"strings"
	"testing"
	"time"
)

// The testdata reports were written by bh v0.1.19 (`bh run --report`), on a
// terminal (local) and with GitHub Actions variables set (github): an --each
// run with one failing directory, a command with secret-looking arguments,
// and terraform test with its summary.
var fixtureTime = time.Date(2026, 12, 10, 5, 0, 0, 0, time.UTC)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestParseRealReports(t *testing.T) {
	local, err := Parse(readFixture(t, "bh-0.1.19-local.json"), fixtureTime)
	if err != nil {
		t.Fatal(err)
	}
	if len(local) != 1 || local[0].CI != nil || local[0].RunKey() != "run:"+local[0].RunID {
		t.Fatalf("local record: %+v", local)
	}

	recs, err := Parse(readFixture(t, "bh-0.1.19-github.json"), fixtureTime)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 6 {
		t.Fatalf("want 6 records, got %d", len(recs))
	}
	for _, r := range recs {
		if r.RunKey() != "ci:github:42" {
			t.Errorf("%s: run key %q", r.Name, r.RunKey())
		}
		if r.CI.URL != "https://github.com/example/infra/actions/runs/12345678" || r.CI.Ref != "development" {
			t.Errorf("%s: ci %+v", r.Name, r.CI)
		}
		if r.Started.Location() != time.UTC {
			t.Errorf("%s: started not in UTC", r.Name)
		}
		if strings.Contains(string(r.Raw), "s3cret") {
			t.Errorf("%s: secret in raw record", r.Name)
		}
	}
	// The --each run: one record per directory, the same run id.
	if recs[1].RunID != recs[2].RunID || recs[1].Dir != "mods/a" || recs[2].Dir != "mods/b" || recs[2].Outcome != Failed {
		t.Errorf("--each records: %+v / %+v", recs[1], recs[2])
	}
	tf := recs[5]
	if tf.Name != "terraform test" || tf.Summary["passed"] != 3 || tf.Summary["skipped"] != 1 || tf.OmittedArgs != 1 {
		t.Errorf("terraform record: %+v", tf)
	}
	if !strings.Contains(string(tf.Raw), `"summary":{`) {
		t.Errorf("raw record not kept: %s", tf.Raw)
	}
}

func TestParseKeepsUnknownFields(t *testing.T) {
	report := `{"schema":1,"future":true,"records":[{"name":"deploy","run_id":"r1","command":["bh","release","deploy"],"dir":".",
		"started":"2026-12-10T04:00:00Z","duration_ms":5,"exit_code":0,"outcome":"ok","bh_version":"0.2.0",
		"deploy":{"target":"ecs","previous_image":"app:1"}}]}`
	recs, err := Parse([]byte(report), fixtureTime)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(recs[0].Raw), `"previous_image":"app:1"`) {
		t.Errorf("unknown field dropped: %s", recs[0].Raw)
	}
}

func TestParseEmptyReport(t *testing.T) {
	recs, err := Parse([]byte(`{"schema":1,"records":[]}`), fixtureTime)
	if err != nil || len(recs) != 0 {
		t.Fatalf("%v %v", recs, err)
	}
}

func TestParseRejects(t *testing.T) {
	const ok = `"name":"t","run_id":"r1","command":["t"],"dir":".","started":"2026-12-10T04:00:00Z","duration_ms":5,"exit_code":0,"outcome":"ok","bh_version":"0.1.19"`
	rec := func(extra string) string { return `{"schema":1,"records":[{` + ok + extra + `}]}` }
	cases := map[string]struct{ report, want string }{
		"not JSON":            {`schema: 1`, "not a bh report"},
		"no schema":           {`{"records":[]}`, "no schema"},
		"newer schema":        {`{"schema":2,"records":[]}`, "schema 2 is not supported"},
		"unknown outcome":     {rec(`,"outcome":"maybe"`), "outcome"},
		"no run id":           {rec(`,"run_id":""`), "run_id"},
		"future start":        {rec(`,"started":"2027-01-01T00:00:00Z"`), "plausible"},
		"negative duration":   {rec(`,"duration_ms":-1`), "duration_ms"},
		"javascript url":      {rec(`,"ci":{"platform":"github","url":"javascript:alert(1)"}`), "ci.url"},
		"ci without platform": {rec(`,"ci":{"pipeline":"1"}`), "ci.platform"},
		"NUL in a field":      {rec(`,"extra":"a\u0000b"`), "NUL"},
		"long name":           {rec(`,"name":"` + strings.Repeat("x", 201) + `"`), "name"},
		"wrong type":          {rec(`,"exit_code":"0"`), "record 0"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(c.report), fixtureTime)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("want error containing %q, got %v", c.want, err)
			}
		})
	}
}

func TestParseTooManyRecords(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"schema":1,"records":[`)
	for i := 0; i <= MaxRecords; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString("{}")
	}
	b.WriteString("]}")
	if _, err := Parse([]byte(b.String()), fixtureTime); err == nil || !strings.Contains(err.Error(), "too many records") {
		t.Errorf("got %v", err)
	}
}

func TestValidRepository(t *testing.T) {
	for name, want := range map[string]bool{
		"ccn8-caleb/infra-nexus": true,
		"group/sub/repo":         true,
		"repo":                   false,
		"owner/../etc":           false,
		"owner/repo?x=1":         false,
		"":                       false,
		"/repo":                  false,
	} {
		if got := ValidRepository(name); got != want {
			t.Errorf("ValidRepository(%q) = %v, want %v", name, got, want)
		}
	}
}
