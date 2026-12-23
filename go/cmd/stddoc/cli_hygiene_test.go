package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"stddoc/pkg/stddocserve"
)

func setupIsolatedHost(t *testing.T, libRoot string) (*stddocserve.Host, *httptest.Server) {
	t.Helper()
	host, err := stddocserve.NewHost(stddocserve.Config{
		StateRoot: t.TempDir(),
		LibDir:    filepath.Join(libRoot, "lib"),
	})
	if err != nil {
		t.Fatalf("NewHost: %v", err)
	}
	ts := httptest.NewServer(host.Handler())
	t.Cleanup(ts.Close)
	t.Setenv("STDDOC_CONFIG_DIR", t.TempDir())
	t.Setenv("STDDOC_HOST_URL", ts.URL)
	t.Setenv("STDDOC_LIB", libRoot)
	return host, ts
}

// B1: `stddoc graduate` supports mounted slugs and mounted dirs (whose feedback
// lives in <StateDir>/feedback/) as well as local dirs containing feedback/.
func TestB1_GraduateMountedSlugAndDir(t *testing.T) {
	libRoot := filepath.Join(repoRootForTest(t), "go", "stddoc-lib")
	host, ts := setupIsolatedHost(t, libRoot)

	// 1. Mounted doc without local <dir>/feedback/ — graduate by slug.
	docDir1 := makeSampleHTMLDir(t, "grad-by-slug")
	m1, err := host.Mount(stddocserve.MountOptions{Dir: docDir1, Slug: "grad-slug"})
	if err != nil {
		t.Fatalf("mount 1: %v", err)
	}
	if _, err := os.Stat(filepath.Join(docDir1, "feedback")); !os.IsNotExist(err) {
		t.Fatalf("expected no local feedback/ under %s in overlay mode", docDir1)
	}
	fb := `{"page_url":"index.html","comments":[{"id":"g1","comment":"please fix","quote":"grad-by-slug"}]}`
	resp, err := http.Post(ts.URL+"/d/grad-slug/feedback", "application/json", strings.NewReader(fb))
	if err != nil {
		t.Fatalf("post feedback: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("post feedback status=%d", resp.StatusCode)
	}

	out, err := captureStdout(t, func() error {
		return run([]string{"graduate", "grad-slug", "--version", "v1"})
	})
	if err != nil {
		t.Fatalf("graduate by slug failed: %v\nout=%s", err, out)
	}
	if !strings.Contains(out, "shed 1 comment(s)") {
		t.Fatalf("expected shed 1 comment(s) in output, got:\n%s", out)
	}
	archInbox := filepath.Join(m1.StateDir, "feedback", "archive", "v1", "inbox.jsonl")
	archData, err := os.ReadFile(archInbox)
	if err != nil || !strings.Contains(string(archData), `"id":"g1"`) {
		t.Fatalf("expected archived comment in %s, err=%v data=%q", archInbox, err, string(archData))
	}
	liveInbox, err := os.ReadFile(filepath.Join(m1.StateDir, "feedback", "inbox.jsonl"))
	if err != nil || len(liveInbox) != 0 {
		t.Fatalf("expected live inbox reset after graduate, err=%v len=%d", err, len(liveInbox))
	}

	// 2. Mounted doc without local <dir>/feedback/ — graduate by directory path.
	docDir2 := makeSampleHTMLDir(t, "grad-by-dir")
	m2, err := host.Mount(stddocserve.MountOptions{Dir: docDir2, Slug: "grad-dir-slug"})
	if err != nil {
		t.Fatalf("mount 2: %v", err)
	}
	resp2, err := http.Post(ts.URL+"/d/grad-dir-slug/feedback", "application/json", strings.NewReader(fb))
	if err != nil {
		t.Fatalf("post feedback 2: %v", err)
	}
	resp2.Body.Close()

	out2, err := captureStdout(t, func() error {
		return run([]string{"graduate", docDir2, "--version", "v2"})
	})
	if err != nil {
		t.Fatalf("graduate by mounted dir failed: %v\nout=%s", err, out2)
	}
	if _, err := os.Stat(filepath.Join(m2.StateDir, "feedback", "archive", "v2", "inbox.jsonl")); err != nil {
		t.Fatalf("expected archived v2 in %s: %v", m2.StateDir, err)
	}

	// 3. Direct local directory containing feedback/ still works standalone.
	localDir := makeSampleHTMLDir(t, "grad-local")
	if err := os.MkdirAll(filepath.Join(localDir, "feedback"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(localDir, "feedback", "inbox.jsonl"), []byte(fb+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out3, err := captureStdout(t, func() error {
		return run([]string{"graduate", localDir, "--version", "v-local"})
	})
	if err != nil {
		t.Fatalf("graduate local dir failed: %v\nout=%s", err, out3)
	}
	if _, err := os.Stat(filepath.Join(localDir, "feedback", "archive", "v-local", "inbox.jsonl")); err != nil {
		t.Fatalf("expected local archive v-local: %v", err)
	}

	// 4. Nonexistent slug/dir fails cleanly non-zero.
	if err := run([]string{"graduate", "no-such-slug-or-dir", "--version", "v9"}); err == nil {
		t.Fatal("expected graduate on nonexistent slug/dir to fail")
	}
}

// B18: Every subcommand rejects unknown flags cleanly with an "unknown flag" error
// instead of silently swallowing them, while respecting `--` end-of-flags.
func TestB18_ZeroSilentFlagSwallowing_AllSubcommands(t *testing.T) {
	libRoot := filepath.Join(repoRootForTest(t), "go", "stddoc-lib")
	_, _ = setupIsolatedHost(t, libRoot)

	tmp := t.TempDir()
	srcPath := filepath.Join(tmp, "source.json")
	src := `{"title":"Hygiene Test","nodes":[{"slug":"n1","title":"Node 1","blocks":[{"type":"prose","text":"Hello."}]}]}`
	if err := os.WriteFile(srcPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	pubDir := filepath.Join(tmp, "pub")
	if err := run([]string{"publish", srcPath, pubDir}); err != nil {
		t.Fatalf("publish fixture: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(pubDir, "feedback"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(pubDir, "feedback", "inbox.jsonl"), []byte(""), 0o644)
	_ = os.WriteFile(filepath.Join(pubDir, "feedback", "history.json"), []byte("[]"), 0o644)

	const badFlag = "--definitely-unknown-flag-xyz"

	cases := []struct {
		name string
		args []string
	}{
		{"help", []string{"help", badFlag}},
		{"--help", []string{"--help", badFlag}},
		{"-h", []string{"-h", badFlag}},
		{"version", []string{"version", badFlag}},
		{"--version", []string{"--version", badFlag}},
		{"-v", []string{"-v", badFlag}},
		{"publish", []string{"publish", srcPath, filepath.Join(tmp, "pub2"), badFlag}},
		{"lint", []string{"lint", srcPath, badFlag}},
		{"freeze", []string{"freeze", pubDir, badFlag}},
		{"serve", []string{"serve", pubDir, "--slug", "b18-test", badFlag}},
		{"daemon-top", []string{"daemon", badFlag}},
		{"daemon-start", []string{"daemon", "start", badFlag}},
		{"daemon-status", []string{"daemon", "status", badFlag}},
		{"daemon-stop", []string{"daemon", "stop", badFlag}},
		{"unmount", []string{"unmount", "b18-nonexistent", badFlag}},
		{"inject", []string{"inject", pubDir, badFlag}},
		{"ls", []string{"ls", badFlag}},
		{"status", []string{"status", pubDir, badFlag}},
		{"roll", []string{"roll", srcPath, "--no-commit", badFlag}},
		{"graduate", []string{"graduate", pubDir, "--version", "v-b18", badFlag}},
		{"primitives", []string{"primitives", badFlag}},
		{"templates", []string{"templates", badFlag}},
		{"bundle-codraw", []string{"bundle-codraw", badFlag}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := captureStdout(t, func() error { return run(tc.args) })
			if err == nil {
				t.Fatalf("subcommand %v silently swallowed %s (err == nil)", tc.args, badFlag)
			}
			msg := strings.ToLower(err.Error())
			if !strings.Contains(msg, "unknown") && !strings.Contains(msg, "unrecognized") && !strings.Contains(msg, "invalid flag") && !strings.Contains(msg, "unexpected") {
				t.Fatalf("subcommand %v error %q does not identify unknown flag", tc.args, err.Error())
			}
		})
	}

	// Verify `version`, `--version`, `-v` and `help`, `--help`, `-h` work cleanly.
	for _, flag := range []string{"version", "--version", "-v"} {
		out, err := captureStdout(t, func() error { return run([]string{flag}) })
		if err != nil || !strings.HasPrefix(out, "stddoc ") {
			t.Fatalf("%s failed: err=%v out=%q", flag, err, out)
		}
	}
	for _, flag := range []string{"help", "--help", "-h"} {
		out, err := captureStdout(t, func() error { return run([]string{flag}) })
		if err != nil || !strings.Contains(out, "Usage:") || !strings.Contains(out, "serve ") {
			t.Fatalf("%s failed: err=%v out=%q", flag, err, out)
		}
	}

	// Verify `--` end-of-flags lets dash-prefixed positional args pass through flag rejection.
	err := run([]string{"status", "--", "-not-a-flag"})
	if err == nil || strings.Contains(err.Error(), "unknown flag") {
		t.Fatalf("expected `--` to stop flag parsing, got err=%v", err)
	}
}

// B19: `stddoc serve` refuses host-level flags when attaching to an already-running
// live host instead of silently ignoring them.
func TestB19_ServeLiveHostFlagHonesty(t *testing.T) {
	libRoot := filepath.Join(repoRootForTest(t), "go", "stddoc-lib")
	_, _ = setupIsolatedHost(t, libRoot)
	docDir := makeSampleHTMLDir(t, "b19-doc")

	hostFlagCases := []struct {
		flag string
		args []string
	}{
		{"--port", []string{"serve", docDir, "--port", "34999"}},
		{"--bind-all", []string{"serve", docDir, "--bind-all"}},
		{"--strict-port", []string{"serve", docDir, "--strict-port"}},
		{"--port-scan", []string{"serve", docDir, "--port-scan", "10"}},
		{"--idle-timeout", []string{"serve", docDir, "--idle-timeout", "30"}},
		{"--exit-with-parent", []string{"serve", docDir, "--exit-with-parent"}},
		{"--state-dir", []string{"serve", docDir, "--state-dir", t.TempDir()}},
	}

	for _, tc := range hostFlagCases {
		t.Run(tc.flag, func(t *testing.T) {
			err := run(tc.args)
			if err == nil {
				t.Fatalf("serve with %s against live host silently succeeded", tc.flag)
			}
			if !strings.Contains(err.Error(), tc.flag) {
				t.Errorf("error %q should name conflicting flag %s", err.Error(), tc.flag)
			}
			if !strings.Contains(err.Error(), "--standalone") {
				t.Errorf("error %q should mention --standalone", err.Error())
			}
		})
	}

	// Attaching WITHOUT conflicting host-level flags succeeds cleanly.
	out, err := captureStdout(t, func() error {
		return run([]string{"serve", docDir, "--slug", "b19-ok"})
	})
	if err != nil {
		t.Fatalf("serve attach without host flags failed: %v\nout=%s", err, out)
	}
}

// B20: `stddoc status <nonexistent>` exits non-zero when neither a live host mount
// nor an existing local directory matches, while an existing dir with 0 comments exits 0.
func TestB20_StatusNonexistentExitsNonZero(t *testing.T) {
	libRoot := filepath.Join(repoRootForTest(t), "go", "stddoc-lib")

	// Case 1: Live host running, target missing on host AND missing on disk -> error.
	_, _ = setupIsolatedHost(t, libRoot)
	if err := run([]string{"status", "definitely-nonexistent-slug"}); err == nil {
		t.Fatal("expected status on nonexistent slug with live host to fail non-zero")
	}

	// Case 2: No live host running, target missing on disk -> error.
	t.Setenv("STDDOC_HOST_URL", "")
	t.Setenv("STDDOC_CONFIG_DIR", t.TempDir())
	missingPath := filepath.Join(t.TempDir(), "does-not-exist")
	if err := run([]string{"status", missingPath}); err == nil {
		t.Fatal("expected status on missing local dir with no host to fail non-zero")
	}

	// Case 3: Valid existing directory with 0 comments -> exits 0 cleanly.
	validDir := makeSampleHTMLDir(t, "empty-comments-dir")
	out, err := captureStdout(t, func() error {
		return run([]string{"status", validDir})
	})
	if err != nil {
		t.Fatalf("expected status on valid empty dir to succeed, got err=%v", err)
	}
	if !strings.Contains(out, "No comments") {
		t.Fatalf("expected 'No comments' output for valid empty dir, got %q", out)
	}
}
