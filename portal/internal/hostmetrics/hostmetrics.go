// Package hostmetrics reads host-level storage, memory and load figures.
//
// Memory and load come from /proc (Linux). Inside a container /proc/meminfo
// and /proc/loadavg still describe the whole host; disk usage is per mount
// point, so a containerized portal needs the host paths mounted (see
// METRICS_DISK_PATHS in .env.example).
package hostmetrics

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Disk is the usage of the filesystem holding Path.
type Disk struct {
	Path        string  `json:"path"`
	TotalBytes  int64   `json:"totalBytes"`
	UsedBytes   int64   `json:"usedBytes"`
	FreeBytes   int64   `json:"freeBytes"` // available to unprivileged users
	UsedPercent float64 `json:"usedPercent"`
}

// Disks returns usage for each path; paths that can't be read are reported as errors.
func Disks(paths []string) ([]Disk, []error) {
	var out []Disk
	var errs []error
	for _, p := range paths {
		d, err := statDisk(p)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p, err))
			continue
		}
		out = append(out, d)
	}
	return out, errs
}

// usedPercent matches df: used / (used + available to unprivileged users).
func usedPercent(used, avail int64) float64 {
	if used+avail == 0 {
		return 0
	}
	return float64(used) / float64(used+avail) * 100
}

// Memory is host memory from /proc/meminfo.
type Memory struct {
	TotalBytes     int64   `json:"totalBytes"`
	AvailableBytes int64   `json:"availableBytes"`
	UsedBytes      int64   `json:"usedBytes"`
	UsedPercent    float64 `json:"usedPercent"`
}

// ReadMemory parses <procDir>/meminfo (values are in kB).
func ReadMemory(procDir string) (Memory, error) {
	f, err := os.Open(filepath.Join(procDir, "meminfo"))
	if err != nil {
		return Memory{}, err
	}
	defer f.Close()
	fields := map[string]int64{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		name, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		parts := strings.Fields(rest)
		if len(parts) == 0 {
			continue
		}
		if v, err := strconv.ParseInt(parts[0], 10, 64); err == nil {
			fields[name] = v * 1024
		}
	}
	if err := sc.Err(); err != nil {
		return Memory{}, err
	}
	total, ok := fields["MemTotal"]
	if !ok || total == 0 {
		return Memory{}, fmt.Errorf("MemTotal not found in meminfo")
	}
	avail, ok := fields["MemAvailable"]
	if !ok { // kernels before 3.14
		avail = fields["MemFree"] + fields["Buffers"] + fields["Cached"]
	}
	used := total - avail
	return Memory{TotalBytes: total, AvailableBytes: avail, UsedBytes: used, UsedPercent: float64(used) / float64(total) * 100}, nil
}

// Load is the run-queue load average over 1, 5 and 15 minutes.
type Load struct {
	One     float64 `json:"one"`
	Five    float64 `json:"five"`
	Fifteen float64 `json:"fifteen"`
}

// ReadLoad parses <procDir>/loadavg.
func ReadLoad(procDir string) (Load, error) {
	raw, err := os.ReadFile(filepath.Join(procDir, "loadavg"))
	if err != nil {
		return Load{}, err
	}
	f := strings.Fields(string(raw))
	if len(f) < 3 {
		return Load{}, fmt.Errorf("unexpected loadavg format")
	}
	var l Load
	var errs [3]error
	l.One, errs[0] = strconv.ParseFloat(f[0], 64)
	l.Five, errs[1] = strconv.ParseFloat(f[1], 64)
	l.Fifteen, errs[2] = strconv.ParseFloat(f[2], 64)
	for _, e := range errs {
		if e != nil {
			return Load{}, fmt.Errorf("unexpected loadavg format: %w", e)
		}
	}
	return l, nil
}
