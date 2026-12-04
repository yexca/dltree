//go:build !linux && !darwin && !windows

package downloads

import "errors"

func diskSpace(string) (free, total int64, err error) {
	return 0, 0, errors.New("downloads: free space is not supported on this platform")
}
