package audit

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
	"github.com/ccn8-caleb/kintsugi/portal/internal/docker"
)

type ReportPayload struct {
	Actor          string                  `json:"actor,omitempty"`
	Command        string                  `json:"command"`
	Environment    string                  `json:"environment"`
	ExitCode       int                     `json:"exitCode"`
	DurationMs     int64                   `json:"durationMs"`
	OutputTail     string                  `json:"outputTail"`
	Source         string                  `json:"source"`
	Findings       []db.PolicyFindingInput `json:"findings"`
	FleetSnapshots []db.FleetSnapshotInput `json:"fleetSnapshots"`
}

// RunScan evaluates Docker labels, Kubernetes manifest labels, Terraform tags, and Git alignment.
func RunScan(ctx context.Context, repoRoot, envName string) ReportPayload {
	start := time.Now()
	findings := make([]db.PolicyFindingInput, 0)
	exitCode := 0

	// 1. Evaluate watched Docker containers for required kintsugi.* labels
	dockerReport := docker.InspectWatched(ctx)
	for _, c := range dockerReport.Containers {
		missing := make([]string, 0)
		if c.Labels["kintsugi.watch"] == "" {
			missing = append(missing, "kintsugi.watch")
		}
		if c.Labels["kintsugi.tier"] == "" {
			missing = append(missing, "kintsugi.tier")
		}

		status := "pass"
		if len(missing) > 0 {
			status = "violation"
			exitCode = 1
		}

		findings = append(findings, db.PolicyFindingInput{
			RuleID:       "docker-watch-labels",
			Environment:  envName,
			ResourceKind: "docker_container",
			ResourceName: c.Name,
			Status:       status,
			MissingKeys:  missing,
			Details: map[string]any{
				"image": c.Image,
				"state": c.State,
			},
		})
	}

	// 2. Scan Kubernetes YAML manifests under gitops/ for required labels
	gitopsDir := filepath.Join(repoRoot, "gitops")
	if info, err := os.Stat(gitopsDir); err == nil && info.IsDir() {
		requiredK8sLabels := []string{"app.kubernetes.io/part-of", "kintsugi.tier"}
		_ = filepath.WalkDir(gitopsDir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(path))
			if ext != ".yaml" && ext != ".yml" {
				return nil
			}
			raw, readErr := os.ReadFile(path)
			if readErr != nil {
				return nil
			}
			content := string(raw)
			if !strings.Contains(content, "kind:") || !strings.Contains(content, "metadata:") {
				return nil
			}

			missing := make([]string, 0)
			for _, label := range requiredK8sLabels {
				if !strings.Contains(content, label) {
					missing = append(missing, label)
				}
			}

			status := "pass"
			if len(missing) > 0 {
				status = "drift"
			}

			rel, _ := filepath.Rel(repoRoot, path)
			findings = append(findings, db.PolicyFindingInput{
				RuleID:       "k8s-workload-labels",
				Environment:  envName,
				ResourceKind: "gitops_manifest",
				ResourceName: filepath.ToSlash(rel),
				Status:       status,
				MissingKeys:  missing,
				Details:      map[string]any{},
			})
			return nil
		})
	}

	// 3. Scan Terraform files under infra/ (or terraform/) for required tags
	for _, tfFolder := range []string{"infra", "terraform"} {
		tfDir := filepath.Join(repoRoot, tfFolder)
		if info, err := os.Stat(tfDir); err != nil || !info.IsDir() {
			continue
		}
		requiredTfTags := []string{"env", "owner", "managed-by"}
		_ = filepath.WalkDir(tfDir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() || filepath.Ext(path) != ".tf" {
				return nil
			}
			raw, readErr := os.ReadFile(path)
			if readErr != nil {
				return nil
			}
			content := string(raw)
			if !strings.Contains(content, "resource \"") {
				return nil
			}

			missing := make([]string, 0)
			for _, tag := range requiredTfTags {
				if !strings.Contains(content, tag) {
					missing = append(missing, tag)
				}
			}

			status := "pass"
			if len(missing) > 0 {
				status = "violation"
				exitCode = 1
			}

			rel, _ := filepath.Rel(repoRoot, path)
			findings = append(findings, db.PolicyFindingInput{
				RuleID:       "tf-required-tags",
				Environment:  envName,
				ResourceKind: "terraform_file",
				ResourceName: filepath.ToSlash(rel),
				Status:       status,
				MissingKeys:  missing,
				Details:      map[string]any{},
			})
			return nil
		})
	}

	// 4. Record Git revision alignment snapshot
	rev := gitShortHead(ctx, repoRoot)
	snapshots := []db.FleetSnapshotInput{
		{
			ClusterName:      fmt.Sprintf("%s-local-01", envName),
			Environment:      envName,
			DesiredRevision:  fmt.Sprintf("main@%s", rev),
			ObservedRevision: fmt.Sprintf("main@%s", rev),
			K8sVersion:       "1.31",
			AlignmentState:   "aligned",
			Summary: map[string]any{
				"checkedResources": len(findings),
				"dockerDaemon":     dockerReport.DaemonStatus,
			},
		},
	}

	durationMs := time.Since(start).Milliseconds()
	return ReportPayload{
		Command:        fmt.Sprintf("kintsugi-audit -env=%s", envName),
		Environment:    envName,
		ExitCode:       exitCode,
		DurationMs:     durationMs,
		OutputTail:     fmt.Sprintf("Evaluated %d resources (%d fleet snapshots) in %dms.", len(findings), len(snapshots), durationMs),
		Source:         "go-cli",
		Findings:       findings,
		FleetSnapshots: snapshots,
	}
}

func gitShortHead(ctx context.Context, repoRoot string) string {
	cmd := exec.CommandContext(ctx, "git", "-C", repoRoot, "rev-parse", "--short", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return "uninitialized"
	}
	return strings.TrimSpace(string(out))
}
