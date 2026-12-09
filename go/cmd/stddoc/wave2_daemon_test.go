package main

import (
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"stddoc/pkg/stddocserve"
)

func TestWave2_BUG6_DaemonHTTPServerSlowlorisTimeout(t *testing.T) {
	t.Parallel()

	srv := newDaemonHTTPServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	if srv.ReadHeaderTimeout != 5*time.Second || srv.WriteTimeout != 0 {
		t.Fatalf("daemon http.Server timeouts mismatch: ReadHeaderTimeout=%v WriteTimeout=%v", srv.ReadHeaderTimeout, srv.WriteTimeout)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	conn, err := net.DialTimeout("tcp", ln.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("GET /health HTTP/1.1\r\nHost: localhost\r\n")); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(7 * time.Second))
	buf := make([]byte, 64)
	_, readErr := conn.Read(buf)
	if readErr == nil {
		t.Fatalf("expected Slowloris connection to be closed by daemon ReadHeaderTimeout")
	}
	if ne, ok := readErr.(net.Error); ok && ne.Timeout() {
		t.Fatalf("Slowloris connection hit client 7s deadline instead of 5s ReadHeaderTimeout: %v", readErr)
	}
}

func TestWave2_BUG12_DiscoverySymlinkRefusedAndRecycledPIDSafeStop(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv(configDirEnv, cfgDir)

	realFile := filepath.Join(t.TempDir(), "real.json")
	if err := writeDiscoveryFile(realFile, hostDiscovery{SchemaVersion: 1, URL: "http://127.0.0.1:39999", PID: 12345}); err != nil {
		t.Fatal(err)
	}
	// Positive control: regular discovery file reads cleanly.
	if d, err := readDiscoveryFile(realFile); err != nil || d.PID != 12345 {
		t.Fatalf("readDiscoveryFile positive control failed: d=%+v err=%v", d, err)
	}

	// Symlink discovery file must be refused.
	symPath := filepath.Join(cfgDir, "sym.json")
	if err := os.Symlink(realFile, symPath); err == nil {
		if _, err := readDiscoveryFile(symPath); err == nil {
			t.Fatalf("readDiscoveryFile accepted symlink %s", symPath)
		}
	}

	// Recycled PID safety: cmdDaemonStop must NOT kill an unrelated alive PID when d.URL is unhealthy.
	sleepCmd := exec.Command("sleep", "30")
	if err := sleepCmd.Start(); err != nil {
		t.Skipf("cannot start sleep subprocess: %v", err)
	}
	unrelatedPID := sleepCmd.Process.Pid
	defer func() {
		_ = sleepCmd.Process.Kill()
		_, _ = sleepCmd.Process.Wait()
	}()

	// Closed listener URL -> unhealthy.
	closedLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadURL := "http://" + closedLn.Addr().String()
	_ = closedLn.Close()

	// Also verify an unrelated HTTP server (non-stddoc /health) does NOT pass checkHostHealth.
	nonDaemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer nonDaemon.Close()

	for _, badURL := range []string{deadURL, nonDaemon.URL} {
		discPath := daemonDiscoveryPath()
		if err := writeDiscoveryFile(discPath, hostDiscovery{
			SchemaVersion: 1,
			URL:           badURL,
			PID:           unrelatedPID,
			Port:          39999,
		}); err != nil {
			t.Fatal(err)
		}
		if err := cmdDaemonStop(nil); err != nil {
			t.Fatalf("cmdDaemonStop(%s) failed: %v", badURL, err)
		}
		if !isPIDAlive(unrelatedPID) {
			t.Fatalf("cmdDaemonStop killed unrelated recycled PID %d when URL %s was not a healthy stddoc daemon!", unrelatedPID, badURL)
		}
		if _, err := os.Stat(discPath); !os.IsNotExist(err) {
			t.Fatalf("expected stale daemon.json to be cleaned up")
		}
	}
}

func TestWave2_BUG12_ConcurrentAutoStartSpawnsSingleDaemon(t *testing.T) {
	bin, libRoot := buildTestStddocBin(t)
	cfgDir := t.TempDir()

	t.Cleanup(func() {
		stopCmd := exec.Command(bin, "daemon", "stop")
		stopCmd.Env = append(os.Environ(), "STDDOC_CONFIG_DIR="+cfgDir, "STDDOC_HOST_URL=")
		_ = stopCmd.Run()
	})

	const callers = 4
	dirs := make([]string, callers)
	for i := 0; i < callers; i++ {
		dirs[i] = makeSampleHTMLDir(t, "concurrent-"+strconv.Itoa(i))
	}

	var wg sync.WaitGroup
	errs := make(chan error, callers)
	for i := 0; i < callers; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			args := []string{"serve", dirs[i], "--slug", "conc-" + strconv.Itoa(i)}
			cmd := exec.Command(bin, args...)
			cmd.Env = append(os.Environ(),
				"STDDOC_CONFIG_DIR="+cfgDir,
				"STDDOC_LIB="+libRoot,
				"STDDOC_HOST_URL=",
			)
			out, err := cmd.CombinedOutput()
			if err != nil {
				errs <- &execErr{idx: i, err: err, out: string(out)}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}

	d, err := readDiscoveryFile(filepath.Join(cfgDir, "daemon.json"))
	if err != nil {
		t.Fatalf("readDiscoveryFile after concurrent serve: %v", err)
	}
	mounts, ok := checkHostHealth(d.URL)
	if !ok {
		t.Fatalf("daemon not healthy at %s", d.URL)
	}
	if mounts != callers {
		t.Fatalf("expected all %d concurrent docs mounted on ONE daemon, got mounts=%d (duplicate daemon spawned?)", callers, mounts)
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "daemon.start.lock")); !os.IsNotExist(err) {
		t.Fatalf("daemon.start.lock was left behind")
	}
}

type execErr struct {
	idx int
	err error
	out string
}

func (e *execErr) Error() string {
	return "caller " + strconv.Itoa(e.idx) + ": " + e.err.Error() + "\n" + e.out
}

func TestWave2_BUG14_CLIListUTF8RuneTruncation(t *testing.T) {
	emojiNote := "1234567890123456🚀🔥✨" // 16 ASCII + 3 multi-byte emojis = 19 runes (> 18)
	var buf bytes.Buffer
	renderHostMounts(&buf, "http://127.0.0.1:33333", "daemon", []stddocserve.Mount{
		{
			Slug:        "emoji-doc",
			Dir:         "/tmp/emoji-doc",
			Note:        emojiNote,
			Pages:       1,
			UnreadCount: 0,
		},
	})
	out := buf.String()
	if !utf8.ValidString(out) {
		t.Fatalf("renderHostMounts produced invalid UTF-8: %q", out)
	}
	if !strings.Contains(out, "1234567890123456🚀…") {
		t.Fatalf("expected rune-safe truncation at 17 runes + ellipsis, got:\n%s", out)
	}
}
