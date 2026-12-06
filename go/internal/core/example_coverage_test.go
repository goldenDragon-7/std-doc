package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"stddoc/internal/gate"
	"stddoc/internal/wire"
)

// TestExampleLibrary_CoversAllTemplatesAndAllPrimitivesInTheWild is the
// executable coverage gate for the Visual Dictionary Example Library:
//
//  1. Parses examples/visual-dictionary/source.json and inspects ONLY `ex-*`
//     nodes (strictly excluding `prim-*` and `walkthrough`).
//  2. Asserts every installed JSON Layout Template in lib.LayoutNames() (11/11)
//     is worn by at least one `ex-*` node.
//  3. Asserts every listed primitive (all 98: templates.json keys minus
//     `children`, plus the 8 structural Go primitives) appears at least once
//     inside `ex-*` nodes in the wild.
//  4. Runs Lint, LintRendered, Publish, and gate.Scan on the full document,
//     asserting 0 errors, 0 warnings, 0 `.std-doc-error`, and 0 external-ref leaks.
func TestExampleLibrary_CoversAllTemplatesAndAllPrimitivesInTheWild(t *testing.T) {
	lib := loadLib(t)

	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "examples", "visual-dictionary", "source.json"))
	if err != nil {
		t.Fatalf("read examples/visual-dictionary/source.json: %v", err)
	}
	doc, err := wire.ParseOrderedJSON(raw)
	if err != nil {
		t.Fatalf("parse examples/visual-dictionary/source.json: %v", err)
	}

	// Derive expected 98 primitives directly from templates.json + 8 structural Go primitives.
	var tmplKeys map[string]any
	if err := json.Unmarshal(lib.TemplatesJSON, &tmplKeys); err != nil {
		t.Fatalf("unmarshal templates.json: %v", err)
	}
	expectedPrims := map[string]bool{}
	for k := range tmplKeys {
		if k == "children" || strings.HasPrefix(k, "_") {
			continue
		}
		expectedPrims[k] = true
	}
	for _, s := range []string{"sections", "diagrams", "statetrack", "swimlane", "tree", "diagram", "canvas", "evidence"} {
		expectedPrims[s] = true
	}
	if len(expectedPrims) != 98 {
		t.Fatalf("expected 98 derived primitives, got %d", len(expectedPrims))
	}

	expectedLayouts := lib.LayoutNames()
	if len(expectedLayouts) != 11 {
		t.Fatalf("expected 11 installed JSON layout templates, got %d (%v)", len(expectedLayouts), expectedLayouts)
	}

	seenLayouts := map[string]bool{}
	seenPrims := map[string]bool{}
	exCount := 0

	var inspectNode func(n *wire.OrderedMap)
	inspectNode = func(n *wire.OrderedMap) {
		slug := str(n, "slug")
		if strings.HasPrefix(slug, "ex-") {
			exCount++
			if nl := resolveLayout(n, doc); nl != "" {
				seenLayouts[nl] = true
			}
			if len(list(n, "sections")) > 0 {
				seenPrims["sections"] = true
			}
			if len(list(n, "diagrams")) > 0 {
				seenPrims["diagrams"] = true
			}
			if ev, ok := get(n, "evidence").(*wire.OrderedMap); ok && ev.Len() > 0 {
				seenPrims["evidence"] = true
			}
			for _, container := range []string{"blocks", "header_blocks", "aside_blocks", "views"} {
				if val, ok := n.Get(container); ok {
					walkNestedBlocks(val, func(_ *wire.OrderedMap, typ string) {
						if expectedPrims[typ] {
							seenPrims[typ] = true
						}
					})
				}
			}
		}
		for _, cv := range list(n, "children") {
			if c, ok := omap(cv); ok {
				inspectNode(c)
			}
		}
	}

	for _, nv := range list(doc, "nodes") {
		if n, ok := omap(nv); ok {
			inspectNode(n)
		}
	}

	if exCount != 11 {
		t.Fatalf("expected 11 ex-* example nodes, found %d", exCount)
	}

	var missingLayouts []string
	for _, l := range expectedLayouts {
		if !seenLayouts[l] {
			missingLayouts = append(missingLayouts, l)
		}
	}
	if len(missingLayouts) > 0 {
		t.Errorf("JSON layout templates missing from ex-* examples: %v", missingLayouts)
	}

	var missingPrims []string
	for p := range expectedPrims {
		if !seenPrims[p] {
			missingPrims = append(missingPrims, p)
		}
	}
	sort.Strings(missingPrims)
	if len(missingPrims) > 0 {
		t.Errorf("%d primitive(s) missing from ex-* examples in the wild: %v", len(missingPrims), missingPrims)
	}

	// Gate 1: Static schema & reachability lint (0 errors, 0 warnings).
	fs, err := Lint(doc, lib)
	if err != nil {
		t.Fatalf("Lint: %v", err)
	}
	if CountErrors(fs) != 0 || CountWarns(fs) != 0 {
		t.Errorf("Lint expected 0 errors and 0 warnings, got: %v", fs)
	}

	// Gate 2: Rendered truth lint (0 errors, 0 warnings).
	rfs, err := LintRendered(parseDoc(t, string(raw)), lib)
	if err != nil {
		t.Fatalf("LintRendered: %v", err)
	}
	if CountErrors(rfs) != 0 || CountWarns(rfs) != 0 {
		t.Errorf("LintRendered expected 0 errors and 0 warnings, got: %v", rfs)
	}

	// Gate 3: Publish + zero render error boxes + zero external-ref leaks.
	pages, err := Publish(parseDoc(t, string(raw)), "nordic-frost", lib)
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	for name, html := range pages {
		if strings.Contains(html, "std-doc-error") {
			t.Errorf("published page %s contains .std-doc-error", name)
		}
		if leaks := gate.Scan(html); len(leaks) > 0 {
			t.Errorf("published page %s has external-ref leaks: %v", name, leaks)
		}
	}
}
