package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"stddoc/pkg/stddocserve"
)

func buildTestStddocBin(t *testing.T) (binPath, libRoot string) {
	t.Helper()
	binPath = filepath.Join(t.TempDir(), "stddoc")
	cmd := exec.Command("go", "build", "-o", binPath, ".")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build stddoc: %v\n%s", err, string(out))
	}
	absLib, err := filepath.Abs(filepath.Join("..", "..", "stddoc-lib"))
	if err != nil {
		t.Fatal(err)
	}
	return binPath, absLib
}

func makeSampleHTMLDir(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	html := fmt.Sprintf("<!doctype html><html><head><title>%s</title></head><body><h1>%s</h1></body></html>", name, name)
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(html), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSingleHostDaemonThreeDocsOneProcess(t *testing.T) {
	bin, libRoot := buildTestStddocBin(t)
	cfgDir := t.TempDir()

	runCLI := func(args ...string) (string, error) {
		cmd := exec.Command(bin, args...)
		cmd.Env = append(os.Environ(),
			"STDDOC_CONFIG_DIR="+cfgDir,
			"STDDOC_LIB="+libRoot,
			"STDDOC_HOST_URL=",
		)
		b, err := cmd.CombinedOutput()
		return string(b), err
	}

	t.Cleanup(func() {
		_, _ = runCLI("daemon", "stop")
	})

	dir1 := makeSampleHTMLDir(t, "alpha-spec")
	dir2 := makeSampleHTMLDir(t, "beta-design")
	dir3 := makeSampleHTMLDir(t, "gamma-notes")

	// 1st serve auto-starts the single user daemon on an isolated port in high range.
	out1, err := runCLI("serve", dir1, "--port", "34500", "--note", "first")
	if err != nil {
		t.Fatalf("serve 1 failed: %v\n%s", err, out1)
	}
	d1, err := readDiscoveryFile(filepath.Join(cfgDir, "daemon.json"))
	if err != nil {
		t.Fatalf("daemon.json missing after 1st serve: %v", err)
	}
	pid1 := d1.PID

	// 2nd and 3rd serve reuse the EXACT same daemon process (0 new processes).
	out2, err := runCLI("serve", dir2, "--note", "second")
	if err != nil {
		t.Fatalf("serve 2 failed: %v\n%s", err, out2)
	}
	out3, err := runCLI("serve", dir3, "--note", "third")
	if err != nil {
		t.Fatalf("serve 3 failed: %v\n%s", err, out3)
	}
	d3, err := readDiscoveryFile(filepath.Join(cfgDir, "daemon.json"))
	if err != nil {
		t.Fatalf("daemon.json missing after 3rd serve: %v", err)
	}
	if d3.PID != pid1 {
		t.Fatalf("expected 1 daemon PID (%d), got %d", pid1, d3.PID)
	}

	// Verify HTTP 200 for all 3 mounted docs and feedback round-trip.
	for _, slug := range []string{"alpha-spec", "beta-design", "gamma-notes"} {
		resp, err := http.Get(d1.URL + "/d/" + slug + "/")
		if err != nil {
			t.Fatalf("GET %s: %v", slug, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("GET %s status=%d", slug, resp.StatusCode)
		}
		if !strings.Contains(string(body), slug) {
			t.Errorf("GET %s body missing slug", slug)
		}
	}

	// Post feedback to beta-design.
	fb := `{"page_url":"index.html","comments":[{"id":"cli-c1","comment":"great work","quote":"beta"}]}`
	fbResp, err := http.Post(d1.URL+"/d/beta-design/feedback", "application/json", strings.NewReader(fb))
	if err != nil {
		t.Fatalf("POST feedback: %v", err)
	}
	fbResp.Body.Close()
	if fbResp.StatusCode != 200 {
		t.Fatalf("POST feedback status=%d", fbResp.StatusCode)
	}

	// Verify `stddoc ls` reports all 3 slugs.
	lsOut, err := runCLI("ls")
	if err != nil {
		t.Fatalf("stddoc ls failed: %v\n%s", err, lsOut)
	}
	for _, slug := range []string{"alpha-spec", "beta-design", "gamma-notes"} {
		if !strings.Contains(lsOut, slug) {
			t.Errorf("stddoc ls missing %q:\n%s", slug, lsOut)
		}
	}

	// Verify `stddoc status beta-design` shows the open comment.
	stOut, err := runCLI("status", "beta-design")
	if err != nil {
		t.Fatalf("stddoc status failed: %v\n%s", err, stOut)
	}
	if !strings.Contains(stOut, "1 open") || !strings.Contains(stOut, "cli-c1") {
		t.Fatalf("unexpected stddoc status output:\n%s", stOut)
	}

	// Verify `stddoc daemon status`, `stddoc unmount`, and `stddoc daemon stop`.
	dstOut, err := runCLI("daemon", "status")
	if err != nil || !strings.Contains(dstOut, "mounts:    3") {
		t.Fatalf("daemon status failed: err=%v out=\n%s", err, dstOut)
	}

	unOut, err := runCLI("unmount", "gamma-notes")
	if err != nil {
		t.Fatalf("unmount failed: %v\n%s", err, unOut)
	}
	lsAfter, _ := runCLI("ls")
	if strings.Contains(lsAfter, "gamma-notes") {
		t.Fatalf("gamma-notes still listed after unmount:\n%s", lsAfter)
	}

	stopOut, err := runCLI("daemon", "stop")
	if err != nil {
		t.Fatalf("daemon stop failed: %v\n%s", err, stopOut)
	}
	if isPIDAlive(pid1) {
		t.Fatalf("daemon pid %d still alive after daemon stop", pid1)
	}
}

func TestServeAutoDiscoversCFServeWithZeroDaemonSpawns(t *testing.T) {
	bin, libRoot := buildTestStddocBin(t)
	cfgDir := t.TempDir()

	// Spin up an in-process stddocserve.Host mounted at /stddoc (simulating cf-serve).
	host, err := stddocserve.NewHost(stddocserve.Config{
		StateRoot:  t.TempDir(),
		LibDir:     filepath.Join(libRoot, "lib"),
		BasePrefix: "/stddoc",
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/stddoc/", http.StripPrefix("/stddoc", host.Handler()))
	ts := httptest.NewServer(mux)
	defer ts.Close()

	// Write <cfgDir>/cf-serve.json pointing at our mock cf-serve /stddoc prefix.
	disc := hostDiscovery{
		SchemaVersion: 1,
		URL:           ts.URL + "/stddoc",
		PID:           os.Getpid(),
		BasePrefix:    "/stddoc",
	}
	if err := writeDiscoveryFile(filepath.Join(cfgDir, "cf-serve.json"), disc); err != nil {
		t.Fatal(err)
	}

	docDir := makeSampleHTMLDir(t, "cf-mounted-doc")
	cmd := exec.Command(bin, "serve", docDir, "--note", "via-cf-serve")
	cmd.Env = append(os.Environ(),
		"STDDOC_CONFIG_DIR="+cfgDir,
		"STDDOC_LIB="+libRoot,
		"STDDOC_HOST_URL=",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("stddoc serve via cf-serve failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "/stddoc/d/cf-mounted-doc/") {
		t.Fatalf("expected /stddoc/d/cf-mounted-doc/ in output:\n%s", string(out))
	}
	// Prove ZERO daemon was started.
	if _, err := os.Stat(filepath.Join(cfgDir, "daemon.json")); !os.IsNotExist(err) {
		t.Fatalf("daemon.json was unexpectedly created when cf-serve was live")
	}
	// Prove the doc is actually served through /stddoc/d/cf-mounted-doc/.
	resp, err := http.Get(ts.URL + "/stddoc/d/cf-mounted-doc/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET /stddoc/d/cf-mounted-doc/ status=%d", resp.StatusCode)
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func TestServeStandaloneLegacyCompat(t *testing.T) {
	bin, libRoot := buildTestStddocBin(t)
	cfgDir := t.TempDir()
	docDir := makeSampleHTMLDir(t, "legacy-standalone")

	cmd := exec.Command(bin, "serve", docDir, "--standalone", "--port", "34610", "--idle-timeout", "0")
	cmd.Env = append(os.Environ(),
		"STDDOC_CONFIG_DIR="+cfgDir,
		"STDDOC_LIB="+libRoot,
	)
	var buf syncBuffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Start(); err != nil {
		t.Fatalf("start standalone: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})

	deadline := time.Now().Add(4 * time.Second)
	var ok bool
	for time.Now().Before(deadline) {
		resp, err := http.Get("http://127.0.0.1:34610/info")
		if err == nil && resp.StatusCode == 200 {
			var info map[string]any
			_ = json.NewDecoder(resp.Body).Decode(&info)
			resp.Body.Close()
			if info["artifact_dir"] != nil {
				ok = true
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !ok {
		t.Fatalf("standalone server did not answer /info:\n%s", buf.String())
	}
	if !strings.Contains(buf.String(), "127.0.0.1:34610") {
		t.Fatalf("expected standalone startup log to report 127.0.0.1:34610 loopback bind, got:\n%s", buf.String())
	}
	// Prove standalone did NOT create daemon.json.
	if _, err := os.Stat(filepath.Join(cfgDir, "daemon.json")); !os.IsNotExist(err) {
		t.Fatalf("standalone mode should not create daemon.json")
	}
}

func TestCLI_HelpExitsZero(t *testing.T) {
	bin, libRoot := buildTestStddocBin(t)
	for _, arg := range []string{"help", "--help", "-h"} {
		cmd := exec.Command(bin, arg)
		cmd.Env = append(os.Environ(), "STDDOC_LIB="+libRoot)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("stddoc %s failed: %v\n%s", arg, err, string(out))
		}
		if !strings.Contains(string(out), "Usage:") || !strings.Contains(string(out), "--bind-all") {
			t.Fatalf("stddoc %s unexpected output:\n%s", arg, string(out))
		}
	}
}
