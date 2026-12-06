package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"stddoc/internal/library"
	"stddoc/internal/registry"
	"stddoc/internal/template"
	"stddoc/internal/wire"
)

// layout.go — pluggable, 100% data-driven JSON page layout templates.
//
// All page layout definitions live as JSON files in stddoc-lib/layouts/*.json
// and are loaded at runtime via library.Library.Layouts. Anyone can drop a new
// layout JSON file into a --plugins/layouts/ directory and use it with zero Go
// recompilation.
//
// Conformance fast-path invariant:
//   - When isPager(doc) and node does NOT override `layout`, rendering takes the
//     exact byte-identical pager path (conformance/cases/pager).
//   - When resolveLayout(n, doc) == "", rendering takes the exact byte-identical
//     left-nav path (all 91 golden HTMLs stay untouched).

// LayoutDef describes a pluggable page layout loaded from layouts/<name>.json.
type LayoutDef struct {
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	Category    string   `json:"category"`
	Description string   `json:"description"`
	ShellClass  string   `json:"shell_class"`
	NavMode     string   `json:"nav_mode"` // "sidebar" | "top-nav" | "none" | "pager"
	Supports    []string `json:"supports"`
	CSS         string   `json:"css"`
	Script      string   `json:"script"`
	NodeShell   []any    `json:"node_shell"`
	IndexShell  []any    `json:"index_shell"`
	AfterMain   []any    `json:"after_main"`
}

// LoadLayout decodes the named layout from lib.Layouts. Returns (nil, false, nil)
// when the layout is not installed in lib.
func LoadLayout(lib *library.Library, name string) (*LayoutDef, bool, error) {
	if lib == nil || len(lib.Layouts) == 0 || name == "" {
		return nil, false, nil
	}
	raw, ok := lib.Layouts[name]
	if !ok {
		return nil, false, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var def LayoutDef
	if err := dec.Decode(&def); err != nil {
		return nil, true, fmt.Errorf("layout %q: %w", name, err)
	}
	if def.Name == "" {
		def.Name = name
	}
	return &def, true, nil
}

// ListLayouts returns all installed LayoutDefs sorted by layout name.
func ListLayouts(lib *library.Library) ([]*LayoutDef, error) {
	names := lib.LayoutNames()
	out := make([]*LayoutDef, 0, len(names))
	for _, name := range names {
		def, ok, err := LoadLayout(lib, name)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, def)
		}
	}
	return out, nil
}

// resolveLayout returns the node's layout override if set, otherwise the doc-level
// layout, or "" when absent.
func resolveLayout(n, doc *wire.OrderedMap) string {
	if n != nil {
		if nl := str(n, "layout"); nl != "" {
			return nl
		}
	}
	if doc != nil {
		return str(doc, "layout")
	}
	return ""
}

// toStreamBlocks converts an authored JSON block array into typed streamBlocks.
func toStreamBlocks(raw []any) []streamBlock {
	if len(raw) == 0 {
		return nil
	}
	out := make([]streamBlock, 0, len(raw))
	for _, bv := range raw {
		b, ok := omap(bv)
		if !ok {
			continue
		}
		out = append(out, streamBlock{Type: str(b, "type"), Data: b})
	}
	return out
}

// navForMode renders the primary navigation chrome for a layout's nav_mode.
func navForMode(mode string, doc *wire.OrderedMap, slug string, isIndex bool) string {
	switch mode {
	case "none", "pager":
		return ""
	case "top-nav":
		return renderTopNav(doc, slug, isIndex)
	default: // "sidebar" or empty
		return renderNav(doc, slug, isIndex)
	}
}

// astHasSlot reports whether an AST references {"slot": target}.
func astHasSlot(ast any, target string) bool {
	switch v := ast.(type) {
	case []any:
		for _, el := range v {
			if astHasSlot(el, target) {
				return true
			}
		}
	case map[string]any:
		if s, ok := v["slot"].(string); ok && s == target {
			return true
		}
		for _, val := range v {
			if astHasSlot(val, target) {
				return true
			}
		}
	}
	return false
}

// atlasJumpItem is one chip in the atlas_jump diagram & section index bar.
type atlasJumpItem struct {
	Label  string
	Anchor string
	Kind   string
}

// anchoredRegistry wraps a template.Registry to inject id='<anchor>' onto
// diagram/figure/canvas wrappers tracked for atlas_jump links.
type anchoredRegistry struct {
	inner   template.Registry
	targets map[*wire.OrderedMap]string
}

func (r *anchoredRegistry) Render(typ string, block *wire.OrderedMap, ctx *template.Ctx) (string, error) {
	out, err := r.inner.Render(typ, block, ctx)
	if err != nil || block == nil || len(r.targets) == 0 {
		return out, err
	}
	if aid, ok := r.targets[block]; ok && aid != "" {
		out = injectRootID(out, aid)
	}
	return out, nil
}

// injectRootID inserts id='<aid>' on the first HTML opening tag in frag if that
// tag does not already carry an id attribute. Keeps canvas class/data-canvas-src
// ordering untouched for freeze.go compatibility.
func injectRootID(frag, aid string) string {
	lt := strings.IndexByte(frag, '<')
	if lt < 0 {
		return frag
	}
	gt := strings.IndexByte(frag[lt:], '>')
	if gt < 0 {
		return frag
	}
	tag := frag[lt : lt+gt]
	if strings.Contains(tag, " id=") {
		return frag
	}
	sp := strings.IndexAny(tag, " \t\r\n")
	insertAt := lt + gt
	if sp >= 0 {
		insertAt = lt + sp
	}
	return frag[:insertAt] + " id='" + esc(aid) + "'" + frag[insertAt:]
}

// buildAtlasAnchors collects ordered jump items for every section, band, and
// diagram/figure/canvas block on the page, and assigns deterministic anchor IDs
// for diagram/figure/canvas wrappers that lack their own id attribute.
func buildAtlasAnchors(blocks []streamBlock, n *wire.OrderedMap, slug string) (map[*wire.OrderedMap]string, []atlasJumpItem) {
	targets := map[*wire.OrderedMap]string{}
	var items []atlasJumpItem
	ord := 0
	nextID := func() string {
		ord++
		return "cf-atlas-" + slug + "-" + itoa(ord)
	}

	for _, sb := range blocks {
		if sb.Type == "sections" && n != nil {
			for j0, sv := range list(n, "sections") {
				s, ok := omap(sv)
				if !ok {
					continue
				}
				sid, _ := anchor(slug, j0+1)
				lbl := firstNonEmpty(str(s, "name"), "Section "+itoa(j0+1))
				items = append(items, atlasJumpItem{Label: lbl, Anchor: sid, Kind: "section"})
			}
			continue
		}
		if sb.Type == "diagrams" && n != nil {
			for _, dv := range list(n, "diagrams") {
				d, ok := omap(dv)
				if !ok {
					continue
				}
				aid := nextID()
				targets[d] = aid
				lbl := firstNonEmpty(str(d, "caption"), str(d, "title"), "diagram")
				items = append(items, atlasJumpItem{Label: lbl, Anchor: aid, Kind: "diagram"})
			}
			continue
		}
		if sb.Data == nil {
			continue
		}
		t, ok := sb.Data.Get("type")
		if !ok {
			continue
		}
		if ts, _ := t.(string); ts != sb.Type {
			continue
		}
		walkNestedBlocks(sb.Data, func(node *wire.OrderedMap, typ string) {
			switch typ {
			case "band":
				lbl := firstNonEmpty(str(node, "label"), str(node, "title"))
				id := str(node, "id")
				if lbl != "" && id != "" {
					items = append(items, atlasJumpItem{Label: lbl, Anchor: id, Kind: "band"})
				}
			case "diagram", "statetrack", "swimlane", "mermaid", "figure-frame", "canvas":
				if _, seen := targets[node]; seen {
					return
				}
				aid := nextID()
				targets[node] = aid
				var lbl string
				switch typ {
				case "diagram":
					lbl = firstNonEmpty(str(node, "label"), str(node, "title"), str(node, "dtype"), "diagram")
				case "statetrack":
					lbl = firstNonEmpty(str(node, "label"), str(node, "title"), "state-track")
				case "swimlane":
					lbl = firstNonEmpty(str(node, "label"), str(node, "title"), "swimlane")
				case "mermaid":
					lbl = firstNonEmpty(str(node, "caption"), str(node, "title"), str(node, "label"), "mermaid")
				case "figure-frame":
					lbl = firstNonEmpty(str(node, "badge"), str(node, "caption"), str(node, "alt"), "figure")
				case "canvas":
					lbl = firstNonEmpty(str(node, "label"), str(node, "id"), "canvas")
				}
				items = append(items, atlasJumpItem{Label: lbl, Anchor: aid, Kind: typ})
			}
		})
	}
	return targets, items
}

// renderAtlasJump emits the jump bar linking to sections, bands, and diagrams.
func renderAtlasJump(items []atlasJumpItem) string {
	if len(items) == 0 {
		return ""
	}
	var h strings.Builder
	h.WriteString("<nav class='atlas-jump' aria-label='Diagram index'>")
	for _, it := range items {
		h.WriteString("<a class='atlas-chip' href='#" + esc(it.Anchor) + "'>" +
			"<span class='atlas-chip-kind'>" + esc(it.Kind) + "</span>" +
			"<span class='atlas-chip-label'>" + esc(it.Label) + "</span></a>")
	}
	h.WriteString("</nav>")
	return h.String()
}

// renderTOCNav builds the sticky chapter TOC + compact page navigation list
// used by documentation guide layouts.
func renderTOCNav(n, doc *wire.OrderedMap, allBlocks []streamBlock, slug string, isIndex bool) string {
	var labels []tocLabel
	if n != nil {
		labels = collectTOCLabels(n, allBlocks)
	}
	buildTree(doc)
	allNodes := list(doc, "_all")
	var pageLinks []string
	overviewCls := ""
	if isIndex {
		overviewCls = " class='active'"
	}
	pageLinks = append(pageLinks, "<li><a"+overviewCls+" href='index.html'>&#9672; Overview</a></li>")
	for _, nv := range allNodes {
		pn, ok := omap(nv)
		if !ok || truthy(get(pn, "is_group")) {
			continue
		}
		pslug := str(pn, "slug")
		cls := ""
		if !isIndex && pslug == slug {
			cls = " class='active'"
		}
		num := str(pn, "_number")
		prefix := ""
		if num != "" {
			prefix = esc(num) + " "
		}
		pageLinks = append(pageLinks, "<li><a"+cls+" href='"+esc(pslug)+".html'>"+prefix+esc(navLabel(str(pn, "title")))+"</a></li>")
	}
	if len(labels) == 0 && len(pageLinks) == 0 {
		return ""
	}
	var h strings.Builder
	h.WriteString("<nav class='guide-toc' aria-label='On this page'>")
	if len(labels) > 0 {
		h.WriteString("<div class='guide-toc-head'>On this page</div><ul class='guide-toc-list'>")
		for _, l := range labels {
			h.WriteString("<li><a href='#" + esc(l.Anchor) + "'>" + esc(l.Text) + "</a></li>")
		}
		h.WriteString("</ul>")
	}
	if len(pageLinks) > 0 {
		h.WriteString("<div class='guide-toc-head'>Contents</div><ul class='guide-toc-pages'>")
		for _, pl := range pageLinks {
			h.WriteString(pl)
		}
		h.WriteString("</ul>")
	}
	h.WriteString("</nav>")
	return h.String()
}

type tabSpec struct {
	ID      string
	Label   string
	Badge   string
	Content string
}

// buildTabs constructs the tablist bar and tabpanels for the tabbed layout:
//  1. Explicit n.views[] array
//  2. Auto-promoted n.sections[] when views is absent and sections is non-empty
//  3. Single "Overview" fallback wrapping bodyHTML
func buildTabs(n *wire.OrderedMap, bodyHTML string, viewBlockLists [][]streamBlock, ctx *template.Ctx, reg *registry.Registry) (string, string, bool) {
	if n == nil {
		return "", "", false
	}
	var tabs []tabSpec
	views := list(n, "views")
	secs := list(n, "sections")

	switch {
	case len(views) > 0:
		used := map[string]bool{}
		for i, vv := range views {
			v, ok := omap(vv)
			if !ok {
				continue
			}
			label := firstNonEmpty(str(v, "label"), str(v, "title"), "View "+itoa(i+1))
			id := strings.TrimSpace(str(v, "id"))
			if id == "" {
				id = slugify(label)
			}
			if used[id] {
				id = id + "-" + itoa(i+1)
			}
			used[id] = true
			content := ""
			if i < len(viewBlockLists) {
				content = renderBlocks(viewBlockLists[i], ctx, reg)
			}
			tabs = append(tabs, tabSpec{
				ID:      id,
				Label:   label,
				Badge:   str(v, "badge"),
				Content: content,
			})
		}
	case len(secs) > 0:
		used := map[string]bool{}
		for j0, sv := range secs {
			s, ok := omap(sv)
			if !ok {
				continue
			}
			label := firstNonEmpty(str(s, "name"), "Section "+itoa(j0+1))
			id := slugify(label)
			if used[id] {
				id = id + "-" + itoa(j0+1)
			}
			used[id] = true
			tabs = append(tabs, tabSpec{
				ID:      id,
				Label:   label,
				Badge:   str(s, "icon"),
				Content: renderSingleSection(n, s, j0, ctx),
			})
		}
		if len(list(n, "blocks")) > 0 {
			extra := toStreamBlocks(list(n, "blocks"))
			id := "details"
			if used[id] {
				id = "details-blocks"
			}
			tabs = append(tabs, tabSpec{
				ID:      id,
				Label:   "Details",
				Content: renderBlocks(extra, ctx, reg),
			})
		}
	default:
		tabs = []tabSpec{{
			ID:      "overview",
			Label:   "Overview",
			Content: bodyHTML,
		}}
	}

	if len(tabs) == 0 {
		tabs = []tabSpec{{ID: "overview", Label: "Overview", Content: bodyHTML}}
	}

	var bar, panels strings.Builder
	bar.WriteString("<div role='tablist' class='ltab-list' aria-label='Page views'>")
	for i, tb := range tabs {
		sel := "false"
		tabIdx := "-1"
		hidden := " hidden"
		if i == 0 {
			sel = "true"
			tabIdx = "0"
			hidden = ""
		}
		eid := esc(tb.ID)
		bar.WriteString("<button type='button' role='tab' class='ltab-btn' id='ltbtn-" + eid +
			"' aria-selected='" + sel + "' aria-controls='ltpanel-" + eid +
			"' data-ltab='" + eid + "' tabindex='" + tabIdx + "'>" + esc(tb.Label))
		if tb.Badge != "" {
			bar.WriteString(" <span class='ltab-badge'>" + esc(tb.Badge) + "</span>")
		}
		bar.WriteString("</button>")
		panels.WriteString("<section role='tabpanel' class='ltab-panel' id='ltpanel-" + eid +
			"' aria-labelledby='ltbtn-" + eid + "' data-ltab-panel='" + eid + "'" + hidden + ">" +
			tb.Content + "</section>")
	}
	bar.WriteString("</div>")
	return bar.String(), panels.String(), true
}
