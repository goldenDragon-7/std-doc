package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// onboarding_test.go — v0.11 S4 + the maintainer's pixel-review fixes
// (style-interview/demo/source.json): the tour gained two S4 stops (the
// v0.11 vocabulary tour + the layout-mode picker) and then two more after
// the visual review surfaced a real scope gap — `diagram` (best-engine
// routing) and `canvas` (live codraw, v2 per-board) were entirely missing
// from a tour that's supposed to show off what std-doc does. Locks it the
// same way the gallery is locked: publish for real, no std-doc-error
// anywhere, PLUS a hard regression guard for the exact bug visual review found —
// a hardcoded "N of 7" progress badge that drifted out of sync with the
// pager's own auto-computed "N / M" once the tour grew past 7 stops. That
// hardcoded field is now REMOVED entirely (the pager already computes it;
// a duplicated computed value is the drift-smell that caused the bug in the
// first place) — this test asserts it can never come back silently.
func TestOnboardingTour_RendersCleanly(t *testing.T) {
	root := repoRoot(t)
	lib := loadLib(t)

	srcPath := filepath.Join(root, "style-interview", "demo", "source.json")
	data, err := os.ReadFile(srcPath)
	if err != nil {
		t.Fatalf("read onboarding source.json: %v", err)
	}
	doc := parseDoc(t, string(data))

	pages, err := Publish(doc, "", lib)
	if err != nil {
		t.Fatalf("Publish onboarding tour: %v", err)
	}
	for _, want := range []string{
		"new-vocabulary.html", "pick-your-shell.html",
		"see-it-draw-itself.html", "draw-with-me.html",
		"multiplayer-and-daemon.html",
	} {
		if _, ok := pages[want]; !ok {
			t.Errorf("onboarding tour missing stop %q", want)
		}
	}
	// Cover must render root.blocks (hero banner, 9-voice switcher, metric strip)
	// even under pager navigation.
	cover := pages["index.html"]
	for _, cls := range []string{"dban", "tsw-wrap", "mstrip"} {
		if !strings.Contains(cover, cls) {
			t.Errorf("onboarding cover index.html missing root.blocks marker %q", cls)
		}
	}
	for name, html := range pages {
		if strings.Contains(html, "std-doc-error") {
			t.Errorf("onboarding page %s carries a std-doc-error", name)
		}
		// The bug visual review found: a hardcoded "N of <stale total>" progress
		// string that disagrees with the pager's own auto "N / M" counter.
		// No page may EVER carry a literal " of " progress phrase again —
		// the pager header is the single source of truth for position.
		if strings.Contains(html, " of 7") || strings.Contains(html, " of 9") {
			t.Errorf("onboarding page %s carries a stale hardcoded page-count string — the pager header already computes this; it must never be duplicated as authored text", name)
		}
		// Presentation coherence invariant: EVERY stop in Meet std-doc stays inside
		// the serene pager reading world (via pager or pager-* echo templates) —
		// NEVER pasting in a foreign top-nav bar, breadcrumb, or legal 2.2/3.2 h1num!
		for _, foreign := range []string{"<header class='topnav'>", "<nav class='crumb'>", "<span class='h1num'>"} {
			if strings.Contains(html, foreign) {
				t.Errorf("onboarding page %s broke presentation flow by rendering foreign chrome %q — use a pager-* echo template", name, foreign)
			}
		}
		if !strings.Contains(html, "pager-shell") {
			t.Errorf("onboarding page %s missing pager-shell atmosphere", name)
		}
	}

	// The pager's own auto-computed position must actually match reality:
	// 12 content stops (the cover is separate, "start").
	last, ok := pages["come-build.html"]
	if !ok {
		t.Fatal("expected the tour's final stop, come-build.html")
	}
	if !strings.Contains(last, "12 / 12") {
		t.Error("expected the pager header on the final stop to read '12 / 12' — the tour has 12 content stops")
	}

	// Stop 12 (come-build) must reflect all three zero-recompile libraries
	// (Template Library, Style Library, Primitive Library) and carry zero
	// Python-era fossils.
	for _, want := range []string{"Template Library", "Style Library", "Primitive Library", "layouts/", "templates.json", "make verify"} {
		if !strings.Contains(last, want) {
			t.Errorf("come-build.html missing refreshed v0.16+ contribution guidance %q", want)
		}
	}
	for _, stale := range []string{"pytest", "all three voices"} {
		if strings.Contains(last, stale) {
			t.Errorf("come-build.html still carries stale text %q", stale)
		}
	}

	// Echo #1: Stop 4 wears layouts/pager-tabbed.json and showcases modern zero-CDN primitives.
	vocabPage := pages["new-vocabulary.html"]
	for _, want := range []string{"pager-tabbed-shell", "ltab-list", "bento-grid", "rg-wrap", "ftbl-wrap"} {
		if !strings.Contains(vocabPage, want) {
			t.Errorf("new-vocabulary.html missing pager-tabbed / modern-primitive marker %q", want)
		}
	}

	// Echo #2 (upgraded O1): "Templates as JSON" wears layouts/pager-split.json
	// with a live searchable filter-table of all 14 drop-in JSON templates
	// (11 standalone + 3 pager-echo) and a pinned right aside_blocks JSON blueprint.
	shellPage, ok := pages["pick-your-shell.html"]
	if !ok {
		t.Fatal("expected pick-your-shell.html")
	}
	for _, want := range []string{"pager-split-shell", "psplit-aside", "ftbl-wrap"} {
		if !strings.Contains(shellPage, want) {
			t.Errorf("O1: pick-your-shell missing pager-split / interactive catalog marker %q", want)
		}
	}
	for _, mode := range []string{"dashboard", "tabbed", "atlas", "split", "guide", "reference", "pager", "pager-tabbed", "pager-split", "pager-atlas", "left-nav", "top-nav", "no-nav", "hero"} {
		if !strings.Contains(shellPage, mode) {
			t.Errorf("O1: pick-your-shell catalog missing the %q JSON template", mode)
		}
	}

	// Echo #3: Stop 9 wears layouts/pager-atlas.json and showcases single-host
	// daemon + Multiplayer (presence-bar, D2 architecture diagram, RBAC matrix).
	mpPage := pages["multiplayer-and-daemon.html"]
	for _, want := range []string{"pager-atlas-shell", "class='pbar'", "evmat", "Ed25519"} {
		if !strings.Contains(mpPage, want) {
			t.Errorf("multiplayer-and-daemon.html missing Multiplayer / pager-atlas marker %q", want)
		}
	}

	// O2: the diagram-routing table must be a real `tree` structure, not
	// prose — every D2 and Mermaid dtype from protocol/diagrams.md's table
	// must appear as an actual tree node.
	diagPage, ok := pages["see-it-draw-itself.html"]
	if !ok {
		t.Fatal("expected see-it-draw-itself.html")
	}
	if !strings.Contains(diagPage, "class='tree-wrap'") {
		t.Error("O2: the diagram routing table must be shown as a `tree` primitive")
	}
	for _, dtype := range []string{"sequence", "class", "erd", "mindmap", "gantt", "sankey", "gitgraph"} {
		if !strings.Contains(diagPage, "class='tn-label'>"+dtype+"<") {
			t.Errorf("O2: routing tree missing dtype %q", dtype)
		}
	}

	// O4: the JSON-canon stop must explicitly say what happens to a
	// drawing canvas (persists to its own scene.json, like feedback.jsonl).
	palacePage, ok := pages["the-palace.html"]
	if !ok {
		t.Fatal("expected the-palace.html")
	}
	if !strings.Contains(palacePage, "scene.json") || !strings.Contains(palacePage, "feedback.jsonl") {
		t.Error("O4: the-palace must explicitly mention canvas persistence (scene.json alongside feedback.jsonl)")
	}

	// Deterministic pager-chain integration invariant: EVERY stop (including
	// shapeshifted tabbed/split/atlas stops) MUST carry <nav class='pagernav'>
	// with a working Next link so walking forward from index.html visits all 12
	// stops in exact sequence and loops back to index.html, and walking backward
	// returns cleanly to index.html.
	wantOrder := []string{
		"index.html",
		"say-something.html",
		"it-does-things.html",
		"pick-your-voice.html",
		"new-vocabulary.html",
		"pick-your-shell.html",
		"see-it-draw-itself.html",
		"draw-with-me.html",
		"freeze-and-ship.html",
		"multiplayer-and-daemon.html",
		"the-palace.html",
		"it-was-a-relationship.html",
		"come-build.html",
	}
	extractHref := func(html, cls string) string {
		marker := "<a class='" + cls + "' href='"
		idx := strings.Index(html, marker)
		if idx < 0 {
			return ""
		}
		rest := html[idx+len(marker):]
		end := strings.IndexByte(rest, '\'')
		if end < 0 {
			return ""
		}
		return rest[:end]
	}
	cur := "index.html"
	for i, want := range wantOrder {
		if cur != want {
			t.Fatalf("forward tour walk step %d: landed on %q, want %q", i, cur, want)
		}
		html, ok := pages[cur]
		if !ok {
			t.Fatalf("forward tour walk step %d: missing page %q", i, cur)
		}
		if !strings.Contains(html, "<nav class='pagerbar'>") {
			t.Errorf("tour page %q missing top progress bar (<nav class='pagerbar'>)", cur)
		}
		if !strings.Contains(html, "<nav class='pagernav'") {
			t.Fatalf("tour page %q missing bottom pager navigation (<nav class='pagernav'>) — dead-end stop!", cur)
		}
		nxt := extractHref(html, "nxt")
		if nxt == "" {
			t.Fatalf("tour page %q has no Next link (<a class='nxt'>) — dead-end stop!", cur)
		}
		cur = nxt
	}
	if cur != "index.html" {
		t.Errorf("final stop come-build.html Start-over link goes to %q, want index.html", cur)
	}
	// Walk backward from final stop all the way back to index.html.
	cur = wantOrder[len(wantOrder)-1]
	for i := len(wantOrder) - 1; i >= 1; i-- {
		if cur != wantOrder[i] {
			t.Fatalf("backward tour walk step %d: landed on %q, want %q", i, cur, wantOrder[i])
		}
		prv := extractHref(pages[cur], "prv")
		if prv == "" {
			t.Fatalf("tour page %q has no Back link (<a class='prv'>)", cur)
		}
		cur = prv
	}
	if cur != "index.html" {
		t.Errorf("backward walk from Stop 1 went to %q, want index.html", cur)
	}
}

// TestOnboardingCanvas_HasStarterScene covers O3 (the maintainer's R2
// pixel-review, high value): the "Draw with me" tour stop's canvas must NOT
// open blank. A pre-authored starter scene ships at
// style-interview/demo/published/feedback/canvas-<id>-scene.json — the exact
// path codrawServer.scenePath resolves for that board id — so it's already
// on disk before the surface is ever served; codrawServer's seedScene only
// writes an empty scene when NOTHING exists at that path yet, so a real
// pre-authored file there is left untouched and IS what the reader sees.
func TestOnboardingCanvas_HasStarterScene(t *testing.T) {
	root := repoRoot(t)
	scenePath := filepath.Join(root, "style-interview", "demo", "published", "feedback", "canvas-tour-canvas-scene.json")
	b, err := os.ReadFile(scenePath)
	if err != nil {
		t.Fatalf("expected a starter scene at %s: %v", scenePath, err)
	}
	var scene map[string]any
	if err := json.Unmarshal(b, &scene); err != nil {
		t.Fatalf("starter scene is not valid JSON: %v", err)
	}
	els, ok := scene["elements"].([]any)
	if !ok || len(els) == 0 {
		t.Error("starter scene must carry at least one element — an empty elements list is the exact blank-canvas bug flagged in review")
	}
	if scene["type"] != "excalidraw" {
		t.Error("starter scene must be a valid excalidraw scene document")
	}
}

// TestStarterHero_ Uses the hero layout and is byte-clean (same shape as
// starter-no-nav's own coverage, S4's third example doc).
func TestStarterHeroExample_RendersCleanly(t *testing.T) {
	root := repoRoot(t)
	lib := loadLib(t)
	data, err := os.ReadFile(filepath.Join(root, "examples", "starter-hero", "source.json"))
	if err != nil {
		t.Fatalf("read starter-hero source.json: %v", err)
	}
	doc := parseDoc(t, string(data))
	pages, err := Publish(doc, "", lib)
	if err != nil {
		t.Fatalf("Publish starter-hero: %v", err)
	}
	html, ok := pages["welcome.html"]
	if !ok {
		t.Fatal("starter-hero missing welcome.html")
	}
	if !strings.Contains(html, "hero-shell") {
		t.Error("starter-hero must use the hero-shell")
	}
	if strings.Contains(html, "<aside") {
		t.Error("starter-hero (layout:hero) must not emit the left-nav aside")
	}
	if !strings.Contains(html, "class='crumb'") {
		t.Error("starter-hero must still carry the breadcrumb (decoupled from sidebar)")
	}
}
