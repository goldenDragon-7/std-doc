package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"stddoc/internal/gate"
	"stddoc/internal/wire"
)

func TestModernUI_AllTenPrimitivesRenderLintAndFreezeClean(t *testing.T) {
	lib := loadLib(t)
	doc := parseDoc(t, `{
		"title": "Modern UI Showcase",
		"nodes": [{
			"slug": "showcase",
			"title": "Modern Primitives",
			"blocks": [
				{"type":"accordion","id":"acc1","title":"FAQ","items":[
					{"summary":"Exclusive details","badge":"Native","open":true,"body":"Uses **bold**, *italic*, `+"`code`"+`, and [safe](https://example.com)."},
					{"summary":"Second item","body":"Sibling closes automatically."}
				]},
				{"type":"popover-note","id":"pop1","lead":"See:","trigger":"Freeze Gate","title":"Zero CDN","body":"Blocks external **scripts** and `+"`url(https:)`"+`.","hint":"Press Esc"},
				{"type":"dialog-detail","id":"dlg1","trigger":"Inspect","title":"Detail Modal","subtitle":"Native dialog","body":"Closed via native `+"`<form method=dialog>`"+`."},
				{"type":"bento-grid","title":"Capabilities","cards":[
					{"eyebrow":"A0-5","title":"Strangler Proof","metric":"91/91","span":"wide","tone":"green","body":"Legacy pages stay **byte-identical**."},
					{"eyebrow":"A0-3","title":"Freeze Gate","metric":"0 leaks","tone":"purple","body":"Zero external network fetches."}
				]},
				{"type":"metric-strip","caption":"Health","items":[
					{"label":"Coverage","value":"100%","delta":"+93%","tone":"green","pct":100,"note":"Derived"},
					{"label":"Leaks","value":"0","delta":"Clean","tone":"amber","pct":100}
				]},
				{"type":"evidence-matrix","caption":"Ledger","rows":[
					{"claim":"All **91** goldens intact","level":"MEASURED","command":"bash conformance/run_go.sh","verdict":"PASS","detail":"SHA-1 verified"},
					{"claim":"Freeze clean","level":"MEASURED","verdict":"PASS"}
				]},
				{"type":"changelog","title":"Releases","releases":[
					{"version":"v0.16.0","date":"2026-12-03","summary":"Modern Web UI","entries":[
						{"kind":"added","text":"Ten native primitives with `+"`richinline`"+` formatting."},
						{"kind":"fixed","text":"Tabs ladder ceiling derived from CSS."}
					]}
				]},
				{"type":"diff-view","title":"Ladder diff","file":"primitive_css.json","mode":"unified","rows":[
					{"op":"del","line":"1","text":"max nth-of-type=8"},
					{"op":"add","line":"1","text":"max nth-of-type=24"}
				]},
				{"type":"arch-card","layer":"LAYER 1","name":"Primitive Engine","status":"LIVE","tone":"green","summary":"Renders declarative `+"`templates.json`"+` with **zero** CDN.","invariants":["A0-1","A0-3","A0-5"],"owner":"std-doc","dependencies":["internal/template"]},
				{"type":"presence-bar","room":"w001-room","status":"2 peers","peers":[
					{"name":"Captain","initials":"CP","role":"Lead","state":"reviewing","tone":"purple"},
					{"name":"Builder","initials":"W1","role":"UI","state":"active","tone":"green"}
				]}
			]
		}]
	}`)

	// Lint (static)
	fs, err := Lint(doc, lib)
	if err != nil {
		t.Fatalf("Lint: %v", err)
	}
	if len(fs) != 0 {
		t.Errorf("expected 0 static lint findings on 10-primitive showcase, got %d: %v", len(fs), fs)
	}

	// LintRendered (ARM 1 / 2 / 2.b / 2.c / 3)
	rfs, err := LintRendered(parseDoc(t, func() string {
		// Re-parse pristine copy because Publish mutates doc tree.
		b, _ := os.ReadFile(filepath.Join(repoRoot(t), "examples", "layer2-templates", "source.json"))
		return string(b)
	}()), lib)
	if err != nil {
		t.Fatalf("LintRendered(layer2-templates): %v", err)
	}
	if CountErrors(rfs) != 0 {
		t.Errorf("expected 0 LintRendered errors on layer2-templates, got: %v", rfs)
	}

	// Publish & verify modern native HTML/CSS markers
	pages, err := Publish(doc, "studio-slate", lib)
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	html := pages["showcase.html"]
	for _, want := range []string{
		"<details class='acc-item' name='acc-acc1'",
		"popovertarget='pop-pop1'",
		"<div id='pop-pop1' popover class='pop-card'>",
		"<dialog id='dlg-dlg1' class='dlg-modal'>",
		"<form method='dialog'>",
		"container-type:inline-size",
		"@container",
		"class='mstrip-bar'",
		"class='evmat'",
		"class='chg-rel'",
		"class='diff-wrap'",
		"class='arch-card",
		"data-cf-presence-room='w001-room'",
		"<strong>bold</strong>",
		"<em>italic</em>",
		"<code>code</code>",
		`<a href="https://example.com">safe</a>`,
		"oklch(",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("showcase.html missing expected modern marker %q", want)
		}
	}
	if strings.Contains(html, "std-doc-error") {
		t.Error("showcase.html contains std-doc-error")
	}

	// A0-3 Freeze security gate
	if err := gate.Enforce(pages); err != nil {
		t.Errorf("freeze security gate failed on modern showcase: %v", err)
	}
}

func TestLayer2_AllEightTemplatesPublishLintAndFreezeClean(t *testing.T) {
	lib := loadLib(t)
	srcPath := filepath.Join(repoRoot(t), "examples", "layer2-templates", "source.json")
	raw, err := os.ReadFile(srcPath)
	if err != nil {
		t.Fatalf("read layer2-templates fixture: %v", err)
	}

	// Confirm library defines all 8 canonical Layer-2 templates.
	tmpls, err := loadPageTemplates(lib)
	if err != nil {
		t.Fatalf("loadPageTemplates: %v", err)
	}
	expectedTemplates := []string{
		"decision-board", "rfc-decision", "architecture-review", "runbook",
		"status-report", "detective-findings", "onboarding-tour", "release-dossier",
	}
	for _, name := range expectedTemplates {
		if _, ok := tmpls[name]; !ok {
			t.Errorf("page_templates.json missing required Layer-2 template %q", name)
		}
	}

	doc, err := wire.ParseOrderedJSON(raw)
	if err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	fs, err := Lint(doc, lib)
	if err != nil {
		t.Fatalf("Lint: %v", err)
	}
	if CountErrors(fs) != 0 || CountWarns(fs) != 0 {
		t.Errorf("layer2-templates expected 0 lint errors/warns, got: %v", fs)
	}

	rfs, err := LintRendered(doc, lib)
	if err != nil {
		t.Fatalf("LintRendered: %v", err)
	}
	if CountErrors(rfs) != 0 {
		t.Errorf("layer2-templates expected 0 LintRendered errors, got: %v", rfs)
	}

	doc2, _ := wire.ParseOrderedJSON(raw)
	pages, err := Publish(doc2, "editorial-ink", lib)
	if err != nil {
		t.Fatalf("Publish(editorial-ink): %v", err)
	}
	for _, slug := range expectedTemplates {
		page, ok := pages[slug+".html"]
		if !ok {
			t.Errorf("missing rendered page %s.html", slug)
			continue
		}
		if strings.Contains(page, "std-doc-error") {
			t.Errorf("page %s.html rendered a std-doc-error", slug)
		}
	}
	if err := gate.Enforce(pages); err != nil {
		t.Errorf("freeze gate failed on layer2-templates: %v", err)
	}

	// RED check: missing required field on a new Layer-2 template fails loudly.
	badDoc := parseDoc(t, `{"title":"Bad","nodes":[{"slug":"x","title":"X","template":"rfc-decision","context":"only context"}]}`)
	if _, err := Publish(badDoc, "", lib); err == nil {
		t.Error("expected loud error when rfc-decision omits required 'options' field")
	}
}

func TestOKLCHStyles_DistinctAgnosticAndFreezeClean(t *testing.T) {
	lib := loadLib(t)
	newStyles := []string{"editorial-ink", "studio-slate"}
	baseRoot, err := lib.Style("techno-dark")
	if err != nil {
		t.Fatalf("lib.Style(techno-dark): %v", err)
	}
	basePages, err := Publish(loadCaseDoc(t, "flat"), "techno-dark", lib)
	if err != nil {
		t.Fatalf("Publish(techno-dark): %v", err)
	}

	for _, s := range newStyles {
		root, err := lib.Style(s)
		if err != nil {
			t.Fatalf("lib.Style(%s): %v", s, err)
		}
		if !strings.Contains(root, ":root{") || !strings.Contains(root, "oklch(") {
			t.Errorf("style %s must define :root{ with oklch() tokens", s)
		}
		pages, err := Publish(loadCaseDoc(t, "flat"), s, lib)
		if err != nil {
			t.Fatalf("Publish(%s): %v", s, err)
		}
		for name, basePage := range basePages {
			want := strings.Replace(basePage, baseRoot, root, 1)
			if pages[name] != want {
				t.Errorf("style %s: page %s differs from techno-dark by more than :root block", s, name)
			}
		}
		if err := gate.Enforce(pages); err != nil {
			t.Errorf("style %s failed freeze gate: %v", s, err)
		}
	}
}
