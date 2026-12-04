package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"stddoc/internal/wire"
)

// TestSearch_DerivedCoverageAcrossAllTextBearingPrimitives measures the exact
// per-primitive coverage fraction across ALL text-bearing primitives in
// lib.TemplatesJSON (legacy + modern) using the living primitive gallery.
// Asserts coverage >= 95% (never a naive "index non-empty" check — C3 pre-probe).
func TestSearch_DerivedCoverageAcrossAllTextBearingPrimitives(t *testing.T) {
	lib := loadLib(t)
	derivedKeys, err := DeriveSearchKeys(lib.TemplatesJSON)
	if err != nil {
		t.Fatalf("DeriveSearchKeys: %v", err)
	}
	if len(derivedKeys) < 60 {
		t.Fatalf("expected >=60 text-bearing primitives derived from templates.json, got %d", len(derivedKeys))
	}

	// Load primitive-gallery/source.json which hosts one live page per primitive.
	galPath := filepath.Join(repoRoot(t), "examples", "primitive-gallery", "source.json")
	raw, err := os.ReadFile(galPath)
	if err != nil {
		t.Fatalf("read gallery: %v", err)
	}
	doc, err := wire.ParseOrderedJSON(raw)
	if err != nil {
		t.Fatalf("parse gallery: %v", err)
	}

	entries := SearchIndexWithLib(doc, lib)
	bySlug := map[string]SearchEntry{}
	for _, e := range entries {
		bySlug[e.Slug] = e
	}

	// Build a second map of the gallery's raw nodes so we can extract an authored
	// sentinel token from each primitive's live sample block and verify it landed
	// in that page's search index entry (beyond title/tagline).
	var galJSON struct {
		Nodes []struct {
			Slug   string `json:"slug"`
			Title  string `json:"title"`
			Blocks []struct {
				Type    string           `json:"type"`
				Content []map[string]any `json:"content"`
			} `json:"blocks"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(raw, &galJSON); err != nil {
		t.Fatalf("unmarshal gallery: %v", err)
	}

	// Map primitive type -> its sample block JSON object inside the showcase block.
	sampleByType := map[string]map[string]any{}
	for _, n := range galJSON.Nodes {
		for _, b := range n.Blocks {
			if b.Type == "showcase" && len(b.Content) > 0 {
				if typ, ok := b.Content[0]["type"].(string); ok {
					sampleByType[typ] = b.Content[0]
				}
			}
		}
	}

	// For every text-bearing primitive that has a standalone gallery sample,
	// verify its sample block's text is indexed in SearchIndexWithLib!
	total := 0
	covered := 0
	coveredSet := map[string]bool{}
	var uncovered []string
	for typ := range derivedKeys {
		sample, ok := sampleByType[typ]
		if !ok {
			continue // structural meta-primitives like children/badges/showcase
		}
		// Pick a distinguishing text string from the sample block (skip structural keys).
		tok := firstDistinguishingToken(sample)
		if tok == "" {
			continue
		}
		total++
		slug := "p-" + strings.ReplaceAll(typ, "_", "-")
		entry, hasEntry := bySlug[slug]
		if hasEntry && strings.Contains(entry.Text, strings.ToLower(tok)) {
			covered++
			coveredSet[typ] = true
		} else {
			uncovered = append(uncovered, fmt.Sprintf("%s (missing %q)", typ, tok))
		}
	}

	// Explicitly confirm all 10 new modern primitives are in the covered set.
	for _, modern := range []string{
		"accordion", "popover-note", "dialog-detail", "bento-grid", "metric-strip",
		"evidence-matrix", "changelog", "diff-view", "arch-card", "presence-bar",
	} {
		if !coveredSet[modern] {
			t.Errorf("new modern primitive %q was not verified as covered in derived search index", modern)
		}
	}

	if total < 60 {
		t.Fatalf("population too small: only tested %d primitives (expected >=60)", total)
	}
	pct := float64(covered) / float64(total)
	t.Logf("Derived search coverage: %d / %d text-bearing primitives (%.1f%%)", covered, total, pct*100)
	if pct < 0.95 {
		t.Errorf("derived search coverage %.1f%% < 95%%; uncovered: %v", pct*100, uncovered)
	}
}

func firstDistinguishingToken(v any) string {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			if isExcludedSearchPath(k) || k == "id" || k == "name" {
				continue
			}
			if s, ok := val.(string); ok {
				for _, w := range strings.Fields(s) {
					clean := strings.Trim(w, ".,:;!?`'\"()[]{}")
					if len(clean) >= 5 && !strings.Contains(clean, "http") {
						return clean
					}
				}
			}
			if tok := firstDistinguishingToken(val); tok != "" {
				return tok
			}
		}
	case []any:
		for _, el := range x {
			if tok := firstDistinguishingToken(el); tok != "" {
				return tok
			}
		}
	}
	return ""
}

// TestSearch_StructuralKeysExcludedAndDiagramsIncluded pins the C3 pre-probe
// Part 3 out-of-scope & in-scope boundaries:
//   - Structural/layout keys (align, gap, variant, w) MUST NOT pollute search.
//   - mermaid and ascii diagram source text ARE indexed.
//   - Layer-2 templated nodes ARE indexed via Publish -> SearchIndex(doc).
func TestSearch_StructuralKeysExcludedAndDiagramsIncluded(t *testing.T) {
	lib := loadLib(t)

	// 1. Structural layout values must NOT be indexed.
	docStruct := parseDoc(t, `{
		"title": "Layout Only",
		"nodes": [{
			"slug": "layout-node",
			"title": "Layout Page",
			"blocks": [
				{"type": "row", "gap": "uniquegaptoken99", "align": "uniquealigntoken88", "cols": [
					{"type": "prose", "text": "visibleprosetoken77"}
				]}
			]
		}]
	}`)
	idx := SearchIndexWithLib(docStruct, lib)
	if len(idx) != 1 {
		t.Fatalf("expected 1 search entry, got %d", len(idx))
	}
	if !strings.Contains(idx[0].Text, "visibleprosetoken77") {
		t.Errorf("expected composed prose text in index, got %q", idx[0].Text)
	}
	for _, forbidden := range []string{"uniquegaptoken99", "uniquealigntoken88"} {
		if strings.Contains(idx[0].Text, forbidden) {
			t.Errorf("structural layout token %q polluted search index: %q", forbidden, idx[0].Text)
		}
	}

	// 2. mermaid and ascii source text ARE indexed (pinned in-scope).
	docDiag := parseDoc(t, `{
		"title": "Diagrams",
		"nodes": [{
			"slug": "diag-node",
			"title": "Diagram Page",
			"blocks": [
				{"type": "mermaid", "caption": "Flow", "mermaid": "graph LR\n  ProbeGoToken --> GateCheck"},
				{"type": "ascii", "caption": "Box", "ascii": "+-- AsciiBoxToken --+"}
			]
		}]
	}`)
	idxDiag := SearchIndexWithLib(docDiag, lib)
	for _, want := range []string{"probegotoken", "asciiboxtoken"} {
		if !strings.Contains(idxDiag[0].Text, want) {
			t.Errorf("expected diagram token %q in search index, got %q", want, idxDiag[0].Text)
		}
	}

	// 3. Publish -> SearchIndex(doc) automatically uses derived schema AND indexes
	// Layer-2 templated nodes and new modern primitives!
	rawL2, err := os.ReadFile(filepath.Join(repoRoot(t), "examples", "layer2-templates", "source.json"))
	if err != nil {
		t.Fatalf("read layer2-templates: %v", err)
	}
	docL2, _ := wire.ParseOrderedJSON(rawL2)
	if _, err := Publish(docL2, "", lib); err != nil {
		t.Fatalf("Publish(layer2-templates): %v", err)
	}
	idxL2 := SearchIndex(docL2) // backward-compatible signature!
	joined := ""
	for _, e := range idxL2 {
		joined += " " + e.Text
	}
	for _, want := range []string{
		"ast-derived",             // rfc-decision metric-strip
		"d4be48daebbd273eecea769", // architecture-review accordion
		"remediated",              // runbook severity callout
		"w001",                    // status-report
		"forensic",                // detective-findings dialog-detail
		"d-001: json is canon",    // onboarding-tour popover-note
		"certification",           // release-dossier
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("SearchIndex after Publish missed Layer-2 token %q", want)
		}
	}
}
