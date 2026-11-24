package docker

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"time"
)

// EnvNames are environment variable names. Decoding a Docker "KEY=value" list
// into EnvNames keeps only the names: values (which may be secrets) are
// dropped inside the decoder and never stored.
type EnvNames []string

func (e *EnvNames) UnmarshalJSON(raw []byte) error {
	var entries []string
	if err := json.Unmarshal(raw, &entries); err != nil {
		return err
	}
	names := make(EnvNames, 0, len(entries))
	for i, kv := range entries {
		name, _, _ := strings.Cut(kv, "=")
		names = append(names, name)
		entries[i] = "" // don't leave the value reachable from this slice
	}
	*e = names
	return nil
}

// EnvNames returns the names (never the values) of a container's environment
// variables (GET /containers/{id}/json → Config.Env).
func (c *Client) EnvNames(ctx context.Context, id string) ([]string, error) {
	if c.configErr != nil {
		return nil, c.configErr
	}
	var inspect struct {
		Config struct {
			Env EnvNames `json:"Env"`
		} `json:"Config"`
	}
	if err := c.getJSON(ctx, "/containers/"+url.PathEscape(id)+"/json", 5*time.Second, &inspect); err != nil {
		return nil, err
	}
	return inspect.Config.Env, nil
}
