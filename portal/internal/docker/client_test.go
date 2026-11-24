package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseStatus(t *testing.T) {
	cases := []struct {
		status, health string
		exit           *int
	}{
		{"Up 5 minutes (healthy)", "healthy", nil},
		{"Up 2 seconds (health: starting)", "starting", nil},
		{"Up 3 hours (unhealthy)", "unhealthy", nil},
		{"Up 1 minute", "", nil},
		{"Exited (137) 2 hours ago", "", ptr(137)},
		{"Exited (0) 5 seconds ago", "", ptr(0)},
		{"Created", "", nil},
	}
	for _, c := range cases {
		if got := parseHealth(c.status); got != c.health {
			t.Errorf("parseHealth(%q) = %q, want %q", c.status, got, c.health)
		}
		got := parseExitCode(c.status)
		if (got == nil) != (c.exit == nil) || (got != nil && *got != *c.exit) {
			t.Errorf("parseExitCode(%q) = %v, want %v", c.status, deref(got), deref(c.exit))
		}
	}
}

func TestToContainerMergesDualStackPorts(t *testing.T) {
	a := apiContainer{ID: "0123456789abcdef", Names: []string{"/db"}, Status: "Up 1 minute (healthy)"}
	a.Ports = append(a.Ports,
		struct {
			IP          string `json:"IP"`
			PrivatePort int    `json:"PrivatePort"`
			PublicPort  int    `json:"PublicPort"`
			Type        string `json:"Type"`
		}{"0.0.0.0", 5432, 5432, "tcp"},
		struct {
			IP          string `json:"IP"`
			PrivatePort int    `json:"PrivatePort"`
			PublicPort  int    `json:"PublicPort"`
			Type        string `json:"Type"`
		}{"::", 5432, 5432, "tcp"},
	)
	c := toContainer(a)
	if c.ID != "0123456789ab" || c.Name != "db" || c.Health != "healthy" {
		t.Errorf("container = %+v", c)
	}
	if len(c.Ports) != 1 {
		t.Errorf("ports = %+v, want the IPv4/IPv6 pair merged", c.Ports)
	}
	if c.Labels == nil {
		t.Error("labels must never be nil")
	}
}

// fakeDaemon serves /containers/json on a unix socket and counts requests.
func fakeDaemon(t *testing.T, body string) (sock string, hits *atomic.Int32) {
	t.Helper()
	dir, err := os.MkdirTemp("", "dk") // short path: unix socket paths are limited to ~100 bytes
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock = filepath.Join(dir, "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	hits = &atomic.Int32{}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch {
		case r.URL.Path == "/containers/json" && r.URL.Query().Get("all") == "true":
			fmt.Fprint(w, body)
		case r.URL.Path == "/info":
			fmt.Fprint(w, `{"NCPU":8,"MemTotal":17179869184,"Containers":5,"ContainersRunning":3,"ContainersStopped":2,"Images":12,"ServerVersion":"29.0.1"}`)
		case r.URL.Path == "/system/df":
			fmt.Fprint(w, `{"LayersSize":1000,"Containers":[{"SizeRw":10},{"SizeRw":5}],"Volumes":[{"UsageData":{"Size":200}},{"UsageData":{"Size":-1}}],"BuildCache":[{"Size":7}]}`)
		default:
			http.NotFound(w, r)
		}
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return sock, hits
}

const twoContainers = `[
 {"Id":"bbbbbbbbbbbbbbbb","Names":["/worker"],"Image":"w","State":"exited","Status":"Exited (1) 1 minute ago","Created":1700000000,"Labels":{"kintsugi.watch":"true"}},
 {"Id":"aaaaaaaaaaaaaaaa","Names":["/api"],"Image":"a","State":"running","Status":"Up 1 minute (unhealthy)","Created":1700000000,
  "Labels":{"kintsugi.watch":"true","kintsugi.tier":"app","com.docker.compose.project":"portal","secret.token":"x"}}
]`

func TestClientListWatchAndCache(t *testing.T) {
	sock, hits := fakeDaemon(t, twoContainers)
	t.Setenv("DOCKER_HOST", "unix://"+sock)
	c := NewClientFromEnv()
	now := time.Unix(1_000_000, 0)
	c.now = func() time.Time { return now }

	report := c.Watch(context.Background())
	if report.Daemon.State != DaemonConnected || report.TotalScanned != 2 || len(report.Containers) != 2 {
		t.Fatalf("report = %+v", report)
	}
	api, worker := report.Containers[0], report.Containers[1]
	if api.Name != "api" || worker.Name != "worker" {
		t.Errorf("containers not sorted by name: %s, %s", api.Name, worker.Name)
	}
	if api.Health != "unhealthy" || api.ComposeProject != "portal" || api.Tier != "app" {
		t.Errorf("api = %+v", api)
	}
	if _, leaked := api.Labels["secret.token"]; leaked {
		t.Error("only kintsugi.* and compose labels should be exposed to the UI")
	}
	if worker.Tier != "unassigned" || worker.ExitCode == nil || *worker.ExitCode != 1 {
		t.Errorf("worker = %+v", worker)
	}

	c.Watch(context.Background())
	if hits.Load() != 1 {
		t.Errorf("daemon queried %d times within the cache window, want 1", hits.Load())
	}
	now = now.Add(cacheTTL + time.Millisecond)
	c.Watch(context.Background())
	if hits.Load() != 2 {
		t.Errorf("daemon queried %d times after the cache expired, want 2", hits.Load())
	}
}

func TestClientErrors(t *testing.T) {
	t.Run("missing socket", func(t *testing.T) {
		t.Setenv("DOCKER_HOST", "unix:///nonexistent/docker.sock")
		r := NewClientFromEnv().Watch(context.Background())
		if r.Daemon.State != DaemonUnreachable || r.Containers == nil {
			t.Errorf("daemon = %+v, containers nil = %v", r.Daemon, r.Containers == nil)
		}
	})
	t.Run("permission denied", func(t *testing.T) {
		s := Status(nil, &net.OpError{Op: "dial", Err: os.ErrPermission})
		if s.State != DaemonUnreachable || !strings.Contains(s.Message, "permission denied") {
			t.Errorf("status = %+v", s)
		}
	})
	t.Run("TLS not supported", func(t *testing.T) {
		t.Setenv("DOCKER_HOST", "tcp://remote:2376")
		t.Setenv("DOCKER_TLS_VERIFY", "1")
		if s := NewClientFromEnv().Watch(context.Background()).Daemon; s.State != DaemonUnsupported {
			t.Errorf("status = %+v", s)
		}
	})
	t.Run("ssh not supported", func(t *testing.T) {
		t.Setenv("DOCKER_HOST", "ssh://user@host")
		if s := NewClientFromEnv().Watch(context.Background()).Daemon; s.State != DaemonUnsupported {
			t.Errorf("status = %+v", s)
		}
	})
	t.Run("bad response", func(t *testing.T) {
		sock, _ := fakeDaemon(t, `not json`)
		t.Setenv("DOCKER_HOST", "unix://"+sock)
		if s := NewClientFromEnv().Watch(context.Background()).Daemon; s.State != DaemonError {
			t.Errorf("status = %+v", s)
		}
	})
	t.Run("generic error", func(t *testing.T) {
		if s := Status(nil, errors.New("boom")); s.State != DaemonError {
			t.Errorf("status = %+v", s)
		}
	})
}

func ptr(i int) *int { return &i }

func deref(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

func TestHostInfoAndDiskUsage(t *testing.T) {
	sock, hits := fakeDaemon(t, "[]")
	t.Setenv("DOCKER_HOST", "unix://"+sock)
	c := NewClientFromEnv()
	info, err := c.Info(context.Background())
	if err != nil || info.CPUs != 8 || info.MemoryBytes != 16<<30 || info.ContainersRunning != 3 {
		t.Fatalf("info = %+v, %v", info, err)
	}
	df, err := c.DiskUsage(context.Background())
	if err != nil || df.Total() != 1000+15+200+7 {
		t.Fatalf("disk usage = %+v (total %d), %v", df, df.Total(), err)
	}
	c.Info(context.Background())
	c.DiskUsage(context.Background())
	if hits.Load() != 2 {
		t.Errorf("daemon queried %d times; info and df should be cached", hits.Load())
	}
}

func TestToContainerNetworksAndMounts(t *testing.T) {
	var a apiContainer
	raw := `{"Id":"0123456789abcdef","Names":["/traefik"],"HostConfig":{"NetworkMode":"proxy"},
		"NetworkSettings":{"Networks":{"proxy":{},"monitoring":{}}},
		"Mounts":[{"Type":"bind","Source":"/var/run/docker.sock","Destination":"/var/run/docker.sock","RW":false}]}`
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		t.Fatal(err)
	}
	c := toContainer(a)
	if c.NetworkMode != "proxy" || len(c.Networks) != 2 || c.Networks[0] != "monitoring" {
		t.Errorf("networks = %v, mode %q", c.Networks, c.NetworkMode)
	}
	if len(c.Mounts) != 1 || c.Mounts[0].Source != "/var/run/docker.sock" || c.Mounts[0].RW {
		t.Errorf("mounts = %+v", c.Mounts)
	}
}

func TestEnvNamesDropValues(t *testing.T) {
	var inspect struct {
		Config struct {
			Env EnvNames `json:"Env"`
		} `json:"Config"`
	}
	raw := `{"Config":{"Env":["PATH=/usr/bin","DB_PASSWORD=hunter2","EMPTY=","FLAG"]}}`
	if err := json.Unmarshal([]byte(raw), &inspect); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(inspect.Config.Env, ",")
	if got != "PATH,DB_PASSWORD,EMPTY,FLAG" || strings.Contains(got, "hunter2") {
		t.Errorf("names = %q", got)
	}
}
