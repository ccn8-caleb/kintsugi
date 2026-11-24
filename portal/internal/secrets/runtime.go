package secrets

import (
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/ccn8-caleb/kintsugi/portal/internal/docker"
)

// RuntimeContainer is what a watched container uses: variable names and
// secret files (Docker/Compose secrets are mounted under /run/secrets).
type RuntimeContainer struct {
	Name    string
	Project string // com.docker.compose.project
	Service string // com.docker.compose.service
	Env     []string
	Secrets []string // file names under /run/secrets
}

// CollectRuntime inspects watched containers. envNames returns a container's
// variable names (docker.Client.EnvNames).
func CollectRuntime(ctx context.Context, containers []docker.Container, envNames func(context.Context, string) ([]string, error)) ([]RuntimeContainer, []string) {
	var out []RuntimeContainer
	var warnings []string
	for _, c := range containers {
		if c.Labels[docker.WatchLabel] != "true" {
			continue
		}
		rc := RuntimeContainer{Name: c.Name, Project: c.ComposeProject, Service: c.Labels["com.docker.compose.service"]}
		names, err := envNames(ctx, c.ID)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("could not inspect %s: %v", c.Name, err))
		}
		rc.Env = names
		for _, m := range c.Mounts {
			if strings.HasPrefix(m.Destination, "/run/secrets/") {
				rc.Secrets = append(rc.Secrets, path.Base(m.Destination))
			}
		}
		out = append(out, rc)
	}
	return out, warnings
}
