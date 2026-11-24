package secrets

import (
	"context"
	"errors"
	"testing"

	"github.com/ccn8-caleb/kintsugi/portal/internal/docker"
)

func TestCollectRuntime(t *testing.T) {
	containers := []docker.Container{
		{ID: "a", Name: "shop-api-1", ComposeProject: "shop",
			Labels: map[string]string{docker.WatchLabel: "true", "com.docker.compose.service": "api"},
			Mounts: []docker.Mount{{Destination: "/run/secrets/stripe_key"}, {Destination: "/data"}}},
		{ID: "b", Name: "unwatched", Labels: map[string]string{}},
		{ID: "c", Name: "broken", Labels: map[string]string{docker.WatchLabel: "true"}},
	}
	env := func(_ context.Context, id string) ([]string, error) {
		if id == "c" {
			return nil, errors.New("gone")
		}
		return []string{"LOG_LEVEL", "DB_PASSWORD"}, nil
	}
	got, warnings := CollectRuntime(context.Background(), containers, env)
	if len(got) != 2 || got[0].Service != "api" || got[0].Secrets[0] != "stripe_key" || len(got[0].Env) != 2 {
		t.Errorf("runtime = %+v", got)
	}
	if len(warnings) != 1 {
		t.Errorf("warnings = %v", warnings)
	}
}
