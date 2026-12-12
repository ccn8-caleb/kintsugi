package demo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/github"
	"github.com/ccn8-caleb/kintsugi/portal/internal/pipeline"
)

// The demo's GitHub data is synthetic and saved as a sync would save it: the
// build makes no outgoing connections. Its links go to github.example.com,
// like the pipeline runs', so they never point at someone's real repository.

const demoGitHub = "https://github.example.com/"

// GitHubSources is the demo server's GitHub source. With it the pages show
// the sync as on; nothing runs one.
func GitHubSources() []github.Source {
	src := github.Source{Name: "example-shop", TokenEnv: "GITHUB_TOKEN_EXAMPLE", Token: "unused"}
	for _, r := range repositories {
		src.Repositories = append(src.Repositories, r.name)
	}
	return []github.Source{src}
}

// repository is one invented repository.
type repository struct {
	name       string // OWNER/REPO
	private    bool
	release    string
	unreleased int
	branches   []demoBranch
	pulls      []demoPull
}

// demoBranch is a branch and the CI run on its head. In a repository with
// pipeline runs (pipelineRepos), a branch that has one takes its commit,
// outcome and times from the latest.
type demoBranch struct {
	name          string
	ahead, behind int
	hours         float64 // since its last push
	ci            string  // success, failure, pending, or '' for none
}

type demoPull struct {
	number   int
	title    string
	author   string
	head     string // a branch above, or of fork
	fork     string // OWNER/REPO the head is in, when it's a fork
	review   string // '', approved, changes_requested, commented
	draft    bool
	openDays int
	// For a pull request from a fork, whose branch isn't listed above.
	hours float64
	ci    string
}

const (
	defaultBranch = "development"
	releaseBranch = "master"
)

var repositories = []repository{
	{
		name: "example-shop/api", private: true, release: "v1.14.2", unreleased: 6,
		branches: []demoBranch{
			{name: defaultBranch, hours: 20, ci: "success"},
			{name: releaseBranch, behind: 6, hours: 150, ci: "success"},
			{name: "feature/checkout-retry", ahead: 4, behind: 2, hours: 30, ci: "success"},
			{name: "fix/stock-race", ahead: 2, behind: 1, hours: 3, ci: "failure"},
			{name: "chore/go-1.26", behind: 31, hours: 700, ci: "success"},
		},
		pulls: []demoPull{
			{number: 212, title: "Retry the payment call when the provider times out", author: "jordan-example", head: "feature/checkout-retry", review: "approved", openDays: 3},
			{number: 214, title: "Reserve stock in the same transaction as the order", author: "riley-example", head: "fix/stock-race", review: "changes_requested", openDays: 1},
		},
	},
	{
		name: "example-shop/infra", private: true, release: "v0.9.0", unreleased: 3,
		branches: []demoBranch{
			{name: defaultBranch, hours: 26, ci: "success"},
			{name: releaseBranch, behind: 3, hours: 220, ci: "success"},
			{name: "feature/bucket-lifecycle", ahead: 2, hours: 40, ci: "success"},
		},
		pulls: []demoPull{
			{number: 87, title: "Expire old order exports after 90 days", author: "avery-example", head: "feature/bucket-lifecycle", review: "commented", openDays: 4},
		},
	},
	{
		name: "example-shop/storefront", release: "v3.2.0",
		branches: []demoBranch{
			{name: defaultBranch, hours: 9, ci: "success"},
			{name: releaseBranch, hours: 9, ci: "success"},
			{name: "feature/dark-theme", ahead: 7, behind: 4, hours: 0.2, ci: "pending"},
			{name: "experiment/image-cdn", ahead: 3, behind: 48, hours: 900, ci: "failure"},
		},
		pulls: []demoPull{
			{number: 341, title: "Dark theme", author: "sam-example", head: "feature/dark-theme", draft: true, openDays: 6},
			{number: 343, title: "Fix a typo on the returns page", author: "visitor-example", head: "fix-returns-typo", fork: "visitor-example/storefront", openDays: 1, hours: 11, ci: "success"},
		},
	},
	{
		name: "example-shop/docs", release: "v1.0.4",
		branches: []demoBranch{
			{name: defaultBranch, hours: 190, ci: "success"},
			{name: releaseBranch, hours: 190, ci: "success"},
		},
	},
}

// seedRepositories saves two syncs of each repository: its first, three weeks
// ago, and one a few minutes ago. runs are the seeded pipeline runs' records
// by repository, oldest first.
func seedRepositories(ctx context.Context, store github.Store, now time.Time, runs map[string][][]pipeline.Record) error {
	for i, r := range repositories {
		snap := snapshot(r, i, now, runs[r.name])
		for _, res := range []github.Result{
			{StartedAt: now.Add(-21 * 24 * time.Hour), Initial: true, DurationMS: 9_400, Requests: 46, RateRemaining: 4_812},
			{StartedAt: now.Add(-4 * time.Minute), DurationMS: 1_300, Requests: 14, NotModified: 11, RateRemaining: 4_951},
		} {
			res.Repository, res.Trigger, res.RateLimit = r.name, "schedule", 5_000
			res.Pulls, res.Runs = len(snap.Pulls), len(snap.Runs)
			snap.Result = res
			if err := store.SaveGitHubSync(ctx, snap); err != nil {
				return fmt.Errorf("%s: %w", r.name, err)
			}
		}
	}
	return nil
}

func snapshot(r repository, index int, now time.Time, runs [][]pipeline.Record) github.Snapshot {
	url := demoGitHub + r.name
	snap := github.Snapshot{
		Repo: github.RepoInfo{
			FullName: r.name, Source: "example-shop", HTMLURL: url, DefaultBranch: defaultBranch, Private: r.private,
			LatestRelease: r.release, LatestTag: r.release, Unreleased: &r.unreleased,
		},
		RepoOK: true, BranchesOK: true, PullsSince: now,
	}
	runID := int64(70_000 + 1_000*index)
	// ci adds the run on a commit and returns the commit and the run's state and time.
	ci := func(branch string, hours float64, state string, pull, fork bool) (string, string, time.Time) {
		if rec := latestRun(runs, branch); rec != nil {
			run, sha := pipelineCIRun(rec)
			if pull {
				run.Event = "pull_request"
			}
			snap.Runs = append(snap.Runs, run)
			return sha, run.Conclusion, run.UpdatedAt
		}
		sha := inventedSHA(r.name + "@" + branch)
		at := now.Add(-time.Duration(hours * float64(time.Hour))).Truncate(time.Second)
		if state == "" {
			return sha, "", at
		}
		runID++
		run := inventedCIRun(runID, sha, branch, url, at, state)
		run.FromFork = fork
		if pull {
			run.Event = "pull_request"
		}
		snap.Runs = append(snap.Runs, run)
		return sha, state, run.UpdatedAt
	}

	pullFor := map[string]bool{}
	for _, p := range r.pulls {
		pullFor[p.head] = p.fork == ""
	}
	type head struct {
		sha, ci string
		at      time.Time
	}
	heads := map[string]head{}
	for _, b := range r.branches {
		sha, state, at := ci(b.name, b.hours, b.ci, pullFor[b.name], false)
		heads[b.name] = head{sha, state, at}
		ahead, behind := b.ahead, b.behind
		snap.Branches = append(snap.Branches, github.Branch{
			Name: b.name, HeadSHA: sha, Ahead: &ahead, Behind: &behind, Protected: b.name == defaultBranch || b.name == releaseBranch,
		})
	}
	for _, p := range r.pulls {
		h, repo := heads[p.head], r.name
		if p.fork != "" {
			repo = p.fork
			h.sha, h.ci, h.at = ci(p.head, p.hours, p.ci, true, true)
		}
		snap.Pulls = append(snap.Pulls, github.Pull{
			Number: p.number, Title: p.title, Author: p.author, HeadRef: p.head, HeadSHA: h.sha, HeadRepository: repo,
			BaseRef: defaultBranch, Draft: p.draft, State: "open", HTMLURL: fmt.Sprintf("%s/pull/%d", url, p.number),
			CreatedAt: h.at.Add(-time.Duration(p.openDays) * 24 * time.Hour), UpdatedAt: h.at,
			ReviewState: p.review, ReviewKnown: true, CIState: h.ci, CIKnown: true,
		})
	}
	return snap
}

// latestRun is the newest of runs on a branch, or nil.
func latestRun(runs [][]pipeline.Record, branch string) []pipeline.Record {
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i][0].CI.Ref == branch {
			return runs[i]
		}
	}
	return nil
}

// pipelineCIRun is the Actions run that a seeded pipeline run came from,
// linked to it as an imported report's is.
func pipelineCIRun(rec []pipeline.Record) (github.Run, string) {
	first, last := rec[0], rec[len(rec)-1]
	var id, number int64
	fmt.Sscanf(first.CI.URL[strings.LastIndex(first.CI.URL, "/")+1:], "%d", &id)
	fmt.Sscanf(first.CI.Pipeline, "%d", &number)
	conclusion := "success"
	for _, r := range rec {
		if r.Outcome == pipeline.Failed {
			conclusion = "failure"
		}
	}
	started, ended := first.Started, last.Started.Add(time.Duration(last.DurationMS)*time.Millisecond)
	return github.Run{
		ID: id, RunNumber: number, Workflow: "CI", Event: "push", HeadSHA: first.CI.Commit, HeadBranch: first.CI.Ref,
		Status: "completed", Conclusion: conclusion, HTMLURL: first.CI.URL, StartedAt: started, UpdatedAt: ended,
		Jobs:             []github.Job{{Name: first.CI.Job, Status: "completed", Conclusion: conclusion, StartedAt: &started, CompletedAt: &ended}},
		ArtifactsChecked: true, PipelineRunKey: first.RunKey(),
	}, first.CI.Commit
}

// inventedCIRun is a run with three jobs: a failure fails its tests, and a
// pending one is still running them.
func inventedCIRun(id int64, sha, branch, url string, at time.Time, state string) github.Run {
	run := github.Run{
		ID: id, RunNumber: id % 1_000, Workflow: "CI", Event: "push", HeadSHA: sha, HeadBranch: branch,
		Status: "completed", Conclusion: state, HTMLURL: fmt.Sprintf("%s/actions/runs/%d", url, id),
		StartedAt: at, ArtifactsChecked: true,
	}
	job := func(name string, secs int, conclusion string) {
		start, end := at, at.Add(time.Duration(secs)*time.Second)
		j := github.Job{Name: name, Status: "completed", Conclusion: conclusion, StartedAt: &start, CompletedAt: &end}
		if conclusion == "" {
			j.Status, j.CompletedAt = "in_progress", nil
		}
		run.Jobs = append(run.Jobs, j)
	}
	tests := state
	if state == "pending" {
		run.Status, run.Conclusion, tests = "in_progress", "", ""
	}
	job("lint", 38, "success")
	job("build", 94, "success")
	job("test", 171, tests)
	run.UpdatedAt = at.Add(171 * time.Second)
	return run
}

// inventedSHA is a commit hash for seed, the same in every build.
func inventedSHA(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:20])
}
