package demo

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/pipeline"
)

func TestSeededSources(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	src, err := Sources(now)
	if err != nil {
		t.Fatal(err)
	}
	_, list, at, err := src.Stats.Latest()
	if err != nil || !at.Equal(now) || len(list) == 0 {
		t.Fatalf("latest: %d samples at %v, %v", len(list), at, err)
	}
	if !sort.SliceIsSorted(list, func(i, j int) bool { return list[i].CPUPercent > list[j].CPUPercent }) {
		t.Error("samples must be sorted by CPU, highest first, as the sampler's are")
	}

	// The same build date draws the same data.
	again, _ := Sources(now)
	_, list2, _, _ := again.Stats.Latest()
	if !reflect.DeepEqual(list, list2) {
		t.Error("seeded stats differ between builds")
	}

	report := src.Containers.Watch(context.Background())
	if report.Daemon.State != "connected" || len(report.Containers) == 0 {
		t.Fatalf("watch: %+v", report.Daemon)
	}
	for _, c := range report.Containers {
		if c.State == "running" && c.Stats == nil {
			t.Errorf("%s runs but has no stats", c.Name)
		}
		if len(src.Stats.History(c.ID)) == 0 && c.State == "running" {
			t.Errorf("%s has no history for its sparkline", c.Name)
		}
	}
	entries, _, err := src.Secrets.List(context.Background())
	if err != nil || len(entries) == 0 {
		t.Errorf("store: %d entries, %v", len(entries), err)
	}
}

// TestSyntheticReportsParse: every seeded run is a report the upload accepts.
func TestSyntheticReportsParse(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	rng := rand.New(rand.NewPCG(1, 2))
	for _, repo := range pipelineRepos {
		for i := 0; i < 30; i++ {
			raw, err := json.Marshal(pipelineRun(rng, repo, i, 100+i, now.Add(-time.Duration(30-i)*17*time.Hour)))
			if err != nil {
				t.Fatal(err)
			}
			records, err := pipeline.Parse(raw, now)
			if err != nil || len(records) == 0 {
				t.Fatalf("%s run %d: %d records, %v", repo.name, i, len(records), err)
			}
		}
	}
}
