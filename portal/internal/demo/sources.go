package demo

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"sort"
	"strconv"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/docker"
	"github.com/ccn8-caleb/kintsugi/portal/internal/hostmetrics"
	"github.com/ccn8-caleb/kintsugi/portal/internal/secrets"
	"github.com/ccn8-caleb/kintsugi/portal/internal/server"
)

// Sources returns seeded stand-ins for Docker, container stats, the host and
// the secret store, as of now. They describe the example shop's host: its
// Compose project, and the monitoring stack next to it.
func Sources(now time.Time) (server.Sources, error) {
	containers := seededContainers(now)
	stats := seededStats(containers, now)
	store, err := secrets.NewOpenBao("https://vault.example.com", "demo", "kv", "shop", "")
	if err != nil {
		return server.Sources{}, err
	}
	return server.Sources{
		Containers: seededDocker{containers: containers, stats: stats},
		Stats:      stats,
		Host:       seededHost{},
		Secrets:    seededStore{OpenBao: store, now: now},
	}, nil
}

type seededContainer struct {
	docker.Container
	env []string // environment variable names
	cpu float64  // typical CPU percent
	mem int64    // typical memory bytes
}

func seededContainers(now time.Time) []seededContainer {
	exit0, exit1 := 0, 1
	compose := func(project, service string, extra map[string]string) map[string]string {
		labels := map[string]string{"com.docker.compose.project": project, "com.docker.compose.service": service, docker.WatchLabel: "true"}
		for k, v := range extra {
			labels[k] = v
		}
		return labels
	}
	up := func(d time.Duration, health string) string {
		s := "Up " + humanDuration(d)
		if health != "" {
			s += " (" + health + ")"
		}
		return s
	}
	c := func(id, name, image, state, status, health string, exit *int, age time.Duration, project string, labels map[string]string, ports []docker.PortMapping) docker.Container {
		return docker.Container{ID: id, Name: name, Image: image, State: state, Status: status, Health: health, ExitCode: exit,
			CreatedAt: now.Add(-age), Labels: labels, ComposeProject: project, Ports: ports, Networks: []string{project + "_default"}, NetworkMode: project + "_default"}
	}
	return []seededContainer{
		{Container: c("3f2a91c0b7de", "shop-api-1", "registry.example.com/shop/api:1.4.2", "running", up(26*time.Hour, "healthy"), "healthy", nil, 26*time.Hour,
			"shop", compose("shop", "api", map[string]string{"kintsugi.tier": "app"}), []docker.PortMapping{{IP: "0.0.0.0", PrivatePort: 8080, PublicPort: 8080, Type: "tcp"}}),
			env: []string{"PUBLIC_URL", "LOG_LEVEL", "DATABASE_URL", "SESSION_SECRET", "PAYMENTS_API_KEY"}, cpu: 18, mem: 310 << 20},
		// No kintsugi.tier label: the docker-watch-labels rule reports it.
		{Container: c("8c41d2e6a019", "shop-worker-1", "registry.example.com/shop/worker:1.4.2", "running", up(26*time.Hour, ""), "", nil, 26*time.Hour,
			"shop", compose("shop", "worker", nil), nil),
			env: []string{"DATABASE_URL", "QUEUE_URL"}, cpu: 6, mem: 140 << 20},
		{Container: c("b5e07a3c9d12", "shop-db-1", "postgres:17", "running", up(9*24*time.Hour, "healthy"), "healthy", nil, 9*24*time.Hour,
			"shop", compose("shop", "db", map[string]string{"kintsugi.tier": "data"}), nil),
			env: []string{"POSTGRES_DB", "POSTGRES_PASSWORD"}, cpu: 4, mem: 520 << 20},
		{Container: c("d93f61b84a07", "shop-migrate-1", "registry.example.com/shop/api:1.4.2", "exited", "Exited (0) 26 hours ago", "", &exit0, 26*time.Hour,
			"shop", compose("shop", "migrate", map[string]string{"kintsugi.tier": "app"}), nil),
			env: []string{"DATABASE_URL"}},
		{Container: c("0a7c5e2f6b38", "shop-search-1", "registry.example.com/shop/search:0.9.0", "exited", "Exited (1) 3 hours ago", "", &exit1, 3*time.Hour,
			"shop", compose("shop", "search", map[string]string{"kintsugi.tier": "app"}), nil),
			env: []string{"SEARCH_URL"}},
		{Container: c("6e18b9d0c4f5", "monitoring-grafana-1", "grafana/grafana:12.3.0", "running", up(9*24*time.Hour, "healthy"), "healthy", nil, 9*24*time.Hour,
			"monitoring", compose("monitoring", "grafana", map[string]string{"kintsugi.tier": "observability"}), []docker.PortMapping{{IP: "127.0.0.1", PrivatePort: 3000, PublicPort: 3300, Type: "tcp"}}),
			env: []string{"GF_SECURITY_ADMIN_PASSWORD", "GF_SERVER_ROOT_URL"}, cpu: 2, mem: 95 << 20},
		{Container: c("f4c2a8e17d63", "monitoring-prometheus-1", "prom/prometheus:v3.8.0", "running", up(9*24*time.Hour, "healthy"), "healthy", nil, 9*24*time.Hour,
			"monitoring", compose("monitoring", "prometheus", map[string]string{"kintsugi.tier": "observability"}), nil),
			cpu: 3, mem: 230 << 20},
	}
}

func humanDuration(d time.Duration) string {
	switch {
	case d >= 48*time.Hour:
		return strconv.Itoa(int(d.Hours()/24)) + " days"
	case d >= 2*time.Hour:
		return strconv.Itoa(int(d.Hours())) + " hours"
	default:
		return strconv.Itoa(int(d.Minutes())) + " minutes"
	}
}

// seededDocker answers like the Docker Engine API would for these containers.
type seededDocker struct {
	containers []seededContainer
	stats      *statsSource
}

func (d seededDocker) list() []docker.Container {
	out := make([]docker.Container, len(d.containers))
	for i, c := range d.containers {
		out[i] = c.Container
	}
	return out
}

func (d seededDocker) List(context.Context) ([]docker.Container, error) { return d.list(), nil }

func (d seededDocker) Watch(context.Context) docker.WatchReport {
	byID, _, _, _ := d.stats.Latest()
	return docker.BuildWatchReport(d.list(), nil, byID)
}

func (d seededDocker) Info(context.Context) (docker.HostInfo, error) {
	running := 0
	for _, c := range d.containers {
		if c.State == "running" {
			running++
		}
	}
	return docker.HostInfo{CPUs: 8, MemoryBytes: 32 << 30, Containers: len(d.containers), ContainersRunning: running,
		ContainersStopped: len(d.containers) - running, Images: 14, ServerVersion: "29.1.2", OperatingSystem: "Ubuntu 24.04.3 LTS"}, nil
}

func (d seededDocker) DiskUsage(context.Context) (docker.DiskUsage, error) {
	return docker.DiskUsage{Images: 6_800 << 20, Containers: 310 << 20, Volumes: 12_400 << 20, BuildCache: 2_100 << 20}, nil
}

func (d seededDocker) Address() string { return "unix:///var/run/docker.sock (default)" }

func (d seededDocker) EnvNames(_ context.Context, id string) ([]string, error) {
	for _, c := range d.containers {
		if c.ID == id {
			return c.env, nil
		}
	}
	return nil, errors.New("no such container")
}

// statsSource holds a fixed history of samples, as the sampler would after
// running for ten minutes.
type statsSource struct {
	at      time.Time
	latest  map[string]docker.ContainerStats
	history map[string][]docker.StatsPoint
}

// seededStats makes the samples from a fixed seed, so every build draws the
// same shapes; only the times move with the build.
func seededStats(containers []seededContainer, now time.Time) *statsSource {
	rng := rand.New(rand.NewPCG(2026, 12))
	const interval = 15 * time.Second
	s := &statsSource{at: now, latest: map[string]docker.ContainerStats{}, history: map[string][]docker.StatsPoint{}}
	for _, c := range containers {
		if c.State != "running" {
			continue
		}
		phase := rng.Float64() * 2 * math.Pi
		var points []docker.StatsPoint
		for i := docker.HistoryLength - 1; i >= 0; i-- {
			wave := math.Sin(phase + float64(i)/5)
			cpu := math.Max(0.2, c.cpu*(1+0.35*wave+0.2*(rng.Float64()-0.5)))
			mem := int64(float64(c.mem) * (1 + 0.04*wave))
			points = append(points, docker.StatsPoint{At: now.Add(-time.Duration(i) * interval), CPUPercent: round1(cpu), MemoryBytes: mem})
		}
		last := points[len(points)-1]
		s.history[c.ID] = points
		s.latest[c.ID] = docker.ContainerStats{ID: c.ID, Name: c.Name, CPUPercent: last.CPUPercent, MemoryBytes: last.MemoryBytes,
			MemoryLimitBytes: 32 << 30, NetRxPerSec: round1(c.cpu * 900 * (0.8 + 0.4*rng.Float64())), NetTxPerSec: round1(c.cpu * 600 * (0.8 + 0.4*rng.Float64())),
			DiskReadPerSec: round1(c.cpu * 40 * rng.Float64()), DiskWritePerSec: round1(c.cpu * 120 * rng.Float64()), PIDs: 8 + rng.IntN(40), SampledAt: now}
	}
	return s
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }

func (s *statsSource) Run(context.Context) {}

func (s *statsSource) Latest() (map[string]docker.ContainerStats, []docker.ContainerStats, time.Time, error) {
	list := make([]docker.ContainerStats, 0, len(s.latest))
	for _, st := range s.latest {
		list = append(list, st)
	}
	// Highest CPU first, as the sampler returns them.
	sort.Slice(list, func(i, j int) bool {
		if list[i].CPUPercent != list[j].CPUPercent {
			return list[i].CPUPercent > list[j].CPUPercent
		}
		return list[i].Name < list[j].Name
	})
	return s.latest, list, s.at, nil
}

func (s *statsSource) History(id string) []docker.StatsPoint { return s.history[id] }

type seededHost struct{}

func (seededHost) Memory() (hostmetrics.Memory, error) {
	total, used := int64(32<<30), int64(19_300<<20)
	return hostmetrics.Memory{TotalBytes: total, AvailableBytes: total - used, UsedBytes: used, UsedPercent: round1(float64(used) / float64(total) * 100)}, nil
}

func (seededHost) Load() (hostmetrics.Load, error) {
	return hostmetrics.Load{One: 1.24, Five: 0.97, Fifteen: 0.88}, nil
}

func (seededHost) Disks() ([]hostmetrics.Disk, []error) {
	disk := func(path string, totalGiB, usedGiB int64) hostmetrics.Disk {
		total, used := totalGiB<<30, usedGiB<<30
		return hostmetrics.Disk{Path: path, TotalBytes: total, UsedBytes: used, FreeBytes: total - used, UsedPercent: round1(float64(used) / float64(total) * 100)}
	}
	// The Docker volume disk is past the 80% warning on purpose.
	return []hostmetrics.Disk{disk("/", 234, 118), disk("/var/lib/docker", 468, 392)}, nil
}

// seededStore is the shop's OpenBao, listing metadata only, as the real one does.
type seededStore struct {
	*secrets.OpenBao
	now time.Time
}

func (s seededStore) List(context.Context) ([]secrets.StoreEntry, []string, error) {
	day := 24 * time.Hour
	entry := func(name string, version int64, age time.Duration, by string) secrets.StoreEntry {
		return secrets.StoreEntry{Path: "shop/production/" + name, Type: "kv", Version: version, LastModified: s.now.Add(-age),
			Metadata: map[string]string{"owner": "storefront", "rotated-by": by}}
	}
	return []secrets.StoreEntry{
		entry("DATABASE_URL", 4, 34*day, "jordan@example.com"),
		entry("PAYMENTS_API_KEY", 7, 12*day, "jordan@example.com"),
		// Older than the 90-day rotation limit.
		entry("SESSION_SECRET", 2, 211*day, "avery@example.com"),
		entry("POSTGRES_PASSWORD", 3, 60*day, "avery@example.com"),
		// Nothing declares or uses it any more.
		entry("LEGACY_SMTP_PASSWORD", 1, 400*day, "avery@example.com"),
	}, nil, nil
}
