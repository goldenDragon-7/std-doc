// Package freeze turns a published directory of live std-doc pages into a
// portable, read-only snapshot: a sibling frozen/ dir plus a single
// <slug>_frozen_<ts>.zip you can hand to anyone.
//
// It is a faithful port of engine/scripts/freeze.py (the Python->Go port had
// silently gutted freeze down to a leak-checker). The pipeline:
//
//  1. bake each <div class="mermaid">SOURCE</div> to inline <svg> via a Renderer
//     (the served form renders client-side from a CDN; the frozen form renders
//     ONCE here so the snapshot is deterministic and never re-executed),
//  2. strip the feedback widget tags and the mermaid/svg-pan-zoom CDN scripts,
//  3. if the page had mermaid, re-inline the offline kit (mermaid.css +
//     svg-pan-zoom + frozen-panzoom.js, ~30KB) so fullscreen pan-zoom still
//     works over file://,
//  4. add the frozen-snapshot banner after the first <main>,
//  5. self-check: every frozen page must have ZERO external references
//     (Covenant IV — a frozen doc reaches out to nothing).
//
// mmdc is an author-side, freeze-time dependency only. It bakes once; the frozen
// OUTPUT stays zero-network. If a doc has diagrams and no renderer is found,
// freeze REFUSES it loudly rather than ship a silently-broken snapshot. d2-only
// docs need no renderer and freeze pure-stdlib.
package freeze

import (
	"fmt"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"stddoc/internal/gate"
)

var (
	// a live .mermaid source block (the form serve injects). Non-greedy body.
	mermaidBlock = regexp.MustCompile(`(?is)<div\s+class=['"]mermaid['"]\s*>(.*?)</div>`)
	// the feedback widget + anything served from /lib/ — always stripped.
	widgetScript     = regexp.MustCompile(`(?i)\s*<script[^>]*(?:feedback|/lib/)[^>]*>\s*</script>`)
	hostConfigScript = regexp.MustCompile(`(?is)\s*<script[^>]*\bid\s*=\s*['"]stddoc-host-config['"][^>]*>.*?</script>`)
	widgetLink       = regexp.MustCompile(`(?i)\s*<link[^>]*(?:feedback|/lib/)[^>]*>`)
	// the mermaid kit's CDN deps (external -> must go; re-inlined when needed).
	cdnScript = regexp.MustCompile(`(?i)\s*<script[^>]*src=['"][^'"]*(?:mermaid|svg-pan-zoom)[^'"]*['"][^>]*>\s*</script>`)
	// the first <main ...> opener, for banner insertion.
	mainOpen  = regexp.MustCompile(`(?i)<main[^>]*>`)
	headClose = regexp.MustCompile(`(?i)</head>`)
	bodyClose = regexp.MustCompile(`(?i)</body>`)
	// a live `canvas` primitive mount (canvasRender output): the canvas-embed div
	// through its iframe and the div's own close. The iframe is an external ref, so
	// a live canvas can't survive freeze — it degrades to a static placeholder.
	// NOTE: match the opener by ATTRIBUTE PRESENCE, never by attribute ORDER.
	// canvas v2 (per-board) began emitting `data-canvas-board` BEFORE `class`,
	// which made an order-pinned pattern silently no-op on every real page:
	// the frozen doc kept a dead <iframe src='codraw:…'> and left the author's
	// snapshot `hidden`, so the drawing vanished. The freeze gate did not catch
	// it either — `codraw:` is not http(s), so it is not an "external ref".
	// Regression-tested against the renderer's ACTUAL output, not a fixture.
	canvasBlock = regexp.MustCompile(`(?is)<div[^>]*class='canvas-embed'[^>]*>(.*?)</iframe>\s*</div>`)
	// the dc-label text inside a canvas block, to carry the caption into the placeholder.
	canvasLabel = regexp.MustCompile(`(?is)<span class='dc-label'>(.*?)</span>`)
	// the author-time snapshot (inline SVG) hidden in a canvas block, if present.
	canvasSnapshot = regexp.MustCompile(`(?is)<div class='canvas-snapshot' hidden>(.*?)</div>`)
)

// Renderer renders mermaid source to an inline "<svg>…</svg>" element, or an
// error. nil means no renderer is available (the caller turns that into a clean
// per-doc refusal). Injectable so tests never depend on a real mmdc install.
type Renderer func(source string) (string, error)

// BakeMermaid replaces each <div class="mermaid">SOURCE</div> with the rendered
// inline SVG. Returns (html, hadMermaid, error). If diagrams exist but render is
// nil it returns an error (the caller surfaces a clean refusal).
func BakeMermaid(htmlStr string, render Renderer) (string, bool, error) {
	locs := mermaidBlock.FindAllStringSubmatchIndex(htmlStr, -1)
	if len(locs) == 0 {
		return htmlStr, false, nil
	}
	if render == nil {
		return "", true, fmt.Errorf("doc has mermaid diagrams but no renderer found — " +
			"install the mermaid CLI (`npm i -g @mermaid-js/mermaid-cli`) to freeze it, or keep it served")
	}
	var b strings.Builder
	last := 0
	for _, m := range locs {
		// m[0:2] = full match, m[2:4] = capture group (the source).
		b.WriteString(htmlStr[last:m[0]])
		// the source may be HTML-escaped (publish esc()s it); mmdc wants raw.
		svg, err := render(html.UnescapeString(htmlStr[m[2]:m[3]]))
		if err != nil {
			return "", true, err
		}
		b.WriteString(`<div class="mermaid">`)
		b.WriteString(svg)
		b.WriteString(`</div>`)
		last = m[1]
	}
	b.WriteString(htmlStr[last:])
	return b.String(), true, nil
}

// FreezePage bakes mermaid, strips the served-only tags, re-inlines the offline
// kit when the page had diagrams, and adds the frozen banner. libDir is the
// stddoc-lib/lib directory (for mermaid.css, vendor/svg-pan-zoom.min.js,
// frozen-panzoom.js).
func FreezePage(htmlStr, title, generated, libDir string, render Renderer) (string, error) {
	htmlStr, hadMermaid, err := BakeMermaid(htmlStr, render)
	if err != nil {
		return "", err
	}
	htmlStr = FreezeCanvas(htmlStr)
	htmlStr = hostConfigScript.ReplaceAllString(htmlStr, "")
	htmlStr = widgetScript.ReplaceAllString(htmlStr, "")
	htmlStr = widgetLink.ReplaceAllString(htmlStr, "")
	htmlStr = cdnScript.ReplaceAllString(htmlStr, "")

	if hadMermaid {
		css, err := readLib(libDir, "mermaid.css")
		if err != nil {
			return "", err
		}
		style := "<style>\n/* std-doc mermaid kit (frozen, inlined) */\n" + css + "\n</style>"
		if loc := headClose.FindStringIndex(htmlStr); loc != nil {
			htmlStr = htmlStr[:loc[0]] + style + "\n" + htmlStr[loc[0]:loc[1]] + htmlStr[loc[1]:]
		}
		panzoom, err := readLib(libDir, filepath.Join("vendor", "svg-pan-zoom.min.js"))
		if err != nil {
			return "", err
		}
		controller, err := readLib(libDir, "frozen-panzoom.js")
		if err != nil {
			return "", err
		}
		script := "<script>\n/* svg-pan-zoom (inlined) */\n" + panzoom +
			"\n</script>\n<script>\n/* frozen pan-zoom controller (inlined) */\n" + controller + "\n</script>"
		if loc := bodyClose.FindStringIndex(htmlStr); loc != nil {
			htmlStr = htmlStr[:loc[0]] + script + "\n" + htmlStr[loc[0]:loc[1]] + htmlStr[loc[1]:]
		}
	}

	banner := "<div class='frozen-banner'>&#128230; <b>Frozen snapshot</b> &middot; " +
		"read-only &middot; " + html.EscapeString(title) + " &middot; " + html.EscapeString(generated) + " &middot; opens anywhere, no server</div>"
	// insert after the first <main ...> only.
	if loc := mainOpen.FindStringIndex(htmlStr); loc != nil {
		htmlStr = htmlStr[:loc[1]] + banner + htmlStr[loc[1]:]
	}
	return htmlStr, nil
}

// FreezeCanvas degrades each live `canvas` mount to a static, self-contained
// placeholder. A canvas is a LIVE co-drawing surface (an iframe to a companion
// server); it reaches out to nothing once frozen, so — per Covenant IV — it
// cannot ship live. Rather than fail the whole freeze on the external iframe,
// the surface becomes an honest static card that names what it was and how to
// get it back (open in serve mode). This is the conservative snapshot: it needs
// no bake toolchain. A future upgrade can replace the placeholder body with a
// real inline-SVG snapshot of the last scene (an author-side, freeze-time bake,
// mirroring the mermaid path) — the transform seam is the same.
func FreezeCanvas(htmlStr string) string {
	return canvasBlock.ReplaceAllStringFunc(htmlStr, func(block string) string {
		label := "canvas"
		if m := canvasLabel.FindStringSubmatch(block); m != nil && strings.TrimSpace(m[1]) != "" {
			label = m[1]
		}
		// Decision 1: if the author captured a scene snapshot, inline it — the frozen
		// canvas shows the REAL drawing (freeze-clean SVG, no toolchain). Otherwise the
		// honest placeholder. The snapshot was hidden under the live iframe; unhide it.
		body := "<div class='canvas-frozen-note' style='padding:1.4rem;color:var(--muted,#94a3b8);font-size:.9rem;line-height:1.5'>" +
			"&#10052;&#65039; This was a <b>live co-drawing surface</b>. A frozen snapshot can't co-draw &mdash; " +
			"open the doc in serve mode (<code>stddoc serve</code>) to draw together.</div>"
		if m := canvasSnapshot.FindStringSubmatch(block); m != nil && strings.TrimSpace(m[1]) != "" {
			body = "<div class='canvas-snapshot'>" + m[1] + "</div>"
		}
		return "<div class='canvas-embed canvas-frozen'><div class='dc-top'>" +
			"<span class='dc-label'>" + label + "</span>" +
			"<span class='dc-render'>frozen &middot; canvas</span></div>" +
			body + "</div>"
	})
}

func readLib(libDir, name string) (string, error) {
	b, err := os.ReadFile(filepath.Join(libDir, name))
	if err != nil {
		return "", fmt.Errorf("freeze: reading offline-kit asset %s: %w", name, err)
	}
	return string(b), nil
}

// Result reports what a freeze run produced.
type Result struct {
	ZipPath string   // the emitted <slug>_frozen_<ts>.zip
	FrozenDir string // the sibling frozen/ directory
	Pages   []string // page names frozen
	Baked   int      // pages that had mermaid baked
	Extras  []string // leak-clean siblings carried (e.g. search-index.js)
}

// Run is the orchestrator (port of freeze.py:freeze). It builds a sibling
// frozen/ dir, refuses if any page needs mermaid and render is nil, freezes
// every page, runs the leak self-check, carries leak-clean siblings, and emits
// the zip. libDir is stddoc-lib/lib.
func Run(outDir, title, generated, libDir string, render Renderer) (res *Result, err error) {
	if title == "" {
		title = "doc"
	}
	info, err := os.Stat(outDir)
	if err != nil {
		return nil, fmt.Errorf("freeze: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("freeze: %q is not a directory", outDir)
	}
	abs, err := filepath.Abs(strings.TrimRight(outDir, string(os.PathSeparator)))
	if err != nil {
		return nil, err
	}
	base := filepath.Dir(abs)
	frozen := filepath.Join(base, "frozen")
	if filepath.Clean(frozen) == filepath.Clean(abs) {
		return nil, fmt.Errorf("freeze: output directory %q cannot be named \"frozen\" (would collide with sibling frozen/ directory)", outDir)
	}
	if err := os.RemoveAll(frozen); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(frozen, 0o755); err != nil {
		return nil, err
	}
	// A blocked freeze must leave NOTHING complete-looking behind (finding
	// 2026-08-12 NEW 3): pages are written to frozen/ before the leak self-check,
	// so any error return past this point would strand a trap artifact that is
	// indistinguishable on disk from a real deliverable. Remove it on failure so
	// "blocked" leaves an empty result, not a landmine beside the real file.
	defer func() {
		if err != nil {
			os.RemoveAll(frozen)
		}
	}()

	var names []string
	err = filepath.WalkDir(outDir, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		name := d.Name()
		if d.IsDir() {
			if path == outDir {
				return nil
			}
			if strings.HasPrefix(name, ".") || name == "feedback" || name == "frozen" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 || !d.Type().IsRegular() {
			return nil
		}
		if strings.HasPrefix(name, ".") {
			return nil
		}
		if strings.ToLower(filepath.Ext(name)) != ".html" {
			return nil
		}
		rel, rerr := filepath.Rel(outDir, path)
		if rerr != nil {
			return rerr
		}
		names = append(names, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(names)

	// per-doc refusal: which pages carry a live mermaid block?
	srcByName := map[string]string{}
	var needs []string
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(outDir, filepath.FromSlash(n)))
		if err != nil {
			return nil, err
		}
		srcByName[n] = string(b)
		if mermaidBlock.MatchString(srcByName[n]) {
			needs = append(needs, n)
		}
	}
	if len(needs) > 0 && render == nil {
		return nil, fmt.Errorf("REFUSED: %d page(s) contain mermaid diagrams but no renderer was found: %v\n"+
			"  Install the mermaid CLI to freeze them:  npm i -g @mermaid-js/mermaid-cli\n"+
			"  (or keep the doc served — served docs render diagrams from the CDN.)", len(needs), needs)
	}

	needsSet := map[string]bool{}
	for _, n := range needs {
		needsSet[n] = true
	}
	baked := 0
	for _, n := range names {
		body, err := FreezePage(srcByName[n], title, generated, libDir, render)
		if err != nil {
			return nil, err
		}
		if needsSet[n] {
			baked++
		}
		dst := filepath.Join(frozen, filepath.FromSlash(n))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(dst, []byte(body), 0o644); err != nil {
			return nil, err
		}
	}

	// leak self-check: every frozen page must have ZERO external references.
	var leaks []string
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(frozen, filepath.FromSlash(n)))
		if err != nil {
			return nil, err
		}
		if found := gate.Scan(string(b)); len(found) > 0 {
			leaks = append(leaks, fmt.Sprintf("%s: %v", n, found))
		}
	}
	if len(leaks) > 0 {
		sort.Strings(leaks)
		return nil, fmt.Errorf("freeze blocked — %d frozen page(s) still carry external references (Covenant IV):\n  %s",
			len(leaks), strings.Join(leaks, "\n  "))
	}

	// carry leak-clean sibling and subdirectory assets the pages reference
	// relatively (they load over file:// and are not external-ref leaks).
	var extras []string
	allowedAssetExt := map[string]bool{
		".svg": true, ".png": true, ".jpg": true, ".jpeg": true,
		".gif": true, ".webp": true, ".css": true, ".ico": true,
		".woff2": true, ".woff": true, ".ttf": true, ".otf": true,
	}
	err = filepath.WalkDir(outDir, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		name := d.Name()
		if d.IsDir() {
			if path == outDir {
				return nil
			}
			if strings.HasPrefix(name, ".") || name == "feedback" || name == "frozen" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 || !d.Type().IsRegular() {
			return nil
		}
		if strings.HasPrefix(name, ".") {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(name))
		if ext == ".html" || ext == ".zip" {
			return nil
		}
		rel, rerr := filepath.Rel(outDir, path)
		if rerr != nil {
			return rerr
		}
		slashRel := filepath.ToSlash(rel)
		if slashRel != "search-index.js" && !allowedAssetExt[ext] {
			return nil
		}
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		dst := filepath.Join(frozen, rel)
		if mkerr := os.MkdirAll(filepath.Dir(dst), 0o755); mkerr != nil {
			return mkerr
		}
		if werr := os.WriteFile(dst, b, 0o644); werr != nil {
			return werr
		}
		extras = append(extras, slashRel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(extras)

	slug := slugify(title)
	stamp := time.Now().Format("20060102-150405")
	zipPath := filepath.Join(base, fmt.Sprintf("%s_frozen_%s.zip", slug, stamp))
	if err := writeZip(zipPath, frozen, slug, append(append([]string{}, names...), extras...)); err != nil {
		return nil, err
	}

	return &Result{ZipPath: zipPath, FrozenDir: frozen, Pages: names, Baked: baked, Extras: extras}, nil
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(title string) string {
	s := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if s == "" {
		return "doc"
	}
	return s
}
