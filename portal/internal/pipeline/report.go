// Package pipeline reads the JSON reports build-helpers writes with
// `bh run --report` (schema 1): one record per command a pipeline step ran,
// with its duration, outcome and CI context.
//
// The format is bh's (internal/report in build-helpers); this package mirrors
// it and checks every record before anything is stored. An unknown schema
// version is refused. Unknown fields inside a record are kept in Raw, because
// bh adds per-command fields (deploy records) under the same schema version.
package pipeline

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Schema is the bh report version this package reads.
const Schema = 1

// Outcomes of a record, as bh writes them.
const (
	OK      = "ok"
	Changes = "changes"
	Failed  = "failed"
	Error   = "error"
)

// Limits on what one report may hold.
const (
	MaxRecords      = 5000
	maxRawRecord    = 16 << 10
	maxText         = 1024
	maxName         = 200
	maxRunID        = 64
	maxCommandWords = 100
	maxWord         = 512
	maxSummaryKeys  = 20
	maxDuration     = 7 * 24 * time.Hour
)

// Record is one command run, as in bh's report.Record.
type Record struct {
	Name        string         `json:"name"`
	RunID       string         `json:"run_id"`
	Command     []string       `json:"command"`
	OmittedArgs int            `json:"omitted_args"`
	Dir         string         `json:"dir"`
	Started     time.Time      `json:"started"`
	DurationMS  int64          `json:"duration_ms"`
	ExitCode    int            `json:"exit_code"`
	Outcome     string         `json:"outcome"`
	Signal      string         `json:"signal"`
	Error       string         `json:"error"`
	Summary     map[string]int `json:"summary"`
	BhVersion   string         `json:"bh_version"`
	BhBuild     string         `json:"bh_build"`
	CI          *CI            `json:"ci"`

	// Raw is the record exactly as received.
	Raw json.RawMessage `json:"-"`
}

// CI is the pipeline a record was made in; nil outside CI.
type CI struct {
	Platform string `json:"platform"`
	Pipeline string `json:"pipeline"`
	Job      string `json:"job"`
	Commit   string `json:"commit"`
	Ref      string `json:"ref"`
	URL      string `json:"url"`
}

// RunKey groups the records of one pipeline run: the CI platform and
// pipeline number, or bh's run id for a run outside CI.
func (r Record) RunKey() string {
	if r.CI != nil && r.CI.Pipeline != "" {
		return "ci:" + r.CI.Platform + ":" + r.CI.Pipeline
	}
	return "run:" + r.RunID
}

var repositoryRe = regexp.MustCompile(`^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)+$`)

// ValidRepository reports whether name looks like OWNER/REPO (GitLab's
// GROUP/SUBGROUP/REPO too).
func ValidRepository(name string) bool {
	return len(name) <= 200 && repositoryRe.MatchString(name) && !strings.Contains(name, "..")
}

// Parse reads a bh report and checks every record. It returns the first
// problem found, naming the record, and no records, so a bad report stores
// nothing.
func Parse(data []byte, now time.Time) ([]Record, error) {
	var doc struct {
		Schema  int               `json:"schema"`
		Records []json.RawMessage `json:"records"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("not a bh report: %v", err)
	}
	if doc.Schema == 0 {
		return nil, fmt.Errorf("not a bh report: no schema version")
	}
	if doc.Schema != Schema {
		return nil, fmt.Errorf("bh report schema %d is not supported (this portal reads schema %d)", doc.Schema, Schema)
	}
	if len(doc.Records) > MaxRecords {
		return nil, fmt.Errorf("too many records (%d; at most %d per upload)", len(doc.Records), MaxRecords)
	}
	records := make([]Record, 0, len(doc.Records))
	for i, raw := range doc.Records {
		if len(raw) > maxRawRecord {
			return nil, fmt.Errorf("record %d: too large (%d bytes; at most %d)", i, len(raw), maxRawRecord)
		}
		if bytes.Contains(raw, []byte(`\u0000`)) {
			return nil, fmt.Errorf("record %d: contains a NUL character", i)
		}
		var r Record
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, fmt.Errorf("record %d: %v", i, err)
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, raw); err != nil {
			return nil, fmt.Errorf("record %d: %v", i, err)
		}
		r.Raw = compact.Bytes()
		r.Started = r.Started.UTC()
		if err := r.check(now); err != nil {
			return nil, fmt.Errorf("record %d (%q): %v", i, r.Name, err)
		}
		records = append(records, r)
	}
	return records, nil
}

func (r Record) check(now time.Time) error {
	switch {
	case r.Name == "" || len(r.Name) > maxName:
		return fmt.Errorf("name must be 1 to %d characters", maxName)
	case r.RunID == "" || len(r.RunID) > maxRunID:
		return fmt.Errorf("run_id must be 1 to %d characters", maxRunID)
	case r.Dir == "" || len(r.Dir) > maxText:
		return fmt.Errorf("dir must be 1 to %d characters", maxText)
	case r.Started.IsZero() || r.Started.Year() < 2020 || r.Started.After(now.Add(time.Hour)):
		return fmt.Errorf("started %s is not a plausible time", r.Started.Format(time.RFC3339))
	case r.DurationMS < 0 || time.Duration(r.DurationMS)*time.Millisecond > maxDuration:
		return fmt.Errorf("duration_ms %d is out of range", r.DurationMS)
	case r.ExitCode < -1 || r.ExitCode > 255:
		return fmt.Errorf("exit_code %d is out of range", r.ExitCode)
	case r.OmittedArgs < 0:
		return fmt.Errorf("omitted_args is negative")
	case len(r.Command) > maxCommandWords:
		return fmt.Errorf("command has %d words (at most %d)", len(r.Command), maxCommandWords)
	case len(r.Summary) > maxSummaryKeys:
		return fmt.Errorf("summary has %d entries (at most %d)", len(r.Summary), maxSummaryKeys)
	}
	switch r.Outcome {
	case OK, Changes, Failed, Error:
	default:
		return fmt.Errorf("outcome %q is not ok, changes, failed or error", r.Outcome)
	}
	for _, w := range r.Command {
		if len(w) > maxWord {
			return fmt.Errorf("a command word is longer than %d characters", maxWord)
		}
	}
	for k := range r.Summary {
		if k == "" || len(k) > 64 {
			return fmt.Errorf("summary key %q must be 1 to 64 characters", k)
		}
	}
	texts := []string{r.Name, r.RunID, r.Dir, r.Signal, r.Error, r.BhVersion, r.BhBuild}
	if r.CI != nil {
		texts = append(texts, r.CI.Platform, r.CI.Pipeline, r.CI.Job, r.CI.Commit, r.CI.Ref, r.CI.URL)
		if r.CI.Platform == "" {
			return fmt.Errorf("ci.platform is missing")
		}
		if r.CI.URL != "" {
			// Shown as a link: only http(s), never javascript: or data:.
			u, err := url.Parse(r.CI.URL)
			if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
				return fmt.Errorf("ci.url must be an http(s) URL")
			}
		}
	}
	for _, s := range append(texts, r.Command...) {
		if len(s) > maxText && s != "" {
			return fmt.Errorf("a field is longer than %d characters", maxText)
		}
		if !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
			return fmt.Errorf("a field is not valid text")
		}
	}
	return nil
}
