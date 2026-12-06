package core

import (
	"strings"
	"testing"

	"stddoc/internal/gate"
)

func TestSuiteBar_AllLayoutsAndByteIdentityWhenAbsent(t *testing.T) {
	lib := loadLib(t)

	suiteJSON := `{
		"brand": "std-doc",
		"brand_href": "../self-doc/index.html",
		"current": "visual-dictionary",
		"items": [
			{"id": "self-doc", "label": "Top Entrance", "href": "../self-doc/index.html"},
			{"id": "meet-std-doc", "label": "First-Run Tour", "href": "../meet-std-doc/index.html"},
			{"id": "visual-dictionary", "label": "Visual Dictionary", "href": "../visual-dictionary/walkthrough.html"},
			{"id": "hub", "label": "Host Hub", "href": "../../"}
		]
	}`

	cases := []struct {
		name      string
		extraRoot string
	}{
		{"left-nav-legacy", ``},
		{"left-nav", `"layout": "left-nav",`},
		{"top-nav", `"layout": "top-nav",`},
		{"dashboard", `"layout": "dashboard",`},
		{"tabbed", `"layout": "tabbed",`},
		{"guide", `"layout": "guide",`},
		{"pager-legacy", `"nav": "pager",`},
		{"pager-layout", `"layout": "pager",`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withoutSuite := `{
				"title": "Suite Test",
				` + tc.extraRoot + `
				"root": {"summary": "Intro"},
				"nodes": [{"slug": "intro", "title": "1 · Intro", "blocks": [{"type": "prose", "text": "Hello"}]}]
			}`
			withEmptyItems := `{
				"title": "Suite Test",
				` + tc.extraRoot + `
				"suite": {"brand": "std-doc", "items": []},
				"root": {"summary": "Intro"},
				"nodes": [{"slug": "intro", "title": "1 · Intro", "blocks": [{"type": "prose", "text": "Hello"}]}]
			}`
			withSuite := `{
				"title": "Suite Test",
				` + tc.extraRoot + `
				"suite": ` + suiteJSON + `,
				"root": {"summary": "Intro"},
				"nodes": [{"slug": "intro", "title": "1 · Intro", "blocks": [{"type": "prose", "text": "Hello"}]}]
			}`

			basePages, err := Publish(parseDoc(t, withoutSuite), "", lib)
			if err != nil {
				t.Fatalf("Publish withoutSuite: %v", err)
			}
			emptyPages, err := Publish(parseDoc(t, withEmptyItems), "", lib)
			if err != nil {
				t.Fatalf("Publish withEmptyItems: %v", err)
			}
			for _, p := range []string{"index.html", "intro.html"} {
				if basePages[p] != emptyPages[p] {
					t.Errorf("%s: empty suite.items must be byte-identical to absent suite", p)
				}
				if strings.Contains(basePages[p], "cf-suite-bar") {
					t.Errorf("%s: absent suite leaked cf-suite-bar CSS/HTML", p)
				}
			}

			suiteDoc := parseDoc(t, withSuite)
			if fs, err := Lint(suiteDoc, lib); err != nil || CountErrors(fs) != 0 || CountWarns(fs) != 0 {
				t.Fatalf("Lint with suite failed: err=%v fs=%v", err, fs)
			}
			pages, err := Publish(suiteDoc, "", lib)
			if err != nil {
				t.Fatalf("Publish withSuite: %v", err)
			}
			if err := gate.Enforce(pages); err != nil {
				t.Fatalf("freeze gate failed: %v", err)
			}
			for _, p := range []string{"index.html", "intro.html"} {
				html := pages[p]
				bodyIdx := strings.Index(html, "<body>")
				barIdx := strings.Index(html, "<nav class='cf-suite-bar' aria-label='Documentation suite'>")
				shellIdx := strings.Index(html, "<div class='shell")
				if bodyIdx < 0 || barIdx < 0 || shellIdx < 0 {
					t.Fatalf("%s: missing body/bar/shell markers (body=%d bar=%d shell=%d)", p, bodyIdx, barIdx, shellIdx)
				}
				if !(bodyIdx < barIdx && barIdx < shellIdx) {
					t.Errorf("%s: suite bar must sit immediately at start of <body> before <div class='shell'", p)
				}
				if !strings.Contains(html, "<a class='cf-sb-link active' href='../visual-dictionary/walkthrough.html' aria-current='page'>Visual Dictionary</a>") {
					t.Errorf("%s: active suite item missing aria-current='page' or active class", p)
				}
				if !strings.Contains(html, ".cf-suite-bar{position:relative;z-index:45") {
					t.Errorf("%s: missing position:relative suiteBarCSS", p)
				}
			}
		})
	}
}

func TestRootBlocks_LegacyAndLayoutIndexAndHideOutline(t *testing.T) {
	lib := loadLib(t)

	for _, layoutLine := range []string{``, `"layout": "top-nav",`, `"layout": "dashboard",`} {
		name := "legacy"
		if layoutLine != "" {
			name = strings.Trim(strings.Split(layoutLine, ":")[1], ` ",`)
		}
		t.Run(name, func(t *testing.T) {
			plainJSON := `{
				"title": "Entrance",
				` + layoutLine + `
				"root": {"summary": "Welcome"},
				"nodes": [{"slug": "guide", "title": "Guide", "blocks": [{"type": "prose", "text": "Body"}]}]
			}`
			withFalseHideJSON := `{
				"title": "Entrance",
				` + layoutLine + `
				"root": {"summary": "Welcome", "hide_outline": false},
				"nodes": [{"slug": "guide", "title": "Guide", "blocks": [{"type": "prose", "text": "Body"}]}]
			}`
			plainPages, err := Publish(parseDoc(t, plainJSON), "", lib)
			if err != nil {
				t.Fatalf("Publish plain: %v", err)
			}
			falsePages, err := Publish(parseDoc(t, withFalseHideJSON), "", lib)
			if err != nil {
				t.Fatalf("Publish hide_outline=false: %v", err)
			}
			if plainPages["index.html"] != falsePages["index.html"] {
				t.Errorf("hide_outline=false must be byte-identical to absent hide_outline")
			}

			// With root.blocks (using a primitive + utility tone + band + canvas) and hide_outline: true
			richJSON := `{
				"title": "Entrance",
				` + layoutLine + `
				"root": {
					"summary": "Welcome",
					"hide_outline": true,
					"blocks": [
						{"type": "subtitle", "text": "Curated suite entrance", "tone": "green", "tight": true},
						{"type": "band", "label": "Start Here", "content": [
							{"type": "bento-grid", "cards": [
								{"eyebrow": "KIT 1", "title": "First-Run Tour", "metric": "11 stops", "tone": "green", "body": "Start the guided tour."}
							]}
						]},
						{"type": "canvas", "label": "Root Sketch", "height": 260}
					]
				},
				"nodes": [{"slug": "guide", "title": "Guide", "blocks": [{"type": "prose", "text": "Body"}]}]
			}`
			richDoc := parseDoc(t, richJSON)
			if fs, err := Lint(richDoc, lib); err != nil || CountErrors(fs) != 0 || CountWarns(fs) != 0 {
				t.Fatalf("Lint rich root.blocks failed: err=%v fs=%v", err, fs)
			}
			rfs, err := LintRendered(parseDoc(t, richJSON), lib)
			if err != nil || CountErrors(rfs) != 0 {
				t.Fatalf("LintRendered rich root.blocks failed: err=%v rfs=%v", err, rfs)
			}
			pages, err := Publish(richDoc, "", lib)
			if err != nil {
				t.Fatalf("Publish rich: %v", err)
			}
			idx := pages["index.html"]
			for _, want := range []string{
				"Start Here",
				"First-Run Tour",
				"index-band-1",
				"index-canvas-0",
				"container-type:inline-size",   // bento-grid primitive CSS collected
				".u-green{color:var(--green)}", // utility CSS collected
				".u-tight{margin-block:.25rem}",
			} {
				if !strings.Contains(idx, want) {
					t.Errorf("index.html missing %q", want)
				}
			}
			if strings.Contains(idx, "<h2>Contents</h2>") {
				t.Errorf("index.html should suppress <h2>Contents</h2> when root.hide_outline=true")
			}

			// Search index includes root.blocks content
			entries := SearchIndexWithLib(parseDoc(t, richJSON), lib)
			foundRoot := false
			for _, e := range entries {
				if e.Slug == "index" && strings.Contains(e.Text, "first-run tour") {
					foundRoot = true
				}
			}
			if !foundRoot {
				t.Errorf("SearchIndexWithLib did not index root.blocks text")
			}
		})
	}
}

func TestLint_SuiteAndRootBlocksValidation(t *testing.T) {
	lib := loadLib(t)

	// RED 1: broken block inside root.blocks
	badBlockDoc := parseDoc(t, `{
		"title": "Bad Root Block",
		"root": {
			"blocks": [{"type": "nonexistent-primitive-xyz"}]
		},
		"nodes": [{"slug": "a", "title": "A"}]
	}`)
	fs, err := Lint(badBlockDoc, lib)
	if err != nil {
		t.Fatalf("Lint: %v", err)
	}
	if f := findingBy(fs, "unknown block type 'nonexistent-primitive-xyz'"); f == nil || f.Slug != "<root>" {
		t.Fatalf("expected unknown block error on <root>, got %v", fs)
	}

	// RED 2: suite.items entry missing href
	badSuiteDoc := parseDoc(t, `{
		"title": "Bad Suite",
		"suite": {"items": [{"id": "a", "label": "Missing Href"}]},
		"nodes": [{"slug": "a", "title": "A"}]
	}`)
	fs2, err := Lint(badSuiteDoc, lib)
	if err != nil {
		t.Fatalf("Lint: %v", err)
	}
	if f := findingBy(fs2, "missing required 'href'"); f == nil || f.Level != "error" {
		t.Fatalf("expected missing href error on suite item, got %v", fs2)
	}

	// RED 3: LintRendered catches broken block inside root.blocks (undeclared palette entity -> std-doc-error on index)
	badRenderDoc := parseDoc(t, `{
		"title": "Bad Render Root",
		"root": {
			"blocks": [{"type": "callout", "kind": "glow", "title": "Oops", "body": "missing palette"}]
		},
		"nodes": [{"slug": "a", "title": "A"}]
	}`)
	rfs, err := LintRendered(badRenderDoc, lib)
	if err != nil {
		t.Fatalf("LintRendered: %v", err)
	}
	if f := findingBy(rfs, "render error box reached the page"); f == nil || f.Slug != "index" {
		t.Fatalf("expected LintRendered ARM 1 on index, got %v", rfs)
	}
}
