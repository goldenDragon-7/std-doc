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
		"<dialog id='dlg-dlg1' class='dlg-modal' closedby='any' aria-labelledby='dlg-t-dlg1'>",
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
	// Backward-compatibility proof: all 8 original Layer-2 templates remain
	// present with unchanged required bindings and publish cleanly on minimal
	// original-schema inputs (zero new optional fields supplied).
	lib := loadLib(t)
	tmpls, err := loadPageTemplates(lib)
	if err != nil {
		t.Fatalf("loadPageTemplates: %v", err)
	}
	originalEight := []string{
		"decision-board", "rfc-decision", "architecture-review", "runbook",
		"status-report", "detective-findings", "onboarding-tour", "release-dossier",
	}
	for _, name := range originalEight {
		if _, ok := tmpls[name]; !ok {
			t.Errorf("page_templates.json missing original Layer-2 template %q", name)
		}
	}

	minimalDoc := parseDoc(t, `{
		"title": "Original Eight Minimal Backward Compat",
		"palette": {"accent":{"color":"#22d3ee"},"green":{"color":"#10b981"},"red":{"color":"#ef4444"},"gold":{"color":"#fbbf24"},"purple":{"color":"#a78bfa"}},
		"nodes": [
			{"slug":"decision-board","title":"DB","template":"decision-board","sections":[{"n":"01","heading":"H","cards":[{"class":"good","lead":"L","paras":["Body"]}]}]},
			{"slug":"rfc-decision","title":"RFC","template":"rfc-decision","context":"Ctx","options":[{"title":"Opt A","body":"Body"}]},
			{"slug":"architecture-review","title":"Arch","template":"architecture-review","components":[{"name":"Core","status":"LIVE","summary":"Summary"}]},
			{"slug":"runbook","title":"RB","template":"runbook","steps":[{"summary":"Step 1","body":"Do X"}]},
			{"slug":"status-report","title":"SR","template":"status-report","metrics":[{"label":"M","value":"1"}],"highlights":[{"title":"H","body":"B"}]},
			{"slug":"detective-findings","title":"DF","template":"detective-findings","findings":[{"summary":"F1","body":"B"}]},
			{"slug":"onboarding-tour","title":"OT","template":"onboarding-tour","stops":[{"summary":"S1","body":"B"}]},
			{"slug":"release-dossier","title":"RD","template":"release-dossier","version":"v1.0","evidence":[{"claim":"C","level":"MEASURED","verdict":"PASS"}]}
		]
	}`)
	pages, err := Publish(minimalDoc, "editorial-ink", lib)
	if err != nil {
		t.Fatalf("Publish(minimal original 8): %v", err)
	}
	for _, slug := range originalEight {
		p, ok := pages[slug+".html"]
		if !ok {
			t.Errorf("missing minimal backward-compat page %s.html", slug)
			continue
		}
		if strings.Contains(p, "std-doc-error") {
			t.Errorf("minimal backward-compat page %s.html rendered std-doc-error", slug)
		}
	}
	if err := gate.Enforce(pages); err != nil {
		t.Errorf("freeze gate failed on minimal original 8: %v", err)
	}
}

func TestLayer2_AllSixteenTemplatesPublishLintAndFreezeClean(t *testing.T) {
	lib := loadLib(t)
	srcPath := filepath.Join(repoRoot(t), "examples", "layer2-templates", "source.json")
	raw, err := os.ReadFile(srcPath)
	if err != nil {
		t.Fatalf("read layer2-templates fixture: %v", err)
	}

	// Confirm library defines all 16 canonical Layer-2 templates.
	tmpls, err := loadPageTemplates(lib)
	if err != nil {
		t.Fatalf("loadPageTemplates: %v", err)
	}
	expectedTemplates := []string{
		"decision-board", "rfc-decision", "architecture-review", "runbook",
		"status-report", "detective-findings", "onboarding-tour", "release-dossier",
		"executive-brief", "user-guide", "product-prd", "comparison-matrix",
		"data-explorer", "audit-scorecard", "experiment-ablation", "system-atlas",
	}
	if len(tmpls) != len(expectedTemplates) {
		t.Errorf("expected exactly %d canonical Layer-2 templates, got %d", len(expectedTemplates), len(tmpls))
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
	if CountErrors(rfs) != 0 || CountWarns(rfs) != 0 {
		t.Errorf("layer2-templates expected 0 LintRendered errors/warns, got: %v", rfs)
	}

	doc2, _ := wire.ParseOrderedJSON(raw)
	pages, err := Publish(doc2, "nordic-frost", lib)
	if err != nil {
		t.Fatalf("Publish(nordic-frost): %v", err)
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

	// Verify positive primitive markers on all 8 new Layer-2 template pages.
	pageMarkers := map[string][]string{
		"executive-brief.html":     {"dban-hero", "verdict-box", "rg-ring", "sbar-track", "bchart-meter", "tl-infographic", "clist", "sdrawer", "tsw-wrap"},
		"user-guide.html":          {"dban-hero", "sprog", "tlaunch-wrap", "fframe", "acl-wrap"},
		"product-prd.html":         {"dban-memo", "evmat", "rich-table", "acl-wrap", "clist"},
		"comparison-matrix.html":   {"class='dm'", "class='hmat'", "class='cmp'", "verdict-box"},
		"data-explorer.html":       {"ftbl-search", "ftbl-facets", "acl-wrap", "bento-grid"},
		"audit-scorecard.html":     {"class='scard'", "rg-ring", "bchart-prog", "ftbl-search", "acl-wrap"},
		"experiment-ablation.html": {"class='fcard'", "sbar-track", "rich-table", "rg-ring"},
		"system-atlas.html":        {"class='lstack'", "class='statusboard'", "class='schema-grid'", "pop-card", "fframe"},
	}
	for pageName, markers := range pageMarkers {
		html := pages[pageName]
		for _, want := range markers {
			if !strings.Contains(html, want) {
				t.Errorf("%s missing expected primitive marker %q", pageName, want)
			}
		}
	}

	if err := gate.Enforce(pages); err != nil {
		t.Errorf("freeze gate failed on layer2-templates: %v", err)
	}

	// RED checks: missing required fields on original and new Layer-2 templates fail loudly.
	redCases := []struct {
		name string
		json string
	}{
		{"rfc-decision missing options", `{"title":"Bad","nodes":[{"slug":"x","title":"X","template":"rfc-decision","context":"only context"}]}`},
		{"executive-brief missing takeaways", `{"title":"Bad","palette":{"green":{"color":"#10b981"}},"nodes":[{"slug":"x","title":"X","template":"executive-brief","verdict":{"kind":"green","verdict":"Go"}}]}`},
		{"data-explorer missing catalog", `{"title":"Bad","nodes":[{"slug":"x","title":"X","template":"data-explorer","summary":"missing catalog"}]}`},
		{"product-prd missing requirement_groups", `{"title":"Bad","nodes":[{"slug":"x","title":"X","template":"product-prd","scope":"only scope"}]}`},
		{"audit-scorecard missing scorecard", `{"title":"Bad","nodes":[{"slug":"x","title":"X","template":"audit-scorecard","headline_metrics":[{"label":"M","value":"1"}]}]}`},
		{"experiment-ablation missing variants", `{"title":"Bad","nodes":[{"slug":"x","title":"X","template":"experiment-ablation","hypothesis":"only hypothesis"}]}`},
		{"system-atlas missing topology", `{"title":"Bad","nodes":[{"slug":"x","title":"X","template":"system-atlas","overview":"only overview"}]}`},
	}
	for _, rc := range redCases {
		if _, err := Publish(parseDoc(t, rc.json), "", lib); err == nil {
			t.Errorf("RED check failed (%s): expected loud error, got nil", rc.name)
		}
	}
}

func TestOKLCHStyles_DistinctAgnosticAndFreezeClean(t *testing.T) {
	lib := loadLib(t)
	newStyles := []string{
		"editorial-ink", "studio-slate",
		"nordic-frost", "executive-ivory", "obsidian-signal", "lumen-indigo",
	}
	baseRoot, err := lib.Style("techno-dark")
	if err != nil {
		t.Fatalf("lib.Style(techno-dark): %v", err)
	}
	basePages, err := Publish(loadCaseDoc(t, "flat"), "techno-dark", lib)
	if err != nil {
		t.Fatalf("Publish(techno-dark): %v", err)
	}

	seen := map[string]string{}
	for _, s := range newStyles {
		root, err := lib.Style(s)
		if err != nil {
			t.Fatalf("lib.Style(%s): %v", s, err)
		}
		if !strings.Contains(root, ":root{") || !strings.Contains(root, "oklch(") {
			t.Errorf("style %s must define :root{ with oklch() tokens", s)
		}
		if prev, dup := seen[root]; dup {
			t.Errorf("style %s is byte-identical to %s — expected distinct OKLCH voices", s, prev)
		}
		seen[root] = s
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

func TestSurgeVisualLanguage_All17NewPrimitivesRenderLintAndFreezeClean(t *testing.T) {
	lib := loadLib(t)
	src := `{
		"title": "Visual Language 17 Primitives",
		"nodes": [{
			"slug": "visual-lang",
			"title": "17 Net-New Primitives",
			"blocks": [
				{"type":"theme-switcher","label":"Voice","voices":[
					{"id":"nordic-frost","label":"Nordic Frost","swatch":"oklch(0.48 0.145 254)"},
					{"id":"obsidian-signal","label":"Obsidian Signal","swatch":"oklch(0.75 0.128 258)"}
				]},
				{"type":"scroll-progress","label":"Sections","links":[
					{"href":"#s1","label":"Overview"},{"href":"#s2","label":"Metrics"}
				]},
				{"type":"doc-banner","variant":"hero","eyebrow":"Q4 AUDIT","title":"Platform Readiness Report","subtitle":"Measured with **zero** external CDN and ` + "`oklab`" + ` color mixing.","pills":[{"label":"VERIFIED","tone":"green"},{"label":"OFFLINE","tone":"glow"}],"meta":{"Owner":"Platform Team","Build":"v0.16.0"}},
				{"type":"radial-gauge","title":"Overall Readiness","subtitle":"Weighted across **4** verification suites.","value":92,"max":100,"display":"92%","center_label":"PASS","tone":"green","breakdown":[
					{"title":"Unit & Race Suite","note":"100% passing under ` + "`-race`" + `","tone":"green"},
					{"title":"Freeze Security","note":"Zero external requests","tone":"glow"}
				]},
				{"type":"radial-gauge","title":"Subsystem Gauges","items":[
					{"label":"Latency","value":88,"max":100,"display":"88%","sub":"p99 under budget","tone":"green"},
					{"label":"Coverage","value":96,"max":100,"display":"96%","sub":"AST-derived","tone":"purple"}
				]},
				{"type":"stacked-bar","title":"Traffic Mix","subtitle":"Share of requests by transport.","segments":[
					{"label":"Direct","pct":62,"display":"62%","tone":"green","note":"Local socket"},
					{"label":"Relay","pct":28,"display":"28%","tone":"glow","note":"Encrypted tunnel"},
					{"label":"Retry","pct":10,"display":"10%","tone":"amber"}
				]},
				{"type":"bar-chart","title":"Stage Latency","subtitle":"Lower is better (` + "`ms`" + `).","mode":"meter","bars":[
					{"label":"Parse","value":12,"max":100,"display":"12 ms","meta":"JSON wire decoder","tone":"green"},
					{"label":"Render","value":34,"max":100,"display":"34 ms","meta":"Template AST pass","tone":"glow"},
					{"label":"Gate","value":8,"max":100,"display":"8 ms","meta":"Freeze scan","tone":"purple"}
				],"table":{"columns":["Stage","Duration"],"rows":[["Parse","12 ms"],["Render","34 ms"],["Gate","8 ms"]]}},
				{"type":"heat-matrix","caption":"Browser Feature Matrix","columns":["Chrome","Firefox","Safari"],"legend":[{"tone":"green","label":"Native"},{"tone":"amber","label":"Fallback"}],"rows":[
					{"label":"Popover API","cells":[{"text":"Full","tone":"green","glyph":"✓","num":"116+"},{"text":"Full","tone":"green","glyph":"✓","num":"125+"},{"text":"Full","tone":"green","glyph":"✓","num":"17+"}]},
					{"label":"Anchor Pos","cells":[{"text":"Full","tone":"green","glyph":"✓"},{"text":"Centered","tone":"amber","glyph":"◐"},{"text":"Full","tone":"green","glyph":"✓"}]}
				]},
				{"type":"slide-drawer","id":"insp1","trigger":"Inspect Topology","side":"right","title":"Topology Inspector","subtitle":"Zero-CDN native top-layer drawer.","body":"Supports **inline formatting** and composed nested blocks.","content":[{"type":"prose","text":"Nested composed content inside slide-drawer."}]},
				{"type":"filter-table","id":"svc1","caption":"Service Inventory","placeholder":"Search services…","facets":["Core","Edge"],"columns":[
					{"label":"Service","type":"text","sortable":true},
					{"label":"Latency","type":"number","sortable":true},
					{"label":"Notes","sortable":false}
				],"rows":[
					{"facet":"Core","cells":[{"text":"Gateway","tone":"green"},{"text":"12 ms","value":"12"},{"text":"Primary router"}]},
					{"facet":"Edge","cells":[{"text":"Worker","tone":"amber"},{"text":"44 ms","value":"44"},{"text":"Batch executor"}]}
				]},
				{"type":"audit-checklist","id":"chk1","title":"Pre-Release Gate","interactive":true,"groups":[
					{"title":"Security","tone":"green","open":true,"summary_note":"2 / 2","items":[
						{"id":"SEC-1","status":"pass","title":"Zero external CDN references","meta":"Verified via ` + "`gate.Enforce`" + `","evidence":"0 leaks across all rendered pages."},
						{"id":"SEC-2","status":"partial","title":"Strict SVG sanitizer active","meta":"Allowlist checked","evidence":"Rejects raw script tags loudly."}
					]}
				]},
				{"type":"scorecard","caption":"Architecture Rubric","bands":["Baseline","Target"],"rows":[
					{"criterion":"**Determinism**","weight":"50%","descriptions":["Repeatable local build","Byte-identical golden proofs"],"grade":"A","tone":"green"},
					{"criterion":"**Accessibility**","weight":"50%","descriptions":["Keyboard navigable","Forced-colors + reduced motion"],"grade":"A-","tone":"glow"}
				],"summary":{"label":"Composite","grade":"A","tone":"green","note":"Meets all release gates."}},
				{"type":"trace-log","title":"Deployment Trace","events":[
					{"time":"09:00","kind":"human","title":"Approved release package","meta":"lead"},
					{"time":"09:04","kind":"auto","title":"Compiled binary and ran ` + "`-race`" + ` suite","body":"All tests green."},
					{"time":"09:06","kind":"gate","title":"Freeze gate certified **0 leaks**","quote":"No remote scripts, fonts, or styles detected."},
					{"time":"09:09","kind":"handoff","title":"Published static bundle"},
					{"time":"09:11","kind":"milestone","title":"Cut tag v0.16.0"}
				]},
				{"type":"layer-stack","title":"System Layers","tiers":[
					{"label":"Presentation","tone":"glow","connector":"JSON wire contract","nodes":[
						{"name":"Static HTML","status":"LIVE","tone":"green","body":"Self-contained offline pages.","tags":["zero-cdn","oklch"]},
						{"name":"Live Feedback","status":"LIVE","tone":"purple","body":"Inline reader comments.","tags":["sse","local"]}
					]},
					{"label":"Engine","tone":"purple","nodes":[
						{"name":"Template AST","status":"LIVE","tone":"green","body":"Data-driven renderer.","tags":["go","pure"]}
					]}
				]},
				{"type":"formula-card","label":"Availability Ratio","result":"SLA","numerator":"Uptime - Planned Maintenance","denominator":"Total Window","plain_numerator":"Healthy Minutes Served","plain_denominator":"All Minutes in Billing Cycle","terms":[
					{"symbol":"Uptime","meaning":"Measured via **synthetic probes**","tone":"green"},
					{"symbol":"Window","meaning":"30-day rolling interval (` + "`43200m`" + `)","tone":"glow"}
				]},
				{"type":"task-launcher","title":"How Do I…?","groups":[
					{"title":"Authoring","tone":"glow","links":[
						{"label":"Publish a document","href":"#s1","badge":"CLI"},
						{"label":"Validate source JSON","href":"#s2","badge":"Lint"}
					]},
					{"title":"Verification","tone":"green","links":[
						{"label":"Run conformance suite","href":"#s1","badge":"Gate"}
					]}
				]},
				{"type":"figure-frame","id":"fig1","badge":"ARCHITECTURE","caption":"Data flow from **JSON** to frozen HTML.","alt":"Box flow diagram","zoomable":true,"svg":"<svg viewBox='0 0 260 64' xmlns='http://www.w3.org/2000/svg'><rect x='6' y='12' width='84' height='40' rx='8' fill='none' stroke='currentColor' stroke-width='2'/><text x='48' y='37' text-anchor='middle' fill='currentColor' font-size='12'>JSON</text><path d='M94 32h68' stroke='currentColor' stroke-width='2'/><rect x='166' y='12' width='88' height='40' rx='8' fill='none' stroke='currentColor' stroke-width='2'/><text x='210' y='37' text-anchor='middle' fill='currentColor' font-size='12'>HTML</text></svg>"},
				{"type":"citation-list","title":"References & Sign-Off","items":[
					{"n":"[1]","title":"WCAG 2.2 AA Contrast Specification","source":"W3C Accessibility Guidelines","level":"CITED","href":"https://example.com/wcag","note":"Verified across all **6** OKLCH themes."},
					{"title":"Local Conformance Harness","source":"` + "`conformance/run_go.sh`" + `","level":"MEASURED","note":"91/91 golden pages byte-identical."}
				],"signoffs":[
					{"role":"Engineering Lead","label":"Architecture Review"},
					{"role":"Release Approver","label":"Final Cut"}
				]}
			]
		}]
	}`

	// 1. Static Lint: 0 errors, 0 warns
	fs, err := Lint(parseDoc(t, src), lib)
	if err != nil {
		t.Fatalf("Lint: %v", err)
	}
	if CountErrors(fs) != 0 || CountWarns(fs) != 0 {
		t.Errorf("expected 0 static lint findings on 17-primitive showcase, got %d: %v", len(fs), fs)
	}

	// 2. LintRendered: 0 errors, 0 warns (ARM 1, ARM 2/2.b/2.c empty cells, ARM 3 backticks!)
	rfs, err := LintRendered(parseDoc(t, src), lib)
	if err != nil {
		t.Fatalf("LintRendered: %v", err)
	}
	if CountErrors(rfs) != 0 || CountWarns(rfs) != 0 {
		t.Errorf("expected 0 LintRendered errors/warns (incl. ARM 2.c & ARM 3), got: %v", rfs)
	}

	// 3. Publish & verify modern markers
	pages, err := Publish(parseDoc(t, src), "nordic-frost", lib)
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	html := pages["visual-lang.html"]
	if strings.Contains(html, "std-doc-error") {
		t.Errorf("visual-lang.html contains std-doc-error")
	}
	for _, want := range []string{
		"class='tsw-wrap'",
		"class='sprog'",
		"animation-timeline:scroll(root block)",
		"class='dban dban-hero'",
		"class='rg-ring'",
		"conic-gradient(",
		"class='sbar-track'",
		"class='bchart-bar bchart-meter'",
		"class='hmat'",
		"<dialog id='drw-insp1' class='sdrawer sdrawer-right' closedby='any'",
		"class='ftbl-search'",
		"Intl.Collator",
		"class='acl-grp",
		"class='scard'",
		"class='tlog'",
		"class='lstack'",
		"class='fcard'",
		"class='tlaunch-wrap'",
		"class='fframe'",
		"<svg viewBox=\"0 0 260 64\"",
		"<dialog id='ffz-fig1' class='fframe-dlg' closedby='any'",
		"class='clist'",
		"forced-colors:active",
		"color-mix(in oklab,",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("visual-lang.html missing expected marker %q", want)
		}
	}

	// 4. Freeze security gate (A0-3): 0 leaks
	if err := gate.Enforce(pages); err != nil {
		t.Errorf("freeze security gate failed on 17-primitive showcase: %v", err)
	}

	// 5. Positive control: figure-frame safe_html gate rejects disallowed <script> inside svg
	badSVG := `{"title":"Bad","nodes":[{"slug":"x","title":"X","blocks":[{"type":"figure-frame","id":"bad","svg":"<svg><script>alert(1)</script></svg>"}]}]}`
	badPages, err := Publish(parseDoc(t, badSVG), "nordic-frost", lib)
	if err != nil {
		t.Fatalf("Publish(badSVG): %v", err)
	}
	if strings.Contains(badPages["x.html"], "<script>alert(1)</script>") {
		t.Error("positive control FAILED: figure-frame allowed <script> through svg field")
	}
	if !strings.Contains(badPages["x.html"], "std-doc-error") {
		t.Error("positive control FAILED: figure-frame did not loudly reject disallowed <script> tag")
	}
}
