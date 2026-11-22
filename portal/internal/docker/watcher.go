package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

type WatchedContainer struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Image   string `json:"image"`
	Tier    string `json:"tier"`
	State   string `json:"state"`
	Status  string `json:"status"`
	LogsCmd string `json:"logsCommand"`
}

type WatchReport struct {
	DaemonStatus string             `json:"daemonStatus"`
	Containers   []WatchedContainer `json:"containers"`
}

func InspectWatched(ctx context.Context) WatchReport {
	sockPath := os.Getenv("DOCKER_SOCK_PATH")
	if sockPath == "" {
		sockPath = "/var/run/docker.sock"
	}

	client := &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", sockPath)
			},
		},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost/containers/json?all=true", nil)
	if err != nil {
		return WatchReport{DaemonStatus: fmt.Sprintf("error: %v", err), Containers: []WatchedContainer{}}
	}

	resp, err := client.Do(req)
	if err != nil {
		return WatchReport{DaemonStatus: fmt.Sprintf("unreachable (%v)", err), Containers: []WatchedContainer{}}
	}
	defer resp.Body.Close()

	var raw []struct {
		ID     string            `json:"Id"`
		Names  []string          `json:"Names"`
		Image  string            `json:"Image"`
		State  string            `json:"State"`
		Status string            `json:"Status"`
		Labels map[string]string `json:"Labels"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return WatchReport{DaemonStatus: fmt.Sprintf("decode error: %v", err), Containers: []WatchedContainer{}}
	}

	watched := make([]WatchedContainer, 0)
	for _, c := range raw {
		if c.Labels["kintsugi.watch"] != "true" {
			continue
		}
		name := c.ID[:12]
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		tier := c.Labels["kintsugi.tier"]
		if tier == "" {
			tier = "platform"
		}
		watched = append(watched, WatchedContainer{
			ID:      c.ID[:12],
			Name:    name,
			Image:   c.Image,
			Tier:    tier,
			State:   c.State,
			Status:  c.Status,
			LogsCmd: "docker logs -f --tail 100 " + name,
		})
	}

	return WatchReport{
		DaemonStatus: fmt.Sprintf("connected (%d total containers scanned)", len(raw)),
		Containers:   watched,
	}
}
