package hostmetrics

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func writeProc(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestReadMemory(t *testing.T) {
	dir := writeProc(t, map[string]string{"meminfo": "MemTotal:       16000000 kB\nMemFree:         1000000 kB\nMemAvailable:    4000000 kB\nBuffers:          200000 kB\n"})
	m, err := ReadMemory(dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.TotalBytes != 16_000_000*1024 || m.UsedBytes != 12_000_000*1024 || math.Abs(m.UsedPercent-75) > 1e-9 {
		t.Errorf("memory = %+v", m)
	}

	old := writeProc(t, map[string]string{"meminfo": "MemTotal: 1000 kB\nMemFree: 100 kB\nBuffers: 100 kB\nCached: 300 kB\n"})
	if m, err := ReadMemory(old); err != nil || m.AvailableBytes != 500*1024 {
		t.Errorf("without MemAvailable: %+v %v", m, err)
	}
	if _, err := ReadMemory(t.TempDir()); err == nil {
		t.Error("missing meminfo should be an error")
	}
}

func TestReadLoad(t *testing.T) {
	dir := writeProc(t, map[string]string{"loadavg": "0.52 1.25 2.00 3/812 12345\n"})
	l, err := ReadLoad(dir)
	if err != nil || l.One != 0.52 || l.Five != 1.25 || l.Fifteen != 2 {
		t.Errorf("load = %+v %v", l, err)
	}
	bad := writeProc(t, map[string]string{"loadavg": "x y\n"})
	if _, err := ReadLoad(bad); err == nil {
		t.Error("malformed loadavg should be an error")
	}
}

func TestDisks(t *testing.T) {
	disks, errs := Disks([]string{t.TempDir(), "/definitely/not/a/path"})
	if len(disks) != 1 || len(errs) != 1 {
		t.Fatalf("disks %+v errs %v", disks, errs)
	}
	d := disks[0]
	if d.TotalBytes <= 0 || d.UsedBytes < 0 || d.FreeBytes < 0 || d.UsedPercent < 0 || d.UsedPercent > 100 {
		t.Errorf("disk = %+v", d)
	}
}
