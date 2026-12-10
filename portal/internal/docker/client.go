// Package docker reads container information from the local Docker Engine API
// (GET /containers/json). It is read-only.
package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	requestTimeout = 2 * time.Second
	// cacheTTL bounds how often the daemon is queried: several dashboard
	// requests within this window share one result (including failures, so an
	// unreachable daemon doesn't add a timeout to every page load).
	cacheTTL = 3 * time.Second
)

// Daemon connection states reported to the UI.
const (
	DaemonConnected   = "connected"
	DaemonUnreachable = "unreachable" // socket/host not reachable, or permission denied
	DaemonError       = "error"       // reachable but returned an error or bad data
	DaemonUnsupported = "unsupported" // DOCKER_HOST uses a transport this client doesn't support
)

// Container is one container as reported by the daemon.
type Container struct {
	ID             string            // short (12-character) ID
	Name           string            //
	Image          string            //
	State          string            // created | running | paused | restarting | exited | dead
	Status         string            // human-readable, e.g. "Up 3 minutes (healthy)"
	Health         string            // healthy | unhealthy | starting | "" (no healthcheck)
	ExitCode       *int              // set for exited containers
	CreatedAt      time.Time         //
	Ports          []PortMapping     // published ports, IPv4/IPv6 duplicates merged
	Labels         map[string]string // all labels
	ComposeProject string            // com.docker.compose.project label, if any
	Networks       []string          // attached network names, sorted
	NetworkMode    string            // HostConfig.NetworkMode, e.g. "bridge", "host", "container:<id>"
	Mounts         []Mount           //
}

// Mount is a volume or bind mount (GET /containers/json "Mounts").
type Mount struct {
	Type        string `json:"type"` // bind | volume | tmpfs | npipe
	Source      string `json:"source"`
	Destination string `json:"destination"`
	RW          bool   `json:"rw"`
}

type PortMapping struct {
	IP          string `json:"ip,omitempty"`
	PrivatePort int    `json:"privatePort"`
	PublicPort  int    `json:"publicPort,omitempty"`
	Type        string `json:"type"`
}

// DaemonStatus describes the outcome of the last daemon query.
type DaemonStatus struct {
	State   string `json:"state"`   // one of the Daemon* constants
	Message string `json:"message"` // human-readable detail (error cause or summary)
}

// Client queries one Docker daemon. Safe for concurrent use.
type Client struct {
	http    *http.Client
	baseURL string
	// address is where it connects, for people (DOCKER_HOST, or the default socket).
	address string
	// configErr is set when DOCKER_HOST can't be used; every List returns it.
	configErr error

	mu        sync.Mutex
	cachedAt  time.Time
	cached    []Container
	cachedErr error
	now       func() time.Time

	infoCache cached[HostInfo]
	dfCache   cached[DiskUsage]
	// sampler, if started, provides per-container resource stats.
	sampler *Sampler
}

// Address says where the client connects, for the Integrations page.
func (c *Client) Address() string { return c.address }

// unsupportedError marks configuration this client can't handle.
type unsupportedError struct{ msg string }

func (e *unsupportedError) Error() string { return e.msg }

// NewClientFromEnv connects according to DOCKER_HOST (unix:// or tcp://), or
// the socket at DOCKER_SOCK_PATH (default /var/run/docker.sock).
func NewClientFromEnv() *Client {
	c := &Client{now: time.Now}
	host := os.Getenv("DOCKER_HOST")
	c.address = host
	if host == "" {
		sock := os.Getenv("DOCKER_SOCK_PATH")
		if sock == "" {
			sock = "/var/run/docker.sock"
		}
		host = "unix://" + sock
		c.address = host + " (default)"
	}

	u, err := url.Parse(host)
	switch {
	case err != nil:
		c.configErr = &unsupportedError{fmt.Sprintf("invalid DOCKER_HOST %q", host)}
	case u.Scheme == "unix":
		path := u.Path
		if path == "" {
			path = u.Opaque
		}
		c.baseURL = "http://docker"
		c.http = &http.Client{
			Timeout: requestTimeout,
			Transport: &http.Transport{
				DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
					return (&net.Dialer{}).DialContext(ctx, "unix", path)
				},
				MaxIdleConns: 2,
			},
		}
	case u.Scheme == "tcp" || u.Scheme == "http":
		if v := os.Getenv("DOCKER_TLS_VERIFY"); v != "" && v != "0" {
			c.configErr = &unsupportedError{"DOCKER_HOST with TLS (DOCKER_TLS_VERIFY) is not supported; use a unix socket or a socket proxy"}
			break
		}
		c.baseURL = "http://" + u.Host
		c.http = &http.Client{Timeout: requestTimeout}
	default:
		c.configErr = &unsupportedError{fmt.Sprintf("DOCKER_HOST scheme %q is not supported (use unix:// or tcp://)", u.Scheme)}
	}
	return c
}

// List returns all containers (running or not), sorted by name.
func (c *Client) List(ctx context.Context) ([]Container, error) {
	if c.configErr != nil {
		return nil, c.configErr
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.cachedAt.IsZero() && c.now().Sub(c.cachedAt) < cacheTTL {
		return c.cached, c.cachedErr
	}
	c.cached, c.cachedErr = c.fetch(ctx)
	c.cachedAt = c.now()
	return c.cached, c.cachedErr
}

// Status classifies a List error for display.
func Status(containers []Container, err error) DaemonStatus {
	var unsupported *unsupportedError
	switch {
	case err == nil:
		return DaemonStatus{State: DaemonConnected, Message: fmt.Sprintf("%d containers", len(containers))}
	case errors.As(err, &unsupported):
		return DaemonStatus{State: DaemonUnsupported, Message: err.Error()}
	case errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EACCES):
		return DaemonStatus{State: DaemonUnreachable, Message: "permission denied on the Docker socket: the portal's user must be able to read it (e.g. member of the socket's group)"}
	case isNetError(err):
		return DaemonStatus{State: DaemonUnreachable, Message: err.Error()}
	default:
		return DaemonStatus{State: DaemonError, Message: err.Error()}
	}
}

func isNetError(err error) bool {
	var netErr net.Error
	var opErr *net.OpError
	return errors.As(err, &netErr) || errors.As(err, &opErr) || errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED)
}

// apiContainer is the subset of the Engine API's container summary we use.
type apiContainer struct {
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
	HostConfig struct {
		NetworkMode string `json:"NetworkMode"`
	} `json:"HostConfig"`
	NetworkSettings struct {
		Networks map[string]struct{} `json:"Networks"`
	} `json:"NetworkSettings"`
	Mounts []struct {
		Type        string `json:"Type"`
		Source      string `json:"Source"`
		Destination string `json:"Destination"`
		RW          bool   `json:"RW"`
	} `json:"Mounts"`
}

func (c *Client) fetch(ctx context.Context) ([]Container, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/containers/json?all=true", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("docker API returned HTTP %d", resp.StatusCode)
	}
	var raw []apiContainer
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, fmt.Errorf("decode docker response: %w", err)
	}

	out := make([]Container, 0, len(raw))
	for _, a := range raw {
		out = append(out, toContainer(a))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func toContainer(a apiContainer) Container {
	id := a.ID
	if len(id) > 12 {
		id = id[:12]
	}
	name := id
	if len(a.Names) > 0 {
		name = strings.TrimPrefix(a.Names[0], "/")
	}
	labels := a.Labels
	if labels == nil {
		labels = map[string]string{}
	}
	c := Container{
		ID:             id,
		Name:           name,
		Image:          a.Image,
		State:          a.State,
		Status:         a.Status,
		Health:         parseHealth(a.Status),
		ExitCode:       parseExitCode(a.Status),
		CreatedAt:      time.Unix(a.Created, 0).UTC(),
		Labels:         labels,
		ComposeProject: labels["com.docker.compose.project"],
		NetworkMode:    a.HostConfig.NetworkMode,
	}
	for name := range a.NetworkSettings.Networks {
		c.Networks = append(c.Networks, name)
	}
	sort.Strings(c.Networks)
	for _, m := range a.Mounts {
		c.Mounts = append(c.Mounts, Mount{Type: m.Type, Source: m.Source, Destination: m.Destination, RW: m.RW})
	}

	// Docker lists a published port once per address family (0.0.0.0 and ::).
	seen := map[string]bool{}
	for _, p := range a.Ports {
		key := fmt.Sprintf("%d/%d/%s", p.PublicPort, p.PrivatePort, p.Type)
		if seen[key] {
			continue
		}
		seen[key] = true
		c.Ports = append(c.Ports, PortMapping{IP: p.IP, PrivatePort: p.PrivatePort, PublicPort: p.PublicPort, Type: p.Type})
	}
	return c
}

var exitedPattern = regexp.MustCompile(`^Exited \((-?\d+)\)`)

// parseExitCode extracts the code from a status like "Exited (137) 2 hours ago".
func parseExitCode(status string) *int {
	m := exitedPattern.FindStringSubmatch(status)
	if m == nil {
		return nil
	}
	code, err := strconv.Atoi(m[1])
	if err != nil {
		return nil
	}
	return &code
}

// parseHealth extracts the healthcheck state from a status like "Up 5 minutes (healthy)".
func parseHealth(status string) string {
	switch {
	case strings.Contains(status, "(healthy)"):
		return "healthy"
	case strings.Contains(status, "(unhealthy)"):
		return "unhealthy"
	case strings.Contains(status, "(health: starting)"):
		return "starting"
	}
	return ""
}
