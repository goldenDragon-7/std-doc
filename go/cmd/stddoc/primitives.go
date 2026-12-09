package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"stddoc/internal/library"
)

// primitives.go — `stddoc primitives`: v0.11 "the discoverability release" S2.
// Lists every primitive with a one-line description and a pointer to its live
// entry in the Living Primitive Gallery (S1, examples/primitive-gallery/).
//
// The LIST of primitives is read from templates.json at runtime (lib.TemplatesJSON)
// — never hardcoded — so it can NEVER drift from what the engine actually
// registers: buildRegistry (internal/core/install.go) auto-registers every
// templates.json entry with no allowlist, and this command reads the exact same
// source data. Add a primitive to templates.json and it appears here for free;
// delete one and it disappears here too — zero double-bookkeeping.
//
// Descriptions are curated prose (oneLiners below) since templates.json carries
// no human-readable summary field. A type with no curated description still
// prints — with a generic fallback — so this command can never silently DROP a
// primitive just because nobody wrote a blurb for it yet.
func cmdPrimitives(args []string) error {
	plugins := ""
	countJSON := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--plugins":
			if i+1 >= len(args) {
				return fmt.Errorf("--plugins needs a value")
			}
			plugins = args[i+1]
			i++
		case "--count":
			countJSON = true
		default:
			if err := rejectUnknownFlag(args[i]); err != nil {
				return err
			}
			return fmt.Errorf("unexpected argument %q for stddoc primitives", args[i])
		}
	}
	root, err := resolveLibRoot(plugins)
	if err != nil {
		return err
	}
	lib, err := library.Load(root)
	if err != nil {
		return err
	}

	var templates map[string]any
	if err := json.Unmarshal(lib.TemplatesJSON, &templates); err != nil {
		return fmt.Errorf("primitives: parse templates.json: %w", err)
	}

	names := make([]string, 0, len(templates))
	for t := range templates {
		switch t {
		case "children":
			continue // node-structural auto-block; never authored directly
		case "showcase":
			continue // CHROME primitive (the gallery's own "LIVE RENDER" box); listed separately below, no gallery page of its own
		}
		names = append(names, t)
	}
	sort.Strings(names)

	// --count: machine-readable SOURCE OF TRUTH for the drift gate. Every number
	// is a NAMED field keyed to the instrument that produced it — never a bare
	// integer — so a gate (or a human) can never again subtract two counts that
	// measured different objects. `declarative` (templates.json) and the
	// structural/chrome sets are distinct denominators; `total_primitives` is
	// their sum, and `page_templates` (layer 2) is counted separately because it
	// is a different KIND of thing entirely (an assembly, not a primitive).
	if countJSON {
		pageTemplates := 0
		if len(lib.PageTemplatesJSON) > 0 {
			var pt map[string]any
			if err := json.Unmarshal(lib.PageTemplatesJSON, &pt); err != nil {
				return fmt.Errorf("primitives: parse page_templates.json: %w", err)
			}
			pageTemplates = len(pt)
		}
		var rawKeys map[string]any
		_ = json.Unmarshal(lib.TemplatesJSON, &rawKeys)
		counts := map[string]any{
			"templates_json_raw_keys":             len(rawKeys), // every key, incl. the children auto-block + showcase chrome
			"declarative_authorable_primitives":   len(names),   // raw_keys minus children (auto) and showcase (chrome)
			"structural_primitives_hand_coded_go": len(structuralPrimitives),
			"chrome_primitives":                   1, // showcase
			"total_listed_by_primitives_command":  len(names) + len(structuralPrimitives) + 1,
			"page_templates_layer2":               pageTemplates,
			"note":                                "Every count names the exact object it measured. total_listed = declarative_authorable + structural + chrome. templates_json_raw_keys is LARGER than declarative_authorable (it includes the children auto-block and the showcase chrome). page_templates is a separate KIND (an assembly, not a primitive) — never add it to a primitive total. A drift gate MUST compare the same named field across artifacts, never two different ones.",
		}
		b, _ := json.MarshalIndent(counts, "", "  ")
		fmt.Println(string(b))
		return nil
	}

	fmt.Println("Declarative primitives (data-driven — templates.json + primitive_css.json):")
	for _, t := range names {
		printPrimitiveLine(t, true)
	}

	fmt.Println()
	fmt.Println("Structural primitives (hand-coded Go RenderFunc — richer/composite shapes):")
	for _, t := range structuralPrimitives {
		printPrimitiveLine(t, t == "canvas") // canvas got a gallery page in R2 (G1/G4 fixes); the rest didn't
	}

	fmt.Println()
	fmt.Println("Chrome primitives (composition helpers — no standalone gallery page):")
	printPrimitiveLine("showcase", false)

	fmt.Println()
	fmt.Println("→ see every primitive live, with copy-paste source.json, in the gallery:")
	fmt.Println("  examples/primitive-gallery/  (stddoc serve examples/primitive-gallery)")
	return nil
}

func printPrimitiveLine(t string, hasGalleryPage bool) {
	desc, ok := oneLiners[t]
	if !ok {
		desc = "(no description yet — see templates.json)"
	}
	fmt.Printf("  %-16s %s\n", t, desc)
	if hasGalleryPage {
		slug := "p-" + strings.ReplaceAll(t, "_", "-")
		fmt.Printf("  %-16s → see gallery: examples/primitive-gallery/%s.html\n", "", slug)
	}
}

// structuralPrimitives are the hand-coded (non-templates.json) primitives
// registered in buildRegistry (internal/core/install.go). Kept as a short,
// hand-maintained list here — unlike the declarative set above, these have no
// single runtime data source to read, since each is its own Go RenderFunc.
var structuralPrimitives = []string{
	"sections", "diagrams", "statetrack", "swimlane", "tree", "diagram", "canvas", "evidence",
}

// oneLiners are curated one-line descriptions, keyed by primitive type. Every
// declarative primitive SHOULD have one; a missing entry degrades to a generic
// fallback rather than hiding the primitive (see cmdPrimitives above).
var oneLiners = map[string]string{
	"prose":          "a plain paragraph of body text",
	"kicker":         "a small emphasized opening line",
	"callout":        "a kind-parameterized colored note box (solid/gradient/dashed/framed)",
	"gradient-band":  "a full-bleed gradient statement band",
	"hero":           "a page-opening hero statement",
	"pill":           "a small colored label — status lookup OR entity accent",
	"badges":         "a row of key:value + status badges",
	"chip":           "an inline entity-accented label",
	"cardgrid":       "a flat responsive grid of accent-bordered cards",
	"cardcluster":    "a grouped card-grid with a cluster header per group",
	"namecard":       "a lead/name/sub identity card",
	"rolecard":       "a color-bordered role/entity card with inline pills",
	"panel":          "a softly-lifted content panel",
	"compare":        "a two-column good/bad or left/right item comparison",
	"split":          "two columns of arbitrary composed content, optional seam gutter",
	"decisionmatrix": "a have/miss/partial verdict grid",
	"decision":       "a static decision-record card (question/chosen/rationale/alternatives)",
	"spectrum":       "a labeled gradient scale with stops",
	"threeaxes":      "a 3-axis computed/blind capability grid",
	"statusboard":    "a grouped-row grid with per-cell status color",
	"pipeline":       "phase-strip cards joined by arrow connectors, with active state",
	"tabs":           "CSS-only tab switching (radio+label trick), no client JS",
	"figure":         "a named inline SVG illustration",
	"ascii":          "a captioned monospace ASCII diagram",
	"endpoint":       "an HTTP endpoint sketch (ASCII art + caption)",
	"mermaid":        "a client-rendered mermaid diagram",
	"flow":           "a numbered step sequence with connectors",
	"descent":        "a layered rewrite/reuse/keep decision cascade",
	"code":           "a syntax-flavored code block (command/filename/snippet modes)",
	"table":          "a grouped, columned data table",
	"howto":          "a numbered how-to with an intro line and an optional code block",
	"call":           "a call-to-action box with weighed options",
	"action":         "a JS-driven runner simulator (pipeline stages + run button)",
	"control":        "a live reader-facing radio/select/text input (feedback widget)",
	"ask":            "a live reader-facing feedback-widget question",
	"style_ab":       "a tabbed A/B comparison of named visual styles",
	"reveal":         "an animated-in reveal paragraph with tone-colored gradient",
	"showcase":       "a labeled 'LIVE RENDER' box wrapping other composed content, with a CSS fade-in",

	// Additional declarative primitives (v0.12–v0.14):
	"attribution":          "an inline speaker/author attribution badge with optional kind",
	"band":                 "a full-width tone-tinted section band for grouping composed blocks",
	"disclosure":           "a native <details>/<summary> expandable disclosure block",
	"enrich-steps":         "a numbered multi-step enrichment/progression sequence",
	"finding":              "a severity-colored finding card with optional ID and details",
	"grid":                 "a responsive multi-column layout grid of composed items",
	"kv":                   "a stacked key/value metadata list with richcode values",
	"landscape-ascii":      "a multi-colored monospace ASCII architecture landscape",
	"legend":               "a color-swatch legend keyed to the document palette",
	"pattern-header":       "a section header with optional era kicker and title",
	"phase-strip":          "a horizontal numbered phase strip colored by kind",
	"presence":             "a compact reader presence strip showing active/idle readers",
	"quote":                "a styled quotation block with optional attribution",
	"row":                  "a weighted multi-column row layout with optional seam divider",
	"schema-grid":          "a grid of schema/table boxes with typed field lists",
	"sincelast":            "a 'since last visit' change summary callout",
	"stamp":                "a date and role provenance stamp bar",
	"stats":                "a multi-column KPI/statistic card strip",
	"stats-bar":            "a compact palette-accented horizontal statistics bar",
	"subtitle":             "a toned subtitle line beneath a page or section heading",
	"synthesis-note":       "an emphasized labeled synthesis/summary note",
	"table-list":           "a name-and-note list formatted as a compact catalog",
	"tag":                  "a small palette-colored inline tag",
	"timeline-infographic": "a stepped visual timeline with kind-colored milestones",
	"verdict-box":          "a prominent kind-colored verdict callout box",

	// Modern zero-CDN native Web UI primitives (v0.15):
	"accordion":       "an exclusive native <details name=...> accordion stack with optional badges",
	"arch-card":       "an architecture component card with layer, status, invariants, owner, and deps",
	"bento-grid":      "a responsive CSS Grid bento layout with wide/tall spans and optional metrics",
	"changelog":       "a structured release changelog grouped by version with added/changed/fixed badges",
	"dialog-detail":   "a zero-JS native <dialog> detail viewer wired via Invoker Commands (commandfor)",
	"diff-view":       "a unified or split code/config diff block with line numbers and +/- highlighting",
	"evidence-matrix": "a verification matrix pairing claims, confidence levels, commands, and verdicts",
	"metric-strip":    "a horizontal KPI strip with deltas, tones, and proportional progress bars",
	"popover-note":    "a zero-JS native HTML Popover API inline note triggered via popovertarget",
	"presence-bar":    "a multiplayer live peer presence bar bound to SSE presence updates",

	// Visual-language & interactive primitives (v0.16):
	"radial-gauge":    "a native <progress> circular conic-gradient gauge with breakdown cards or multi-gauge strip",
	"stacked-bar":     "a proportional multi-segment horizontal bar with balanced swatch legend",
	"bar-chart":       "a native <progress>/<meter> horizontal bar chart with optional expandable raw data table",
	"heat-matrix":     "a sticky-header heat-shaded matrix table with non-color glyphs and legend",
	"slide-drawer":    "a native top-layer <dialog closedby=any> edge drawer (right/left/bottom) composing nested blocks",
	"filter-table":    "a live-searchable, facet-filterable, Intl.Collator-sortable semantic data table",
	"audit-checklist": "a collapsible status checklist with non-color glyphs, nested evidence, and optional live filter/progress",
	"doc-banner":      "a fluid hero or memo document banner with balanced status pills and <dl> provenance metadata",
	"scorecard":       "a weighted rubric scorecard table with grade pills, summary footer, and mobile card layout",
	"trace-log":       "a chronological vertical event rail with inline SVG kind icons, timestamps, and quote excerpts",
	"layer-stack":     "a multi-tier architecture stack with subgrid node cards, directional connectors, and tags",
	"scroll-progress": "a sticky glassmorphic jump bar with a pure-CSS scroll-driven reading-progress hairline",
	"formula-card":    "a zero-CDN fraction formula card with plain-English mirror and <dl> term glossary",
	"task-launcher":   "a categorized container-queried task directory with subgrid groups and hover arrows",
	"figure-frame":    "a framed inline-SVG/ASCII/image visual with caption and optional native <dialog> click-to-zoom",
	"citation-list":   "a numbered executive bibliography with confidence tags, notes, and printable sign-off lines",
	"theme-switcher":  "a live visual-voice switcher toolbar persisting reader theme picks across pages",

	// Structural (hand-coded) primitives — no gallery page (composite/heavy;
	// see their own docs), but still listed so `stddoc primitives` never
	// silently omits a real registered type.
	"sections":   "node children rendered as nested sub-sections",
	"diagrams":   "a node's root.diagrams array rendered inline",
	"statetrack": "a state-machine track diagram",
	"swimlane":   "a multi-actor swimlane diagram",
	"tree":       "a decision/dependency tree (keep/refactor/rewrite/trash)",
	"diagram":    "a raw-source diagram, routed to the best rendering engine per type",
	"canvas":     "a live co-drawing surface (Excalidraw), per-canvas boards (v2)",
	"evidence":   "an additive evidence drill-down for a node/item",
}
