package docker

import (
	"context"
	"net/url"
	"sort"
	"sync"
	"time"
)

// ContainerStats is one container's resource use, from two consecutive samples.
type ContainerStats struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// CPUPercent: 100 = one full CPU core (like `docker stats`). Zero until a
	// second sample exists.
	CPUPercent float64 `json:"cpuPercent"`
	// MemoryBytes excludes reclaimable page cache (like `docker stats`).
	MemoryBytes      int64     `json:"memoryBytes"`
	MemoryLimitBytes int64     `json:"memoryLimitBytes"`
	NetRxPerSec      float64   `json:"netRxPerSec"`
	NetTxPerSec      float64   `json:"netTxPerSec"`
	DiskReadPerSec   float64   `json:"diskReadPerSec"`
	DiskWritePerSec  float64   `json:"diskWritePerSec"`
	PIDs             int       `json:"pids"`
	SampledAt        time.Time `json:"sampledAt"`
	// Rates and CPU need two samples; Partial is true for the first one.
	Partial bool `json:"partial"`
}

// rawStats is the subset of GET /containers/{id}/stats we use.
type rawStats struct {
	Read     time.Time `json:"read"`
	CPUStats struct {
		CPUUsage struct {
			TotalUsage  uint64   `json:"total_usage"`
			PercpuUsage []uint64 `json:"percpu_usage"`
		} `json:"cpu_usage"`
		SystemUsage uint64 `json:"system_cpu_usage"`
		OnlineCPUs  int    `json:"online_cpus"`
	} `json:"cpu_stats"`
	MemoryStats struct {
		Usage uint64            `json:"usage"`
		Limit uint64            `json:"limit"`
		Stats map[string]uint64 `json:"stats"`
	} `json:"memory_stats"`
	Networks map[string]struct {
		RxBytes uint64 `json:"rx_bytes"`
		TxBytes uint64 `json:"tx_bytes"`
	} `json:"networks"`
	BlkioStats struct {
		IOServiceBytesRecursive []struct {
			Op    string `json:"op"`
			Value uint64 `json:"value"`
		} `json:"io_service_bytes_recursive"`
	} `json:"blkio_stats"`
	PidsStats struct {
		Current int `json:"current"`
	} `json:"pids_stats"`
}

type counters struct {
	at                  time.Time
	cpuTotal, cpuSystem uint64
	netRx, netTx        uint64
	diskRead, diskWrite uint64
}

func (r rawStats) counters() counters {
	c := counters{at: r.Read, cpuTotal: r.CPUStats.CPUUsage.TotalUsage, cpuSystem: r.CPUStats.SystemUsage}
	for _, n := range r.Networks {
		c.netRx += n.RxBytes
		c.netTx += n.TxBytes
	}
	for _, io := range r.BlkioStats.IOServiceBytesRecursive {
		switch io.Op {
		case "read", "Read":
			c.diskRead += io.Value
		case "write", "Write":
			c.diskWrite += io.Value
		}
	}
	return c
}

// memoryBytes subtracts page cache like the Docker CLI: inactive_file on
// cgroup v2, total_inactive_file on cgroup v1.
func (r rawStats) memoryBytes() int64 {
	used := r.MemoryStats.Usage
	cache := r.MemoryStats.Stats["inactive_file"]
	if v, ok := r.MemoryStats.Stats["total_inactive_file"]; ok {
		cache = v
	}
	if cache < used {
		used -= cache
	}
	return int64(used)
}

func (r rawStats) onlineCPUs() int {
	if r.CPUStats.OnlineCPUs > 0 {
		return r.CPUStats.OnlineCPUs
	}
	if n := len(r.CPUStats.CPUUsage.PercpuUsage); n > 0 {
		return n
	}
	return 1
}

// computeStats derives a ContainerStats from the current sample and the previous counters (if any).
func computeStats(id, name string, cur rawStats, prev *counters) ContainerStats {
	s := ContainerStats{
		ID: id, Name: name, SampledAt: cur.Read,
		MemoryBytes: cur.memoryBytes(), MemoryLimitBytes: int64(cur.MemoryStats.Limit),
		PIDs: cur.PidsStats.Current, Partial: prev == nil,
	}
	if prev == nil {
		return s
	}
	now := cur.counters()
	if now.cpuSystem > prev.cpuSystem && now.cpuTotal >= prev.cpuTotal {
		s.CPUPercent = float64(now.cpuTotal-prev.cpuTotal) / float64(now.cpuSystem-prev.cpuSystem) * float64(cur.onlineCPUs()) * 100
	}
	if secs := now.at.Sub(prev.at).Seconds(); secs > 0 {
		rate := func(a, b uint64) float64 {
			if a < b { // counter reset (container restarted)
				return 0
			}
			return float64(a-b) / secs
		}
		s.NetRxPerSec, s.NetTxPerSec = rate(now.netRx, prev.netRx), rate(now.netTx, prev.netTx)
		s.DiskReadPerSec, s.DiskWritePerSec = rate(now.diskRead, prev.diskRead), rate(now.diskWrite, prev.diskWrite)
	}
	return s
}

// Sampler collects stats for watched, running containers in the background.
type Sampler struct {
	client   *Client
	interval time.Duration

	mu      sync.Mutex
	prev    map[string]counters
	latest  map[string]ContainerStats
	history map[string][]StatsPoint
	err     error
	at      time.Time
}

// HistoryLength is how many samples History keeps per container
// (40 × the 15-second interval = the last 10 minutes).
const HistoryLength = 40

// StatsPoint is one sample, for sparklines.
type StatsPoint struct {
	At          time.Time `json:"at"`
	CPUPercent  float64   `json:"cpuPercent"`
	MemoryBytes int64     `json:"memoryBytes"`
}

// NewSampler creates a sampler; call Run to start it.
func (c *Client) NewSampler(interval time.Duration) *Sampler {
	s := &Sampler{client: c, interval: interval, prev: map[string]counters{}, latest: map[string]ContainerStats{}, history: map[string][]StatsPoint{}}
	c.sampler = s
	return s
}

// Run samples until ctx is cancelled.
func (s *Sampler) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		s.SampleOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// SampleOnce takes one sample of every watched, running container.
func (s *Sampler) SampleOnce(ctx context.Context) {
	containers, err := s.client.List(ctx)
	if err != nil {
		s.mu.Lock()
		s.err, s.at = err, time.Now()
		s.mu.Unlock()
		return
	}
	type result struct {
		c   Container
		raw rawStats
		err error
	}
	var targets []Container
	for _, c := range containers {
		if c.Labels[WatchLabel] == "true" && c.State == "running" {
			targets = append(targets, c)
		}
	}
	results := make(chan result, len(targets))
	sem := make(chan struct{}, 4) // at most 4 stats requests at once
	for _, c := range targets {
		go func(c Container) {
			sem <- struct{}{}
			defer func() { <-sem }()
			var raw rawStats
			err := s.client.getJSON(ctx, "/containers/"+url.PathEscape(c.ID)+"/stats?stream=false&one-shot=true", 5*time.Second, &raw)
			if err == nil && raw.Read.IsZero() {
				raw.Read = time.Now()
			}
			results <- result{c, raw, err}
		}(c)
	}

	latest := map[string]ContainerStats{}
	prev := map[string]counters{}
	s.mu.Lock()
	old := s.prev
	s.mu.Unlock()
	for range targets {
		r := <-results
		if r.err != nil {
			continue // the container may have stopped between list and stats
		}
		var p *counters
		if c, ok := old[r.c.ID]; ok {
			p = &c
		}
		latest[r.c.ID] = computeStats(r.c.ID, r.c.Name, r.raw, p)
		prev[r.c.ID] = r.raw.counters()
	}
	s.mu.Lock()
	s.latest, s.prev, s.err, s.at = latest, prev, nil, time.Now()
	s.history = appendHistory(s.history, latest)
	s.mu.Unlock()
}

// appendHistory adds this round's samples, keeps the last HistoryLength per
// container, and forgets containers that were not sampled (stopped or gone).
func appendHistory(history map[string][]StatsPoint, latest map[string]ContainerStats) map[string][]StatsPoint {
	next := make(map[string][]StatsPoint, len(latest))
	for id, st := range latest {
		points := append(history[id], StatsPoint{At: st.SampledAt, CPUPercent: st.CPUPercent, MemoryBytes: st.MemoryBytes})
		if len(points) > HistoryLength {
			points = append([]StatsPoint(nil), points[len(points)-HistoryLength:]...)
		}
		next[id] = points
	}
	return next
}

// History returns recent samples for a container (oldest first; nil if none).
func (s *Sampler) History(id string) []StatsPoint {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]StatsPoint(nil), s.history[id]...)
}

// Latest returns the most recent stats keyed by short container ID, sorted
// list by CPU use (highest first), and when they were taken.
func (s *Sampler) Latest() (map[string]ContainerStats, []ContainerStats, time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := make([]ContainerStats, 0, len(s.latest))
	for _, st := range s.latest {
		list = append(list, st)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].CPUPercent != list[j].CPUPercent {
			return list[i].CPUPercent > list[j].CPUPercent
		}
		return list[i].Name < list[j].Name
	})
	byID := make(map[string]ContainerStats, len(s.latest))
	for k, v := range s.latest {
		byID[k] = v
	}
	return byID, list, s.at, s.err
}
