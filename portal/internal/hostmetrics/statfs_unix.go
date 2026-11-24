//go:build unix

package hostmetrics

import "syscall"

func statDisk(path string) (Disk, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return Disk{}, err
	}
	bsize := int64(st.Bsize)
	total := int64(st.Blocks) * bsize
	used := (int64(st.Blocks) - int64(st.Bfree)) * bsize
	avail := int64(st.Bavail) * bsize
	return Disk{Path: path, TotalBytes: total, UsedBytes: used, FreeBytes: avail, UsedPercent: usedPercent(used, avail)}, nil
}
