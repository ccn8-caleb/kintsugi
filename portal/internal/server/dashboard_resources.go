package server

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/docker"
)

// statsInterval is how often per-container resource stats are sampled.
const statsInterval = 15 * time.Second

// Thresholds for host resource tones (percent used).
const (
	storageWarn, storageFail = 80.0, 90.0
	memoryWarn, memoryFail   = 85.0, 95.0
)

// resourceCard fills container and host resource cards; it returns false for other card IDs.
func (c *cardSources) resourceCard(id string, card *Card) bool {
	switch id {
	case "container_cpu", "container_memory", "container_network", "container_disk_io":
		c.containerStatsCard(id, card)
	case "host_storage":
		c.hostStorageCard(card)
	case "host_memory":
		mem, err := c.s.host.Memory()
		if err != nil {
			c.s.logger.Warn("host memory unavailable", "error", err)
			card.Value, card.Detail, card.Tone = "—", "Not available on this host", "neutral"
			return true
		}
		card.Value = fmt.Sprintf("%.0f%%", mem.UsedPercent)
		card.Detail = fmt.Sprintf("%s of %s used", humanBytes(mem.UsedBytes), humanBytes(mem.TotalBytes))
		card.Tone = percentTone(mem.UsedPercent, memoryWarn, memoryFail)
		card.Meter = percentMeter(mem.UsedPercent)
	case "host_load":
		load, err := c.s.host.Load()
		if err != nil {
			c.s.logger.Warn("host load unavailable", "error", err)
			card.Value, card.Detail, card.Tone = "—", "Not available on this host", "neutral"
			return true
		}
		cpus := c.hostCPUs()
		card.Value = fmt.Sprintf("%.2f", load.Five)
		card.Detail = fmt.Sprintf("5-min average · 1m %.2f · 15m %.2f · %d CPUs", load.One, load.Fifteen, cpus)
		perCPU := load.Five / float64(cpus)
		switch {
		case perCPU > 2:
			card.Tone = "fail"
		case perCPU > 1:
			card.Tone = "warn"
		default:
			card.Tone = "ok"
		}
	default:
		return false
	}
	return true
}

// hostCPUs prefers the Docker host's CPU count (the portal may run in a container).
func (c *cardSources) hostCPUs() int {
	if info, err := c.s.docker.Info(c.ctx); err == nil && info.CPUs > 0 {
		return info.CPUs
	}
	return runtime.NumCPU()
}

func (c *cardSources) containerStatsCard(id string, card *Card) {
	if c.s.sampler == nil {
		card.Value, card.Detail = "—", "Resource sampling is not running"
		return
	}
	_, list, at, err := c.s.sampler.Latest()
	switch {
	case err != nil:
		st := docker.Status(nil, err)
		card.Value, card.Detail, card.Tone = "—", "Docker "+st.State, "warn"
		return
	case at.IsZero():
		card.Value, card.Detail = "Collecting…", "First sample in a few seconds"
		return
	case len(list) == 0:
		card.Value, card.Detail = "—", "No running watched containers"
		return
	}
	ready := list[:0:0]
	for _, s := range list {
		if !s.Partial {
			ready = append(ready, s)
		}
	}
	needsRates := id != "container_memory"
	if needsRates && len(ready) == 0 {
		card.Value, card.Detail = "Collecting…", fmt.Sprintf("Needs two samples (%s apart)", statsInterval)
		return
	}

	switch id {
	case "container_cpu":
		total, top := 0.0, ready[0] // ready is sorted by CPU, highest first
		for _, s := range ready {
			total += s.CPUPercent
		}
		card.Value = fmt.Sprintf("%.0f%%", total)
		card.Detail = fmt.Sprintf("%d CPUs, 100%% each", c.hostCPUs())
		card.Subject = &Subject{"Busiest", top.Name, fmt.Sprintf("%.0f%%", top.CPUPercent)}
		if capacity := float64(c.hostCPUs()) * 100; capacity > 0 {
			card.Tone = percentTone(total/capacity*100, 80, 95)
		}
	case "container_memory":
		var total int64
		top := list[0]
		for _, s := range list {
			total += s.MemoryBytes
			if s.MemoryBytes > top.MemoryBytes {
				top = s
			}
		}
		card.Value = humanBytes(total)
		card.Subject = &Subject{"Largest", top.Name, humanBytes(top.MemoryBytes)}
		if info, err := c.s.docker.Info(c.ctx); err == nil && info.MemoryBytes > 0 {
			pct := float64(total) / float64(info.MemoryBytes) * 100
			card.Detail = fmt.Sprintf("%.0f%% of the host's memory", pct)
			card.Tone = percentTone(pct, memoryWarn, memoryFail)
			card.Meter = percentMeter(pct)
		}
	case "container_network":
		var rx, tx float64
		top := ready[0]
		for _, s := range ready {
			rx, tx = rx+s.NetRxPerSec, tx+s.NetTxPerSec
			if s.NetRxPerSec+s.NetTxPerSec > top.NetRxPerSec+top.NetTxPerSec {
				top = s
			}
		}
		card.Value = fmt.Sprintf("↓ %s ↑ %s", humanRate(rx), humanRate(tx))
		card.Subject = &Subject{"Busiest", top.Name, humanRate(top.NetRxPerSec + top.NetTxPerSec)}
	case "container_disk_io":
		var r, w float64
		top := ready[0]
		for _, s := range ready {
			r, w = r+s.DiskReadPerSec, w+s.DiskWritePerSec
			if s.DiskReadPerSec+s.DiskWritePerSec > top.DiskReadPerSec+top.DiskWritePerSec {
				top = s
			}
		}
		card.Value = fmt.Sprintf("R %s · W %s", humanRate(r), humanRate(w))
		card.Subject = &Subject{"Busiest", top.Name, humanRate(top.DiskReadPerSec + top.DiskWritePerSec)}
	}
}

func (c *cardSources) hostStorageCard(card *Card) {
	disks, errs := c.s.host.Disks()
	for _, err := range errs {
		c.s.logger.Warn("disk usage unavailable", "error", err)
	}
	if len(disks) == 0 {
		card.Value, card.Detail, card.Tone = "—", "No readable paths in METRICS_DISK_PATHS", "warn"
		return
	}
	fullest := disks[0]
	for _, d := range disks {
		if d.UsedPercent > fullest.UsedPercent {
			fullest = d
		}
	}
	card.Value = fmt.Sprintf("%.0f%%", fullest.UsedPercent)
	card.Detail = fmt.Sprintf("%s free of %s", humanBytes(fullest.FreeBytes), humanBytes(fullest.TotalBytes))
	card.Subject = &Subject{"Fullest", fullest.Path, fmt.Sprintf("%.0f%%", fullest.UsedPercent)}
	if len(disks) > 1 {
		others := make([]string, 0, len(disks)-1)
		for _, d := range disks {
			if d.Path != fullest.Path {
				others = append(others, fmt.Sprintf("%s %.0f%%", d.Path, d.UsedPercent))
			}
		}
		card.Detail += " · " + strings.Join(others, " · ")
	}
	card.Tone = percentTone(fullest.UsedPercent, storageWarn, storageFail)
	card.Meter = percentMeter(fullest.UsedPercent)
}

func percentTone(pct, warn, fail float64) string {
	switch {
	case pct >= fail:
		return "fail"
	case pct >= warn:
		return "warn"
	}
	return "ok"
}

func humanRate(bytesPerSec float64) string {
	return humanBytes(int64(bytesPerSec)) + "/s"
}
