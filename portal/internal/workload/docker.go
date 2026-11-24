package workload

import (
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/ccn8-caleb/kintsugi/portal/internal/docker"
)

// Labels shown with a workload: Kintsugi's own, Compose metadata and Traefik routing.
var shownLabelPrefixes = []string{"kintsugi.", "com.docker.compose.", "traefik."}

var (
	socketPaths      = map[string]bool{"/var/run/docker.sock": true, "/run/docker.sock": true}
	socketProxyImage = regexp.MustCompile(`(?i)(docker-?socket-?proxy|socket-proxy|docker-proxy)`)
	routerRule       = regexp.MustCompile(`^traefik\.http\.routers\.([^.]+)\.rule$`)
	hostMatcher      = regexp.MustCompile(`Host(?:SNI)?\(([^)]*)\)`)
	quoted           = regexp.MustCompile("[`\"']([^`\"']+)[`\"']")
)

// DockerInput is what FromDocker needs besides the container list.
type DockerInput struct {
	Containers []docker.Container
	Daemon     docker.DaemonStatus
	Stats      map[string]docker.ContainerStats // by short ID
	History    func(id string) []docker.StatsPoint
	// Environment resolves a container's environment slug from its labels and Compose project.
	Environment func(labels map[string]string, composeProject string) string
}

// FromDocker builds the report: watched containers, their unwatched network peers, and networks.
func FromDocker(in DockerInput) Report {
	report := Report{
		Sources:   []Source{{Kind: "docker", Name: "local", State: in.Daemon.State, Message: in.Daemon.Message, TotalScanned: len(in.Containers)}},
		Workloads: []Workload{},
		Peers:     []Workload{},
		Networks:  []Network{},
	}
	watchedNets := map[string]*Network{}
	for _, c := range in.Containers {
		if c.Labels[docker.WatchLabel] != "true" {
			continue
		}
		w := fromContainer(c, in)
		report.Workloads = append(report.Workloads, w)
		for _, n := range w.Networks {
			if watchedNets[n] == nil {
				watchedNets[n] = &Network{Name: n, Source: "docker"}
			}
			watchedNets[n].Watched++
		}
	}
	for _, c := range in.Containers {
		if c.Labels[docker.WatchLabel] == "true" {
			continue
		}
		shared := false
		for _, n := range c.Networks {
			if net := watchedNets[n]; net != nil {
				net.Peers++
				shared = true
			}
		}
		if shared {
			report.Peers = append(report.Peers, fromContainer(c, in))
		}
	}
	for _, n := range watchedNets {
		report.Networks = append(report.Networks, *n)
	}
	sort.Slice(report.Networks, func(i, j int) bool { return report.Networks[i].Name < report.Networks[j].Name })
	return report
}

func fromContainer(c docker.Container, in DockerInput) Workload {
	tier := c.Labels["kintsugi.tier"]
	if tier == "" {
		tier = "unassigned"
	}
	labels := map[string]string{}
	for k, v := range c.Labels {
		for _, prefix := range shownLabelPrefixes {
			if strings.HasPrefix(k, prefix) {
				labels[k] = v
			}
		}
	}
	w := Workload{
		ID:          "docker:" + c.ID,
		Source:      "docker",
		Name:        c.Name,
		Group:       c.ComposeProject,
		Tier:        tier,
		Image:       c.Image,
		State:       c.State,
		Status:      c.Status,
		Health:      c.Health,
		ExitCode:    c.ExitCode,
		CreatedAt:   c.CreatedAt,
		Watched:     c.Labels[docker.WatchLabel] == "true",
		Networks:    append([]string{}, c.Networks...),
		Ports:       ports(c.Ports),
		Entrypoints: entrypoints(c),
		Privileges:  privileges(c),
		Labels:      labels,
		// Container names are restricted to [a-zA-Z0-9][a-zA-Z0-9_.-]*, so they are shell-safe.
		Commands: map[string]string{
			"logs":    "docker logs -f --tail 100 " + c.Name,
			"inspect": "docker inspect " + c.Name,
			"stats":   "docker stats --no-stream " + c.Name,
		},
	}
	if in.Environment != nil {
		w.Environment = in.Environment(c.Labels, c.ComposeProject)
	}
	if st, ok := in.Stats[c.ID]; ok && c.State == "running" {
		r := &Resources{
			CPUPercent: st.CPUPercent, MemoryBytes: st.MemoryBytes, MemoryLimitBytes: st.MemoryLimitBytes,
			NetRxPerSec: st.NetRxPerSec, NetTxPerSec: st.NetTxPerSec,
			DiskReadPerSec: st.DiskReadPerSec, DiskWritePerSec: st.DiskWritePerSec,
			PIDs: st.PIDs, SampledAt: st.SampledAt, Partial: st.Partial, History: []Point{},
		}
		if in.History != nil {
			for _, p := range in.History(c.ID) {
				r.History = append(r.History, Point{At: p.At, CPUPercent: p.CPUPercent, MemoryBytes: p.MemoryBytes})
			}
		}
		w.Resources = r
	}
	return w
}

func isLoopback(ip string) bool {
	addr, err := netip.ParseAddr(ip)
	return err == nil && addr.Unmap().IsLoopback()
}

func ports(in []docker.PortMapping) []Port {
	out := []Port{}
	for _, p := range in {
		out = append(out, Port{HostIP: p.IP, HostPort: p.PublicPort, Port: p.PrivatePort, Protocol: p.Type, LocalOnly: p.PublicPort > 0 && isLoopback(p.IP)})
	}
	return out
}

// entrypoints lists published ports and Traefik HTTP routes (by router, sorted).
func entrypoints(c docker.Container) []Entrypoint {
	out := []Entrypoint{}
	for _, p := range c.Ports {
		if p.PublicPort == 0 {
			continue
		}
		label := ":" + strconv.Itoa(p.PublicPort) + "/" + p.Type
		if p.PublicPort != p.PrivatePort {
			label += " → " + strconv.Itoa(p.PrivatePort)
		}
		out = append(out, Entrypoint{Kind: "port", Label: label, LocalOnly: isLoopback(p.IP)})
	}
	if c.Labels["traefik.enable"] == "false" {
		return out
	}
	var routers []string
	for k := range c.Labels {
		if m := routerRule.FindStringSubmatch(k); m != nil {
			routers = append(routers, m[1])
		}
	}
	sort.Strings(routers)
	for _, r := range routers {
		via := "traefik:" + r
		network := c.Labels["traefik.docker.network"]
		hosts := routeHosts(c.Labels["traefik.http.routers."+r+".rule"])
		if len(hosts) == 0 {
			out = append(out, Entrypoint{Kind: "route", Label: c.Labels["traefik.http.routers."+r+".rule"], Via: via, Network: network})
		}
		for _, h := range hosts {
			out = append(out, Entrypoint{Kind: "route", Label: h, Via: via, Network: network})
		}
	}
	return out
}

// routeHosts extracts host names from a Traefik rule such as
// Host(`a.example.com`) || Host(`b.example.com`) && PathPrefix(`/api`).
func routeHosts(rule string) []string {
	var hosts []string
	for _, m := range hostMatcher.FindAllStringSubmatch(rule, -1) {
		for _, q := range quoted.FindAllStringSubmatch(m[1], -1) {
			hosts = append(hosts, q[1])
		}
	}
	return hosts
}

func privileges(c docker.Container) []Privilege {
	out := []Privilege{}
	for _, m := range c.Mounts {
		if socketPaths[m.Source] {
			mode := "read-only"
			if m.RW {
				mode = "read-write"
			}
			out = append(out, Privilege{Kind: "docker-socket", Detail: m.Source + " (" + mode + ")"})
		}
	}
	if socketProxyImage.MatchString(c.Image) {
		out = append(out, Privilege{Kind: "socket-proxy", Detail: "Docker socket proxy (" + c.Image + "): what it exposes depends on its settings"})
	}
	if c.NetworkMode == "host" {
		out = append(out, Privilege{Kind: "host-network", Detail: "shares the host's network stack"})
	}
	return out
}
