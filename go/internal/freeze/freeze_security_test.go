package freeze

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFreeze_B15_BannerEscapesTitleAndGenerated(t *testing.T) {
	out := writePublished(t, map[string]string{"index.html": cleanPage})
	badTitle := `<img src=x onerror=alert(7)>`
	badGen := `<script>alert(8)</script>`

	res, err := Run(out, badTitle, badGen, libDir(t), nil)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(res.FrozenDir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	if strings.Contains(got, "<img src=x onerror=alert(7)>") || strings.Contains(got, "<script>alert(8)</script>") {
		t.Fatalf("frozen banner leaked raw HTML from title/generated:\n%s", got)
	}
	if !strings.Contains(got, "&lt;img src=x onerror=alert(7)&gt;") {
		t.Errorf("frozen banner must HTML-escape title:\n%s", got)
	}
	if !strings.Contains(got, "&lt;script&gt;alert(8)&lt;/script&gt;") {
		t.Errorf("frozen banner must HTML-escape generated:\n%s", got)
	}
}

func TestFreeze_B16_StripsHostConfigAndValidatesOutDir(t *testing.T) {
	// 1. Strip <script id="stddoc-host-config">...</script> during freeze.
	hostedPage := `<!doctype html><html><head>` +
		`<script id="stddoc-host-config">window.__cfFeedbackUrl="/feedback";fetch("https://host.example/ping");</script>` +
		`</head><body><main class="doc"><h1>Hi</h1></main></body></html>`
	out := writePublished(t, map[string]string{"index.html": hostedPage})
	res, err := Run(out, "Hosted", "", libDir(t), nil)
	if err != nil {
		t.Fatalf("freeze must succeed after stripping stddoc-host-config: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(res.FrozenDir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "stddoc-host-config") || strings.Contains(string(b), "__cfFeedbackUrl") {
		t.Errorf("stddoc-host-config script was not stripped:\n%s", string(b))
	}

	// 2. Validate outDir BEFORE calling os.RemoveAll(frozen).
	parent := t.TempDir()
	preFrozen := filepath.Join(parent, "frozen")
	if err := os.MkdirAll(preFrozen, 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(preFrozen, "keep.txt")
	if err := os.WriteFile(sentinel, []byte("precious"), 0o644); err != nil {
		t.Fatal(err)
	}
	missingOut := filepath.Join(parent, "does-not-exist")
	if _, err := Run(missingOut, "Missing", "", libDir(t), nil); err == nil {
		t.Fatal("expected error for missing outDir")
	}
	if _, err := os.Stat(sentinel); err != nil {
		t.Errorf("pre-existing frozen/ dir must NOT be deleted when outDir does not exist: %v", err)
	}

	fileOut := filepath.Join(parent, "not-a-dir.txt")
	if err := os.WriteFile(fileOut, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(fileOut, "NotDir", "", libDir(t), nil); err == nil {
		t.Fatal("expected error when outDir is a regular file")
	}
	if _, err := os.Stat(sentinel); err != nil {
		t.Errorf("pre-existing frozen/ dir must NOT be deleted when outDir is not a directory: %v", err)
	}
}

func TestFreeze_B23_PreservesLocalAssetsInDirAndZip(t *testing.T) {
	out := writePublished(t, map[string]string{
		"index.html":      cleanPage,
		"search-index.js": "window.CF_SEARCH_INDEX=[];",
	})
	mustWrite := func(rel, content string) {
		t.Helper()
		p := filepath.Join(out, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Must be preserved:
	mustWrite("assets/diagram.svg", "<svg><rect/></svg>")
	mustWrite("images/logo.png", "PNGDATA")
	mustWrite("styles/custom.css", "body{color:red}")
	// Must be skipped:
	mustWrite("feedback/inbox.json", "[]")
	mustWrite("frozen/stale.html", "<html></html>")
	mustWrite(".DS_Store", "junk")
	mustWrite(".hidden/secret.png", "nope")
	mustWrite("old.zip", "PK")

	res, err := Run(out, "Asset Doc", "", libDir(t), nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	for _, want := range []struct {
		rel  string
		body string
	}{
		{"assets/diagram.svg", "<svg><rect/></svg>"},
		{"images/logo.png", "PNGDATA"},
		{"styles/custom.css", "body{color:red}"},
		{"search-index.js", "window.CF_SEARCH_INDEX=[];"},
	} {
		got, err := os.ReadFile(filepath.Join(res.FrozenDir, filepath.FromSlash(want.rel)))
		if err != nil {
			t.Errorf("frozen dir missing %s: %v", want.rel, err)
			continue
		}
		if string(got) != want.body {
			t.Errorf("%s content mismatch: got %q want %q", want.rel, string(got), want.body)
		}
	}

	for _, skip := range []string{"feedback/inbox.json", "frozen/stale.html", ".DS_Store", ".hidden/secret.png", "old.zip"} {
		if _, err := os.Stat(filepath.Join(res.FrozenDir, filepath.FromSlash(skip))); !os.IsNotExist(err) {
			t.Errorf("%s should have been skipped, but exists in frozen/", skip)
		}
	}

	// Verify zip contains relative paths under asset-doc/.
	zr, err := zip.OpenReader(res.ZipPath)
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	defer zr.Close()
	inZip := map[string]bool{}
	for _, f := range zr.File {
		inZip[f.Name] = true
	}
	for _, wantZip := range []string{
		"asset-doc/index.html",
		"asset-doc/search-index.js",
		"asset-doc/assets/diagram.svg",
		"asset-doc/images/logo.png",
		"asset-doc/styles/custom.css",
	} {
		if !inZip[wantZip] {
			t.Errorf("zip missing %q; got keys=%v", wantZip, inZip)
		}
	}
	for _, skipZip := range []string{
		"asset-doc/feedback/inbox.json",
		"asset-doc/frozen/stale.html",
		"asset-doc/.DS_Store",
		"asset-doc/.hidden/secret.png",
		"asset-doc/old.zip",
	} {
		if inZip[skipZip] {
			t.Errorf("zip must NOT contain %q", skipZip)
		}
	}
}

func TestFreeze_BUGW2_8_OutDirNamedFrozenNestedHTMLCaseTagsAndSymlinks(t *testing.T) {
	// 1. Refuse loudly if outDir itself is named "frozen", without deleting it.
	parent := t.TempDir()
	frozenNamedOut := filepath.Join(parent, "frozen")
	if err := os.MkdirAll(frozenNamedOut, 0o755); err != nil {
		t.Fatal(err)
	}
	precious := filepath.Join(frozenNamedOut, "index.html")
	if err := os.WriteFile(precious, []byte(cleanPage), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(frozenNamedOut, "Collision", "", libDir(t), nil); err == nil {
		t.Fatal("expected error when outDir is named \"frozen\"")
	}
	if _, err := os.Stat(precious); err != nil {
		t.Fatalf("outDir named \"frozen\" must NOT be deleted on refusal: %v", err)
	}

	// 2. Recursively walk nested subdirs for .html (skipping feedback/, frozen/, dotfiles, symlinks)
	//    AND handle uppercase </HEAD> and </BODY> tags in FreezePage.
	out := writePublished(t, map[string]string{
		"index.html": cleanPage,
	})
	nestedPage := `<!doctype html><html><head><script src="https://cdn.example/mermaid.min.js"></script></HEAD><body><main class="doc"><div class="mermaid">graph TD; A--&gt;B</div></main></BODY></html>`
	deepPage := `<!doctype html><html><head></head><body><main class="doc"><p>deep</p></main></body></html>`
	mustWrite := func(rel, body string) {
		t.Helper()
		p := filepath.Join(out, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("sub/page.html", nestedPage)
	mustWrite("sub/deep/doc.html", deepPage)
	mustWrite("feedback/ignored.html", "<html></html>")
	mustWrite("frozen/ignored.html", "<html></html>")
	mustWrite(".hidden/ignored.html", "<html></html>")
	mustWrite(".dotpage.html", "<html></html>")

	// Symlink .html must be skipped.
	outside := filepath.Join(t.TempDir(), "outside.html")
	if err := os.WriteFile(outside, []byte(cleanPage), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(out, "linked.html")); err != nil {
		t.Fatal(err)
	}

	fake := func(source string) (string, error) {
		return `<svg xmlns="http://www.w3.org/2000/svg"><text>ok</text></svg>`, nil
	}
	res, err := Run(out, "Nested Doc", "", libDir(t), fake)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if res.Baked != 1 {
		t.Errorf("Baked = %d, want 1", res.Baked)
	}

	// Verify nested pages exist in frozen/ with upper-case </HEAD>/</BODY> offline kit inlined.
	subBytes, err := os.ReadFile(filepath.Join(res.FrozenDir, "sub", "page.html"))
	if err != nil {
		t.Fatalf("missing frozen sub/page.html: %v", err)
	}
	subHTML := string(subBytes)
	if !strings.Contains(subHTML, "std-doc mermaid kit (frozen, inlined)") ||
		!strings.Contains(subHTML, "frozen pan-zoom controller (inlined)") {
		t.Errorf("uppercase </HEAD>/</BODY> did not receive offline mermaid kit:\n%s", subHTML)
	}
	if _, err := os.Stat(filepath.Join(res.FrozenDir, "sub", "deep", "doc.html")); err != nil {
		t.Errorf("missing frozen sub/deep/doc.html: %v", err)
	}
	for _, skip := range []string{"linked.html", "feedback/ignored.html", "frozen/ignored.html", ".hidden/ignored.html", ".dotpage.html"} {
		if _, err := os.Stat(filepath.Join(res.FrozenDir, filepath.FromSlash(skip))); !os.IsNotExist(err) {
			t.Errorf("%s should have been skipped in frozen/", skip)
		}
	}

	// Verify zip contains nested paths and skips symlinks/ignored paths.
	zr, err := zip.OpenReader(res.ZipPath)
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	defer zr.Close()
	inZip := map[string]bool{}
	for _, f := range zr.File {
		inZip[f.Name] = true
	}
	for _, want := range []string{"nested-doc/index.html", "nested-doc/sub/page.html", "nested-doc/sub/deep/doc.html"} {
		if !inZip[want] {
			t.Errorf("zip missing %q", want)
		}
	}
	if inZip["nested-doc/linked.html"] {
		t.Error("zip must NOT include symlinked linked.html")
	}

	// Verify leak gate also checks nested pages.
	mustWrite("sub/leaky.html", `<!doctype html><html><head></head><body><main></main><script>fetch("https://evil.example/x")</script></body></html>`)
	if _, err := Run(out, "Nested Leaky", "", libDir(t), fake); err == nil {
		t.Fatal("freeze must block when a nested page carries an external leak")
	}
}
