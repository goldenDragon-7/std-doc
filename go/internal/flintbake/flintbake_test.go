package flintbake

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setupBakeDir(t *testing.T) (libRoot, scriptPath string) {
	t.Helper()
	libRoot = t.TempDir()
	bakeDir := filepath.Join(libRoot, "flint", "bake")
	if err := os.MkdirAll(bakeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	scriptPath = filepath.Join(bakeDir, "render.mjs")
	if err := os.WriteFile(scriptPath, []byte("// fake script\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return libRoot, scriptPath
}

func installFakeNode(t *testing.T, body string) {
	t.Helper()
	binDir := t.TempDir()
	nodePath := filepath.Join(binDir, "node")
	if err := os.WriteFile(nodePath, []byte("#!/bin/sh\nset -e\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	basePath := os.Getenv("PATH")
	if basePath == "" {
		basePath = "/bin:/usr/bin"
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+basePath)
}

func TestRenderer_MissingScriptError(t *testing.T) {
	fn := Renderer(t.TempDir())
	_, err := fn([]byte(`{}`))
	if err == nil {
		t.Fatal("expected error when render.mjs is missing")
	}
	if !strings.Contains(err.Error(), "render.mjs not found") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestRenderer_MissingNodeError(t *testing.T) {
	libRoot, _ := setupBakeDir(t)
	t.Setenv("PATH", t.TempDir()) // empty PATH -> node absent
	fn := Renderer(libRoot)
	_, err := fn([]byte(`{}`))
	if err == nil {
		t.Fatal("expected error when node is missing from PATH")
	}
	if !strings.Contains(err.Error(), "Node.js on PATH") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestRenderer_NonZeroExitAndInvalidOutput(t *testing.T) {
	libRoot, _ := setupBakeDir(t)

	// 1. Non-zero exit surfaces stderr.
	installFakeNode(t, `echo "bad chart spec" >&2; exit 2`)
	fn := Renderer(libRoot)
	_, err := fn([]byte(`{"bad":true}`))
	if err == nil {
		t.Fatal("expected error on non-zero exit")
	}
	if !strings.Contains(err.Error(), "flint bake failed") || !strings.Contains(err.Error(), "bad chart spec") {
		t.Errorf("expected stderr in error, got: %v", err)
	}

	// 2. Zero exit with non-SVG stdout fails loudly.
	installFakeNode(t, `echo "not-an-svg"`)
	_, err = fn([]byte(`{}`))
	if err == nil || !strings.Contains(err.Error(), "produced no SVG") {
		t.Errorf("expected 'produced no SVG' error, got: %v", err)
	}

	// 3. Positive control: valid SVG output passes and receives stdin.
	installFakeNode(t, `cat >/dev/null; printf '  <svg xmlns="http://www.w3.org/2000/svg"><rect/></svg>  '`)
	svg, err := fn([]byte(`{"data":[1,2]}`))
	if err != nil {
		t.Fatalf("positive control failed: %v", err)
	}
	if svg != `<svg xmlns="http://www.w3.org/2000/svg"><rect/></svg>` {
		t.Errorf("svg = %q", svg)
	}
}

func TestRenderer_Timeout(t *testing.T) {
	libRoot, _ := setupBakeDir(t)
	installFakeNode(t, `sleep 2`)
	orig := bakeTimeout
	bakeTimeout = 60 * time.Millisecond
	defer func() { bakeTimeout = orig }()

	fn := Renderer(libRoot)
	_, err := fn([]byte(`{}`))
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected timeout error, got: %v", err)
	}
}

func TestAvailableAndUnavailable(t *testing.T) {
	emptyRoot := t.TempDir()
	if Available(emptyRoot) {
		t.Fatal("Available must be false when render.mjs is absent")
	}
	if msg := Unavailable(emptyRoot); !strings.Contains(msg, "script not found") {
		t.Errorf("Unavailable = %q", msg)
	}

	libRoot, _ := setupBakeDir(t)
	t.Setenv("PATH", t.TempDir())
	if msg := Unavailable(libRoot); !strings.Contains(msg, "node is not on PATH") {
		t.Errorf("Unavailable without node = %q", msg)
	}

	installFakeNode(t, `exit 0`)
	if msg := Unavailable(libRoot); !strings.Contains(msg, "npm install") {
		t.Errorf("Unavailable without node_modules = %q", msg)
	}

	if err := os.MkdirAll(filepath.Join(libRoot, "flint", "bake", "node_modules", "vega-lite"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !Available(libRoot) || Unavailable(libRoot) != "" {
		t.Errorf("expected Available=true when script, node, and vega-lite exist; Unavailable=%q", Unavailable(libRoot))
	}
}
