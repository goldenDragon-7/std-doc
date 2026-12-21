package core

import (
	"strings"
	"testing"

	"stddoc/internal/gate"
	"stddoc/internal/palette"
	"stddoc/internal/template"
	"stddoc/internal/wire"
)

func TestSecurity_B10_SlugPathTraversalRefusedInRender(t *testing.T) {
	lib := loadLib(t)
	badSlugs := []string{
		"../../pwn",
		"../escape",
		"sub/page",
		`sub\page`,
		"bad\x00slug",
		"..",
		".",
		"/etc/passwd",
		"C:pwn",
	}
	for _, bad := range badSlugs {
		doc, err := wire.ParseOrderedJSON([]byte(`{"title":"T","nodes":[{"slug":` + jsonQuote(bad) + `,"title":"X"}]}`))
		if err != nil {
			t.Fatalf("parse doc (%q): %v", bad, err)
		}
		if _, err := Publish(doc, "", lib); err == nil {
			t.Errorf("Publish must refuse path-traversal slug %q (even without Lint)", bad)
		}

		standalone, err := wire.ParseOrderedJSON([]byte(`{"title":"T","layout":"page","slug":` + jsonQuote(bad) + `,"blocks":[]}`))
		if err != nil {
			t.Fatalf("parse standalone (%q): %v", bad, err)
		}
		if _, _, err := RenderStandalone(standalone, lib); err == nil {
			t.Errorf("RenderStandalone must refuse path-traversal slug %q", bad)
		}
	}

	// Positive control: valid plain slug succeeds.
	good := parseDoc(t, `{"title":"T","nodes":[{"slug":"safe-page","title":"Safe"}]}`)
	if pages, err := Publish(good, "", lib); err != nil || pages["safe-page.html"] == "" {
		t.Fatalf("positive control failed for safe-page: err=%v", err)
	}
}

func jsonQuote(s string) string {
	b, _ := wire.MarshalCompact(s)
	return string(b)
}

func TestSecurity_B11_DiagramFlintSVGSanitized(t *testing.T) {
	lib := loadLib(t)
	reg, err := buildRegistry(lib)
	if err != nil {
		t.Fatalf("buildRegistry: %v", err)
	}

	attacks := []struct {
		name      string
		blockJSON string
		forbid    []string
	}{
		{
			name:      "flint_script_and_onload",
			blockJSON: `{"type":"diagram","dtype":"histogram","flint":"<svg><script>alert(1)</script><rect onload='alert(2)'/></svg>"}`,
			forbid:    []string{"<script", "onload="},
		},
		{
			name:      "svg_foreignObject",
			blockJSON: `{"type":"diagram","dtype":"histogram","svg":"<svg><foreignObject><body onload=alert(1)></body></foreignObject></svg>"}`,
			forbid:    []string{"<foreignObject", "<foreignobject", "onload="},
		},
		{
			name:      "source_javascript_href",
			blockJSON: `{"type":"diagram","dtype":"histogram","source":"<svg><a xlink:href='javascript:alert(1)'><text>x</text></a></svg>"}`,
			forbid:    []string{"javascript:"},
		},
		{
			name:      "flint_iframe_embed",
			blockJSON: `{"type":"diagram","dtype":"histogram","flint":"<svg><iframe src='https://evil.test'></iframe><object data='https://evil.test'></object><embed src='https://evil.test'></svg>"}`,
			forbid:    []string{"<iframe", "<object", "<embed"},
		},
	}

	for _, tc := range attacks {
		t.Run(tc.name, func(t *testing.T) {
			blk, err := wire.ParseOrderedJSON([]byte(tc.blockJSON))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			ctx := makeCtx(wire.NewOrderedMap(), reg, palette.New(wire.NewOrderedMap()))
			out, err := reg.Render("diagram", blk, ctx)
			if err != nil {
				t.Fatalf("reg.Render: %v", err)
			}
			if !strings.Contains(out, "std-doc-error") {
				t.Errorf("expected loud std-doc-error rejection, got:\n%s", out)
			}
			low := strings.ToLower(out)
			for _, f := range tc.forbid {
				if strings.Contains(low, strings.ToLower(f)) {
					t.Errorf("rendered HTML leaked forbidden %q:\n%s", f, out)
				}
			}
		})
	}

	// Live-bake output from flintBake must also be sanitized.
	fn := diagramRenderWith(loadDiagramEngineTable(lib.DiagramEnginesJSON), lib.FlintSVGs,
		func([]byte) (string, error) {
			return `<svg><script>alert(9)</script><rect onload="alert(10)"/></svg>`, nil
		})
	blk, _ := wire.ParseOrderedJSON([]byte(`{"type":"diagram","dtype":"histogram","engine":"flint","spec":{"data":{"values":[{"x":1}]}}}`))
	ctx := makeCtx(wire.NewOrderedMap(), reg, palette.New(wire.NewOrderedMap()))
	if out, err := fn(blk, ctx); err == nil || strings.Contains(out, "<script") {
		t.Fatalf("live bake XSS must be rejected, got err=%v out=%s", err, out)
	}

	// Positive control: safe Flint SVG still renders.
	good := renderDiagram(t, `{"type":"diagram","dtype":"histogram","label":"ok","flint":"<svg xmlns='http://www.w3.org/2000/svg' width='20' height='20'><rect width='20' height='20'/></svg>"}`)
	if !strings.Contains(good, "<svg") || !strings.Contains(good, "<rect") || strings.Contains(good, "std-doc-error") {
		t.Fatalf("positive control failed for safe Flint SVG:\n%s", good)
	}
}

func TestSecurity_B12_CanvasSnapshotSVGSanitized(t *testing.T) {
	attacks := []struct {
		name      string
		blockJSON string
		forbid    []string
	}{
		{
			name:      "script_tag",
			blockJSON: `{"type":"canvas","id":"c1","snapshot":"<script>alert(3)</script>"}`,
			forbid:    []string{"<script"},
		},
		{
			name:      "img_onerror",
			blockJSON: `{"type":"canvas","id":"c2","snapshot":"<img src=x onerror=alert(4)>"}`,
			forbid:    []string{"<img", "onerror="},
		},
		{
			name:      "svg_onload",
			blockJSON: `{"type":"canvas","id":"c3","snapshot":"<svg><rect onload='alert(5)'/></svg>"}`,
			forbid:    []string{"onload="},
		},
	}

	for _, tc := range attacks {
		t.Run(tc.name, func(t *testing.T) {
			out := renderCanvas(t, tc.blockJSON)
			if !strings.Contains(out, "std-doc-error") {
				t.Errorf("expected std-doc-error on unsafe snapshot, got:\n%s", out)
			}
			low := strings.ToLower(out)
			for _, f := range tc.forbid {
				if strings.Contains(low, strings.ToLower(f)) {
					t.Errorf("canvas HTML leaked forbidden %q:\n%s", f, out)
				}
			}
		})
	}

	// Positive control: safe SVG snapshot renders inside canvas-snapshot.
	good := renderCanvas(t, `{"type":"canvas","id":"c4","snapshot":"<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 10 10'><rect width='10' height='10'/></svg>"}`)
	if !strings.Contains(good, "<div class='canvas-snapshot' hidden><svg") || strings.Contains(good, "std-doc-error") {
		t.Fatalf("positive control failed for safe canvas snapshot:\n%s", good)
	}
}

func TestSecurity_B13_OnclickNoJSStringBreakout(t *testing.T) {
	lib := loadLib(t)
	payload := `x');alert(1);//`
	doc := parseDoc(t, `{
		"title": "B13",
		"nodes": [{
			"slug": "b13",
			"title": "B13",
			"blocks": [
				{"type":"dialog-detail","id":`+jsonQuote(payload)+`,"title":"D"},
				{"type":"slide-drawer","id":`+jsonQuote(payload)+`,"title":"S"},
				{"type":"figure-frame","id":`+jsonQuote(payload)+`,"zoomable":true,"ascii":"[box]"}
			]
		}]
	}`)
	pages, err := Publish(doc, "", lib)
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	html := pages["b13.html"]
	if strings.Contains(html, "getElementById('dlg-") ||
		strings.Contains(html, "getElementById('drw-") ||
		strings.Contains(html, "getElementById('ffz-") {
		t.Errorf("inline JS string interpolation of id must be removed:\n%s", html)
	}
	for _, want := range []string{
		"data-cf-dlg='dlg-x&#x27;);alert(1);//'",
		"data-cf-dlg='drw-x&#x27;);alert(1);//'",
		"data-cf-dlg='ffz-x&#x27;);alert(1);//'",
		"document.getElementById(this.dataset.cfDlg)",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("expected safe data-cf-dlg lookup %q in rendered HTML", want)
		}
	}
}

func TestSecurity_B14_FigureFrameSafeSrc(t *testing.T) {
	lib := loadLib(t)
	badSrcs := []string{
		"javascript:alert(6)",
		"JaVaScRiPt:alert(6)",
		"java\tscript:alert(6)",
		"vbscript:msgbox(1)",
		"data:text/html,<script>alert(1)</script>",
		"data:image/svg+xml,<svg onload=alert(1)/>",
		"//evil.test/x.png",
	}
	for _, bad := range badSrcs {
		doc := parseDoc(t, `{
			"title": "B14",
			"nodes": [{
				"slug": "b14",
				"title": "B14",
				"blocks": [{"type":"figure-frame","id":"f1","zoomable":true,"src":`+jsonQuote(bad)+`}]
			}]
		}`)
		// Lint must catch it.
		fs, err := Lint(doc, lib)
		if err != nil {
			t.Fatalf("Lint(%q): %v", bad, err)
		}
		if CountErrors(fs) == 0 {
			t.Errorf("Lint must error on unsafe figure-frame src %q", bad)
		}
		// Publish (even without Lint) must NEVER emit src='javascript:...' etc.
		pages, err := Publish(parseDoc(t, `{
			"title": "B14",
			"nodes": [{
				"slug": "b14",
				"title": "B14",
				"blocks": [{"type":"figure-frame","id":"f1","zoomable":true,"src":`+jsonQuote(bad)+`}]
			}]
		}`), "", lib)
		if err != nil {
			t.Fatalf("Publish(%q): %v", bad, err)
		}
		html := pages["b14.html"]
		low := strings.ToLower(html)
		if strings.Contains(low, "src='javascript:") || strings.Contains(low, `src="javascript:`) ||
			strings.Contains(low, "src='vbscript:") || strings.Contains(low, "src='data:text/html") ||
			strings.Contains(low, "src='//") {
			t.Errorf("figure-frame leaked unsafe src %q in HTML:\n%s", bad, html)
		}
		if !strings.Contains(html, "std-doc-error") {
			t.Errorf("figure-frame must emit loud std-doc-error on %q", bad)
		}
	}

	// Positive controls: relative path, https://, and raster data:image/png;base64
	for _, good := range []string{
		"assets/diagram.png",
		"https://example.com/chart.png",
		"data:image/png;base64,iVBORw0KGgo=",
	} {
		doc := parseDoc(t, `{
			"title": "B14ok",
			"nodes": [{
				"slug": "b14ok",
				"title": "B14ok",
				"blocks": [{"type":"figure-frame","id":"f1","src":`+jsonQuote(good)+`}]
			}]
		}`)
		pages, err := Publish(doc, "", lib)
		if err != nil {
			t.Fatalf("Publish(%q): %v", good, err)
		}
		if !strings.Contains(pages["b14ok.html"], "<img class='fframe-img' src='"+good+"'") {
			t.Errorf("positive control %q failed to render <img>", good)
		}
	}
}

func TestSecurity_B21_D2QuoteEscaping(t *testing.T) {
	ctx := &template.Ctx{Palette: palette.New(wire.NewOrderedMap())}

	stBlk := parseDoc(t, `{
		"type": "statetrack",
		"states": [{"id": "s1"}, {"id": "s2"}],
		"transitions": [["s1", "s2", "say \"hi\"\nline2\\end"]]
	}`)
	stSrc, err := statetrackSource(stBlk, ctx)
	if err != nil {
		t.Fatalf("statetrackSource: %v", err)
	}
	if !strings.Contains(stSrc, `say \"hi\"\nline2\\end`) {
		t.Errorf("statetrackSource did not escape quote/backslash/newline properly:\n%s", stSrc)
	}
	if svg := renderD2SVG(stSrc); !strings.Contains(svg, "<svg") {
		t.Errorf("escaped statetrack D2 source failed to compile:\n%s", stSrc)
	}

	swBlk := parseDoc(t, `{
		"type": "swimlane",
		"lanes": [{"name": "lane \"A\"\\1", "steps": ["step\n\"one\""]}]
	}`)
	swSrc, err := swimlaneSource(swBlk, ctx)
	if err != nil {
		t.Fatalf("swimlaneSource: %v", err)
	}
	if !strings.Contains(swSrc, `"lane \"A\"\\1"`) || !strings.Contains(swSrc, `"step\n\"one\""`) {
		t.Errorf("swimlaneSource did not escape quote/backslash/newline properly:\n%s", swSrc)
	}
	if svg := renderD2SVG(swSrc); !strings.Contains(svg, "<svg") {
		t.Errorf("escaped swimlane D2 source failed to compile:\n%s", swSrc)
	}
}

func TestSecurity_B22_SearchIndexRootAndSafeHref(t *testing.T) {
	lib := loadLib(t)
	doc := parseDoc(t, `{
		"title": "MainDocTitle",
		"root": {
			"title": "RootTitleTok",
			"subtitle": "RootSubTok",
			"summary": "RootSumTok",
			"facets": {"Owner": "FacetOwnerTok"},
			"diagrams": [{"caption": "RootDiagCapTok", "ascii": "RootAsciiTok"}]
		},
		"nodes": [{
			"slug": "x' onmouseover='alert(1)",
			"title": "Crafted",
			"sections": [{"name": "Sec"}]
		}]
	}`)
	entries := SearchIndexWithLib(doc, lib)

	var indexEntry *SearchEntry
	var craftedEntry *SearchEntry
	for i := range entries {
		switch entries[i].Slug {
		case "index":
			indexEntry = &entries[i]
		default:
			craftedEntry = &entries[i]
		}
	}
	if indexEntry == nil || indexEntry.URL != "index.html" {
		t.Fatalf("expected index.html entry even when root.blocks is empty; got %+v", entries)
	}
	for _, tok := range []string{"maindoctitle", "roottitletok", "rootsubtok", "rootsumtok", "facetownertok", "rootdiagcaptok", "rootasciitok"} {
		if !strings.Contains(indexEntry.Text, tok) {
			t.Errorf("index.html search entry missing %q in %q", tok, indexEntry.Text)
		}
	}

	if craftedEntry == nil {
		t.Fatal("expected crafted node entry")
	}
	for _, bad := range []string{"'", `"`, "<", ">", " "} {
		if strings.Contains(craftedEntry.URL, bad) {
			t.Errorf("search entry URL leaked unescaped %q: %q", bad, craftedEntry.URL)
		}
		if len(craftedEntry.Sections) > 0 && strings.Contains(craftedEntry.Sections[0].Anchor, bad) {
			t.Errorf("search section Anchor leaked unescaped %q: %q", bad, craftedEntry.Sections[0].Anchor)
		}
	}
	if !strings.Contains(craftedEntry.URL, "%27") {
		t.Errorf("expected percent-encoded %%27 in URL, got %q", craftedEntry.URL)
	}
}

func TestSecurity_B27_ThemeSwitcherSelfContainedAndScoped(t *testing.T) {
	lib := loadLib(t)

	// 1. Default layout page with theme-switcher
	docDefault := parseDoc(t, `{
		"title": "TSW Default",
		"nodes": [{
			"slug": "tsw",
			"title": "Switcher",
			"blocks": [{"type":"theme-switcher","label":"Voice"}]
		}]
	}`)
	pagesDefault, err := Publish(docDefault, "nordic-frost", lib)
	if err != nil {
		t.Fatalf("Publish default: %v", err)
	}
	htmlDefault := pagesDefault["tsw.html"]
	for _, voice := range []string{
		"techno-dark", "parchment-light", "playful",
		"editorial-ink", "studio-slate", "nordic-frost",
		"executive-ivory", "obsidian-signal", "lumen-indigo",
	} {
		if !strings.Contains(htmlDefault, `[data-style="`+voice+`"]`) {
			t.Errorf("page with theme-switcher missing inlined [data-style=%q] CSS", voice)
		}
	}
	if !strings.Contains(htmlDefault, `html[data-style]:not([data-style="custom"]):not([data-style="_page"]) body`) {
		t.Error("page with theme-switcher missing scoped html[data-style] body rule")
	}
	if !strings.Contains(htmlDefault, "stddoc-style:") {
		t.Error("theme-switcher script must use per-doc scoped stddoc-style: key")
	}
	if strings.Contains(htmlDefault, "localStorage.setItem('stddoc-style'") {
		t.Error("theme-switcher script must NOT write to unscoped global localStorage['stddoc-style']")
	}
	if leaks := gate.Scan(htmlDefault); len(leaks) != 0 {
		t.Errorf("theme-switcher page must stay freeze-clean, got leaks: %v", leaks)
	}

	// 2. LayoutDef path (split) + Standalone path
	docSplit := parseDoc(t, `{
		"title": "TSW Split",
		"layout": "split",
		"nodes": [{
			"slug": "tsw",
			"title": "Switcher",
			"blocks": [{"type":"theme-switcher","label":"Voice"}]
		}]
	}`)
	pagesSplit, err := Publish(docSplit, "nordic-frost", lib)
	if err != nil {
		t.Fatalf("Publish split: %v", err)
	}
	if !strings.Contains(pagesSplit["tsw.html"], `[data-style="obsidian-signal"]`) {
		t.Error("split layout page with theme-switcher missing inlined [data-style] CSS")
	}

	standalone := parseDoc(t, `{
		"title": "TSW Standalone",
		"layout": "page",
		"slug": "tsw-page",
		"blocks": [{"type":"theme-switcher","label":"Voice"}]
	}`)
	standaloneHTML, _, err := RenderStandalone(standalone, lib)
	if err != nil {
		t.Fatalf("RenderStandalone: %v", err)
	}
	if !strings.Contains(standaloneHTML, `[data-style="nordic-frost"]`) {
		t.Error("standalone page with theme-switcher missing inlined [data-style] CSS")
	}

	// 3. Positive control: page WITHOUT theme-switcher gets zero extra [data-style=] CSS
	plain := parseDoc(t, `{"title":"Plain","nodes":[{"slug":"p","title":"P","blocks":[{"type":"prose","text":"hi"}]}]}`)
	plainPages, err := Publish(plain, "nordic-frost", lib)
	if err != nil {
		t.Fatalf("Publish plain: %v", err)
	}
	if strings.Contains(plainPages["p.html"], `[data-style="nordic-frost"]`) {
		t.Error("plain page without theme-switcher should not inline style-lock rules")
	}
}

func TestSecurity_BUGW2_1_ActionDOMXSSRejected(t *testing.T) {
	lib := loadLib(t)
	attacks := []struct {
		name      string
		blockJSON string
		forbid    string
	}{
		{
			name:      "idle_text_img_onerror",
			blockJSON: `{"type":"action","idle_text":"<img src=x onerror=alert(1)>"}`,
			forbid:    "onerror=alert(1)",
		},
		{
			name:      "done_text_script",
			blockJSON: `{"type":"action","done_text":"<script>alert(1)</script>"}`,
			forbid:    "<script>alert(1)</script>",
		},
		{
			name:      "step_detail_svg_onload",
			blockJSON: `{"type":"action","steps":[{"label":"s","detail":"<svg onload=alert(1)>"}]}`,
			forbid:    "onload=alert(1)",
		},
		{
			name:      "idle_text_iframe",
			blockJSON: `{"type":"action","idle_text":"<iframe src='https://evil.test'></iframe>"}`,
			forbid:    "<iframe",
		},
		{
			name:      "done_text_javascript_link",
			blockJSON: `{"type":"action","done_text":"<a href='javascript:alert(1)'>click</a>"}`,
			forbid:    "click</a>",
		},
		{
			name:      "step_detail_style_tag",
			blockJSON: `{"type":"action","steps":[{"label":"s","detail":"<style>body{display:none}</style>"}]}`,
			forbid:    "<style>body{display:none}</style>",
		},
	}

	for _, tc := range attacks {
		t.Run(tc.name, func(t *testing.T) {
			docJSON := `{"title":"Action XSS","nodes":[{"slug":"act","title":"Act","blocks":[` + tc.blockJSON + `]}]}`
			fs, err := Lint(parseDoc(t, docJSON), lib)
			if err != nil {
				t.Fatalf("Lint: %v", err)
			}
			if CountErrors(fs) == 0 {
				t.Errorf("Lint must reject unsafe action payload %s", tc.name)
			}

			rfs, err := LintRendered(parseDoc(t, docJSON), lib)
			if err != nil {
				t.Fatalf("LintRendered: %v", err)
			}
			if CountErrors(rfs) == 0 {
				t.Errorf("LintRendered must reject unsafe action payload %s", tc.name)
			}

			pages, err := Publish(parseDoc(t, docJSON), "", lib)
			if err != nil {
				t.Fatalf("Publish: %v", err)
			}
			html := pages["act.html"]
			if !strings.Contains(html, "std-doc-error") {
				t.Errorf("Publish must emit std-doc-error for unsafe action %s", tc.name)
			}
			if strings.Contains(html, "data-idle=") || strings.Contains(html, "data-done=") || strings.Contains(html, "data-detail=") {
				t.Errorf("Publish must NOT render action data-* attributes on unsafe payload %s", tc.name)
			}
			if strings.Contains(strings.ToLower(html), strings.ToLower(tc.forbid)) {
				t.Errorf("rendered HTML leaked payload %q:\n%s", tc.forbid, html)
			}
		})
	}

	// Positive controls: plain text and safe inline HTML (<code>) render cleanly.
	okDoc := `{
		"title": "Action OK",
		"nodes": [{
			"slug": "act-ok",
			"title": "Act OK",
			"blocks": [{
				"type": "action",
				"run_label": "Run",
				"idle_text": "IDLE — ready with <code>go test</code>",
				"done_text": "COMPLETED — <strong>all green</strong>",
				"steps": [{"label": "test", "detail": "run <em>unit</em> suite"}]
			}]
		}]
	}`
	if fs, err := Lint(parseDoc(t, okDoc), lib); err != nil || CountErrors(fs) != 0 {
		t.Fatalf("positive control Lint failed: err=%v fs=%v", err, fs)
	}
	pages, err := Publish(parseDoc(t, okDoc), "", lib)
	if err != nil {
		t.Fatalf("positive control Publish: %v", err)
	}
	if strings.Contains(pages["act-ok.html"], "std-doc-error") || !strings.Contains(pages["act-ok.html"], "class='act-btn'") {
		t.Fatalf("positive control failed to render action widget:\n%s", pages["act-ok.html"])
	}
}

func TestSecurity_BUGW2_4_UnsafeHrefRejectedAcrossPrimitivesAndSuite(t *testing.T) {
	lib := loadLib(t)
	badHrefs := []string{
		"javascript:alert(1)",
		"JaVaScRiPt:alert(1)",
		"java\tscript:alert(1)",
		"vbscript:msgbox(1)",
		"data:text/html,<script>alert(1)</script>",
		"//evil.example/pwn",
	}

	for _, bad := range badHrefs {
		q := jsonQuote(bad)
		docs := []struct {
			name string
			json string
		}{
			{
				name: "scroll-progress",
				json: `{"title":"T","nodes":[{"slug":"p","title":"P","blocks":[{"type":"scroll-progress","label":"Nav","links":[{"label":"X","href":` + q + `}]}]}]}`,
			},
			{
				name: "task-launcher",
				json: `{"title":"T","nodes":[{"slug":"p","title":"P","blocks":[{"type":"task-launcher","groups":[{"title":"G","links":[{"label":"X","href":` + q + `}]}]}]}]}`,
			},
			{
				name: "citation-list",
				json: `{"title":"T","nodes":[{"slug":"p","title":"P","blocks":[{"type":"citation-list","items":[{"title":"Ref","href":` + q + `}]}]}]}`,
			},
		}
		for _, tc := range docs {
			t.Run(tc.name+"_"+bad, func(t *testing.T) {
				fs, err := Lint(parseDoc(t, tc.json), lib)
				if err != nil {
					t.Fatalf("Lint: %v", err)
				}
				if CountErrors(fs) == 0 {
					t.Errorf("%s: Lint must error on unsafe href %q", tc.name, bad)
				}
				pages, err := Publish(parseDoc(t, tc.json), "", lib)
				if err != nil {
					t.Fatalf("Publish: %v", err)
				}
				html := pages["p.html"]
				if !strings.Contains(html, "std-doc-error") {
					t.Errorf("%s: Publish must emit std-doc-error on %q", tc.name, bad)
				}
				low := strings.ToLower(html)
				if strings.Contains(low, "href='javascript:") || strings.Contains(low, "href='vbscript:") ||
					strings.Contains(low, "href='data:") || strings.Contains(low, "href='//") {
					t.Errorf("%s leaked unsafe href %q in HTML:\n%s", tc.name, bad, html)
				}
			})
		}

		// Suite bar: Lint errors and Publish never emits unsafe href in cf-suite-bar.
		suiteDoc := `{"title":"S","suite":{"brand":"Suite","brand_href":` + q + `,"items":[{"id":"a","label":"Item","href":` + q + `}]},"nodes":[{"slug":"p","title":"P"}]}`
		sfs, err := Lint(parseDoc(t, suiteDoc), lib)
		if err != nil {
			t.Fatalf("Lint suite: %v", err)
		}
		if CountErrors(sfs) < 2 {
			t.Errorf("Lint must error on unsafe suite brand_href and item href %q, got %v", bad, sfs)
		}
		spages, err := Publish(parseDoc(t, suiteDoc), "", lib)
		if err != nil {
			t.Fatalf("Publish suite: %v", err)
		}
		lowSuite := strings.ToLower(spages["p.html"])
		if strings.Contains(lowSuite, "href='javascript:") || strings.Contains(lowSuite, "href='vbscript:") ||
			strings.Contains(lowSuite, "href='data:") || strings.Contains(lowSuite, "href='//") {
			t.Errorf("suite bar leaked unsafe href %q in HTML:\n%s", bad, spages["p.html"])
		}
	}

	// Positive controls for safe hrefs (relative, #fragment, https://, http://, mailto:).
	goodDoc := `{
		"title":"Safe Hrefs",
		"suite":{"brand":"Suite","brand_href":"../index.html","items":[{"id":"a","label":"Docs","href":"https://example.com/docs"}]},
		"nodes":[{
			"slug":"p",
			"title":"P",
			"blocks":[
				{"type":"scroll-progress","label":"Nav","links":[{"label":"Top","href":"#top"}]},
				{"type":"task-launcher","groups":[{"title":"G","links":[{"label":"Mail","href":"mailto:team@example.com"}]}]},
				{"type":"citation-list","items":[{"title":"Spec","href":"http://example.com/spec"}]}
			]
		}]
	}`
	if fs, err := Lint(parseDoc(t, goodDoc), lib); err != nil || CountErrors(fs) != 0 {
		t.Fatalf("positive control Lint failed: err=%v fs=%v", err, fs)
	}
	pages, err := Publish(parseDoc(t, goodDoc), "", lib)
	if err != nil {
		t.Fatalf("positive control Publish: %v", err)
	}
	html := pages["p.html"]
	for _, want := range []string{
		"href='../index.html'",
		"href='https://example.com/docs'",
		"href='#top'",
		"href='mailto:team@example.com'",
		"href='http://example.com/spec'",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("positive control missing %s", want)
		}
	}
}

func TestSecurity_Blocker1_SVGCSSEscapeAndCommentBypassRejected(t *testing.T) {
	lib := loadLib(t)
	reg, err := buildRegistry(lib)
	if err != nil {
		t.Fatalf("buildRegistry: %v", err)
	}
	ctx := makeCtx(wire.NewOrderedMap(), reg, palette.New(wire.NewOrderedMap()))

	payloads := []struct {
		name string
		svg  string
	}{
		{
			name: "hex_escape_url",
			svg:  `<svg style="background-image: \75 rl(http://127.0.0.1/exfil)"><rect width="10" height="10"/></svg>`,
		},
		{
			name: "css_comment_url",
			svg:  `<svg style="background-image: u/*c*/rl(http://127.0.0.1/exfil)"><rect width="10" height="10"/></svg>`,
		},
		{
			name: "multi_hex_escape_url",
			svg:  `<svg style="background-image: \75\72\6c(https://evil.test/exfil)"><rect width="10" height="10"/></svg>`,
		},
		{
			name: "escaped_data_scheme",
			svg:  `<svg style="background: \64 ata:text/html,evil"><rect width="10" height="10"/></svg>`,
		},
	}

	for _, tc := range payloads {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := sanitizeSVGFragment(tc.svg); err == nil {
				t.Errorf("sanitizeSVGFragment must reject CSS bypass %s: %s", tc.name, tc.svg)
			}

			diagBlk, err := wire.ParseOrderedJSON([]byte(`{"type":"diagram","dtype":"histogram","flint":` + jsonQuote(tc.svg) + `}`))
			if err != nil {
				t.Fatalf("parse diagram: %v", err)
			}
			diagOut, err := reg.Render("diagram", diagBlk, ctx)
			if err != nil {
				t.Fatalf("diagram Render: %v", err)
			}
			if !strings.Contains(diagOut, "std-doc-error") {
				t.Errorf("diagram must emit std-doc-error for %s, got:\n%s", tc.name, diagOut)
			}
			if strings.Contains(diagOut, "background-image") || strings.Contains(diagOut, "127.0.0.1") || strings.Contains(diagOut, "evil.test") {
				t.Errorf("diagram leaked SVG payload for %s:\n%s", tc.name, diagOut)
			}

			canvasOut := renderCanvas(t, `{"type":"canvas","id":"c-blk1","snapshot":`+jsonQuote(tc.svg)+`}`)
			if !strings.Contains(canvasOut, "std-doc-error") {
				t.Errorf("canvas snapshot must emit std-doc-error for %s, got:\n%s", tc.name, canvasOut)
			}
			if strings.Contains(canvasOut, "background-image") || strings.Contains(canvasOut, "127.0.0.1") || strings.Contains(canvasOut, "evil.test") {
				t.Errorf("canvas snapshot leaked SVG payload for %s:\n%s", tc.name, canvasOut)
			}
		})
	}

	// Positive controls: normal SVG style without escapes/comments/external refs renders cleanly.
	safeSVG := `<svg xmlns='http://www.w3.org/2000/svg' style='fill:red;opacity:0.8' viewBox='0 0 10 10'><rect width='10' height='10'/></svg>`
	if _, err := sanitizeSVGFragment(safeSVG); err != nil {
		t.Fatalf("positive control sanitizeSVGFragment failed: %v", err)
	}
	goodCanvas := renderCanvas(t, `{"type":"canvas","id":"c-ok","snapshot":`+jsonQuote(safeSVG)+`}`)
	if strings.Contains(goodCanvas, "std-doc-error") || !strings.Contains(goodCanvas, "<div class='canvas-snapshot' hidden><svg") {
		t.Fatalf("positive control canvas snapshot failed:\n%s", goodCanvas)
	}
}
