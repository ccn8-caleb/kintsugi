//go:build !unix

package hostmetrics

import "errors"

func statDisk(string) (Disk, error) {
	return Disk{}, errors.New("disk usage is only supported on Unix-like systems")
}
