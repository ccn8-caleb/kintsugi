// Command kintsugi-audit checks a Kintsugi repository (and, optionally, local
// Docker containers) against the portal's policy rules and uploads the result.
//
// Exit codes: 0 = no violations, 1 = violations found, 2 = could not run or
// upload (portal unreachable, bad token, invalid response).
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
	"strings"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/audit"
	"github.com/ccn8-caleb/kintsugi/portal/internal/docker"
)

const exitError = 2

func main() {
	env := flag.String("env", "development", "Target environment (development, staging, production)")
	repo := flag.String("repo", "", "Repository root (default: current directory, or its parent when run inside portal/)")
	portalURL := flag.String("portal", envOr("KINTSUGI_PORTAL_URL", "http://localhost:9500"), "Portal base URL")
	token := flag.String("token", envOr("KINTSUGI_CLI_TOKEN", "kintsugi-local-cli-token"), "CLI bearer token (the portal's CLI_API_TOKEN)")
	noDocker := flag.Bool("no-docker", false, "Skip Docker container checks")
	printJSON := flag.Bool("json", false, "Print the full JSON report to stdout")
	policies := flag.String("policies", "", "Policy rules directory (default: <repo>/"+audit.PoliciesDir+")")
	flag.Parse()

	root, err := repoRoot(*repo)
	if err != nil {
		fail("%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	client := &portalClient{base: *portalURL, token: *token, http: &http.Client{
		Timeout: 30 * time.Second,
		// A redirect means a wrong URL (e.g. the login page), not success.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}

	// Rules come from the checkout being scanned, like the portal's own scans.
	dir := *policies
	if dir == "" {
		dir = filepath.Join(root, audit.PoliciesDir)
	}
	loaded := audit.LoadPolicies(os.DirFS(dir), ".")
	if !loaded.Found {
		fail("no policy rules: %s does not exist (rules live in %s/*.yaml)", dir, audit.PoliciesDir)
	}
	if len(loaded.Rules) == 0 {
		fail("no usable policy rules in %s: %v", dir, loaded.Problems)
	}

	opts := audit.Options{RepoRoot: root, Environment: *env, Rules: loaded.Rules, RuleProblems: loaded.Problems, Source: "go-cli"}
	if !*noDocker {
		opts.Containers = docker.NewClientFromEnv().List
	}
	report := audit.RunScan(ctx, opts)

	if *printJSON {
		out, _ := json.MarshalIndent(report, "", "  ")
		fmt.Println(string(out))
	} else {
		fmt.Printf("[kintsugi-audit] %s\n", report.OutputTail)
		for _, f := range report.Findings {
			if f.Status != audit.StatusPass {
				fmt.Printf("  %-9s %-22s %s  missing: %v%s\n", f.Status, f.RuleID, f.ResourceName, f.MissingKeys, invalidSummary(f.Details))
			}
		}
		for _, w := range report.Warnings {
			fmt.Printf("  warning: %s\n", w)
		}
	}

	var ack struct {
		Status        string `json:"status"`
		RunID         string `json:"runId"`
		FindingsSaved int    `json:"findingsSaved"`
	}
	if err := client.call(ctx, http.MethodPost, "/api/v1/cli/report", report, &ack); err != nil {
		fail("could not upload the report: %v", err)
	}
	fmt.Printf("[kintsugi-audit] uploaded run %s (%d findings)\n", ack.RunID, ack.FindingsSaved)
	os.Exit(report.ExitCode)
}

type portalClient struct {
	base, token string
	http        *http.Client
}

// call sends a JSON request and decodes a JSON response, turning non-2xx
// responses into errors that include the portal's message.
func (c *portalClient) call(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &e) == nil && e.Error != "" {
			return fmt.Errorf("HTTP %d: %s", resp.StatusCode, e.Error)
		}
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("unexpected response (not JSON): %.200s", raw)
	}
	return nil
}

func repoRoot(flagValue string) (string, error) {
	if flagValue != "" {
		return filepath.Abs(flagValue)
	}
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if filepath.Base(wd) == "portal" {
		return filepath.Dir(wd), nil
	}
	return wd, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "[kintsugi-audit] "+format+"\n", args...)
	os.Exit(exitError)
}

// invalidSummary describes keys with disallowed values, e.g. " invalid: tier=edge (one of app, data)".
func invalidSummary(details map[string]any) string {
	invalid, _ := details["invalid"].([]audit.Invalid)
	if len(invalid) == 0 {
		return ""
	}
	parts := make([]string, len(invalid))
	for i, v := range invalid {
		parts[i] = fmt.Sprintf("%s=%s (%s)", v.Key, v.Value, v.Expected)
	}
	return "  invalid: " + strings.Join(parts, ", ")
}
