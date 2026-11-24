package workload

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/docker"
)

func TestRouteHosts(t *testing.T) {
	cases := map[string][]string{
		"Host(`grafana.example.com`)":                                {"grafana.example.com"},
		"Host(`a.example.com`) || Host(`b.example.com`)":             {"a.example.com", "b.example.com"},
		"Host(`a.example.com`, `b.example.com`) && PathPrefix(`/x`)": {"a.example.com", "b.example.com"},
		`HostSNI("db.example.com")`:                                  {"db.example.com"},
		"PathPrefix(`/api`)":                                         nil,
	}
	for rule, want := range cases {
		if got := routeHosts(rule); !reflect.DeepEqual(got, want) {
			t.Errorf("routeHosts(%q) = %v, want %v", rule, got, want)
		}
	}
}

func TestFromDocker(t *testing.T) {
	watch := map[string]string{docker.WatchLabel: "true"}
	with := func(extra map[string]string) map[string]string {
		m := map[string]string{}
		for k, v := range watch {
			m[k] = v
		}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	containers := []docker.Container{
		{
			ID: "aaa", Name: "grafana", Image: "grafana/grafana", State: "running", ComposeProject: "mon",
			Networks: []string{"monitoring", "proxy"},
			Labels: with(map[string]string{
				"kintsugi.tier": "observability", "secret.token": "x",
				"traefik.http.routers.graf.rule": "Host(`grafana.example.com`)",
				"traefik.docker.network":         "proxy",
			}),
			Ports: []docker.PortMapping{{IP: "127.0.0.1", PublicPort: 3300, PrivatePort: 3000, Type: "tcp"}},
		},
		{
			ID: "bbb", Name: "traefik", Image: "traefik:v3", State: "running", Networks: []string{"proxy"},
			Labels: watch,
			Mounts: []docker.Mount{{Type: "bind", Source: "/var/run/docker.sock", Destination: "/var/run/docker.sock", RW: false}},
		},
		// Unwatched: one shares "monitoring" (a peer), one shares nothing.
		{ID: "ccc", Name: "prometheus", Image: "prom/prometheus", State: "running", Networks: []string{"monitoring"}, Labels: map[string]string{}},
		{ID: "ddd", Name: "loner", Image: "x", State: "running", Networks: []string{"other"}, Labels: map[string]string{}},
		{ID: "eee", Name: "proxy", Image: "tecnativa/docker-socket-proxy", State: "running", NetworkMode: "host", Labels: watch},
	}
	stats := map[string]docker.ContainerStats{"aaa": {CPUPercent: 3.5, MemoryBytes: 100}}
	history := func(id string) []docker.StatsPoint {
		if id == "aaa" {
			return []docker.StatsPoint{{At: time.Unix(1, 0), CPUPercent: 2}, {At: time.Unix(2, 0), CPUPercent: 3.5}}
		}
		return nil
	}
	r := FromDocker(DockerInput{
		Containers: containers, Daemon: docker.DaemonStatus{State: "connected"}, Stats: stats, History: history,
		Environment: func(labels map[string]string, project string) string {
			if project == "mon" {
				return "production"
			}
			return "development"
		},
	})

	if len(r.Workloads) != 3 || len(r.Peers) != 1 || r.Peers[0].Name != "prometheus" || r.Peers[0].Watched {
		t.Fatalf("workloads=%d peers=%+v", len(r.Workloads), r.Peers)
	}
	g := r.Workloads[0]
	if g.ID != "docker:aaa" || g.Group != "mon" || g.Tier != "observability" || g.Environment != "production" {
		t.Errorf("grafana = %+v", g)
	}
	if _, leaked := g.Labels["secret.token"]; leaked || g.Labels["traefik.docker.network"] != "proxy" {
		t.Errorf("labels = %v", g.Labels)
	}
	wantEntry := []Entrypoint{
		{Kind: "port", Label: ":3300/tcp → 3000", LocalOnly: true},
		{Kind: "route", Label: "grafana.example.com", Via: "traefik:graf", Network: "proxy"},
	}
	if !reflect.DeepEqual(g.Entrypoints, wantEntry) {
		t.Errorf("entrypoints = %+v", g.Entrypoints)
	}
	if g.Resources == nil || g.Resources.CPUPercent != 3.5 || len(g.Resources.History) != 2 {
		t.Errorf("resources = %+v", g.Resources)
	}
	if tr := r.Workloads[1]; len(tr.Privileges) != 1 || tr.Privileges[0].Kind != "docker-socket" || !strings.Contains(tr.Privileges[0].Detail, "read-only") {
		t.Errorf("traefik privileges = %+v", tr.Privileges)
	}
	if px := r.Workloads[2]; len(px.Privileges) != 2 || px.Privileges[0].Kind != "socket-proxy" || px.Privileges[1].Kind != "host-network" {
		t.Errorf("proxy privileges = %+v", px.Privileges)
	}
	wantNets := []Network{{Name: "monitoring", Source: "docker", Watched: 1, Peers: 1}, {Name: "proxy", Source: "docker", Watched: 2}}
	if !reflect.DeepEqual(r.Networks, wantNets) {
		t.Errorf("networks = %+v", r.Networks)
	}
}
