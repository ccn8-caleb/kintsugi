package docker

import (
	"context"
	"strings"
	"time"
)

// WatchLabel opts a container into the portal's container views.
const WatchLabel = "kintsugi.watch"

// WatchedContainer is a container labelled kintsugi.watch=true, shaped for the UI.
type WatchedContainer struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Image          string `json:"image"`
	Tier           string `json:"tier"`
	State          string `json:"state"`
	Status         string `json:"status"`
	Health         string `json:"health,omitempty"`
	ExitCode       *int   `json:"exitCode,omitempty"`
	ComposeProject string `json:"composeProject,omitempty"`
	// Environment is filled in by the server from the portal's environment settings ("" = none).
	Environment string            `json:"environment"`
	CreatedAt   time.Time         `json:"createdAt"`
	Ports       []PortMapping     `json:"ports"`
	Labels      map[string]string `json:"labels"` // kintsugi.* and com.docker.compose.* only
	LogsCmd     string            `json:"logsCommand"`
	InspectCmd  string            `json:"inspectCommand"`
	StatsCmd    string            `json:"statsCommand"`
	// Stats is the latest resource sample (running containers, once the sampler has run).
	Stats *ContainerStats `json:"stats,omitempty"`
}

// WatchReport is the container view shown in the portal.
type WatchReport struct {
	Daemon       DaemonStatus       `json:"daemon"`
	TotalScanned int                `json:"totalScanned"`
	Containers   []WatchedContainer `json:"containers"`
}

// Watch lists containers labelled kintsugi.watch=true.
func (c *Client) Watch(ctx context.Context) WatchReport {
	all, err := c.List(ctx)
	var stats map[string]ContainerStats
	if c.sampler != nil {
		stats, _, _, _ = c.sampler.Latest()
	}
	return BuildWatchReport(all, err, stats)
}

// BuildWatchReport makes the container view from a container list (and the
// error listing them gave), with each running container's latest stats.
func BuildWatchReport(all []Container, err error, stats map[string]ContainerStats) WatchReport {
	report := WatchReport{Daemon: Status(all, err), TotalScanned: len(all), Containers: []WatchedContainer{}}
	for _, ct := range all {
		if ct.Labels[WatchLabel] != "true" {
			continue
		}
		tier := ct.Labels["kintsugi.tier"]
		if tier == "" {
			tier = "unassigned"
		}
		labels := map[string]string{}
		for k, v := range ct.Labels {
			if strings.HasPrefix(k, "kintsugi.") || strings.HasPrefix(k, "com.docker.compose.") {
				labels[k] = v
			}
		}
		report.Containers = append(report.Containers, WatchedContainer{
			ID:             ct.ID,
			Name:           ct.Name,
			Image:          ct.Image,
			Tier:           tier,
			State:          ct.State,
			Status:         ct.Status,
			Health:         ct.Health,
			ExitCode:       ct.ExitCode,
			ComposeProject: ct.ComposeProject,
			CreatedAt:      ct.CreatedAt,
			Ports:          ct.Ports,
			Labels:         labels,
			// Container names are restricted to [a-zA-Z0-9][a-zA-Z0-9_.-]*, so they are shell-safe.
			LogsCmd:    "docker logs -f --tail 100 " + ct.Name,
			InspectCmd: "docker inspect " + ct.Name,
			StatsCmd:   "docker stats --no-stream " + ct.Name,
		})
		if st, ok := stats[ct.ID]; ok && ct.State == "running" {
			report.Containers[len(report.Containers)-1].Stats = &st
		}
	}
	return report
}
