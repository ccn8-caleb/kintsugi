package demo

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/pipeline"
)

// pipelineRepo is an invented repository whose CI runs its checks through
// bh run, as build-helpers' own pipelines do.
type pipelineRepo struct {
	name  string // OWNER/REPO
	steps []pipelineStep
}

type pipelineStep struct {
	name    string
	command []string
	dirs    []string // more than one: run with bh run --each
	ms      float64  // typical duration
	growth  float64  // extra duration per run (a step getting slower)
	failure float64  // chance a run fails here
	tests   int      // > 0: the tool reports passed/failed/skipped
}

var pipelineRepos = []pipelineRepo{
	{name: "example-shop/api", steps: []pipelineStep{
		{name: "go vet", command: []string{"go", "vet", "./..."}, dirs: []string{"."}, ms: 9_500},
		{name: "golangci-lint", command: []string{"golangci-lint", "run"}, dirs: []string{"."}, ms: 41_000, failure: 0.06},
		// The integration tests slow down as the suite grows.
		{name: "go test", command: []string{"go", "test", "-race", "./..."}, dirs: []string{"."}, ms: 72_000, growth: 1_900, failure: 0.12, tests: 214},
		{name: "docker build", command: []string{"docker", "build", "-t", "registry.example.com/shop/api", "."}, dirs: []string{"."}, ms: 96_000, failure: 0.02},
	}},
	{name: "example-shop/infra", steps: []pipelineStep{
		{name: "terraform fmt", command: []string{"terraform", "fmt", "-check"}, dirs: []string{"modules/bucket", "modules/database", "envs/production"}, ms: 400},
		{name: "terraform validate", command: []string{"terraform", "validate"}, dirs: []string{"modules/bucket", "modules/database", "envs/production"}, ms: 6_200},
		{name: "terraform test", command: []string{"terraform", "test"}, dirs: []string{"modules/bucket", "modules/database"}, ms: 31_000, failure: 0.08, tests: 9},
		{name: "kubeconform", command: []string{"kubeconform", "-strict", "-summary"}, dirs: []string{"gitops/apps/shop"}, ms: 1_300, failure: 0.03},
	}},
}

var pipelineRefs = []string{"development", "development", "development", "main", "feature/checkout-retry", "feature/bucket-lifecycle"}

// seedPipelines uploads 30 runs per repository over the last three weeks,
// each as the report its CI job's always-run step would send. It returns the
// runs' records by repository, oldest first.
func seedPipelines(cli *Client, now time.Time) (map[string][][]pipeline.Record, error) {
	seeded := map[string][][]pipeline.Record{}
	rng := rand.New(rand.NewPCG(42, 2026))
	const runs = 30
	for ri, repo := range pipelineRepos {
		for i := 0; i < runs; i++ {
			// Oldest first; about 17 hours apart, at varying times of day.
			started := now.Add(-time.Duration(runs-i)*17*time.Hour - time.Duration(rng.IntN(240))*time.Minute).Truncate(time.Second).UTC()
			number := 4100 + ri*900 + i*3 + rng.IntN(3)
			report := pipelineRun(rng, repo, i, number, started)
			raw, err := json.Marshal(report)
			if err != nil {
				return nil, err
			}
			if err := cli.Expect("POST", "/api/v1/cli/pipeline-report?repository="+url.QueryEscape(repo.name), json.RawMessage(raw), http.StatusOK, nil); err != nil {
				return nil, fmt.Errorf("%s run %d: %w", repo.name, number, err)
			}
			seeded[repo.name] = append(seeded[repo.name], report.Records)
		}
	}
	return seeded, nil
}

type bhReport struct {
	Schema  int               `json:"schema"`
	Records []pipeline.Record `json:"records"`
}

// pipelineRun is one CI run: every step in order, stopping after a failure as
// a job does.
func pipelineRun(rng *rand.Rand, repo pipelineRepo, i, number int, started time.Time) bhReport {
	ci := &pipeline.CI{
		Platform: "github", Pipeline: strconv.Itoa(number), Job: "check",
		Commit: inventedSHA(strconv.FormatUint(rng.Uint64(), 16)), Ref: pipelineRefs[rng.IntN(len(pipelineRefs))],
		URL: fmt.Sprintf("https://github.example.com/%s/actions/runs/%d", repo.name, 880_000+number),
	}
	runID := fmt.Sprintf("%016x", rng.Uint64())
	at := started
	var records []pipeline.Record
	for _, step := range repo.steps {
		failed := false
		for _, dir := range step.dirs {
			ms := int64((step.ms + step.growth*float64(i)) * (0.85 + 0.3*rng.Float64()))
			r := pipeline.Record{
				Name: step.name, RunID: runID, Command: step.command, Dir: dir, Started: at, DurationMS: ms,
				Outcome: pipeline.OK, BhVersion: "0.1.19", BhBuild: "v0.1.19", CI: ci,
			}
			if step.failure > 0 && rng.Float64() < step.failure/float64(len(step.dirs)) {
				r.Outcome, r.ExitCode, failed = pipeline.Failed, 1, true
			}
			if step.tests > 0 {
				failures := 0
				if failed {
					failures = 1 + rng.IntN(3)
				}
				skipped := rng.IntN(3)
				r.Summary = map[string]int{"passed": step.tests - failures - skipped, "failed": failures, "skipped": skipped}
			}
			records = append(records, r)
			at = at.Add(time.Duration(ms) * time.Millisecond).Truncate(time.Second)
		}
		if failed {
			break
		}
	}
	return bhReport{Schema: pipeline.Schema, Records: records}
}
