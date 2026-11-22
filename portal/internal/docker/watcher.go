package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type PortMapping struct {
	IP          string `json:"ip,omitempty"`
	PrivatePort int    `json:"privatePort"`
	PublicPort  int    `json:"publicPort,omitempty"`
	Type        string `json:"type"`
}

type WatchedContainer struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Image      string            `json:"image"`
	Tier       string            `json:"tier"`
	State      string            `json:"state"`
	Status     string            `json:"status"`
	CreatedAt  time.Time         `json:"createdAt"`
	Ports      []PortMapping     `json:"ports"`
	Labels     map[string]string `json:"labels"`
	LogsCmd    string            `json:"logsCommand"`
	InspectCmd string            `json:"inspectCommand"`
	StatsCmd   string            `json:"statsCommand"`
}

type WatchReport struct {
	DaemonStatus string             `json:"daemonStatus"`
	TotalScanned int                `json:"totalScanned"`
	Containers   []WatchedContainer `json:"containers"`
}

func newDockerClient() (*http.Client, string) {
	sockPath := os.Getenv("DOCKER_SOCK_PATH")
	if sockPath == "" {
		sockPath = "/var/run/docker.sock"
	}

	dockerHost := os.Getenv("DOCKER_HOST")
	if dockerHost == "" {
		dockerHost = "unix://" + sockPath
	}

	if strings.HasPrefix(dockerHost, "unix://") {
		path := strings.TrimPrefix(dockerHost, "unix://")
		return &http.Client{
			Timeout: 2 * time.Second,
			Transport: &http.Transport{
				DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
					return (&net.Dialer{}).DialContext(ctx, "unix", path)
				},
			},
		}, "http://localhost"
	}

	parsed, err := url.Parse(dockerHost)
	if err != nil || parsed.Host == "" {
		return &http.Client{Timeout: 2 * time.Second}, "http://localhost"
	}
	scheme := parsed.Scheme
	if scheme == "tcp" {
		scheme = "http"
	}
	return &http.Client{Timeout: 2 * time.Second}, fmt.Sprintf("%s://%s", scheme, parsed.Host)
}

func InspectWatched(ctx context.Context) WatchReport {
	client, baseURL := newDockerClient()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/containers/json?all=true", nil)
	if err != nil {
		return WatchReport{DaemonStatus: "error", Containers: []WatchedContainer{}}
	}

	resp, err := client.Do(req)
	if err != nil {
		return WatchReport{DaemonStatus: "unreachable", Containers: []WatchedContainer{}}
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return WatchReport{
			DaemonStatus: fmt.Sprintf("http_%d", resp.StatusCode),
			Containers:   []WatchedContainer{},
		}
	}

	var raw []struct {
		ID      string            `json:"Id"`
		Names   []string          `json:"Names"`
		Image   string            `json:"Image"`
		State   string            `json:"State"`
		Status  string            `json:"Status"`
		Created int64             `json:"Created"`
		Labels  map[string]string `json:"Labels"`
		Ports   []struct {
			IP          string `json:"IP"`
			PrivatePort int    `json:"PrivatePort"`
			PublicPort  int    `json:"PublicPort"`
			Type        string `json:"Type"`
		} `json:"Ports"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return WatchReport{DaemonStatus: "decode_error", Containers: []WatchedContainer{}}
	}

	watched := make([]WatchedContainer, 0)
	for _, c := range raw {
		if c.Labels["kintsugi.watch"] != "true" {
			continue
		}

		shortID := c.ID
		if len(shortID) > 12 {
			shortID = shortID[:12]
		}

		name := shortID
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}

		tier := c.Labels["kintsugi.tier"]
		if tier == "" {
			tier = "platform"
		}

		ports := make([]PortMapping, 0, len(c.Ports))
		for _, p := range c.Ports {
			ports = append(ports, PortMapping{
				IP:          p.IP,
				PrivatePort: p.PrivatePort,
				PublicPort:  p.PublicPort,
				Type:        p.Type,
			})
		}

		interestingLabels := map[string]string{}
		for k, v := range c.Labels {
			if strings.HasPrefix(k, "kintsugi.") || strings.HasPrefix(k, "com.docker.compose.") {
				interestingLabels[k] = v
			}
		}

		watched = append(watched, WatchedContainer{
			ID:         shortID,
			Name:       name,
			Image:      c.Image,
			Tier:       tier,
			State:      c.State,
			Status:     c.Status,
			CreatedAt:  time.Unix(c.Created, 0).UTC(),
			Ports:      ports,
			Labels:     interestingLabels,
			LogsCmd:    "docker logs -f --tail 100 " + name,
			InspectCmd: "docker inspect " + name,
			StatsCmd:   "docker stats --no-stream " + name,
		})
	}

	return WatchReport{
		DaemonStatus: fmt.Sprintf("connected (%d scanned)", len(raw)),
		TotalScanned: len(raw),
		Containers:   watched,
	}
}
