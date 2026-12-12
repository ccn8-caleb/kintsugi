package server

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/auth"
	"github.com/ccn8-caleb/kintsugi/portal/internal/config"
	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
	"github.com/ccn8-caleb/kintsugi/portal/internal/github"
	"github.com/ccn8-caleb/kintsugi/portal/internal/github/githubtest"
)

const testGitHubToken = "github_pat_server_test_secret"

// githubEnv is a portal whose one source covers a fresh repository on a fake
// GitHub. The repository name is new each test: the tests share a database.
func githubEnv(t *testing.T) (*testEnv, *githubtest.Server, string) {
	t.Helper()
	f := githubtest.New(t, testGitHubToken)
	repo := "test/gh-" + strings.ToLower(auth.RandomToken()[:8])
	now := time.Now().UTC().Truncate(time.Second)
	f.Repos[repo] = &githubtest.Repo{
		DefaultBranch: "development",
		Branches:      map[string]string{"development": "d1", "master": "m1", "feat/x": "f1", "old/z": "z1"},
		Compare: map[string][2]int{"development...master": {0, 1}, "development...feat/x": {2, 0}, "master...development": {1, 0},
			"development...old/z": {0, 5}},
		Pulls: []githubtest.Pull{
			{Number: 4, Title: "<script>alert(1)</script> Add x", Author: "dev", HeadRef: "feat/x", HeadSHA: "f1", HeadRepo: repo,
				BaseRef: "development", State: "open", CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Minute)},
			{Number: 2, Title: "Merged", Author: "dev", HeadRef: "fix/y", HeadSHA: "y1", HeadRepo: repo, BaseRef: "development",
				State: "closed", CreatedAt: now.Add(-3 * time.Hour), UpdatedAt: now.Add(-2 * time.Hour),
				ClosedAt: ptrTime(now.Add(-2 * time.Hour)), MergedAt: ptrTime(now.Add(-2 * time.Hour))},
		},
		Runs: []githubtest.Run{
			{ID: 11, Name: "CI", Event: "pull_request", HeadSHA: "f1", HeadBranch: "feat/x", Status: "in_progress", StartedAt: now, UpdatedAt: now},
			{ID: 12, Name: "CI", Event: "push", HeadSHA: "d1", HeadBranch: "development", Status: "completed", Conclusion: "success", StartedAt: now, UpdatedAt: now},
		},
		Jobs:      map[int64][]githubtest.Job{12: {{Name: "go", Status: "completed", Conclusion: "success"}}},
		Releases:  []string{"v1.0.0"},
		Tags:      []string{"v1.0.0"},
		Artifacts: map[int64][]githubtest.Artifact{12: {{ID: 1, Name: "bh-report-go", Zip: reportZip(t)}}},
	}
	env := newTestEnv(t, func(c *config.Config) {
		c.GitHubSources = []github.Source{{Name: "test", TokenEnv: "GITHUB_TOKEN_TEST", Repositories: []string{repo}, Token: testGitHubToken}}
		c.GitHubAPIURL = f.URL
		c.GitHubRetention = 365 * 24 * time.Hour
	})
	return env, f, repo
}

func ptrTime(t time.Time) *time.Time { return &t }

// reportZip is an artifact holding the sample bh report (pipeline 42, six records).
func reportZip(t *testing.T) []byte {
	t.Helper()
	report, err := os.ReadFile("../pipeline/testdata/bh-0.1.19-github.json")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("bh-report.json")
	if err == nil {
		_, err = w.Write(report)
	}
	if err == nil {
		err = zw.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestGitHubSyncAndRead(t *testing.T) {
	env, f, repo := githubEnv(t)
	operator := env.client()
	opEmail := env.createUser(roleOperator, testTOTPSecret)
	operator.mustLogin(opEmail, testTOTPSecret)
	viewer := env.client()
	viewer.mustLogin(env.createUser(roleViewer, testTOTPSecret), testTOTPSecret)

	// Only operators may ask for a sync; anonymous callers get nothing.
	expectStatus(t, "viewer sync", viewer.do("POST", "/api/v1/github/sync", nil), http.StatusForbidden)
	expectStatus(t, "anonymous sync", env.client().do("POST", "/api/v1/github/sync", nil), http.StatusUnauthorized)
	expectStatus(t, "anonymous read", env.client().do("GET", "/api/v1/github/repositories", nil), http.StatusUnauthorized)
	expectStatus(t, "bad name", operator.do("POST", "/api/v1/github/sync", map[string]any{"repositories": []string{"../x"}}), http.StatusBadRequest)
	expectStatus(t, "not covered", operator.do("POST", "/api/v1/github/sync", map[string]any{"repositories": []string{"other/repo"}}), http.StatusBadRequest)

	r := operator.do("POST", "/api/v1/github/sync", map[string]any{"repositories": []string{repo}})
	expectStatus(t, "sync", r, http.StatusOK)
	results, _ := r.Body["results"].([]any)
	if len(results) != 1 || results[0].(map[string]any)["error"] != nil {
		t.Fatalf("sync results: %s", r.Raw)
	}
	if strings.Contains(r.Raw, testGitHubToken) {
		t.Fatal("token in the response")
	}
	var audits int
	if err := env.pool.QueryRow(context.Background(), `
		SELECT COUNT(*) FROM audit_logs WHERE action = 'github.sync_requested' AND actor_email = $1 AND target = $2`,
		opEmail, repo).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("audit entries: %d %v", audits, err)
	}

	r = viewer.do("GET", "/api/v1/github/repositories", nil)
	expectStatus(t, "list", r, http.StatusOK)
	if r.Body["enabled"] != true {
		t.Fatalf("list: %s", r.Raw)
	}
	var found map[string]any
	for _, x := range r.Body["repositories"].([]any) {
		if m := x.(map[string]any); m["fullName"] == repo {
			found = m
		}
	}
	if found == nil || found["openPullRequests"] != float64(1) || found["unreleasedCommits"] != float64(1) ||
		found["latestRelease"] != "v1.0.0" || found["defaultBranchCi"] != "success" || found["syncError"] != "" ||
		found["source"] != "test" || found["failingPullRequests"] != float64(0) {
		t.Fatalf("repository: %v", found)
	}
	// feat/x has an open pull request, and development and master are the
	// release branches: only old/z is idle (merged, 5 behind).
	idle, _ := found["branchesWithoutPullRequest"].([]any)
	if len(idle) != 1 {
		t.Fatalf("branches without a pull request: %v", found["branchesWithoutPullRequest"])
	}
	if b := idle[0].(map[string]any); b["name"] != "old/z" || b["ahead"] != float64(0) || b["behind"] != float64(5) || b["headSha"] != "z1" {
		t.Fatalf("idle branch: %v", b)
	}

	r = viewer.do("GET", "/api/v1/github/repositories/"+repo, nil)
	expectStatus(t, "detail", r, http.StatusOK)
	// The push run's bh report was imported into Pipelines, and the run links to it.
	var pushRun map[string]any
	for _, x := range r.Body["runs"].([]any) {
		if m := x.(map[string]any); m["id"] == float64(12) {
			pushRun = m
		}
	}
	if pushRun == nil || pushRun["pipelineRunKey"] != "ci:github:42" {
		t.Fatalf("run 12: %v", pushRun)
	}
	p := viewer.do("GET", "/api/v1/pipelines?repository="+repo, nil)
	expectStatus(t, "pipelines", p, http.StatusOK)
	if runs, _ := p.Body["runs"].([]any); len(runs) != 1 || runs[0].(map[string]any)["runKey"] != "ci:github:42" {
		t.Fatalf("imported pipeline runs: %s", p.Raw)
	}
	var imports int
	if err := env.pool.QueryRow(context.Background(), `
		SELECT COUNT(*) FROM pipeline_records WHERE repository = $1 AND received_via = 'import'`, repo).Scan(&imports); err != nil || imports != 6 {
		t.Fatalf("imported records: %d %v", imports, err)
	}
	if err := env.pool.QueryRow(context.Background(), `
		SELECT COUNT(*) FROM audit_logs WHERE action = 'pipeline.report_received' AND actor_email = 'github-sync' AND target = $1`,
		repo).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("import audit entries: %d %v", audits, err)
	}
	branches := r.Body["branches"].([]any)
	if len(branches) != 4 || branches[0].(map[string]any)["name"] != "development" {
		t.Fatalf("branches: %v", branches)
	}
	pulls := r.Body["pullRequests"].([]any)
	if len(pulls) != 2 {
		t.Fatalf("pulls: %v", pulls)
	}
	open := pulls[0].(map[string]any)
	if open["number"] != float64(4) || open["ciState"] != "pending" || open["title"] != "<script>alert(1)</script> Add x" {
		t.Fatalf("open pull: %v", open)
	}
	if merged := pulls[1].(map[string]any); merged["state"] != "merged" {
		t.Fatalf("merged pull: %v", merged)
	}
	runs := r.Body["runs"].([]any)
	if len(runs) != 2 {
		t.Fatalf("runs: %v", runs)
	}
	if syncs := r.Body["syncs"].([]any); len(syncs) != 1 || syncs[0].(map[string]any)["trigger"] != "request" {
		t.Fatalf("syncs: %v", syncs)
	}
	expectStatus(t, "unknown repo", viewer.do("GET", "/api/v1/github/repositories/nobody/nothing", nil), http.StatusNotFound)

	r = viewer.do("GET", "/api/v1/github/pull-requests?state=open&repository="+repo, nil)
	expectStatus(t, "pulls", r, http.StatusOK)
	if got := r.Body["pullRequests"].([]any); len(got) != 1 {
		t.Fatalf("open pulls: %s", r.Raw)
	}
	expectStatus(t, "bad state", viewer.do("GET", "/api/v1/github/pull-requests?state=everything", nil), http.StatusBadRequest)
	expectStatus(t, "bad since", viewer.do("GET", "/api/v1/github/pull-requests?since=yesterday", nil), http.StatusBadRequest)

	// The run finishes and fails, the branch goes, a second sync picks it up.
	f.Mu.Lock()
	gr := f.Repos[repo]
	gr.Runs[0].Status, gr.Runs[0].Conclusion, gr.Runs[0].UpdatedAt = "completed", "failure", time.Now().UTC()
	delete(gr.Branches, "feat/x")
	f.Mu.Unlock()
	expectStatus(t, "second sync", operator.do("POST", "/api/v1/github/sync", nil), http.StatusOK)
	r = viewer.do("GET", "/api/v1/github/repositories/"+repo, nil)
	if len(r.Body["branches"].([]any)) != 3 {
		t.Fatalf("deleted branch still listed: %v", r.Body["branches"])
	}
	if open := r.Body["pullRequests"].([]any)[0].(map[string]any); open["ciState"] != "failure" {
		t.Fatalf("after the run failed: %v", open)
	}
}

func TestGitHubSyncOff(t *testing.T) {
	env := newTestEnv(t)
	operator := env.client()
	operator.mustLogin(env.createUser(roleOperator, testTOTPSecret), testTOTPSecret)
	r := operator.do("POST", "/api/v1/github/sync", nil)
	expectStatus(t, "sync while off", r, http.StatusConflict)
	r = operator.do("GET", "/api/v1/github/repositories", nil)
	expectStatus(t, "list while off", r, http.StatusOK)
	if r.Body["enabled"] != false || r.Body["message"] == nil {
		t.Fatalf("list while off: %s", r.Raw)
	}
}

func TestGitHubSyncErrorIsStored(t *testing.T) {
	env, f, repo := githubEnv(t)
	f.FailPrefix, f.FailStatus = "/repos/"+repo+"/branches", http.StatusInternalServerError
	operator := env.client()
	operator.mustLogin(env.createUser(roleOperator, testTOTPSecret), testTOTPSecret)
	r := operator.do("POST", "/api/v1/github/sync", nil)
	expectStatus(t, "sync", r, http.StatusOK)
	r = operator.do("GET", "/api/v1/github/repositories/"+repo, nil)
	expectStatus(t, "detail", r, http.StatusOK)
	rep := r.Body["repository"].(map[string]any)
	if rep["syncError"] == "" || rep["syncedAt"] != nil || rep["latestRelease"] != "v1.0.0" {
		t.Fatalf("repository after a failed sync: %v", rep)
	}
}

func TestGitHubSyncIntervalSetting(t *testing.T) {
	env, _, repo := githubEnv(t)
	ctx := context.Background()
	t.Cleanup(func() { _ = env.store.DeleteSetting(ctx, githubIntervalKey) })
	admin := env.client()
	adminEmail := env.createUser(roleAdmin, testTOTPSecret)
	admin.mustLogin(adminEmail, testTOTPSecret)
	viewer := env.client()
	viewer.mustLogin(env.createUser(roleViewer, testTOTPSecret), testTOTPSecret)
	operator := env.client()
	operator.mustLogin(env.createUser(roleOperator, testTOTPSecret), testTOTPSecret)

	// Not synced yet: one repository, assumed to cost assumedRequestsPerRepo.
	r := viewer.do("GET", "/api/v1/settings/github-sync", nil)
	expectStatus(t, "get", r, http.StatusOK)
	if r.Body["enabled"] != true || r.Body["fromSetting"] != false || r.Body["intervalMinutes"] != float64(0) {
		t.Fatalf("get: %s", r.Raw) // githubEnv leaves GITHUB_SYNC_INTERVAL at 0
	}
	src := r.Body["sources"].([]any)[0].(map[string]any)
	if src["repositories"] != float64(1) || src["measured"] != float64(0) || src["countedPerSync"] != float64(assumedRequestsPerRepo) ||
		src["rateLimit"] != float64(assumedRateLimit) || src["rateLimitSeen"] != false {
		t.Fatalf("source before a sync: %v", src)
	}

	expectStatus(t, "viewer put", viewer.do("PUT", "/api/v1/settings/github-sync", map[string]any{"intervalMinutes": 10}), http.StatusForbidden)
	expectStatus(t, "operator put", operator.do("PUT", "/api/v1/settings/github-sync", map[string]any{"intervalMinutes": 10}), http.StatusForbidden)
	expectStatus(t, "too long", admin.do("PUT", "/api/v1/settings/github-sync", map[string]any{"intervalMinutes": 1441}), http.StatusBadRequest)
	expectStatus(t, "negative", admin.do("PUT", "/api/v1/settings/github-sync", map[string]any{"intervalMinutes": -1}), http.StatusBadRequest)

	r = admin.do("PUT", "/api/v1/settings/github-sync", map[string]any{"intervalMinutes": 15})
	expectStatus(t, "set 15", r, http.StatusOK)
	if r.Body["intervalMinutes"] != float64(15) || r.Body["fromSetting"] != true || env.srv.githubInterval.Load() != 15 {
		t.Fatalf("after set: %s", r.Raw)
	}
	var audit string
	if err := env.pool.QueryRow(ctx, `
		SELECT metadata::text FROM audit_logs WHERE action = 'settings.github_sync_interval' AND actor_email = $1
		ORDER BY created_at DESC LIMIT 1`, adminEmail).Scan(&audit); err != nil || !strings.Contains(audit, `"to": 15`) {
		t.Fatalf("audit: %q %v", audit, err)
	}

	// Measured syncs: 500 requests, 100 of them free 304s, so 400 counted
	// each: 12,000 an hour every 2 minutes (over 4,800 usable), 4,800 every 5.
	for i := 0; i < 3; i++ {
		if _, err := env.pool.Exec(ctx, `
			INSERT INTO github_repositories (full_name, source) VALUES ($1, 'test') ON CONFLICT DO NOTHING;`, repo); err != nil {
			t.Fatal(err)
		}
		if _, err := env.pool.Exec(ctx, `
			INSERT INTO github_sync_results (repository, started_at, trigger, duration_ms, requests, not_modified, rate_limit)
			VALUES ($1, NOW() - make_interval(mins => $2), 'schedule', 1000, 500, 100, 5000)`, repo, i); err != nil {
			t.Fatal(err)
		}
	}
	r = viewer.do("GET", "/api/v1/settings/github-sync", nil)
	src = r.Body["sources"].([]any)[0].(map[string]any)
	if src["measured"] != float64(1) || src["countedPerSync"] != float64(400) || src["worstPerSync"] != float64(500) || src["rateLimitSeen"] != true {
		t.Fatalf("measured source: %v", src)
	}
	r = admin.do("PUT", "/api/v1/settings/github-sync", map[string]any{"intervalMinutes": 2})
	expectStatus(t, "over the limit", r, http.StatusBadRequest)
	if !strings.Contains(r.Raw, "12000 requests an hour") || env.srv.githubInterval.Load() != 15 {
		t.Fatalf("refusal: %s", r.Raw)
	}
	expectStatus(t, "within the limit", admin.do("PUT", "/api/v1/settings/github-sync", map[string]any{"intervalMinutes": 5}), http.StatusOK)
	expectStatus(t, "off", admin.do("PUT", "/api/v1/settings/github-sync", map[string]any{"intervalMinutes": 0}), http.StatusOK)

	r = admin.do("PUT", "/api/v1/settings/github-sync", map[string]any{"intervalMinutes": nil})
	expectStatus(t, "back to the default", r, http.StatusOK)
	if r.Body["fromSetting"] != false || r.Body["intervalMinutes"] != r.Body["defaultMinutes"] {
		t.Fatalf("after reset: %s", r.Raw)
	}
}

func TestPullRequestsCard(t *testing.T) {
	two := 2
	var card Card
	pullRequestsCard(nil, false, &card)
	if card.Value != "—" || !strings.Contains(card.Detail, "GITHUB_SOURCES_FILE") {
		t.Errorf("off: %+v", card)
	}
	card = Card{Tone: "neutral"}
	pullRequestsCard([]db.GitHubRepository{
		{FullName: "o/a", OpenPullRequests: 2, FailingPullRequests: 1, UnreleasedCommits: &two},
		{FullName: "o/b", OpenPullRequests: 1, SyncError: "boom"},
	}, true, &card)
	if card.Value != "3" || card.Tone != "fail" || card.Detail != "2 repositories · 1 failing CI · 1 with work to release · 1 sync error" {
		t.Errorf("busy: %+v", card)
	}
	card = Card{Tone: "neutral"}
	pullRequestsCard([]db.GitHubRepository{{FullName: "o/a", SyncError: "boom"}}, true, &card)
	if card.Value != "0" || card.Tone != "warn" {
		t.Errorf("sync error only: %+v", card)
	}
}
