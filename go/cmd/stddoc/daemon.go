package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"stddoc/pkg/stddocserve"
)

const (
	configDirEnv = "STDDOC_CONFIG_DIR"
	hostURLEnv   = "STDDOC_HOST_URL"
)

type hostDiscovery struct {
	SchemaVersion int    `json:"schema_version"`
	URL           string `json:"url"`
	PID           int    `json:"pid"`
	Port          int    `json:"port"`
	StateDir      string `json:"state_dir,omitempty"`
	BasePrefix    string `json:"base_prefix,omitempty"`
	StartedAt     string `json:"started_at,omitempty"`
}

func stddocConfigDir() string {
	if env := strings.TrimSpace(os.Getenv(configDirEnv)); env != "" {
		return env
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.Getenv("HOME")
	}
	return filepath.Join(home, ".config", "stddoc")
}

func daemonDiscoveryPath() string {
	return filepath.Join(stddocConfigDir(), "daemon.json")
}

func cfServeDiscoveryPath() string {
	return filepath.Join(stddocConfigDir(), "cf-serve.json")
}

func readDiscoveryFile(path string) (*hostDiscovery, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing symlink discovery file %s", path)
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("refusing non-regular discovery file %s", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var d hostDiscovery
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, err
	}
	d.URL = strings.TrimRight(strings.TrimSpace(d.URL), "/")
	if d.URL == "" {
		return nil, errors.New("empty url in discovery file")
	}
	return &d, nil
}

func writeDiscoveryFile(path string, d hostDiscovery) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp := fmt.Sprintf("%s.tmp.%d", path, os.Getpid())
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func removeDiscoveryFileIfOwned(path string, pid int) {
	d, err := readDiscoveryFile(path)
	if err != nil {
		return
	}
	if d.PID == pid {
		_ = os.Remove(path)
	}
}

func checkHostHealth(baseURL string) (mounts int, ok bool) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return 0, false
	}
	client := &http.Client{Timeout: 800 * time.Millisecond}
	resp, err := client.Get(baseURL + "/health")
	if err != nil {
		return 0, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, false
	}
	var payload struct {
		Status string `json:"status"`
		Mounts int    `json:"mounts"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return 0, false
	}
	if payload.Status != "ok" {
		return 0, false
	}
	return payload.Mounts, true
}

// discoverLiveHost checks host discovery sources in strict order:
//  1. STDDOC_HOST_URL env var
//  2. <config>/cf-serve.json
//  3. <config>/daemon.json
//
// Returns (baseURL, sourceLabel, true) on the first endpoint that answers
// GET /health with HTTP 200 and {"status":"ok"}.
func discoverLiveHost() (string, string, bool) {
	if envURL := strings.TrimRight(strings.TrimSpace(os.Getenv(hostURLEnv)), "/"); envURL != "" {
		if _, ok := checkHostHealth(envURL); ok {
			return envURL, "env:" + hostURLEnv, true
		}
	}
	if d, err := readDiscoveryFile(cfServeDiscoveryPath()); err == nil {
		if _, ok := checkHostHealth(d.URL); ok {
			return d.URL, "cf-serve", true
		}
	}
	if d, err := readDiscoveryFile(daemonDiscoveryPath()); err == nil {
		if _, ok := checkHostHealth(d.URL); ok {
			return d.URL, "daemon", true
		}
	}
	return "", "", false
}

// cmdDaemon handles:
//
//	stddoc daemon start [--port <p>] [--state-dir <d>] [--bind-all] [--plugins <dir>] [--foreground]
//	stddoc daemon status
//	stddoc daemon stop
func cmdDaemon(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: stddoc daemon <start|status|stop> [flags]")
	}
	sub, rest := args[0], args[1:]
	if err := rejectUnknownFlag(sub); err != nil {
		return err
	}
	switch sub {
	case "start":
		return cmdDaemonStart(rest)
	case "status":
		return cmdDaemonStatus(rest)
	case "stop":
		return cmdDaemonStop(rest)
	default:
		return fmt.Errorf("unknown daemon subcommand %q (expected start|status|stop)", sub)
	}
}

type daemonStartOpts struct {
	Port       int
	StateDir   string
	BindAll    bool
	Plugins    string
	Foreground bool
}

func cmdDaemonStart(args []string) error {
	var opts daemonStartOpts
	for i := 0; i < len(args); i++ {
		a := args[i]
		next := func() (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s needs a value", a)
			}
			i++
			return args[i], nil
		}
		switch a {
		case "--port":
			v, err := next()
			if err != nil {
				return err
			}
			if opts.Port, err = strconv.Atoi(v); err != nil {
				return fmt.Errorf("--port: %w", err)
			}
		case "--state-dir":
			v, err := next()
			if err != nil {
				return err
			}
			opts.StateDir = v
		case "--plugins":
			v, err := next()
			if err != nil {
				return err
			}
			opts.Plugins = v
		case "--bind-all":
			opts.BindAll = true
		case "--foreground":
			opts.Foreground = true
		default:
			if err := rejectUnknownFlag(a); err != nil {
				return err
			}
			return fmt.Errorf("unexpected argument %q for stddoc daemon start", a)
		}
	}

	if opts.StateDir == "" {
		opts.StateDir = filepath.Join(stddocConfigDir(), "state")
	}

	if opts.Foreground {
		return runDaemonForeground(opts)
	}

	// Background mode: idempotent if daemon is already live.
	if d, err := readDiscoveryFile(daemonDiscoveryPath()); err == nil {
		if mounts, ok := checkHostHealth(d.URL); ok {
			fmt.Printf("stddoc daemon already running at %s (pid %d, %d mount(s))\n", d.URL, d.PID, mounts)
			return nil
		}
	}

	d, err := startDaemonBackground(opts)
	if err != nil {
		return err
	}
	fmt.Printf("stddoc daemon started at %s (pid %d, state: %s)\n", d.URL, d.PID, d.StateDir)
	return nil
}

func daemonStartLockPath() string {
	return filepath.Join(stddocConfigDir(), "daemon.start.lock")
}

func acquireDaemonStartLock(timeout time.Duration) (func(), error) {
	cfgDir := stddocConfigDir()
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		return nil, fmt.Errorf("create config dir: %w", err)
	}
	lockPath := daemonStartLockPath()
	deadline := time.Now().Add(timeout)
	for {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
			_ = f.Close()
			return func() { _ = os.Remove(lockPath) }, nil
		}
		if os.IsExist(err) {
			if fi, serr := os.Lstat(lockPath); serr == nil && time.Since(fi.ModTime()) > 15*time.Second {
				_ = os.Remove(lockPath)
				continue
			}
			if time.Now().After(deadline) {
				return nil, fmt.Errorf("timed out waiting for daemon start lock %s", lockPath)
			}
			time.Sleep(25 * time.Millisecond)
			continue
		}
		return nil, fmt.Errorf("acquire daemon start lock %s: %w", lockPath, err)
	}
}

func startDaemonBackground(opts daemonStartOpts) (*hostDiscovery, error) {
	unlock, err := acquireDaemonStartLock(10 * time.Second)
	if err != nil {
		return nil, err
	}
	defer unlock()

	// Re-check inside lock so concurrent callers never launch duplicate daemons.
	if d, err := readDiscoveryFile(daemonDiscoveryPath()); err == nil {
		if _, ok := checkHostHealth(d.URL); ok {
			return d, nil
		}
	}
	if liveURL, _, ok := discoverLiveHost(); ok {
		return &hostDiscovery{URL: liveURL}, nil
	}

	if opts.StateDir == "" {
		opts.StateDir = filepath.Join(stddocConfigDir(), "state")
	}
	if err := os.MkdirAll(opts.StateDir, 0o755); err != nil {
		return nil, fmt.Errorf("create daemon state dir: %w", err)
	}

	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("resolve executable: %w", err)
	}

	childArgs := []string{"daemon", "start", "--foreground", "--state-dir", opts.StateDir}
	if opts.Port > 0 {
		childArgs = append(childArgs, "--port", strconv.Itoa(opts.Port))
	}
	if opts.BindAll {
		childArgs = append(childArgs, "--bind-all")
	}
	if opts.Plugins != "" {
		childArgs = append(childArgs, "--plugins", opts.Plugins)
	}

	logPath := filepath.Join(opts.StateDir, "daemon.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open daemon log %s: %w", logPath, err)
	}
	defer logFile.Close()

	// Remove stale dead discovery file so our readiness poll observes the fresh one.
	if prev, err := readDiscoveryFile(daemonDiscoveryPath()); err == nil {
		if _, ok := checkHostHealth(prev.URL); !ok {
			_ = os.Remove(daemonDiscoveryPath())
		}
	}

	cmd := exec.Command(exe, childArgs...)
	cmd.Env = os.Environ()
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Stdin = nil
	detachDaemonCmd(cmd)

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("launch daemon: %w", err)
	}
	childPID := cmd.Process.Pid
	_ = cmd.Process.Release()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if d, err := readDiscoveryFile(daemonDiscoveryPath()); err == nil && d.PID == childPID {
			if _, ok := checkHostHealth(d.URL); ok {
				return d, nil
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	return nil, fmt.Errorf("stddoc daemon (pid %d) did not become healthy within 5s (see %s)", childPID, logPath)
}

func newDaemonHTTPServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}
}

func runDaemonForeground(opts daemonStartOpts) error {
	libDir := ""
	if libRoot, err := resolveLibRoot(opts.Plugins); err == nil {
		libDir = filepath.Join(libRoot, "lib")
	}

	host, err := stddocserve.NewHost(stddocserve.Config{
		StateRoot: opts.StateDir,
		LibDir:    libDir,
		BindAll:   opts.BindAll,
	})
	if err != nil {
		return err
	}

	startPort := opts.Port
	if startPort == 0 {
		startPort = stddocserve.DefaultPort
	}
	ln, chosenPort, err := host.Listen(startPort, 50, false)
	if err != nil {
		return err
	}

	url := fmt.Sprintf("http://127.0.0.1:%d", chosenPort)
	disc := hostDiscovery{
		SchemaVersion: 1,
		URL:           url,
		PID:           os.Getpid(),
		Port:          chosenPort,
		StateDir:      host.StateRoot(),
		StartedAt:     time.Now().UTC().Format(time.RFC3339),
	}
	if err := writeDiscoveryFile(daemonDiscoveryPath(), disc); err != nil {
		_ = ln.Close()
		return fmt.Errorf("write daemon discovery: %w", err)
	}
	defer removeDiscoveryFileIfOwned(daemonDiscoveryPath(), os.Getpid())

	srv := newDaemonHTTPServer(host.Handler())
	sigCh := make(chan os.Signal, 1)
	notifyShutdownSignals(sigCh)
	go func() {
		<-sigCh
		_ = srv.Close()
		_ = ln.Close()
	}()

	fmt.Printf("[stddoc-daemon] listening on %s (hub: %s/, state: %s)\n", ln.Addr(), url, host.StateRoot())
	err = srv.Serve(ln)
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func cmdDaemonStatus(args []string) error {
	for _, a := range args {
		if err := rejectUnknownFlag(a); err != nil {
			return err
		}
		return fmt.Errorf("unexpected argument %q for stddoc daemon status", a)
	}
	d, err := readDiscoveryFile(daemonDiscoveryPath())
	if err != nil {
		return fmt.Errorf("stddoc daemon is not running (no %s)", daemonDiscoveryPath())
	}
	mounts, ok := checkHostHealth(d.URL)
	if !ok {
		return fmt.Errorf("stddoc daemon at %s (pid %d) is not responding", d.URL, d.PID)
	}
	fmt.Printf("stddoc daemon: running\n  url:       %s\n  pid:       %d\n  port:      %d\n  mounts:    %d\n  state_dir: %s\n",
		d.URL, d.PID, d.Port, mounts, d.StateDir)
	return nil
}

func cmdDaemonStop(args []string) error {
	for _, a := range args {
		if err := rejectUnknownFlag(a); err != nil {
			return err
		}
		return fmt.Errorf("unexpected argument %q for stddoc daemon stop", a)
	}
	path := daemonDiscoveryPath()
	d, err := readDiscoveryFile(path)
	if err != nil {
		fmt.Println("stddoc daemon is not running.")
		return nil
	}
	if _, ok := checkHostHealth(d.URL); !ok {
		_ = os.Remove(path)
		fmt.Printf("Cleaned up stale daemon.json (daemon at %s, pid %d is not responding).\n", d.URL, d.PID)
		return nil
	}
	if !isPIDAlive(d.PID) {
		_ = os.Remove(path)
		fmt.Printf("Cleaned up stale daemon.json (pid %d was not running).\n", d.PID)
		return nil
	}
	proc, err := os.FindProcess(d.PID)
	if err != nil {
		return err
	}
	if err := signalDaemonStop(proc); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return fmt.Errorf("signal pid %d: %w", d.PID, err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !isPIDAlive(d.PID) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !isPIDAlive(d.PID) {
		_ = os.Remove(path)
		fmt.Printf("Stopped stddoc daemon (pid %d).\n", d.PID)
		return nil
	}
	return fmt.Errorf("stddoc daemon (pid %d) did not exit after SIGTERM", d.PID)
}

func cmdUnmount(args []string) error {
	rest := []string{}
	endOfFlags := false
	for _, a := range args {
		if !endOfFlags {
			if a == "--" {
				endOfFlags = true
				continue
			}
			if err := rejectUnknownFlag(a); err != nil {
				return err
			}
		}
		rest = append(rest, a)
	}
	if len(rest) < 1 || strings.TrimSpace(rest[0]) == "" {
		return fmt.Errorf("usage: stddoc unmount <slug>")
	}
	if len(rest) > 1 {
		return fmt.Errorf("unexpected argument %q for stddoc unmount", rest[1])
	}
	slug := strings.TrimSpace(rest[0])
	baseURL, source, ok := discoverLiveHost()
	if !ok {
		return fmt.Errorf("no live stddoc host found (checked %s, cf-serve.json, daemon.json)", hostURLEnv)
	}
	if err := unmountOnHost(baseURL, slug); err != nil {
		return err
	}
	fmt.Printf("Unmounted %q from %s (%s)\n", slug, baseURL, source)
	return nil
}

// --- HTTP Control API clients ---

func mountOnHost(baseURL string, opts stddocserve.MountOptions) (*stddocserve.Mount, error) {
	body, err := json.Marshal(opts)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(baseURL, "/")+"/api/v1/mounts", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for _, hdr := range [][2]string{
		{"CF_CITIZEN_NAME", "X-Cf-Citizen"},
		{"CF_HOST_ID", "X-Cf-Host"},
		{"CF_USER_ID", "X-Cf-User"},
	} {
		if v := strings.TrimSpace(os.Getenv(hdr[0])); v != "" {
			req.Header.Set(hdr[1], v)
		}
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out struct {
		OK    bool               `json:"ok"`
		Error string             `json:"error"`
		Mount *stddocserve.Mount `json:"mount"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("mount response decode (status %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK || !out.OK || out.Mount == nil {
		if out.Error != "" {
			return nil, fmt.Errorf("mount failed: %s", out.Error)
		}
		return nil, fmt.Errorf("mount failed with HTTP %d", resp.StatusCode)
	}
	return out.Mount, nil
}

func unmountOnHost(baseURL, slug string) error {
	req, err := http.NewRequest(http.MethodDelete, strings.TrimRight(baseURL, "/")+"/api/v1/mounts/"+slug, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("unmount %q failed (HTTP %d): %s", slug, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}

func listMountsOnHost(baseURL string) ([]stddocserve.Mount, error) {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(strings.TrimRight(baseURL, "/") + "/api/v1/mounts")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("list mounts HTTP %d", resp.StatusCode)
	}
	var out struct {
		OK     bool                `json:"ok"`
		Mounts []stddocserve.Mount `json:"mounts"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out.Mounts, nil
}

func statusOnHost(baseURL, slug string) (*stddocserve.MountStatus, error) {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(strings.TrimRight(baseURL, "/") + "/api/v1/status/" + slug)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status HTTP %d", resp.StatusCode)
	}
	var st stddocserve.MountStatus
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		return nil, err
	}
	return &st, nil
}
