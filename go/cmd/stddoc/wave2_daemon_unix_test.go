//go:build !windows

package main

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestWave2_BUG12_ReadDiscoveryFileRefusesFIFOWithoutHanging(t *testing.T) {
	fifoPath := filepath.Join(t.TempDir(), "daemon.json")
	if err := syscall.Mkfifo(fifoPath, 0o600); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := readDiscoveryFile(fifoPath)
		done <- err
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Fatalf("readDiscoveryFile accepted FIFO %s", fifoPath)
		}
	case <-time.After(1 * time.Second):
		t.Fatalf("readDiscoveryFile hung on FIFO %s", fifoPath)
	}
}
