package github_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/github"
	"github.com/ccn8-caleb/kintsugi/portal/internal/github/githubtest"
)

const testToken = "github_pat_test_secret_value"

// memStore keeps snapshots the way the database does, enough for the sync
// to read its state back.
type memStore struct {
	mu    sync.Mutex
	saved []github.Snapshot
	state map[string]github.State
}

func newMemStore() *memStore { return &memStore{state: map[string]github.State{}} }

func (m *memStore) GitHubState(_ context.Context, repo string) (github.State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.state[repo]
	if !ok {
		return github.State{Branches: map[string]github.BranchState{}, RunUpdated: map[int64]time.Time{}}, nil
	}
	return st, nil
}

func (m *memStore) SaveGitHubSync(_ context.Context, snap github.Snapshot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.saved = append(m.saved, snap)
	st, ok := m.state[snap.Repo.FullName]
	if !ok {
		st = github.State{Branches: map[string]github.BranchState{}, RunUpdated: map[int64]time.Time{}, RunsChecked: map[int64]bool{}}
	}
	if snap.RepoOK {
		st.ReleaseHeads, st.Unreleased = snap.Repo.ReleaseHeads, snap.Repo.Unreleased
	}
	if snap.BranchesOK {
		st.Branches = map[string]github.BranchState{}
		for _, b := range snap.Branches {
			st.Branches[b.Name] = github.BranchState{HeadSHA: b.HeadSHA, Ahead: b.Ahead, Behind: b.Behind}
		}
		st.DefaultHead = st.Branches[snap.Repo.DefaultBranch].HeadSHA
	}
	if !snap.PullsSince.IsZero() {
		st.PullsSince = snap.PullsSince
	}
	for _, r := range snap.Runs {
		st.RunUpdated[r.ID] = r.UpdatedAt
		st.RunsChecked[r.ID] = r.ArtifactsChecked
	}
	m.state[snap.Repo.FullName] = st
	return nil
}

func (m *memStore) last() github.Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.saved[len(m.saved)-1]
}

var t0 = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func ptr[T any](v T) *T { return &v }

// sampleRepo: development is 2 ahead of master; PR #7 is open with a
// failing CI run and an approval; PR #5 merged yesterday; PR #3 closed
// long ago.
func sampleRepo() *githubtest.Repo {
	return &githubtest.Repo{
		DefaultBranch: "development",
		Branches:      map[string]string{"development": "d1", "master": "m1", "feat/x": "f1"},
		Compare: map[string][2]int{
			"development...master": {0, 2},
			"development...feat/x": {3, 1},
			"master...development": {2, 0},
		},
		Pulls: []githubtest.Pull{
			{Number: 7, Title: "Add x", Author: "dev", HeadRef: "feat/x", HeadSHA: "f1", HeadRepo: "o/r", BaseRef: "development",
				State: "open", CreatedAt: t0, UpdatedAt: t0.Add(time.Hour)},
			{Number: 5, Title: "Fix y", Author: "dev", HeadRef: "fix/y", HeadSHA: "y1", HeadRepo: "o/r", BaseRef: "development",
				State: "closed", CreatedAt: t0.Add(-48 * time.Hour), UpdatedAt: t0.Add(-24 * time.Hour),
				ClosedAt: ptr(t0.Add(-24 * time.Hour)), MergedAt: ptr(t0.Add(-24 * time.Hour))},
			{Number: 3, Title: "Old", Author: "someone", HeadRef: "old", HeadSHA: "o1", BaseRef: "development",
				State: "closed", CreatedAt: t0.Add(-90 * 24 * time.Hour), UpdatedAt: t0.Add(-80 * 24 * time.Hour),
				ClosedAt: ptr(t0.Add(-80 * 24 * time.Hour))},
		},
		Reviews: map[int][]githubtest.Review{
			7: {{User: "a", State: "CHANGES_REQUESTED"}, {User: "a", State: "APPROVED"}, {User: "b", State: "COMMENTED"}},
		},
		Runs: []githubtest.Run{
			{ID: 100, Name: "CI", Event: "pull_request", HeadSHA: "f1", HeadBranch: "feat/x", Status: "completed", Conclusion: "success", StartedAt: t0, UpdatedAt: t0},
			{ID: 101, Name: "CI", Event: "pull_request", HeadSHA: "f1", HeadBranch: "feat/x", Status: "completed", Conclusion: "failure", StartedAt: t0.Add(time.Minute), UpdatedAt: t0.Add(2 * time.Minute)},
			{ID: 200, Name: "CI", Event: "push", HeadSHA: "d1", HeadBranch: "development", Status: "completed", Conclusion: "success", StartedAt: t0, UpdatedAt: t0},
		},
		Jobs: map[int64][]githubtest.Job{
			101: {{Name: "go", Status: "completed", Conclusion: "failure"}, {Name: "ui", Status: "completed", Conclusion: "success"}},
		},
		Tags:     []string{"v0.2.0", "v0.1.0"},
		Releases: []string{"v0.2.0"},
	}
}

func newSyncer(t *testing.T, f *githubtest.Server, store github.Store, sources ...github.Source) *github.Syncer {
	t.Helper()
	if len(sources) == 0 {
		sources = []github.Source{{Name: "main", TokenEnv: "GITHUB_TOKEN_MAIN", Repositories: []string{"o/r"}, Token: testToken}}
	}
	s, err := github.NewSyncer(sources, f.URL, nil, store, slog.New(slog.NewTextHandler(io.Discard, nil)), 365*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	github.SetClock(s, func() time.Time { return t0.Add(2 * time.Hour) })
	return s
}

func TestSyncReadsRepository(t *testing.T) {
	f := githubtest.New(t, testToken)
	f.Repos["o/r"] = sampleRepo()
	store := newMemStore()
	s := newSyncer(t, f, store)

	results, err := s.SyncAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Error != "" || results[0].Trigger != "schedule" {
		t.Fatalf("results: %+v", results)
	}
	snap := store.last()
	if !snap.RepoOK || !snap.BranchesOK {
		t.Fatalf("parts missing: %+v", snap)
	}
	if snap.Repo.LatestRelease != "v0.2.0" || snap.Repo.LatestTag != "v0.2.0" || snap.Repo.Unreleased == nil || *snap.Repo.Unreleased != 2 {
		t.Fatalf("repo: %+v", snap.Repo)
	}
	branches := map[string]github.Branch{}
	for _, b := range snap.Branches {
		branches[b.Name] = b
	}
	if b := branches["feat/x"]; b.Ahead == nil || *b.Ahead != 3 || *b.Behind != 1 {
		t.Fatalf("feat/x: %+v", b)
	}
	if b := branches["development"]; !b.Protected || *b.Ahead != 0 {
		t.Fatalf("development: %+v", b)
	}

	pulls := map[int]github.Pull{}
	for _, p := range snap.Pulls {
		pulls[p.Number] = p
	}
	if len(pulls) != 3 {
		t.Fatalf("pulls: %+v", snap.Pulls)
	}
	// #7: changes requested then approved by the same reviewer = approved;
	// the latest CI run (101) failed.
	if p := pulls[7]; p.State != "open" || p.ReviewState != "approved" || p.CIState != "failure" || !p.CIKnown {
		t.Fatalf("#7: %+v", p)
	}
	if p := pulls[5]; p.State != "merged" || !p.ReviewKnown {
		t.Fatalf("#5: %+v", p)
	}
	// #3 closed long ago: stored, but its reviews and checks aren't read.
	if p := pulls[3]; p.State != "closed" || p.ReviewKnown || p.CIKnown || p.HeadRepository != "" {
		t.Fatalf("#3: %+v", p)
	}
	if !snap.PullsSince.Equal(t0.Add(time.Hour)) {
		t.Fatalf("pulls since: %v", snap.PullsSince)
	}

	runs := map[int64]github.Run{}
	for _, r := range snap.Runs {
		runs[r.ID] = r
	}
	if len(runs) != 3 {
		t.Fatalf("runs: %+v", snap.Runs)
	}
	if r := runs[101]; len(r.Jobs) != 2 || r.Jobs[0].Conclusion != "failure" || r.FromFork {
		t.Fatalf("run 101: %+v", r)
	}
	if f.Requests["/repos/o/r/pulls/3/reviews"] != 0 {
		t.Fatal("read reviews of a pull request closed long ago")
	}
}

func TestSecondSyncAsksOnlyForWhatChanged(t *testing.T) {
	f := githubtest.New(t, testToken)
	f.Repos["o/r"] = sampleRepo()
	store := newMemStore()
	s := newSyncer(t, f, store)
	if first, err := s.SyncAll(context.Background()); err != nil || !first[0].Initial {
		t.Fatalf("first sync: %v %+v", err, first)
	}
	f.Mu.Lock()
	compares := f.Requests["/repos/o/r/compare/development...feat/x"]
	jobs := f.Requests["/repos/o/r/actions/runs/101/jobs"]
	f.NotModified = 0
	f.Mu.Unlock()

	results, err := s.Sync(context.Background(), []string{"O/R"}, "someone@example.test")
	if err != nil || len(results) != 1 || results[0].Error != "" || results[0].Trigger != "request" || results[0].Initial {
		t.Fatalf("second sync: %v %+v", err, results)
	}
	f.Mu.Lock()
	defer f.Mu.Unlock()
	if f.Requests["/repos/o/r/compare/development...feat/x"] != compares {
		t.Error("compared a branch whose head didn't move")
	}
	if f.Requests["/repos/o/r/actions/runs/101/jobs"] != jobs {
		t.Error("read the jobs of a run that didn't change")
	}
	if f.Requests["/repos/o/r/pulls/5/reviews"] != 1 {
		t.Error("re-read reviews of a pull request that didn't change")
	}
	if f.NotModified == 0 {
		t.Error("no conditional requests")
	}
	snap := store.last()
	for _, p := range snap.Pulls {
		if p.Number == 7 && (p.ReviewKnown || p.CIState != "failure") {
			t.Errorf("#7 on the second sync: %+v", p)
		}
	}
	for _, r := range snap.Runs {
		if r.Jobs != nil {
			t.Errorf("run %d: jobs re-read", r.ID)
		}
	}
}

// Syncs of different repositories share their source's client. Each result
// must count only its own requests, even while another sync is running.
func TestConcurrentSyncsCountTheirOwnRequests(t *testing.T) {
	f := githubtest.New(t, testToken)
	f.Repos["o/r"] = sampleRepo()
	f.Repos["o/s"] = sampleRepo()
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	f.Hook = func(r *http.Request) {
		if r.URL.Path == "/repos/o/r" {
			once.Do(func() { close(started); <-release })
		}
	}
	src := github.Source{Name: "main", TokenEnv: "GITHUB_TOKEN_MAIN", Repositories: []string{"o/r", "o/s"}, Token: testToken}
	s := newSyncer(t, f, newMemStore(), src)

	done := make(chan []github.Result)
	go func() {
		res, err := s.Sync(context.Background(), []string{"o/r"}, "a@example.test")
		if err != nil {
			t.Error(err)
		}
		done <- res
	}()
	<-started // o/r's sync is under way, held on its first request
	other, err := s.Sync(context.Background(), []string{"o/s"}, "b@example.test")
	if err != nil {
		t.Fatal(err)
	}
	close(release)
	held := <-done
	if len(held) != 1 || len(other) != 1 {
		t.Fatalf("results: %+v %+v", held, other)
	}
	f.Mu.Lock()
	total := 0
	for _, n := range f.Requests {
		total += n
	}
	f.Mu.Unlock()
	r, o := held[0], other[0]
	if r.Requests != o.Requests || r.Requests+o.Requests != int64(total) {
		t.Errorf("o/r counted %d requests and o/s %d (the server answered %d): a sync counted the other's", r.Requests, o.Requests, total)
	}
}

// zipOf makes an artifact zip holding the named files.
func zipOf(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSyncImportsBhReportsFromArtifacts(t *testing.T) {
	report, err := os.ReadFile("../pipeline/testdata/bh-0.1.19-github.json")
	if err != nil {
		t.Fatal(err)
	}
	f := githubtest.New(t, testToken)
	repo := sampleRepo()
	repo.Runs = append(repo.Runs, githubtest.Run{ID: 300, Name: "CI", Event: "pull_request", HeadSHA: "f1", HeadBranch: "feat/x",
		HeadRepo: "someone/fork", Status: "completed", Conclusion: "success", StartedAt: t0, UpdatedAt: t0})
	repo.Artifacts = map[int64][]githubtest.Artifact{
		200: {
			{ID: 1, Name: "bh-report-go", Zip: zipOf(t, map[string][]byte{"bh-report.json": report})},
			{ID: 2, Name: "bh-report-two", Zip: zipOf(t, map[string][]byte{"a.json": report, "b.json": report})},
			{ID: 3, Name: "bh-report-big", Zip: []byte("x"), Size: 2 << 20},
			{ID: 4, Name: "bh-report", Zip: zipOf(t, map[string][]byte{"r.json": report}), Expired: true},
			{ID: 5, Name: "coverage", Zip: zipOf(t, map[string][]byte{"c.json": report})},
			{ID: 6, Name: "bh-report-junk", Zip: zipOf(t, map[string][]byte{"r.json": []byte(`{"schema": 99, "records": []}`)})},
		},
		300: {{ID: 7, Name: "bh-report", Zip: zipOf(t, map[string][]byte{"r.json": report})}},
	}
	f.Repos["o/r"] = repo
	store := newMemStore()
	s := newSyncer(t, f, store)
	// The sample report's records are from 2026-12-10: a clock after that.
	github.SetClock(s, func() time.Time { return time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC) })

	if res, err := s.SyncAll(context.Background()); err != nil || res[0].Error != "" {
		t.Fatalf("sync: %v %+v", err, res)
	}
	snap := store.last()
	if len(snap.Imports) != 1 || snap.Imports[0].Artifact != "bh-report-go" || snap.Imports[0].RunID != 200 || len(snap.Imports[0].Records) != 6 {
		t.Fatalf("imports: %+v", snap.Imports)
	}
	for _, r := range snap.Runs {
		switch r.ID {
		case 200:
			if !r.ArtifactsChecked || r.PipelineRunKey != "ci:github:42" {
				t.Errorf("run 200: checked %v, key %q", r.ArtifactsChecked, r.PipelineRunKey)
			}
		case 300:
			if r.ArtifactsChecked || r.PipelineRunKey != "" {
				t.Errorf("fork run 300 was looked at: %+v", r)
			}
		}
	}
	f.Mu.Lock()
	if n := f.Requests["/repos/o/r/actions/runs/300/artifacts"]; n != 0 {
		t.Errorf("listed a fork run's artifacts %d times", n)
	}
	for _, id := range []string{"3", "4", "5"} {
		if n := f.Requests["/repos/o/r/actions/artifacts/"+id+"/zip"]; n != 0 {
			t.Errorf("downloaded artifact %s (too big, expired or not a report)", id)
		}
	}
	if len(f.StorageAuth) != 0 {
		t.Errorf("the token went to the storage host: %v", f.StorageAuth)
	}
	listed := f.Requests["/repos/o/r/actions/runs/200/artifacts"]
	f.Mu.Unlock()

	// Unchanged runs aren't looked at again; a re-run (updated) is.
	if _, err := s.SyncAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.Mu.Lock()
	if n := f.Requests["/repos/o/r/actions/runs/200/artifacts"]; n != listed {
		t.Errorf("listed an unchanged run's artifacts again (%d → %d)", listed, n)
	}
	for i := range f.Repos["o/r"].Runs {
		if f.Repos["o/r"].Runs[i].ID == 200 {
			f.Repos["o/r"].Runs[i].UpdatedAt = t0.Add(time.Hour)
		}
	}
	f.Mu.Unlock()
	if _, err := s.SyncAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.Mu.Lock()
	defer f.Mu.Unlock()
	if n := f.Requests["/repos/o/r/actions/runs/200/artifacts"]; n != listed+1 {
		t.Errorf("a re-run's artifacts weren't looked at again (%d → %d)", listed, n)
	}
}

func TestSyncStoresWhatItGotBeforeAnError(t *testing.T) {
	f := githubtest.New(t, testToken)
	f.Repos["o/r"] = sampleRepo()
	f.FailPrefix, f.FailStatus = "/repos/o/r/pulls", 500
	store := newMemStore()
	s := newSyncer(t, f, store)

	results, _ := s.SyncAll(context.Background())
	if len(results) != 1 || results[0].Error == "" {
		t.Fatalf("results: %+v", results)
	}
	if strings.Contains(results[0].Error, testToken) {
		t.Fatal("token in the error")
	}
	snap := store.last()
	if !snap.RepoOK || !snap.BranchesOK || len(snap.Pulls) != 0 || !snap.PullsSince.IsZero() {
		t.Fatalf("snapshot: %+v", snap)
	}
}

func TestSyncStopsWhenRateLimitIsLow(t *testing.T) {
	f := githubtest.New(t, testToken)
	f.Repos["o/r"] = sampleRepo()
	f.RateRemaining = 50
	store := newMemStore()
	s := newSyncer(t, f, store)
	results, _ := s.SyncAll(context.Background())
	if len(results) != 1 || !strings.Contains(results[0].Error, "requests left") {
		t.Fatalf("results: %+v", results)
	}
}

func TestBadTokenErrorHasNoToken(t *testing.T) {
	f := githubtest.New(t, "another-token")
	f.Repos["o/r"] = sampleRepo()
	store := newMemStore()
	s := newSyncer(t, f, store)
	results, _ := s.SyncAll(context.Background())
	if len(results) != 1 || results[0].Error == "" || strings.Contains(results[0].Error, testToken) {
		t.Fatalf("results: %+v", results)
	}
	if snap := store.last(); snap.RepoOK {
		t.Fatal("repository marked read with a refused token")
	}
}

func TestAllAccessibleSourceSkipsExcludedAndArchived(t *testing.T) {
	f := githubtest.New(t, testToken)
	f.Repos["o/r"] = sampleRepo()
	f.Repos["o/skip"] = sampleRepo()
	f.Repos["o/old"] = sampleRepo()
	f.Accessible = map[string]bool{"o/r": false, "o/skip": false, "o/old": true}
	store := newMemStore()
	s := newSyncer(t, f, store,
		github.Source{Name: "all", TokenEnv: "GITHUB_TOKEN_ALL", AllAccessible: true, Exclude: []string{"O/Skip"}, Token: testToken},
		github.Source{Name: "list", TokenEnv: "GITHUB_TOKEN_LIST", Repositories: []string{"o/r", "o/skip"}, Token: testToken},
	)
	targets, err := s.Targets(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []github.Target{{Repo: "o/r", Source: "all"}, {Repo: "o/skip", Source: "list"}}
	if len(targets) != len(want) || targets[0] != want[0] || targets[1] != want[1] {
		t.Fatalf("targets: %+v", targets)
	}
	if _, err := s.Sync(context.Background(), []string{"o/old"}, "x"); !errors.Is(err, github.ErrNotCovered) {
		t.Fatalf("archived repository: %v", err)
	}
}

func TestForkRunsAreMarked(t *testing.T) {
	f := githubtest.New(t, testToken)
	repo := sampleRepo()
	repo.Pulls[0].HeadRepo = "stranger/r"
	repo.Runs[1].HeadRepo = "stranger/r"
	f.Repos["o/r"] = repo
	store := newMemStore()
	if _, err := newSyncer(t, f, store).SyncAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, r := range store.last().Runs {
		if (r.ID == 101) != r.FromFork {
			t.Errorf("run %d: from fork %v", r.ID, r.FromFork)
		}
	}
}
