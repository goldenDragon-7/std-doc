package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func copyDirFiles(t *testing.T, src, dst string, skip string) {
	t.Helper()
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() == skip || e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, e.Name()), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func makeMinimalLib(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"templates.json":     `{"prose":["<p>",{"esc":"text"},"</p>"]}`,
		"page_atoms.json":    `{"text":[{"esc":"s"}]}`,
		"primitive_css.json": `{"prose":".prose{margin:0}"}`,
		"body.css":           `body{margin:0}`,
		"search.js":          `console.log("search");`,
		"nav_scroll.js":      `console.log("nav");`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "styles"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "styles", DefaultStyle+".css"), []byte("  :root{--bg:#000} \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoad_RealStddocLib(t *testing.T) {
	root := filepath.Join("..", "..", "stddoc-lib")
	lib, err := Load(root)
	if err != nil {
		t.Fatalf("Load(%q) failed: %v", root, err)
	}
	if lib.Root != root {
		t.Errorf("Root = %q, want %q", lib.Root, root)
	}
	if len(lib.TemplatesJSON) == 0 || len(lib.PageAtomsJSON) == 0 || len(lib.PrimitiveCSSJSON) == 0 {
		t.Error("required JSON blobs must be non-empty")
	}
	var tmpls map[string]any
	if err := json.Unmarshal(lib.TemplatesJSON, &tmpls); err != nil {
		t.Fatalf("templates.json invalid JSON: %v", err)
	}
	if len(tmpls) == 0 {
		t.Error("expected non-empty templates.json map")
	}
	if lib.BodyCSS == "" || lib.SearchJS == "" || lib.NavScrollJS == "" {
		t.Error("required CSS/JS assets must be non-empty")
	}
	if _, err := lib.Style(DefaultStyle); err != nil {
		t.Errorf("Style(%q) failed: %v", DefaultStyle, err)
	}
	if _, err := lib.Style("nonexistent-style-xyz"); err == nil || !strings.Contains(err.Error(), DefaultStyle) {
		t.Errorf("Style(nonexistent) must fail loudly naming available styles, got: %v", err)
	}
	if got := lib.Theme("nonexistent-theme-xyz"); got != "" {
		t.Errorf("absent Theme() must return empty string, got %q", got)
	}
	if names := lib.LayoutNames(); len(names) == 0 {
		t.Error("expected layouts in real stddoc-lib")
	}
}

func TestLoad_MissingDirError(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	if _, err := Load(missing); err == nil {
		t.Fatal("Load on missing dir must return an error")
	}
}

func TestLoad_MissingRequiredFiles(t *testing.T) {
	required := []string{
		"templates.json",
		"page_atoms.json",
		"primitive_css.json",
		"body.css",
		"search.js",
		"nav_scroll.js",
		"styles",
	}
	for _, omit := range required {
		t.Run("missing_"+omit, func(t *testing.T) {
			dir := makeMinimalLib(t)
			if err := os.RemoveAll(filepath.Join(dir, omit)); err != nil {
				t.Fatal(err)
			}
			_, err := Load(dir)
			if err == nil {
				t.Fatalf("Load must fail loudly when %q is missing", omit)
			}
			if !strings.Contains(err.Error(), omit) {
				t.Errorf("error %q should name missing %q", err.Error(), omit)
			}
		})
	}
}

func TestLoad_CorruptTemplatesJSONAndDotfileSkip(t *testing.T) {
	dir := makeMinimalLib(t)
	// AppleDouble dotfiles must be ignored in styles/, themes/, layouts/, flint/.
	for _, sub := range []string{"styles", "themes", "layouts", "flint"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(dir, "styles", "._junk.css"), []byte("bad"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "themes", "._junk.css"), []byte("bad"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "layouts", "._junk.json"), []byte("bad"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "flint", "._junk.svg"), []byte("bad"), 0o644)

	// Corrupt templates.json is loaded verbatim as raw bytes; downstream JSON
	// parsing fails loudly rather than silently succeeding.
	corrupt := []byte("{not-json")
	if err := os.WriteFile(filepath.Join(dir, "templates.json"), corrupt, 0o644); err != nil {
		t.Fatal(err)
	}
	lib, err := Load(dir)
	if err != nil {
		t.Fatalf("Load with minimal valid structure failed: %v", err)
	}
	if _, has := lib.Styles["._junk"]; has {
		t.Error("dotfile ._junk.css must not be registered in Styles")
	}
	if _, has := lib.Themes["._junk"]; has {
		t.Error("dotfile ._junk.css must not be registered in Themes")
	}
	if _, has := lib.Layouts["._junk"]; has {
		t.Error("dotfile ._junk.json must not be registered in Layouts")
	}
	if _, has := lib.FlintSVGs["._junk"]; has {
		t.Error("dotfile ._junk.svg must not be registered in FlintSVGs")
	}
	if got := lib.Styles[DefaultStyle]; got != ":root{--bg:#000}" {
		t.Errorf("Styles[%q] = %q, want trimmed :root{--bg:#000}", DefaultStyle, got)
	}
	var parsed map[string]any
	if err := json.Unmarshal(lib.TemplatesJSON, &parsed); err == nil {
		t.Fatal("corrupt templates.json must fail JSON unmarshaling")
	}
}
