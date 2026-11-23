// Command dashgen writes Kintsugi's Grafana dashboards as JSON for Grafana's
// file provisioning.
//
//	go run ./cmd/dashgen            # from infra/monitoring; writes grafana/dashboards
//	go run ./cmd/dashgen -check     # exits 1 if the JSON on disk is out of date
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/ccn8-caleb/kintsugi/infra/monitoring/dashboards"
)

func main() {
	out := flag.String("out", "grafana/dashboards", "directory to write the dashboard JSON to")
	check := flag.Bool("check", false, "only report files that differ from the generated output")
	flag.Parse()

	if err := run(*out, *check); err != nil {
		fmt.Fprintln(os.Stderr, "dashgen:", err)
		os.Exit(1)
	}
}

func run(out string, check bool) error {
	files, err := dashboards.Render()
	if err != nil {
		return err
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)

	var stale []string
	for _, name := range names {
		path := filepath.Join(out, name)
		if check {
			current, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(current, files[name]) {
				stale = append(stale, path)
			}
			continue
		}
		// 0644: Grafana reads these as a different user (UID 472).
		if err := os.WriteFile(path, files[name], 0o644); err != nil {
			return err
		}
		fmt.Println("wrote", path)
	}
	if len(stale) > 0 {
		return fmt.Errorf("out of date (run go run ./cmd/dashgen): %v", stale)
	}
	return nil
}
