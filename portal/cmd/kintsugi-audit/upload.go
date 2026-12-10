package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"
)

// uploadBhReport uploads a report written by `bh run --report` (or any bh
// command's --report) to the portal's Pipelines page, and returns the exit
// code: 0 uploaded, 2 not (usage, no report, portal refused or unreachable).
// The report is sent byte for byte: the portal checks it.
func uploadBhReport(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("upload-bh-report", flag.ContinueOnError)
	fs.SetOutput(stderr)
	portalURL := fs.String("portal", envOr("KINTSUGI_PORTAL_URL", "http://localhost:9500"), "Portal base URL")
	token := fs.String("token", envOr("KINTSUGI_CLI_TOKEN", "kintsugi-local-cli-token"), "CLI bearer token (the portal's CLI_API_TOKEN)")
	repository := fs.String("repository", envOr("GITHUB_REPOSITORY", os.Getenv("CI_PROJECT_PATH")),
		"Repository the report belongs to, as OWNER/REPO (default: GITHUB_REPOSITORY, else CI_PROJECT_PATH)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: kintsugi-audit upload-bh-report [flags] [FILE]")
		fmt.Fprintln(stderr, "\nUploads a bh run report (FILE, default $BH_REPORT) to the portal's Pipelines page.")
		fmt.Fprintln(stderr, "Run it in a CI step that always runs, after the bh steps that wrote the report.\n\nFlags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return exitError
	}
	errorf := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "[kintsugi-audit] "+format+"\n", a...)
		return exitError
	}

	file := os.Getenv("BH_REPORT")
	switch fs.NArg() {
	case 0:
	case 1:
		file = fs.Arg(0)
	default:
		return errorf("upload-bh-report takes one report file, got %d", fs.NArg())
	}
	if file == "" {
		return errorf("no report: name the file, or set BH_REPORT as for bh")
	}
	if *repository == "" {
		return errorf("no repository: pass -repository OWNER/REPO (GITHUB_REPOSITORY and CI_PROJECT_PATH are empty)")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return errorf("reading the report: %v", err)
	}
	if !json.Valid(data) {
		return errorf("%s is not JSON, so not a bh report", file)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	client := &portalClient{base: *portalURL, token: *token, http: &http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	var ack struct {
		Records int `json:"records"`
		Added   int `json:"added"`
		Skipped int `json:"skipped"`
	}
	path := "/api/v1/cli/pipeline-report?" + url.Values{"repository": {*repository}}.Encode()
	if err := client.callRaw(ctx, http.MethodPost, path, data, &ack); err != nil {
		return errorf("could not upload the report: %v", err)
	}
	fmt.Fprintf(stdout, "[kintsugi-audit] uploaded %s for %s: %d records (%d new, %d already there)\n",
		file, *repository, ack.Records, ack.Added, ack.Skipped)
	return 0
}
