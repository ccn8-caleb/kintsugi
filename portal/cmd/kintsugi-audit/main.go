package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/audit"
)

func main() {
	envFlag := flag.String("env", "development", "Target environment (development, staging, production)")
	repoFlag := flag.String("repo", "", "Path to Kintsugi repository root (defaults to parent of portal/)")
	portalFlag := flag.String("portal", envOrDefault("KINTSUGI_PORTAL_URL", "http://localhost:9500"), "Kintsugi portal base URL")
	tokenFlag := flag.String("token", envOrDefault("KINTSUGI_CLI_TOKEN", "kintsugi-local-cli-token"), "CLI bearer token")
	printJSON := flag.Bool("json", false, "Print full JSON report to stdout")
	flag.Parse()

	repoRoot := *repoFlag
	if repoRoot == "" {
		wd, _ := os.Getwd()
		if filepath.Base(wd) == "portal" {
			repoRoot = filepath.Dir(wd)
		} else {
			repoRoot = wd
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	report := audit.RunScan(ctx, repoRoot, *envFlag)
	body, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to encode report: %v\n", err)
		os.Exit(2)
	}

	if *printJSON {
		fmt.Println(string(body))
	} else {
		fmt.Printf("[kintsugi-audit] %s\n", report.OutputTail)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, *portalFlag+"/api/v1/cli/report", bytes.NewReader(body))
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to build request: %v\n", err)
		os.Exit(2)
	}
	req.Header.Set("Authorization", "Bearer "+*tokenFlag)
	req.Header.Set("Content-Type", "application/json")

	httpClient := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[kintsugi-audit] could not reach portal at %s: %v\n", *portalFlag, err)
		os.Exit(report.ExitCode)
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		fmt.Fprintf(os.Stderr, "[kintsugi-audit] portal returned HTTP %d (is POST /api/v1/cli/report registered?)\n", resp.StatusCode)
		os.Exit(1)
	}

	var ack struct {
		Status        string `json:"status"`
		FindingsSaved int    `json:"findingsSaved"`
		FleetSaved    int    `json:"fleetSaved"`
	}
	if err := json.Unmarshal(respBytes, &ack); err != nil || ack.Status != "recorded" {
		fmt.Fprintf(os.Stderr, "[kintsugi-audit] unexpected non-JSON response from portal: %s\n", string(respBytes))
		os.Exit(1)
	}

	fmt.Printf("[kintsugi-audit] synced to portal: status=%s findingsSaved=%d fleetSaved=%d\n", ack.Status, ack.FindingsSaved, ack.FleetSaved)
	os.Exit(report.ExitCode)
}

func envOrDefault(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
