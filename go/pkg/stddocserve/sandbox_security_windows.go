//go:build windows

package stddocserve

import (
	"errors"
	"fmt"
	"os"
)

func openReadOnlyNoFollow(keyPath string) (*os.File, error) {
	fi, err := os.Lstat(keyPath)
	if err != nil {
		return nil, fmt.Errorf("sandbox key %s: stat: %w", keyPath, err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("sandbox key %s: refusing symlink", keyPath)
	}
	f, err := os.OpenFile(keyPath, os.O_RDONLY, 0)
	if err != nil {
		return nil, fmt.Errorf("sandbox key %s: open: %w", keyPath, err)
	}
	return f, nil
}

func isReadOnlyOrPermError(err error) bool {
	return errors.Is(err, os.ErrPermission)
}
