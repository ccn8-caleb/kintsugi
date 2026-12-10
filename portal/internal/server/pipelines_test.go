package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/auth"
)

// The fixtures are real bh v0.1.19 reports (internal/pipeline/testdata): the
// GitHub one is pipeline 42 with six records, two of them failed.
func bhFixture(t *testing.T, name string) json.RawMessage {
	t.Helper()
	data, err := os.ReadFile("../pipeline/testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func testRepo() string { return "test/pipelines-" + auth.RandomToken()[:8] }

func (c *client) uploadBhReport(repo string, report json.RawMessage) response {
	c.t.Helper()
	return c.do("POST", "/api/v1/cli/pipeline-report?repository="+url.QueryEscape(repo), report,
		"Authorization", "Bearer "+testCLIToken)
}

// freshReport is a one-record GitHub report for pipeline `pipeline`, started now.
func freshReport(pipeline, outcome string, started time.Time) json.RawMessage {
	exit := 0
	if outcome == "failed" {
		exit = 1
	}
	return json.RawMessage(fmt.Sprintf(`{"schema":1,"records":[{"name":"terraform plan","run_id":"run-%s","command":["terraform","plan"],
		"dir":".","started":%q,"duration_ms":2500,"exit_code":%d,"outcome":%q,"bh_version":"0.1.19",
		"ci":{"platform":"github","pipeline":%q,"job":"plan","commit":"abc","ref":"main","url":"https://github.com/o/r/actions/runs/1"}}]}`,
		pipeline, started.UTC().Format(time.RFC3339), exit, outcome, pipeline))
}

func TestPipelineReportUploadAndRead(t *testing.T) {
	env := newTestEnv(t)
	cli := env.client()
	viewer := env.client()
	viewer.mustLogin(env.createUser(roleViewer, testTOTPSecret), testTOTPSecret)
	repo := testRepo()

	r := cli.uploadBhReport(repo, bhFixture(t, "bh-0.1.19-github.json"))
	expectStatus(t, "upload", r, http.StatusOK)
	if r.Body["added"] != float64(6) || r.Body["skipped"] != float64(0) {
		t.Fatalf("first upload: %v", r.Body)
	}
	// A later job re-uploads the shared report: nothing is stored twice.
	r = cli.uploadBhReport(repo, bhFixture(t, "bh-0.1.19-github.json"))
	expectStatus(t, "upload again", r, http.StatusOK)
	if r.Body["added"] != float64(0) || r.Body["skipped"] != float64(6) {
		t.Fatalf("second upload: %v", r.Body)
	}

	// Every upload is in the audit log.
	var uploads int
	if err := env.pool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM audit_logs WHERE action = 'pipeline.report_received' AND target = $1`, repo).Scan(&uploads); err != nil {
		t.Fatal(err)
	}
	if uploads != 2 {
		t.Errorf("want 2 audit entries, got %d", uploads)
	}

	r = viewer.do("GET", "/api/v1/pipelines?repository="+url.QueryEscape(repo), nil)
	expectStatus(t, "list", r, http.StatusOK)
	runs := r.Body["runs"].([]any)
	if len(runs) != 1 {
		t.Fatalf("want 1 run, got %v", runs)
	}
	run := runs[0].(map[string]any)
	for k, want := range map[string]any{
		"runKey": "ci:github:42", "steps": float64(6), "failed": float64(2), "outcome": "failed",
		"ref": "development", "platform": "github", "url": "https://github.com/example/infra/actions/runs/12345678",
	} {
		if run[k] != want {
			t.Errorf("run %s = %v, want %v", k, run[k], want)
		}
	}
	if !contains(r.Body["repositories"].([]any), repo) {
		t.Errorf("repository not listed: %v", r.Body["repositories"])
	}

	r = viewer.do("GET", "/api/v1/pipelines/run?repository="+url.QueryEscape(repo)+"&key=ci:github:42", nil)
	expectStatus(t, "run", r, http.StatusOK)
	records := r.Body["records"].([]any)
	if len(records) != 6 {
		t.Fatalf("want 6 records, got %d", len(records))
	}
	// In the order they ran (the report's order): bh records start times to the
	// second, so four of them share one.
	var order []string
	for _, x := range records {
		m := x.(map[string]any)
		order = append(order, m["name"].(string)+" "+m["dir"].(string))
	}
	if got, want := strings.Join(order, ", "), "true ., sh mods/a, sh mods/b, deploy -var secret ., terraform test mods/a, terraform test mods/b"; got != want {
		t.Errorf("record order:\n got %s\nwant %s", got, want)
	}
	var tf map[string]any
	for _, x := range records {
		if m := x.(map[string]any); m["name"] == "terraform test" && m["dir"] == "mods/b" {
			tf = m
		}
	}
	if tf == nil || tf["summary"].(map[string]any)["passed"] != float64(3) || tf["job"] != "test" {
		t.Errorf("terraform test record: %v", tf)
	}

	r = viewer.do("GET", "/api/v1/pipelines/run?repository="+url.QueryEscape(repo)+"&key=ci:github:999", nil)
	expectStatus(t, "missing run", r, http.StatusNotFound)

	r = viewer.do("GET", "/api/v1/pipelines/steps?repository="+url.QueryEscape(repo), nil)
	expectStatus(t, "steps", r, http.StatusOK)
	steps := map[string]map[string]any{}
	for _, x := range r.Body["steps"].([]any) {
		m := x.(map[string]any)
		steps[m["name"].(string)] = m
	}
	// The --each run's two directories count as one step in the run, failed.
	if sh := steps["sh"]; sh == nil || sh["runs"] != float64(1) || sh["failed"] != float64(1) {
		t.Errorf("sh step: %v", steps["sh"])
	}
	if len(steps) != 4 {
		t.Errorf("want 4 step names, got %v", steps)
	}
}

func TestPipelineRunsFilterAndPage(t *testing.T) {
	env := newTestEnv(t)
	cli := env.client()
	viewer := env.client()
	viewer.mustLogin(env.createUser(roleViewer, testTOTPSecret), testTOTPSecret)
	repo := testRepo()
	now := time.Now().Add(-time.Hour)
	expectStatus(t, "upload 1", cli.uploadBhReport(repo, freshReport("1", "ok", now)), http.StatusOK)
	expectStatus(t, "upload 2", cli.uploadBhReport(repo, freshReport("2", "failed", now.Add(time.Minute))), http.StatusOK)
	expectStatus(t, "upload 3", cli.uploadBhReport(repo, freshReport("3", "ok", now.Add(2*time.Minute))), http.StatusOK)

	base := "/api/v1/pipelines?repository=" + url.QueryEscape(repo)
	r := viewer.do("GET", base+"&outcome=failed", nil)
	expectStatus(t, "failed only", r, http.StatusOK)
	if runs := r.Body["runs"].([]any); len(runs) != 1 || runs[0].(map[string]any)["runKey"] != "ci:github:2" {
		t.Errorf("failed only: %v", runs)
	}

	r = viewer.do("GET", base+"&limit=2", nil)
	expectStatus(t, "page 1", r, http.StatusOK)
	runs := r.Body["runs"].([]any)
	if len(runs) != 2 || runs[0].(map[string]any)["runKey"] != "ci:github:3" || r.Body["next"] == nil {
		t.Fatalf("page 1: %v next %v", runs, r.Body["next"])
	}
	r = viewer.do("GET", base+"&limit=2&before="+url.QueryEscape(r.Body["next"].(string)), nil)
	expectStatus(t, "page 2", r, http.StatusOK)
	if runs := r.Body["runs"].([]any); len(runs) != 1 || runs[0].(map[string]any)["runKey"] != "ci:github:1" || r.Body["next"] != nil {
		t.Errorf("page 2: %v next %v", runs, r.Body["next"])
	}
}

func TestPipelineReportAccessAndValidation(t *testing.T) {
	env := newTestEnv(t)
	cli := env.client()
	anon := env.client()
	viewer := env.client()
	viewer.mustLogin(env.createUser(roleViewer, testTOTPSecret), testTOTPSecret)
	repo := testRepo()
	report := bhFixture(t, "bh-0.1.19-local.json")

	// The upload takes the CLI token only, not a session.
	expectStatus(t, "no token", anon.do("POST", "/api/v1/cli/pipeline-report?repository="+repo, report), http.StatusUnauthorized)
	expectStatus(t, "session, no token", viewer.do("POST", "/api/v1/cli/pipeline-report?repository="+repo, report), http.StatusUnauthorized)
	expectStatus(t, "wrong token", anon.do("POST", "/api/v1/cli/pipeline-report?repository="+repo, report, "Authorization", "Bearer nope"), http.StatusUnauthorized)
	for _, path := range []string{"/api/v1/pipelines", "/api/v1/pipelines/run?repository=a/b&key=x", "/api/v1/pipelines/steps?repository=a/b"} {
		expectStatus(t, "anonymous "+path, anon.do("GET", path, nil), http.StatusUnauthorized)
	}

	bad := map[string]struct {
		repo   string
		report json.RawMessage
		want   string
	}{
		"no repository":     {"", report, "repository"},
		"bad repository":    {"just-a-name", report, "repository"},
		"newer schema":      {repo, json.RawMessage(`{"schema":2,"records":[]}`), "schema 2"},
		"not a report":      {repo, json.RawMessage(`{"command":"ci"}`), "not a bh report"},
		"javascript ci url": {repo, json.RawMessage(strings.Replace(string(freshReport("9", "ok", time.Now())), "https://github.com/o/r/actions/runs/1", "javascript:alert(1)", 1)), "ci.url"},
	}
	for name, c := range bad {
		r := cli.uploadBhReport(c.repo, c.report)
		expectStatus(t, name, r, http.StatusBadRequest)
		if msg, _ := r.Body["error"].(string); !strings.Contains(msg, c.want) {
			t.Errorf("%s: error %q, want it to mention %q", name, msg, c.want)
		}
	}
	var stored int
	if err := env.pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM pipeline_records WHERE repository = $1`, repo).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 0 {
		t.Errorf("rejected reports stored %d records", stored)
	}

	expectStatus(t, "bad list repository", viewer.do("GET", "/api/v1/pipelines?repository=../x", nil), http.StatusBadRequest)
	expectStatus(t, "bad before", viewer.do("GET", "/api/v1/pipelines?before=yesterday", nil), http.StatusBadRequest)
	expectStatus(t, "steps without repository", viewer.do("GET", "/api/v1/pipelines/steps", nil), http.StatusBadRequest)
}

func TestPipelineRetentionAndCard(t *testing.T) {
	env := newTestEnv(t)
	cli := env.client()
	viewer := env.client()
	viewer.mustLogin(env.createUser(roleViewer, testTOTPSecret), testTOTPSecret)
	repo := testRepo()
	expectStatus(t, "old run", cli.uploadBhReport(repo, freshReport("old", "ok", time.Now().Add(-48*time.Hour))), http.StatusOK)
	expectStatus(t, "new run", cli.uploadBhReport(repo, freshReport("new", "failed", time.Now().Add(-time.Minute))), http.StatusOK)

	expectStatus(t, "choose card", viewer.do("PUT", "/api/v1/me/dashboard", map[string]any{"cards": []string{"pipelines"}}), http.StatusOK)
	r := viewer.do("GET", "/api/v1/dashboard", nil)
	expectStatus(t, "dashboard", r, http.StatusOK)
	card := r.Body["cards"].([]any)[0].(map[string]any)
	if card["id"] != "pipelines" || card["tone"] != "fail" || !strings.Contains(card["detail"].(string), "failed") {
		t.Errorf("pipelines card: %v", card)
	}

	if _, err := env.store.PrunePipelineRecords(context.Background(), 24*time.Hour); err != nil {
		t.Fatal(err)
	}
	r = viewer.do("GET", "/api/v1/pipelines?repository="+url.QueryEscape(repo), nil)
	expectStatus(t, "after prune", r, http.StatusOK)
	if runs := r.Body["runs"].([]any); len(runs) != 1 || runs[0].(map[string]any)["runKey"] != "ci:github:new" {
		t.Errorf("after prune: %v", runs)
	}
}

func contains(list []any, v any) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func TestStepDuration(t *testing.T) {
	for ms, want := range map[int64]string{400: "0.4s", 12_345: "12.3s", 245_000: "4m 05s", 3_720_000: "1h 02m"} {
		if got := stepDuration(ms); got != want {
			t.Errorf("stepDuration(%d) = %q, want %q", ms, got, want)
		}
	}
}
