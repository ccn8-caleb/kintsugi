package dashboards

import (
	"encoding/json"
	"fmt"

	"github.com/grafana/grafana-foundation-sdk/go/dashboard"
)

// All returns every dashboard, keyed by output file name.
func All() map[string]*dashboard.DashboardBuilder {
	return map[string]*dashboard.DashboardBuilder{
		"containers.json": Containers(),
		"host.json":       Host(),
	}
}

// Render builds every dashboard and returns its provisioning JSON, keyed by
// file name. The output is deterministic, so it can be diffed and committed.
func Render() (map[string][]byte, error) {
	out := map[string][]byte{}
	for name, builder := range All() {
		d, err := builder.Build()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		b, err := json.MarshalIndent(d, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out[name] = append(b, '\n')
	}
	return out, nil
}
