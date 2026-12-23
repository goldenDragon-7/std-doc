//go:build !windows

package stddocserve

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

func openReadOnlyNoFollow(keyPath string) (*os.File, error) {
	f, err := os.OpenFile(keyPath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return nil, fmt.Errorf("sandbox key %s: refusing symlink: %w", keyPath, err)
		}
		return nil, fmt.Errorf("sandbox key %s: open: %w", keyPath, err)
	}
	return f, nil
}

func isReadOnlyOrPermError(err error) bool {
	return errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EROFS) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM)
}
