// Package workload is the source-neutral view of running software behind the
// Platform Containers views (list, tile, network). Docker containers map onto
// it today; Kubernetes snapshots (pods/deployments) are meant to map onto the
// same shape later, so the UI never needs to know where a workload came from.
package workload

import "time"

// Workload is one container (Docker) or pod/deployment (Kubernetes, later).
type Workload struct {
	ID     string `json:"id"`     // source-qualified, e.g. "docker:3f2a9c1b0d4e"
	Source string `json:"source"` // "docker" (later: "kubernetes")
	Name   string `json:"name"`
	// Group is the Compose project (Docker) or namespace (Kubernetes); "" if none.
	Group       string `json:"group"`
	Tier        string `json:"tier"`        // kintsugi.tier label, "unassigned" if missing
	Environment string `json:"environment"` // slug from Settings → Environments, "" = none
	Image       string `json:"image"`
	// State: created | running | paused | restarting | exited | dead (Kubernetes phases map onto these).
	State     string    `json:"state"`
	Status    string    `json:"status"`           // human-readable, e.g. "Up 3 minutes (healthy)"
	Health    string    `json:"health,omitempty"` // healthy | unhealthy | starting | "" (no check)
	ExitCode  *int      `json:"exitCode,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	// Watched workloads opted in (kintsugi.watch=true); unwatched ones are
	// returned only as network peers of watched ones.
	Watched     bool              `json:"watched"`
	Networks    []string          `json:"networks"`
	Ports       []Port            `json:"ports"`
	Entrypoints []Entrypoint      `json:"entrypoints"`
	Privileges  []Privilege       `json:"privileges"`
	Labels      map[string]string `json:"labels"`
	Resources   *Resources        `json:"resources,omitempty"`
	// Commands are copyable CLI commands: logs, inspect, stats.
	Commands map[string]string `json:"commands"`
}

type Port struct {
	HostIP    string `json:"hostIp,omitempty"`
	HostPort  int    `json:"hostPort,omitempty"` // 0 = exposed but not published
	Port      int    `json:"port"`
	Protocol  string `json:"protocol"`
	LocalOnly bool   `json:"localOnly,omitempty"` // published on a loopback address only
}

// Entrypoint is a way in from outside: a published port or a reverse-proxy route.
type Entrypoint struct {
	Kind  string `json:"kind"`  // "port" | "route"
	Label string `json:"label"` // e.g. ":9500/tcp" or "grafana.example.com"
	// Via is the router or proxy that serves it, e.g. "traefik:grafana".
	Via string `json:"via,omitempty"`
	// Network the route reaches the workload on ("" = not stated / host port).
	Network   string `json:"network,omitempty"`
	LocalOnly bool   `json:"localOnly,omitempty"`
}

// Privilege is something that gives a workload power over its host.
type Privilege struct {
	Kind   string `json:"kind"`   // "docker-socket" | "socket-proxy" | "host-network"
	Detail string `json:"detail"` // e.g. "/var/run/docker.sock (read-write)"
}

type Resources struct {
	CPUPercent       float64   `json:"cpuPercent"`
	MemoryBytes      int64     `json:"memoryBytes"`
	MemoryLimitBytes int64     `json:"memoryLimitBytes"`
	NetRxPerSec      float64   `json:"netRxPerSec"`
	NetTxPerSec      float64   `json:"netTxPerSec"`
	DiskReadPerSec   float64   `json:"diskReadPerSec"`
	DiskWritePerSec  float64   `json:"diskWritePerSec"`
	PIDs             int       `json:"pids"`
	SampledAt        time.Time `json:"sampledAt"`
	// Partial: only one sample so far, so CPU and rates are not known yet.
	Partial bool    `json:"partial"`
	History []Point `json:"history"`
}

type Point struct {
	At          time.Time `json:"at"`
	CPUPercent  float64   `json:"cpuPercent"`
	MemoryBytes int64     `json:"memoryBytes"`
}

// Source reports whether one data source could be read.
type Source struct {
	Kind         string `json:"kind"`  // "docker"
	Name         string `json:"name"`  // e.g. "local"
	State        string `json:"state"` // connected | unreachable | error | ...
	Message      string `json:"message"`
	TotalScanned int    `json:"totalScanned"`
}

// Network is a network that at least one watched workload is attached to.
type Network struct {
	Name    string `json:"name"`
	Source  string `json:"source"`
	Watched int    `json:"watched"` // watched workloads attached
	Peers   int    `json:"peers"`   // unwatched workloads attached
}

// Report is everything the three views need.
type Report struct {
	Sources   []Source   `json:"sources"`
	Workloads []Workload `json:"workloads"` // watched
	Peers     []Workload `json:"peers"`     // unwatched, sharing a network with a watched one
	Networks  []Network  `json:"networks"`
}
