package demo

import (
	"context"
	"testing"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/github"
	"github.com/ccn8-caleb/kintsugi/portal/internal/pipeline"
)

type fakeGitHubStore struct{ saved []github.Snapshot }

func (f *fakeGitHubStore) GitHubState(context.Context, string) (github.State, error) {
	return github.State{}, nil
}

func (f *fakeGitHubStore) SaveGitHubSync(_ context.Context, s github.Snapshot) error {
	f.saved = append(f.saved, s)
	return nil
}

// The GitHub data agrees with itself and with the pipeline runs.
func TestSeedRepositories(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	started := now.Add(-5 * time.Hour)
	run := func(number, ref, outcome string) []pipeline.Record {
		return []pipeline.Record{{Name: "go test", Started: started, DurationMS: 60_000, Outcome: outcome, CI: &pipeline.CI{
			Platform: "github", Pipeline: number, Job: "check", Commit: "c" + number, Ref: ref,
			URL: demoGitHub + "example-shop/api/actions/runs/88" + number}}}
	}
	store := &fakeGitHubStore{}
	if err := seedRepositories(context.Background(), store, now, map[string][][]pipeline.Record{
		"example-shop/api": {run("1", "feature/checkout-retry", pipeline.OK), run("2", "feature/checkout-retry", pipeline.Failed)},
	}); err != nil {
		t.Fatal(err)
	}
	if len(store.saved) != 2*len(repositories) {
		t.Fatalf("%d syncs saved, want a first and a later one for each of %d repositories", len(store.saved), len(repositories))
	}
	for _, s := range store.saved {
		if !github.ValidRepo(s.Repo.FullName) {
			t.Errorf("%q isn't OWNER/REPO", s.Repo.FullName)
		}
		runs := map[string]github.Run{}
		for _, r := range s.Runs {
			runs[r.HeadSHA] = r
		}
		for _, b := range s.Branches {
			if _, ok := runs[b.HeadSHA]; !ok {
				t.Errorf("%s: branch %s has no run", s.Repo.FullName, b.Name)
			}
		}
		for _, p := range s.Pulls {
			r, ok := runs[p.HeadSHA]
			if !ok {
				t.Errorf("%s#%d has no run", s.Repo.FullName, p.Number)
				continue
			}
			want := r.Conclusion
			if r.Status != "completed" {
				want = "pending"
			}
			if p.CIState != want || r.Event != "pull_request" || r.FromFork != (p.HeadRepository != s.Repo.FullName) {
				t.Errorf("%s#%d: CI %q, run %+v", s.Repo.FullName, p.Number, p.CIState, r)
			}
			if !p.CreatedAt.Before(p.UpdatedAt) || p.UpdatedAt.After(now) {
				t.Errorf("%s#%d: opened %v, updated %v", s.Repo.FullName, p.Number, p.CreatedAt, p.UpdatedAt)
			}
		}
	}
	// The branch takes its latest pipeline run, not the older one.
	p := store.saved[0].Pulls[0]
	if p.HeadSHA != "c2" || p.CIState != "failure" {
		t.Errorf("#%d: head %s, CI %s; want the latest pipeline run's", p.Number, p.HeadSHA, p.CIState)
	}
	for _, r := range store.saved[0].Runs {
		if r.HeadSHA == "c2" && (r.PipelineRunKey != "ci:github:2" || r.ID != 882 || r.RunNumber != 2) {
			t.Errorf("run from the pipeline: %+v", r)
		}
	}
}
