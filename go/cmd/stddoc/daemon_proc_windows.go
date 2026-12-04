//go:build windows

package main

import (
	"os"
	"os/exec"
	"os/signal"
)

func detachDaemonCmd(cmd *exec.Cmd) {}

func isPIDAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	_, err := os.FindProcess(pid)
	return err == nil
}

func signalDaemonStop(proc *os.Process) error {
	return proc.Kill()
}

func notifyShutdownSignals(sigCh chan<- os.Signal) {
	signal.Notify(sigCh, os.Interrupt)
}
