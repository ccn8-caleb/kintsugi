package server

import (
	"context"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/docker"
	"github.com/ccn8-caleb/kintsugi/portal/internal/hostmetrics"
	"github.com/ccn8-caleb/kintsugi/portal/internal/secrets"
)

// ContainerSource is what the portal reads about containers. In a real
// install it's the Docker Engine API (docker.Client); the demo build feeds it
// seeded containers instead, so it needs no Docker socket.
type ContainerSource interface {
	List(ctx context.Context) ([]docker.Container, error)
	Watch(ctx context.Context) docker.WatchReport
	Info(ctx context.Context) (docker.HostInfo, error)
	DiskUsage(ctx context.Context) (docker.DiskUsage, error)
	// EnvNames returns a container's environment variable names, never values.
	EnvNames(ctx context.Context, id string) ([]string, error)
	// Address says where it reads from, for people (DOCKER_HOST).
	Address() string
}

// StatsSource holds per-container resource samples (docker.Sampler).
type StatsSource interface {
	// Run samples until ctx ends; ListenAndServe starts it.
	Run(ctx context.Context)
	// Latest returns the newest sample per container, by ID and as a list
	// sorted by CPU, highest first, and when it was taken.
	Latest() (byID map[string]docker.ContainerStats, list []docker.ContainerStats, at time.Time, err error)
	History(id string) []docker.StatsPoint
}

// HostSource reads the host's memory, load and disk usage.
type HostSource interface {
	Memory() (hostmetrics.Memory, error)
	Load() (hostmetrics.Load, error)
	Disks() ([]hostmetrics.Disk, []error)
}

// Sources are where the server reads containers, host metrics and the
// secret store's metadata from. A nil field keeps the real one.
type Sources struct {
	Containers ContainerSource
	Stats      StatsSource
	Host       HostSource
	Secrets    secrets.Store
}

// UseSources replaces the server's container and host readers. The demo
// build uses it; call it before Handler or ListenAndServe.
func (s *Server) UseSources(src Sources) {
	if src.Containers != nil {
		s.docker = src.Containers
	}
	if src.Stats != nil {
		s.sampler = src.Stats
	}
	if src.Host != nil {
		s.host = src.Host
	}
	if src.Secrets != nil {
		s.secretsCache.store, s.secretsCache.storeErr = src.Secrets, nil
	}
}

// procHost reads host metrics from /proc and the configured mount points.
type procHost struct {
	procDir   string
	diskPaths []string
}

func (h procHost) Memory() (hostmetrics.Memory, error) { return hostmetrics.ReadMemory(h.procDir) }
func (h procHost) Load() (hostmetrics.Load, error)     { return hostmetrics.ReadLoad(h.procDir) }
func (h procHost) Disks() ([]hostmetrics.Disk, []error) {
	return hostmetrics.Disks(h.diskPaths)
}
