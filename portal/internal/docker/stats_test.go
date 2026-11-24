package docker

import (
	"context"
	"fmt"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func sample(at time.Time, cpuTotal, system uint64, mem uint64, cache map[string]uint64, rx, tx, read, write uint64) rawStats {
	var r rawStats
	r.Read = at
	r.CPUStats.CPUUsage.TotalUsage = cpuTotal
	r.CPUStats.SystemUsage = system
	r.CPUStats.OnlineCPUs = 4
	r.MemoryStats.Usage = mem
	r.MemoryStats.Limit = 1 << 30
	r.MemoryStats.Stats = cache
	r.Networks = map[string]struct {
		RxBytes uint64 `json:"rx_bytes"`
		TxBytes uint64 `json:"tx_bytes"`
	}{"eth0": {rx, tx}}
	r.BlkioStats.IOServiceBytesRecursive = []struct {
		Op    string `json:"op"`
		Value uint64 `json:"value"`
	}{{"read", read}, {"write", write}}
	r.PidsStats.Current = 7
	return r
}

func TestComputeStats(t *testing.T) {
	t0 := time.Unix(1_000_000, 0)
	first := sample(t0, 1_000, 100_000, 300<<20, map[string]uint64{"inactive_file": 100 << 20}, 0, 0, 0, 0)
	s := computeStats("abc", "api", first, nil)
	if !s.Partial || s.CPUPercent != 0 || s.MemoryBytes != 200<<20 || s.PIDs != 7 {
		t.Errorf("first sample = %+v", s)
	}

	prev := first.counters()
	// 10 s later: the container used 5,000 of 100,000 system ticks on a 4-CPU host → 20%.
	second := sample(t0.Add(10*time.Second), 6_000, 200_000, 300<<20, map[string]uint64{"total_inactive_file": 50 << 20}, 10_000, 5_000, 2_000, 4_000)
	s = computeStats("abc", "api", second, &prev)
	if s.Partial || math.Abs(s.CPUPercent-20) > 1e-9 {
		t.Errorf("cpu = %v (partial %v), want 20", s.CPUPercent, s.Partial)
	}
	if s.MemoryBytes != 250<<20 {
		t.Errorf("memory = %d: cgroup v1 total_inactive_file should be subtracted", s.MemoryBytes)
	}
	if s.NetRxPerSec != 1000 || s.NetTxPerSec != 500 || s.DiskReadPerSec != 200 || s.DiskWritePerSec != 400 {
		t.Errorf("rates = %+v", s)
	}

	// A restarted container's counters start over: no negative rates.
	restarted := sample(t0.Add(20*time.Second), 10, 300_000, 1<<20, nil, 5, 5, 5, 5)
	p2 := second.counters()
	s = computeStats("abc", "api", restarted, &p2)
	if s.NetRxPerSec != 0 || s.DiskWritePerSec != 0 || s.CPUPercent != 0 {
		t.Errorf("after restart = %+v", s)
	}
}

func TestSamplerAgainstFakeDaemon(t *testing.T) {
	dir, err := os.MkdirTemp("", "dk")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var round atomic.Int64
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/containers/json":
			fmt.Fprint(w, `[
			 {"Id":"aaaaaaaaaaaa1111","Names":["/api"],"State":"running","Status":"Up","Labels":{"kintsugi.watch":"true"}},
			 {"Id":"bbbbbbbbbbbb2222","Names":["/idle"],"State":"exited","Status":"Exited (0)","Labels":{"kintsugi.watch":"true"}},
			 {"Id":"cccccccccccc3333","Names":["/other"],"State":"running","Status":"Up","Labels":{}}]`)
		case strings.HasPrefix(r.URL.Path, "/containers/aaaaaaaaaaaa/stats"):
			if r.URL.Query().Get("stream") != "false" {
				t.Errorf("stats must not stream: %s", r.URL)
			}
			n := round.Add(1)
			fmt.Fprintf(w, `{"read":"%s","cpu_stats":{"cpu_usage":{"total_usage":%d},"system_cpu_usage":%d,"online_cpus":2},
			  "memory_stats":{"usage":%d,"limit":1073741824,"stats":{"inactive_file":0}},"pids_stats":{"current":3}}`,
				time.Unix(1_000_000+10*n, 0).Format(time.RFC3339Nano), 50_000*n, 100_000*n, 64<<20)
		default:
			t.Errorf("unexpected request %s", r.URL)
			http.NotFound(w, r)
		}
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	t.Setenv("DOCKER_HOST", "unix://"+sock)

	c := NewClientFromEnv()
	now := time.Unix(2_000_000, 0)
	c.now = func() time.Time { return now }
	s := c.NewSampler(time.Hour)

	s.SampleOnce(context.Background())
	byID, list, _, err := s.Latest()
	if err != nil || len(list) != 1 || !byID["aaaaaaaaaaaa"].Partial {
		t.Fatalf("first sample: %+v %v", list, err)
	}
	now = now.Add(5 * time.Second) // let the container list cache expire
	s.SampleOnce(context.Background())
	byID, _, _, _ = s.Latest()
	api := byID["aaaaaaaaaaaa"]
	// 50,000 of 100,000 system ticks on 2 CPUs → 100% (one full core).
	if api.Partial || math.Abs(api.CPUPercent-100) > 1e-9 || api.MemoryBytes != 64<<20 || api.Name != "api" {
		t.Errorf("second sample = %+v", api)
	}

	// Watch() attaches stats to running watched containers only.
	report := c.Watch(context.Background())
	for _, ct := range report.Containers {
		if (ct.Name == "api") != (ct.Stats != nil) {
			t.Errorf("%s: stats attached = %v", ct.Name, ct.Stats != nil)
		}
	}
}

func TestAppendHistory(t *testing.T) {
	h := map[string][]StatsPoint{}
	for i := 0; i < HistoryLength+5; i++ {
		h = appendHistory(h, map[string]ContainerStats{"a": {CPUPercent: float64(i)}})
	}
	if len(h["a"]) != HistoryLength || h["a"][0].CPUPercent != 5 || h["a"][HistoryLength-1].CPUPercent != HistoryLength+4 {
		t.Errorf("history = %d points, first %v", len(h["a"]), h["a"][0])
	}
	h = appendHistory(h, map[string]ContainerStats{"b": {}})
	if _, kept := h["a"]; kept || len(h["b"]) != 1 {
		t.Errorf("unsampled containers should be dropped: %v", h)
	}
}
