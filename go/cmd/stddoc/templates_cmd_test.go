package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func captureStdout(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	runErr := fn()
	w.Close()
	os.Stdout = old
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(r)
	return buf.String(), runErr
}

func TestTemplatesCmd(t *testing.T) {
	root := repoRootForTest(t)
	libRoot := filepath.Join(root, "go", "stddoc-lib")
	t.Setenv("STDDOC_LIB", libRoot)

	// Default list
	out, err := captureStdout(t, func() error { return run([]string{"templates"}) })
	if err != nil {
		t.Fatalf("stddoc templates: %v", err)
	}
	for _, name := range []string{"left-nav", "no-nav", "top-nav", "hero", "reference", "pager", "tabbed", "atlas", "dashboard", "split", "guide", "pager-tabbed", "pager-split", "pager-atlas"} {
		if !strings.Contains(out, name) {
			t.Errorf("stddoc templates missing %q", name)
		}
	}

	// --count
	cntOut, err := captureStdout(t, func() error { return run([]string{"templates", "--count"}) })
	if err != nil {
		t.Fatalf("stddoc templates --count: %v", err)
	}
	var cnt struct {
		LayoutTemplates int      `json:"layout_templates"`
		Names           []string `json:"names"`
	}
	if err := json.Unmarshal([]byte(cntOut), &cnt); err != nil {
		t.Fatalf("unmarshal --count output: %v\n%s", err, cntOut)
	}
	if cnt.LayoutTemplates != 14 || len(cnt.Names) != 14 {
		t.Fatalf("expected 14 layout templates, got %+v", cnt)
	}

	// --json
	jsonOut, err := captureStdout(t, func() error { return run([]string{"templates", "--json"}) })
	if err != nil {
		t.Fatalf("stddoc templates --json: %v", err)
	}
	var items []map[string]any
	if err := json.Unmarshal([]byte(jsonOut), &items); err != nil {
		t.Fatalf("unmarshal --json output: %v", err)
	}
	if len(items) != 14 {
		t.Fatalf("expected 14 items in --json output, got %d", len(items))
	}
}

func TestPublishLayoutFlagAndEnv(t *testing.T) {
	root := repoRootForTest(t)
	libRoot := filepath.Join(root, "go", "stddoc-lib")
	t.Setenv("STDDOC_LIB", libRoot)

	tmp := t.TempDir()
	srcPath := filepath.Join(tmp, "source.json")
	src := `{"title":"CLI Layout Test","nodes":[{"slug":"one","title":"One","blocks":[{"type":"prose","text":"Hello CLI."}]}]}`
	if err := os.WriteFile(srcPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. --layout guide flag override
	outDir1 := filepath.Join(tmp, "out1")
	if err := run([]string{"publish", srcPath, outDir1, "--layout", "guide"}); err != nil {
		t.Fatalf("publish --layout guide: %v", err)
	}
	b1, err := os.ReadFile(filepath.Join(outDir1, "one.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b1), "guide-shell") || !strings.Contains(string(b1), "guide-hero") {
		t.Errorf("publish --layout guide did not render guide layout")
	}

	// 2. STDDOC_LAYOUT env override
	t.Setenv("STDDOC_LAYOUT", "split")
	outDir2 := filepath.Join(tmp, "out2")
	if err := run([]string{"publish", srcPath, outDir2}); err != nil {
		t.Fatalf("publish STDDOC_LAYOUT=split: %v", err)
	}
	b2, err := os.ReadFile(filepath.Join(outDir2, "one.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b2), "split-shell") {
		t.Errorf("STDDOC_LAYOUT=split did not render split layout")
	}

	// 3. Unknown --layout must fail lint loudly
	outDir3 := filepath.Join(tmp, "out3")
	if err := run([]string{"publish", srcPath, outDir3, "--layout", "does-not-exist"}); err == nil {
		t.Fatalf("expected publish --layout does-not-exist to fail lint loudly")
	}
}
