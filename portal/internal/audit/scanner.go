// Package audit checks the repository and local containers against the policy
// rules (tags on Terraform resources, labels on Kubernetes manifests and Docker
// containers). Used by the portal's "Run Audit Scan" and the kintsugi-audit CLI.
package audit

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	pathpkg "path"
	"sort"
	"strings"
	"testing/fstest"
	"time"

	"github.com/hashicorp/hcl/v2/hclparse"

	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
	"github.com/ccn8-caleb/kintsugi/portal/internal/docker"
)

// ReportPayload is a scan result; it is also the upload format of the CLI.
type ReportPayload struct {
	Actor       string `json:"actor,omitempty"`
	Command     string `json:"command"`
	Environment string `json:"environment"`
	// ExitCode is 1 when any finding is a violation (a failed "block" rule), else 0.
	ExitCode   int    `json:"exitCode"`
	DurationMs int64  `json:"durationMs"`
	OutputTail string `json:"outputTail"`
	Source     string `json:"source"`
	// Warnings are checks that could not run or files that could not be read.
	// They don't change the exit code but are shown with the results.
	Warnings []string                `json:"warnings"`
	Repo     *RepoInfo               `json:"repo,omitempty"`
	Findings []db.PolicyFindingInput `json:"findings"`
	// FleetSnapshots come from cluster integrations; the repository scan
	// doesn't produce any.
	FleetSnapshots []db.FleetSnapshotInput `json:"fleetSnapshots"`
}

// RepoInfo identifies what was scanned.
type RepoInfo struct {
	Revision string `json:"revision"`
	Branch   string `json:"branch"`
	Dirty    bool   `json:"dirty"` // uncommitted changes present
}

// ContainerLister returns all local containers (see docker.Client.List).
type ContainerLister func(ctx context.Context) ([]docker.Container, error)

type Options struct {
	// RepoRoot is the repository checkout to scan (also used for Git info).
	RepoRoot string
	// FS, if set, is scanned instead of RepoRoot (e.g. generated files held in
	// memory). Paths in it are repository-relative.
	FS          fs.FS
	Environment string
	Rules       []Rule
	// Containers is nil to skip Docker checks entirely (e.g. in CI).
	Containers ContainerLister
	// ComposeProjects: containers in these Docker Compose projects are checked
	// even if they carry no kintsugi.* labels yet.
	ComposeProjects []string
	Source          string
	// K8sRoot and TerraformRoots are where manifests and .tf files are looked
	// for (defaults: "gitops"; "infra" and "terraform"). "." scans everything.
	K8sRoot        string
	TerraformRoots []string
	// RuleProblems are rule files that could not be loaded (see LoadPolicies);
	// they are reported as warnings.
	RuleProblems []string
}

// scanner accumulates findings and warnings for one scan.
type scanner struct {
	fsys     fs.FS // repository contents; paths are slash-separated and relative
	env      string
	hcl      *hclparse.Parser
	findings []db.PolicyFindingInput
	warnings []string

	k8sChecked, tfChecked, containersChecked int
	// tfUntaggable counts resources of types that take no tags (not checked).
	tfUntaggable int
}

// RunScan checks the repository and containers against the rules.
func RunScan(ctx context.Context, opts Options) ReportPayload {
	start := time.Now()
	s := &scanner{fsys: opts.FS, env: opts.Environment, hcl: hclparse.NewParser(),
		findings: []db.PolicyFindingInput{}, warnings: []string{}} // [] rather than null in JSON
	s.warnings = append(s.warnings, opts.RuleProblems...)
	k8sRoot, tfRoots := opts.K8sRoot, opts.TerraformRoots
	if k8sRoot == "" {
		k8sRoot = "gitops"
	}
	if tfRoots == nil {
		tfRoots = []string{"infra", "terraform"}
	}
	var repo *RepoInfo

	if s.fsys == nil {
		if info, err := os.Stat(opts.RepoRoot); err == nil && info.IsDir() {
			s.fsys = os.DirFS(opts.RepoRoot)
			repo = repoInfo(ctx, opts.RepoRoot)
		}
	}
	if s.fsys == nil {
		s.warnf("repository root %q is not a readable directory; file checks skipped", opts.RepoRoot)
	} else {
		if rules := rulesFor(opts.Rules, ScopeK8sLabel, opts.Environment); len(rules) > 0 {
			if dir := k8sRoot; s.isDir(dir) {
				s.checkKubernetes(dir, rules)
			}
		}
		if rules := rulesFor(opts.Rules, ScopeTerraformTag, opts.Environment); len(rules) > 0 {
			var dirs []string
			for _, name := range tfRoots {
				if dir := name; s.isDir(dir) {
					dirs = append(dirs, dir)
				}
			}
			s.checkTerraform(dirs, rules)
		}
	}
	if rules := rulesFor(opts.Rules, ScopeDockerLabel, opts.Environment); len(rules) > 0 {
		s.checkDocker(ctx, opts, rules)
	}

	exitCode := 0
	counts := map[string]int{}
	for _, f := range s.findings {
		counts[f.Status]++
		if f.Status == StatusViolation {
			exitCode = 1
		}
	}
	duration := time.Since(start).Milliseconds()

	return ReportPayload{
		Command:     fmt.Sprintf("kintsugi-audit -env=%s", opts.Environment),
		Environment: opts.Environment,
		ExitCode:    exitCode,
		DurationMs:  duration,
		OutputTail: fmt.Sprintf("Checked %d Kubernetes objects, %d Terraform resources%s, %d containers: %d pass, %d drift, %d violations, %d warnings (%dms).",
			s.k8sChecked, s.tfChecked, untaggableNote(s.tfUntaggable), s.containersChecked,
			counts[StatusPass], counts[StatusDrift], counts[StatusViolation], len(s.warnings), duration),
		Source:         opts.Source,
		Warnings:       s.warnings,
		Repo:           repo,
		Findings:       s.findings,
		FleetSnapshots: []db.FleetSnapshotInput{},
	}
}

func untaggableNote(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(" (and skipped %d whose types take no tags)", n)
}

// checkDocker evaluates docker_label rules against containers that belong to
// the platform: any container with a kintsugi.* label, or in one of the
// configured Compose projects.
func (s *scanner) checkDocker(ctx context.Context, opts Options, rules []Rule) {
	if opts.Containers == nil {
		s.warnf("Docker checks skipped: no Docker daemon configured for this scan")
		return
	}
	containers, err := opts.Containers(ctx)
	if err != nil {
		status := docker.Status(nil, err)
		s.warnf("Docker checks skipped: daemon %s (%s)", status.State, status.Message)
		return
	}
	projects := map[string]bool{}
	for _, p := range opts.ComposeProjects {
		projects[p] = true
	}
	for _, c := range containers {
		if !hasKintsugiLabel(c.Labels) && !projects[c.ComposeProject] {
			continue
		}
		s.containersChecked++
		for _, rule := range rules {
			if !rule.matches("container", c.Name, c.ComposeProject) {
				continue
			}
			res := rule.check(labelValues(c.Labels))
			status := StatusPass
			if len(res.Missing) > 0 || len(res.Invalid) > 0 {
				status = failStatus(rule)
			}
			s.add(db.PolicyFindingInput{
				RuleID:       rule.ID,
				ResourceKind: "docker_container",
				ResourceName: c.Name,
				Status:       status,
				MissingKeys:  res.Missing,
				Details:      res.details(rule, map[string]any{"image": c.Image, "state": c.State, "composeProject": c.ComposeProject}),
			})
		}
	}
}

func hasKintsugiLabel(labels map[string]string) bool {
	for k := range labels {
		if strings.HasPrefix(k, "kintsugi.") {
			return true
		}
	}
	return false
}

func (s *scanner) add(f db.PolicyFindingInput) {
	f.Environment = s.env
	if f.MissingKeys == nil {
		f.MissingKeys = []string{}
	}
	s.findings = append(s.findings, f)
}

func (s *scanner) warnf(format string, args ...any) {
	s.warnings = append(s.warnings, fmt.Sprintf(format, args...))
}

// rel returns path relative to the repository root, with forward slashes.
func (s *scanner) rel(path string) string {
	return path // paths in s.fsys are already repository-relative
}

// skippedDirs are never scanned (tool caches, dependencies, VCS data).
var skippedDirs = map[string]bool{".git": true, ".terraform": true, "node_modules": true, "vendor": true}

// collectFiles returns files under dir with one of the extensions, sorted.
func (s *scanner) collectFiles(dir string, exts ...string) []string {
	var files []string
	err := fs.WalkDir(s.fsys, dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			s.warnf("could not read %s: %v", s.rel(path), err)
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if path != dir && skippedDirs[d.Name()] {
				return fs.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(pathpkg.Ext(path))
		for _, want := range exts {
			if ext == want {
				files = append(files, path)
				break
			}
		}
		return nil
	})
	if err != nil {
		s.warnf("could not walk %s: %v", s.rel(dir), err)
	}
	sort.Strings(files)
	return files
}

func (s *scanner) isDir(path string) bool {
	info, err := fs.Stat(s.fsys, path)
	return err == nil && info.IsDir()
}

// repoInfo reads the Git revision, branch and dirty state; nil outside a Git checkout.
func repoInfo(ctx context.Context, root string) *RepoInfo {
	git := func(args ...string) (string, bool) {
		out, err := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...).Output()
		return strings.TrimSpace(string(out)), err == nil
	}
	rev, ok := git("rev-parse", "--short", "HEAD")
	if !ok {
		return nil
	}
	branch, _ := git("rev-parse", "--abbrev-ref", "HEAD")
	status, _ := git("status", "--porcelain")
	return &RepoInfo{Revision: rev, Branch: branch, Dirty: status != ""}
}

// ScanFiles runs the file checks on files held in memory, keyed by
// repository-relative path, wherever they are: Kubernetes labels on k8sFiles
// and Terraform tags on terraformFiles. Used to check what a template would
// generate before it is written anywhere.
func ScanFiles(ctx context.Context, k8sFiles, terraformFiles map[string]string, env string, rules []Rule) ReportPayload {
	files := map[string]string{}
	for p, c := range k8sFiles {
		files[p] = c
	}
	for p, c := range terraformFiles {
		files[p] = c
	}
	fsys := fstest.MapFS{}
	for p, content := range files {
		fsys[p] = &fstest.MapFile{Data: []byte(content), Mode: 0o644}
	}
	// Only file-based rules apply; containers and clusters aren't part of generated files.
	var fileRules []Rule
	for _, r := range rules {
		if r.Scope == ScopeK8sLabel || r.Scope == ScopeTerraformTag {
			fileRules = append(fileRules, r)
		}
	}
	opts := Options{FS: fsys, Environment: env, Rules: fileRules, Source: "template-preview", K8sRoot: ".", TerraformRoots: []string{"."}}
	if len(k8sFiles) == 0 {
		opts.Rules = rulesWithout(opts.Rules, ScopeK8sLabel)
	}
	if len(terraformFiles) == 0 {
		opts.Rules = rulesWithout(opts.Rules, ScopeTerraformTag)
	}
	return RunScan(ctx, opts)
}

func rulesWithout(rules []Rule, scope string) []Rule {
	var out []Rule
	for _, r := range rules {
		if r.Scope != scope {
			out = append(out, r)
		}
	}
	return out
}
