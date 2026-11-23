package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// HostInfo is the subset of GET /info shown on the overview.
type HostInfo struct {
	CPUs              int    `json:"NCPU"`
	MemoryBytes       int64  `json:"MemTotal"`
	Containers        int    `json:"Containers"`
	ContainersRunning int    `json:"ContainersRunning"`
	ContainersStopped int    `json:"ContainersStopped"`
	Images            int    `json:"Images"`
	ServerVersion     string `json:"ServerVersion"`
	OperatingSystem   string `json:"OperatingSystem"`
}

// DiskUsage totals GET /system/df (bytes).
type DiskUsage struct {
	Images     int64 `json:"images"`
	Containers int64 `json:"containers"` // writable layers
	Volumes    int64 `json:"volumes"`
	BuildCache int64 `json:"buildCache"`
}

func (d DiskUsage) Total() int64 { return d.Images + d.Containers + d.Volumes + d.BuildCache }

// cached holds one value fetched at most once per ttl (errors included).
type cached[T any] struct {
	mu  sync.Mutex
	at  time.Time
	val T
	err error
}

func (c *cached[T]) get(now time.Time, ttl time.Duration, fetch func() (T, error)) (T, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.at.IsZero() || now.Sub(c.at) >= ttl {
		c.val, c.err = fetch()
		c.at = now
	}
	return c.val, c.err
}

// Info returns host information (cached for 30 seconds).
func (c *Client) Info(ctx context.Context) (HostInfo, error) {
	if c.configErr != nil {
		return HostInfo{}, c.configErr
	}
	return c.infoCache.get(c.now(), 30*time.Second, func() (HostInfo, error) {
		var info HostInfo
		err := c.getJSON(ctx, "/info", requestTimeout, &info)
		return info, err
	})
}

// DiskUsage returns Docker's disk usage (cached for 2 minutes: /system/df can be slow).
func (c *Client) DiskUsage(ctx context.Context) (DiskUsage, error) {
	if c.configErr != nil {
		return DiskUsage{}, c.configErr
	}
	return c.dfCache.get(c.now(), 2*time.Minute, func() (DiskUsage, error) {
		var raw struct {
			LayersSize int64
			Containers []struct{ SizeRw int64 }
			Volumes    []struct {
				UsageData *struct{ Size int64 }
			}
			BuildCache []struct{ Size int64 }
		}
		if err := c.getJSON(ctx, "/system/df", 10*time.Second, &raw); err != nil {
			return DiskUsage{}, err
		}
		d := DiskUsage{Images: raw.LayersSize}
		for _, ct := range raw.Containers {
			d.Containers += ct.SizeRw
		}
		for _, v := range raw.Volumes {
			if v.UsageData != nil && v.UsageData.Size > 0 { // -1 means "not computed"
				d.Volumes += v.UsageData.Size
			}
		}
		for _, b := range raw.BuildCache {
			d.BuildCache += b.Size
		}
		return d, nil
	})
}

func (c *Client) getJSON(ctx context.Context, path string, timeout time.Duration, dst any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	client := *c.http
	client.Timeout = timeout
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("docker API %s returned HTTP %d", path, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}
