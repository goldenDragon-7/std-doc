package core

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"stddoc/internal/library"
)

func makeTabsDoc(t *testing.T, n int) string {
	t.Helper()
	var tabs []string
	for i := 1; i <= n; i++ {
		tabs = append(tabs, fmt.Sprintf(
			`{"label":"Tab %d","content":[{"type":"prose","text":"panel_body_%d"}]}`, i, i))
	}
	return fmt.Sprintf(
		`{"title":"Tabs Test","nodes":[{"slug":"t","title":"T","blocks":[{"type":"tabs","id":"demo","tabs":[%s]}]}]}`,
		strings.Join(tabs, ","))
}

// TestTabsLadder_24CleanAnd25Warns proves #21:
//   - Shipped primitive_css.json supports 24 tabs cleanly (0 warnings).
//   - Tab 25 triggers a CSS-derived lint warning naming 25 and ceiling 24.
//   - Anti-tautology: tab 25 content IS in rendered HTML while reveal rule 25 is absent.
func TestTabsLadder_24CleanAnd25Warns(t *testing.T) {
	lib := loadLib(t)

	// 24 tabs -> GREEN (0 warnings)
	doc24 := parseDoc(t, makeTabsDoc(t, 24))
	fs24, err := Lint(doc24, lib)
	if err != nil {
		t.Fatalf("Lint(24 tabs): %v", err)
	}
	if len(fs24) != 0 {
		t.Errorf("24 tabs should be clean with 24-step CSS ladder, got: %v", fs24)
	}

	// 25 tabs -> anti-tautology check first
	doc25Render := parseDoc(t, makeTabsDoc(t, 25))
	pages, err := Publish(doc25Render, "", lib)
	if err != nil {
		t.Fatalf("Publish(25 tabs): %v", err)
	}
	html := pages["t.html"]
	if !strings.Contains(html, "panel_body_25") {
		t.Fatal("anti-tautology failed: tab 25 panel text not present in rendered HTML")
	}
	if strings.Contains(html, "nth-of-type(25):checked") {
		t.Skip("premise changed: CSS reveal ladder now covers tab 25")
	}
	if !strings.Contains(html, "nth-of-type(24):checked") {
		t.Fatal("expected CSS reveal ladder to cover tab 24")
	}

	// 25 tabs -> RED warn
	doc25 := parseDoc(t, makeTabsDoc(t, 25))
	fs25, err := Lint(doc25, lib)
	if err != nil {
		t.Fatalf("Lint(25 tabs): %v", err)
	}
	w := findingBy(fs25, "reveal ladder ceiling (24)")
	if w == nil {
		t.Fatalf("expected CSS-derived reveal ladder warning for 25 tabs, got: %v", fs25)
	}
	if w.Level != "warn" {
		t.Errorf("expected level 'warn', got %q", w.Level)
	}
}

// TestTabsLadder_CeilingDerivedFromCSSNotHardcoded mutates primitive_css.json
// in memory so the tabs ladder has only 8 steps, proving 8 is clean and 9 warns
// with ceiling (8) — impossible if the threshold were hardcoded to 24.
func TestTabsLadder_CeilingDerivedFromCSSNotHardcoded(t *testing.T) {
	base := loadLib(t)
	var cssMap map[string]string
	if err := json.Unmarshal(base.PrimitiveCSSJSON, &cssMap); err != nil {
		t.Fatalf("unmarshal primitive_css.json: %v", err)
	}
	ladder8 := make([]string, 0, 8)
	for i := 1; i <= 8; i++ {
		ladder8 = append(ladder8, fmt.Sprintf(
			".tabs-input:nth-of-type(%d):checked~.tabs-panels .tabs-panel:nth-child(%d)", i, i))
	}
	cssMap["tabs"] = ".tabs{margin:1rem 0}" + strings.Join(ladder8, ",") + "{display:block}"
	mutBytes, err := json.Marshal(cssMap)
	if err != nil {
		t.Fatalf("marshal mutated css: %v", err)
	}
	mutLib := &library.Library{
		TemplatesJSON:      base.TemplatesJSON,
		PageAtomsJSON:      base.PageAtomsJSON,
		PrimitiveCSSJSON:   mutBytes,
		DiagramEnginesJSON: base.DiagramEnginesJSON,
		HTMLWhitelistJSON:  base.HTMLWhitelistJSON,
		UtilityCSSJSON:     base.UtilityCSSJSON,
		PageTemplatesJSON:  base.PageTemplatesJSON,
		BodyCSS:            base.BodyCSS,
		SearchJS:           base.SearchJS,
		NavScrollJS:        base.NavScrollJS,
		Styles:             base.Styles,
		Themes:             base.Themes,
		FlintSVGs:          base.FlintSVGs,
		Root:               base.Root,
	}

	// 8 tabs -> clean on 8-step CSS
	if fs8, err := Lint(parseDoc(t, makeTabsDoc(t, 8)), mutLib); err != nil || len(fs8) != 0 {
		t.Errorf("expected 8 tabs clean on 8-step CSS, err=%v findings=%v", err, fs8)
	}

	// 9 tabs -> warns with ceiling (8) on 8-step CSS!
	fs9, err := Lint(parseDoc(t, makeTabsDoc(t, 9)), mutLib)
	if err != nil {
		t.Fatalf("Lint(9 tabs on 8-step CSS): %v", err)
	}
	if findingBy(fs9, "reveal ladder ceiling (8)") == nil {
		t.Errorf("expected CSS-derived ceiling (8) warning for 9 tabs, got: %v", fs9)
	}
}
