//go:build !windows && !linux && !darwin

package storage

import "errors"

func diskAvailable(string) (uint64, error) {
	return 0, errors.New("archive disk accounting is unavailable on this operating system")
}
