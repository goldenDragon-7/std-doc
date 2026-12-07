package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"stddoc/internal/gate"
	"stddoc/internal/library"
	"stddoc/internal/wire"
)

func TestAllElevenJSONLayoutsRenderLintAndFreezeClean(t *testing.T) {
	lib := loadLib(t)
	names := lib.LayoutNames()
	expected := []string{
		"atlas", "dashboard", "guide", "hero", "left-nav",
		"no-nav", "pager", "pager-atlas", "pager-split", "pager-tabbed",
		"reference", "split", "tabbed", "top-nav",
	}
	if len(names) != len(expected) {
		t.Fatalf("expected %d layouts %v, got %d %v", len(expected), expected, len(names), names)
	}
	for i, w := range expected {
		if names[i] != w {
			t.Fatalf("layout[%d]: want %q, got %q (full: %v)", i, w, names[i], names)
		}
	}

	defs, err := ListLayouts(lib)
	if err != nil {
		t.Fatalf("ListLayouts: %v", err)
	}
	if len(defs) != 14 {
		t.Fatalf("ListLayouts returned %d defs, want 14", len(defs))
	}
	for _, d := range defs {
		if d.Name == "" || d.Label == "" || d.Category == "" || d.Description == "" || d.ShellClass == "" || d.NavMode == "" {
			t.Errorf("layout %q has incomplete metadata: %+v", d.Name, d)
		}
		if strings.Contains(string(lib.Layouts[d.Name]), "`") {
			t.Errorf("layout %q JSON must not contain backticks (ARM 3 invariant)", d.Name)
		}
	}

	// Verify 2026 CSS guardrails on all 5 modern standalone layouts + 3 pager-echo layouts.
	for _, modern := range []string{"tabbed", "atlas", "dashboard", "split", "guide", "pager-tabbed", "pager-split", "pager-atlas"} {
		def, ok, err := LoadLayout(lib, modern)
		if err != nil || !ok {
			t.Fatalf("LoadLayout(%q): ok=%v err=%v", modern, ok, err)
		}
		for _, needle := range []string{
			"color-mix(in oklab,",
			"@media (forced-colors: active)",
			"@media (prefers-reduced-motion: reduce)",
			"@media print",
		} {
			if !strings.Contains(def.CSS, needle) {
				t.Errorf("layout %q CSS missing guardrail %q", modern, needle)
			}
		}
		if strings.Contains(def.CSS, "in oklch") {
			t.Errorf("layout %q CSS must not use color-mix(in oklch, ...)", modern)
		}
	}

	// Distinct structural landmarks per layout.
	markersByLayout := map[string][]string{
		"left-nav":  {"class='shell'", "<aside class='nav'>"},
		"no-nav":    {"nonav-shell"},
		"top-nav":   {"topnav-shell", "class='topnav'"},
		"hero":      {"hero-shell"},
		"reference": {"reference-shell", "<aside class='otp'>"},
		"pager":     {"pager-shell", "class='pagerbar'", "class='pagernav'"},
		"tabbed":    {"tabbed-shell", "role='tablist'", "role='tabpanel'", "id='ltbtn-", "id='ltpanel-"},
		"atlas":     {"atlas-shell", "class='atlas-jump'", "class='atlas-chip'", "class='atlas-rail'"},
		"dashboard": {"dashboard-shell", "class='dash-kpi-band'", "class='dash-workspace'"},
		"split":        {"split-shell", "class='split-grid'", "class='split-aside'"},
		"guide":        {"guide-shell", "class='guide-hero'", "class='guide-sidebar'", "class='guide-toc'"},
		"pager-tabbed": {"pager-tabbed-shell", "class='pagerbar'", "class='pagernav'", "role='tablist'", "role='tabpanel'"},
		"pager-split":  {"pager-split-shell", "class='pagerbar'", "class='pagernav'", "class='psplit-grid'", "class='psplit-aside'"},
		"pager-atlas":  {"pager-atlas-shell", "class='pagerbar'", "class='pagernav'", "patlas-stage", "class='patlas-rail'"},
	}

	baseDoc := `{
		"title": "Layout Verification Suite",
		"generated_date": "2026-12-05",
		"layout": %q,
		"root": {"summary": "Verifying all 11 layouts."},
		"nodes": [{
			"slug": "overview",
			"title": "1 · Overview",
			"tagline": "Testing all 11 layouts and chrome",
			"status": "LIVE",
			"updated": "2026-12-05",
			"header_blocks": [
				{"type": "metric-strip", "items": [{"label": "Health", "value": "100%", "tone": "green"}]}
			],
			"aside_blocks": [
				{"type": "panel", "lead": "Inspector", "body": "Sticky rail note."}
			],
			"sections": [
				{"name": "Architecture", "summary": "System boundaries.", "items": [{"name": "Core", "desc": "Pure Go renderer."}]}
			],
			"blocks": [
				{"type": "band", "label": "Pipeline", "content": [
					{"type": "prose", "text": "Content inside a band with inline ` + "`code`" + `."}
				]},
				{"type": "mermaid", "caption": "Flow Map", "mermaid": "flowchart LR\nA-->B"}
			]
		}]
	}`

	for _, layoutName := range expected {
		t.Run(layoutName, func(t *testing.T) {
			docJSON := strings.Replace(baseDoc, "%q", `"`+layoutName+`"`, 1)
			doc := parseDoc(t, docJSON)
			fs, err := Lint(doc, lib)
			if err != nil {
				t.Fatalf("Lint(%s): %v", layoutName, err)
			}
			if len(fs) != 0 {
				t.Errorf("Lint(%s) unexpected findings: %v", layoutName, fs)
			}

			rfs, err := LintRendered(parseDoc(t, docJSON), lib)
			if err != nil {
				t.Fatalf("LintRendered(%s): %v", layoutName, err)
			}
			if CountErrors(rfs) != 0 || CountWarns(rfs) != 0 {
				t.Errorf("LintRendered(%s) unexpected findings: %v", layoutName, rfs)
			}

			pages, err := Publish(parseDoc(t, docJSON), "", lib)
			if err != nil {
				t.Fatalf("Publish(%s): %v", layoutName, err)
			}
			page := pages["overview.html"]
			if page == "" {
				t.Fatalf("Publish(%s) missing overview.html", layoutName)
			}
			for _, m := range markersByLayout[layoutName] {
				if !strings.Contains(page, m) {
					t.Errorf("layout %q missing marker %q", layoutName, m)
				}
			}
			if leaks := gate.Scan(page); len(leaks) > 0 {
				t.Errorf("layout %q leaked external refs: %v", layoutName, leaks)
			}
		})
	}
}

func TestTabbedLayoutModesAndKeyboardScript(t *testing.T) {
	lib := loadLib(t)

	// 1. Explicit views[] with badge and blocks
	docViews := parseDoc(t, `{
		"title": "Workbook",
		"layout": "tabbed",
		"palette": {"glow": {"label": "Glow", "color": "#22d3ee"}},
		"nodes": [{
			"slug": "wb",
			"title": "Workbook",
			"views": [
				{"id": "exec", "label": "Executive Summary", "badge": "TL;DR", "blocks": [{"type": "prose", "text": "Exec view content."}]},
				{"id": "deep", "label": "Deep Dive", "blocks": [{"type": "callout", "kind": "glow", "lead": "Note", "body": "Deep dive details."}]}
			]
		}]
	}`)
	pages, err := Publish(docViews, "", lib)
	if err != nil {
		t.Fatalf("Publish(views): %v", err)
	}
	html := pages["wb.html"]
	for _, want := range []string{
		"id='ltbtn-exec'", "aria-selected='true'", "aria-controls='ltpanel-exec'", "data-ltab='exec'",
		"Executive Summary", "<span class='ltab-badge'>TL;DR</span>",
		"id='ltpanel-exec'", "aria-labelledby='ltbtn-exec'", "data-ltab-panel='exec'",
		"id='ltbtn-deep'", "id='ltpanel-deep'", "data-ltab-panel='deep' hidden",
		"Exec view content.", "Deep dive details.",
		"ArrowRight", "ArrowLeft", "location.hash",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("tabbed views missing %q", want)
		}
	}

	// 2. Auto-promoted sections[] when views[] is absent
	docSecs := parseDoc(t, `{
		"title": "SecTabs",
		"layout": "tabbed",
		"nodes": [{
			"slug": "st",
			"title": "Sections as Tabs",
			"sections": [
				{"name": "Alpha", "summary": "First section summary."},
				{"name": "Beta", "summary": "Second section summary."}
			]
		}]
	}`)
	pages2, err := Publish(docSecs, "", lib)
	if err != nil {
		t.Fatalf("Publish(sections): %v", err)
	}
	html2 := pages2["st.html"]
	if !strings.Contains(html2, "id='ltpanel-alpha'") || !strings.Contains(html2, "id='ltpanel-beta'") {
		t.Errorf("tabbed sections auto-promotion missing expected panels")
	}

	// 3. Fallback single Overview tab when neither views nor sections exist
	docFallback := parseDoc(t, `{
		"title": "FallbackTabs",
		"layout": "tabbed",
		"nodes": [{
			"slug": "fb",
			"title": "Fallback",
			"blocks": [{"type": "prose", "text": "Plain body block."}]
		}]
	}`)
	pages3, err := Publish(docFallback, "", lib)
	if err != nil {
		t.Fatalf("Publish(fallback): %v", err)
	}
	html3 := pages3["fb.html"]
	if !strings.Contains(html3, "id='ltbtn-overview'") || !strings.Contains(html3, "Overview") || !strings.Contains(html3, "Plain body block.") {
		t.Errorf("tabbed fallback Overview tab missing expected markup")
	}
}

func TestAtlasJumpAnchorsResolveInDOM(t *testing.T) {
	lib := loadLib(t)
	doc := parseDoc(t, `{
		"title": "Atlas",
		"layout": "atlas",
		"nodes": [{
			"slug": "map",
			"title": "System Map",
			"sections": [{"name": "Overview", "summary": "S1"}],
			"blocks": [
				{"type": "band", "label": "Control Plane", "content": [
					{"type": "mermaid", "caption": "Bus Flow", "mermaid": "flowchart LR\nA-->B"}
				]},
				{"type": "statetrack", "label": "Lifecycle", "states": [{"id": "init"}], "transitions": []},
				{"type": "swimlane", "label": "Handoff", "lanes": [{"name": "A", "steps": ["one"]}], "flow": []},
				{"type": "figure-frame", "badge": "Arch Diagram", "ascii": "[box]"},
				{"type": "canvas", "label": "Whiteboard"}
			]
		}]
	}`)
	pages, err := Publish(doc, "", lib)
	if err != nil {
		t.Fatalf("Publish(atlas): %v", err)
	}
	page := pages["map.html"]
	if !strings.Contains(page, "class='atlas-jump'") {
		t.Fatalf("atlas page missing atlas-jump bar")
	}
	// Extract every #anchor in atlas-jump and assert an id='<anchor>' exists on page.
	rest := page
	count := 0
	for {
		i := strings.Index(rest, "class='atlas-chip' href='#")
		if i < 0 {
			break
		}
		rest = rest[i+len("class='atlas-chip' href='#"):]
		j := strings.Index(rest, "'")
		if j < 0 {
			t.Fatalf("unterminated atlas-chip href")
		}
		frag := rest[:j]
		count++
		if !strings.Contains(page, "id='"+frag+"'") {
			t.Errorf("atlas-jump chip links to #%s, but id='%s' is absent in DOM", frag, frag)
		}
	}
	if count < 7 {
		t.Errorf("expected at least 7 atlas-jump chips (section + band + mermaid + statetrack + swimlane + figure-frame + canvas), got %d", count)
	}
}

func TestZeroRecompilationDropInCustomLayout(t *testing.T) {
	srcLib := filepath.Join(repoRoot(t), "go", "stddoc-lib")
	tmpLib := t.TempDir()

	// Copy minimal required library tree into tmpLib without touching srcLib.
	for _, f := range []string{"templates.json", "page_atoms.json", "primitive_css.json", "body.css", "search.js", "nav_scroll.js", "utility_css.json"} {
		b, err := os.ReadFile(filepath.Join(srcLib, f))
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		if err := os.WriteFile(filepath.Join(tmpLib, f), b, 0o644); err != nil {
			t.Fatalf("write %s: %v", f, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(tmpLib, "styles"), 0o755); err != nil {
		t.Fatal(err)
	}
	styleBytes, err := os.ReadFile(filepath.Join(srcLib, "styles", "techno-dark.css"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpLib, "styles", "techno-dark.css"), styleBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// Verify older plugin tree WITHOUT layouts/ still loads cleanly.
	noLayoutsLib, err := library.Load(tmpLib)
	if err != nil {
		t.Fatalf("library.Load without layouts dir must succeed: %v", err)
	}
	if len(noLayoutsLib.LayoutNames()) != 0 {
		t.Fatalf("expected 0 layouts when layouts/ dir absent, got %v", noLayoutsLib.LayoutNames())
	}

	// Drop in a brand-new layout JSON with zero Go edits / recompilation.
	if err := os.MkdirAll(filepath.Join(tmpLib, "layouts"), 0o755); err != nil {
		t.Fatal(err)
	}
	customLayout := `{
		"name": "custom-boardroom",
		"label": "Custom Boardroom",
		"category": "executive",
		"description": "Drop-in zero-recompilation custom layout.",
		"shell_class": "shell boardroom-shell",
		"nav_mode": "none",
		"supports": ["header_blocks", "aside_blocks"],
		"css": ".boardroom-shell{grid-template-columns:1fr;max-width:1280px;margin:0 auto}.boardroom-banner{border:2px solid var(--glow);padding:12px}",
		"node_shell": [
			"<div class='shell boardroom-shell'>",
			"<header class='boardroom-banner'>", {"esc": "doc_title"}, "</header>",
			"<main class='wrap'>", {"slot": "title_block"}, {"slot": "body"}, "</main>",
			"</div>"
		]
	}`
	if err := os.WriteFile(filepath.Join(tmpLib, "layouts", "custom-boardroom.json"), []byte(customLayout), 0o644); err != nil {
		t.Fatal(err)
	}

	lib, err := library.Load(tmpLib)
	if err != nil {
		t.Fatalf("library.Load with custom layout: %v", err)
	}
	doc := parseDoc(t, `{
		"title": "Q4 Board Deck",
		"layout": "custom-boardroom",
		"nodes": [{"slug": "summary", "title": "Summary", "blocks": [{"type": "prose", "text": "Revenue up 40%."}]}]
	}`)
	if fs, err := Lint(doc, lib); err != nil || len(fs) != 0 {
		t.Fatalf("Lint(custom-boardroom): err=%v fs=%v", err, fs)
	}
	pages, err := Publish(doc, "", lib)
	if err != nil {
		t.Fatalf("Publish(custom-boardroom): %v", err)
	}
	page := pages["summary.html"]
	for _, want := range []string{"boardroom-shell", "boardroom-banner", "Q4 Board Deck", "Revenue up 40%."} {
		if !strings.Contains(page, want) {
			t.Errorf("custom-boardroom missing %q", want)
		}
	}
}

func TestLintUnknownLayoutAndExtraContainers(t *testing.T) {
	lib := loadLib(t)

	// RED: unknown doc-level layout must emit an error naming available layouts.
	badDoc := parseDoc(t, `{"title":"T","layout":"does-not-exist","nodes":[{"slug":"a","title":"A"}]}`)
	fs, err := Lint(badDoc, lib)
	if err != nil {
		t.Fatalf("Lint: %v", err)
	}
	f := findingBy(fs, "unknown layout")
	if f == nil || f.Level != "error" || !strings.Contains(f.Message, "tabbed") || !strings.Contains(f.Message, "guide") {
		t.Fatalf("expected error naming available layouts, got %v", fs)
	}

	// RED: unknown node-level layout override must emit an error scoped to that slug.
	badNode := parseDoc(t, `{"title":"T","nodes":[{"slug":"n1","title":"N1","layout":"phantom-mode"}]}`)
	fsNode, err := Lint(badNode, lib)
	if err != nil {
		t.Fatalf("Lint(node): %v", err)
	}
	fn := findingBy(fsNode, "unknown layout")
	if fn == nil || fn.Level != "error" || fn.Slug != "n1" {
		t.Fatalf("expected node-scoped unknown layout error, got %v", fsNode)
	}

	// Lint must catch misspelled/unknown blocks inside header_blocks, aside_blocks, and views[].blocks.
	badExtra := parseDoc(t, `{
		"title": "T",
		"layout": "tabbed",
		"nodes": [{
			"slug": "n",
			"title": "N",
			"header_blocks": [{"type": "callout", "kind": "glow", "lead": "L", "bodyy": "typo"}],
			"aside_blocks": [{"type": "not-a-primitive"}],
			"views": [{"id": "v1", "label": "V1", "blocks": [{"type": "band", "items": [{"type": "prose", "text": "orphan"}]}]}]
		}]
	}`)
	fsExtra, err := Lint(badExtra, lib)
	if err != nil {
		t.Fatalf("Lint(extra): %v", err)
	}
	if findingBy(fsExtra, "did you mean 'body'") == nil {
		t.Errorf("expected lint to catch typo inside header_blocks, got %v", fsExtra)
	}
	if findingBy(fsExtra, "unknown block type 'not-a-primitive'") == nil {
		t.Errorf("expected lint to catch unknown block type inside aside_blocks, got %v", fsExtra)
	}
	if findingBy(fsExtra, "never rendered") == nil {
		t.Errorf("expected reachability lint to catch orphan inside views[].blocks, got %v", fsExtra)
	}
}

func TestPerNodeLayoutOverrideAndPipelineWiring(t *testing.T) {
	lib := loadLib(t)
	doc := parseDoc(t, `{
		"title": "Mixed Site",
		"layout": "left-nav",
		"palette": {"glow": {"label": "Glow", "color": "#22d3ee"}},
		"nodes": [
			{
				"slug": "home",
				"title": "Home",
				"blocks": [{"type": "prose", "text": "Default site shell."}]
			},
			{
				"slug": "special",
				"title": "Special View",
				"layout": "split",
				"header_blocks": [
					{"type": "metric-strip", "items": [{"label": "Signal", "value": "HEADER_METRIC_TOKEN", "tone": "green"}]},
					{"type": "canvas", "label": "Header Canvas"}
				],
				"aside_blocks": [
					{"type": "callout", "kind": "glow", "lead": "ASIDE_LEAD_TOKEN", "body": "ASIDE_BODY_TOKEN"},
					{"type": "canvas", "label": "Aside Canvas"}
				],
				"blocks": [
					{"type": "panel", "lead": "Main", "body": "Primary content."},
					{"type": "canvas", "label": "Body Canvas"}
				]
			},
			{
				"slug": "tabs",
				"title": "Tabbed View",
				"layout": "tabbed",
				"header_blocks": [
					{"type": "canvas", "label": "Tab Header Canvas"}
				],
				"views": [
					{"id": "v1", "label": "TabOne", "blocks": [
						{"type": "bento-grid", "cards": [{"title": "VIEW_CARD_TOKEN", "tone": "purple", "body": "Inside view."}]},
						{"type": "canvas", "label": "View Canvas"}
					]}
				]
			}
		]
	}`)

	pages, err := Publish(doc, "", lib)
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if !strings.Contains(pages["home.html"], "<aside class='nav'>") {
		t.Errorf("home.html should retain left-nav sidebar")
	}
	sp := pages["special.html"]
	if !strings.Contains(sp, "split-shell") || !strings.Contains(sp, "class='split-aside'") {
		t.Errorf("special.html should use overridden split layout")
	}
	// CSS for primitives used ONLY in header_blocks / aside_blocks must be emitted.
	for _, cssMarker := range []string{".mstrip", ".callout", ".canvas-embed"} {
		if !strings.Contains(sp, cssMarker) {
			t.Errorf("special.html missing collected block CSS %q", cssMarker)
		}
	}
	// Sequential canvas board IDs across header_blocks, blocks, and aside_blocks.
	for _, cid := range []string{"special-canvas-0", "special-canvas-1", "special-canvas-2"} {
		if !strings.Contains(sp, "data-canvas-board='"+cid+"'") {
			t.Errorf("special.html missing unique sequential canvas board id %q", cid)
		}
	}

	tp := pages["tabs.html"]
	if !strings.Contains(tp, ".bento-grid") {
		t.Errorf("tabs.html missing collected block CSS for views[].blocks")
	}
	for _, cid := range []string{"tabs-canvas-0", "tabs-canvas-1"} {
		if !strings.Contains(tp, "data-canvas-board='"+cid+"'") {
			t.Errorf("tabs.html missing unique sequential canvas board id %q across header_blocks and views[]", cid)
		}
	}

	// SearchIndex must index header_blocks, aside_blocks, and views[].blocks.
	entries := SearchIndexWithLib(doc, lib)
	rawIdx, _ := json.Marshal(entries)
	idxStr := string(rawIdx)
	for _, tok := range []string{"header_metric_token", "aside_lead_token", "aside_body_token", "view_card_token"} {
		if !strings.Contains(idxStr, tok) {
			t.Errorf("SearchIndexWithLib missing token %q from header_blocks/aside_blocks/views", tok)
		}
	}
}

// Verify utility CSS is collected from header_blocks/aside_blocks/views[].blocks.
func TestUtilityCSSCollectedFromExtraLayoutContainers(t *testing.T) {
	lib := loadLib(t)
	doc := parseDoc(t, `{
		"title": "UtilTest",
		"layout": "split",
		"nodes": [{
			"slug": "u",
			"title": "U",
			"aside_blocks": [
				{"type": "panel", "lead": "Tone", "tone": "amber", "body": "Check utility CSS."}
			],
			"blocks": [{"type": "prose", "text": "Main."}]
		}]
	}`)
	pages, err := Publish(doc, "", lib)
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	// Verify u-amber utility CSS is emitted when used inside aside_blocks.
	_ = wire.Esc
	if strings.Contains(pages["u.html"], "u-amber") && !strings.Contains(pages["u.html"], ".u-amber") {
		t.Errorf("u.html used class u-amber in aside_blocks without collecting .u-amber utility CSS")
	}
}
