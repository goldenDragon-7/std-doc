package core

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"stddoc/internal/library"
	"stddoc/internal/palette"
	"stddoc/internal/registry"
	"stddoc/internal/sanitize"
	"stddoc/internal/template"
	"stddoc/internal/wire"
)

// head renders the page shell up to <main> (publish.head). styleRoot is the
// selected :root token block; current is the node slug (isIndex => index page).
func head(title string, doc *wire.OrderedMap, current string, isIndex bool, styleRoot string, lib *library.Library) string {
	css := styleRoot + "\n" + lib.BodyCSS
	shell := "shell"
	nav := renderNav(doc, current, isIndex)
	shellStyle := ""
	if isPager(doc) {
		// Pager docs drop the left-nav tree for a single-column shell; PAGER_CSS
		// rides only here so tree-nav output stays byte-identical.
		css += "\n" + pagerCSS
		shell = "shell pager-shell"
		nav = ""
		shellStyle = pagerShellStyle(doc, current, isIndex)
	} else if mode := resolveLayout(nil, doc); mode != "" {
		// Data-driven JSON layout templates (go/stddoc-lib/layouts/*.json).
		// Absent layout stays byte-identical to left-nav (conformance holds).
		if def, ok, err := LoadLayout(lib, mode); ok && err == nil {
			if def.CSS != "" {
				css += "\n" + def.CSS
			}
			if def.ShellClass != "" {
				shell = def.ShellClass
			}
			nav = navForMode(def.NavMode, doc, current, isIndex)
			if def.NavMode == "pager" {
				shellStyle = pagerShellStyle(doc, current, isIndex)
			}
		}
	}
	suiteBar := renderSuiteBar(doc)
	if suiteBar != "" {
		css += "\n" + suiteBarCSS
	}
	return "<!doctype html><html><head><meta charset='utf-8'>" +
		"<meta name='viewport' content='width=device-width,initial-scale=1'>" +
		"<title>" + esc(title) + "</title><style>" + css + "</style>" +
		"<script src='search-index.js' defer></script>" +
		"<script>" + lib.SearchJS + "</script>" +
		"<script>" + lib.NavScrollJS + "</script></head><body>" +
		suiteBar +
		"<div class='" + shell + "'" + shellStyle + ">" + nav + "<main class='wrap'>"
}

// makeCtx assembles the render ctx for a doc page (mirrors render_node's ctx).
// AnchorAttr stays nil in doc-tree mode (no anchor_attr in publish's ctx), so a
// template anchor op renders "".
func makeCtx(doc *wire.OrderedMap, reg *registry.Registry, pal *palette.Palette) *template.Ctx {
	return makeCtxWithLib(doc, reg, pal, nil)
}

func makeCtxWithLib(doc *wire.OrderedMap, reg *registry.Registry, pal *palette.Palette, lib *library.Library) *template.Ctx {
	var sanFn func(string) (string, error)
	if lib != nil && len(lib.HTMLWhitelistJSON) > 0 {
		if pol, err := sanitize.LoadPolicy(lib.HTMLWhitelistJSON); err == nil {
			sanFn = func(s string) (string, error) {
				return sanitize.Sanitize(s, pol, sanitize.ModeServe)
			}
		}
	}
	return &template.Ctx{
		Palette:        pal,
		Registry:       reg,
		Anchor:         anchor,
		RenderEvidence: renderEvidence,
		RichText:       richText,
		RichTextCode:   richTextCode,
		RichInline:     richInlineFormat,
		SanitizeHTML:   sanFn,
		Doc:            doc,
	}
}

func renderNode(n, doc *wire.OrderedMap, reg *registry.Registry, styleRoot string, lib *library.Library) string {
	buildTree(doc)
	nodeLayout := ""
	if n != nil {
		nodeLayout = str(n, "layout")
	}
	// Conformance fast-path: doc-level pager without node override, or absent
	// layout -> keep the exact existing byte-identical render path.
	if !(isPager(doc) && nodeLayout == "") {
		if resolved := resolveLayout(n, doc); resolved != "" {
			if def, ok, err := LoadLayout(lib, resolved); ok && err == nil {
				return renderNodeWithLayout(n, doc, reg, styleRoot, lib, def)
			}
		}
	}
	num := str(n, "_number")
	nid, nanchor := anchor(str(n, "slug"))
	pgr := isPager(doc)
	var h strings.Builder
	h.WriteString(head(str(n, "title"), doc, str(n, "slug"), false, styleRoot, lib))
	// Narrative (pager) pages read as editorial prose: a progress header instead
	// of a breadcrumb, no legal number, no "N · " title prefix. The doc-tree path
	// keeps the breadcrumb + number, byte-identical.
	if pgr {
		h.WriteString(renderPagerTop(doc, str(n, "slug"), false))
	} else {
		h.WriteString(renderBreadcrumb(n))
	}
	title := str(n, "title")
	h1num := "<span class='h1num'>" + esc(num) + "</span>"
	if pgr {
		title = pagerNumPrefixRe.ReplaceAllString(title, "")
		h1num = ""
	}
	h.WriteString("<h1 id='" + nid + "' data-cf-anchor='" + esc(nanchor) + "'>" +
		h1num + esc(title) + "</h1>")
	// tagline is PROSE — richText, not esc. Deliberate, and reversible in two
	// lines: it completes the inline-code work rather than extending it, since
	// tagline was excluded from prose features by accident. See
	// summary_tagline_richtext_test.go for the full contract.
	if truthy(get(n, "tagline")) {
		h.WriteString("<p class='tagline'>" + richText(str(n, "tagline")) + "</p>")
	}
	palMap, _ := get(doc, "palette").(*wire.OrderedMap)
	pal := palette.New(palMap)
	ctx := makeCtxWithLib(doc, reg, pal, lib)
	if pcss := pal.CSS(); pcss != "" {
		h.WriteString("<style>" + pcss + "</style>")
	}
	nblocks := adaptNode(n)
	// LAYER 2: a node naming a page `template` has its friendly data assembled
	// into primitive blocks here, replacing the default node stream. Expansion
	// errors become a VISIBLE block (never a silent empty page). A node with no
	// `template` key is untouched — the strangler-safe path.
	if tb, isTmpl, terr := expandTemplatedNode(n, lib); isTmpl {
		if terr != nil {
			nblocks = templateErrorBlock(str(n, "slug"), terr)
		} else {
			nblocks = tb
		}
	}
	assignCanvasBoardIDs(nblocks, str(n, "slug"))
	assignBandAnchorIDs(nblocks, str(n, "slug"))
	if icss := collectBlockCSS(nblocks, reg); icss != "" {
		h.WriteString("<style>" + icss + "</style>")
	}
	// Utility layer (utility.go): render the body FIRST, then emit CSS for only
	// the utility classes it actually contains. A page using none gets zero
	// bytes and stays byte-identical to the pre-utility engine.
	body := renderBlocks(nblocks, ctx, reg)
	if ucss := collectUtilityCSS(body, loadUtilityCSS(lib.UtilityCSSJSON)); ucss != "" {
		h.WriteString("<style>" + ucss + "</style>")
	}
	if tcss := themeSwitcherCSS(body, lib); tcss != "" {
		h.WriteString("<style>" + tcss + "</style>")
	}
	h.WriteString(body)
	if pgr {
		h.WriteString(renderPagerNav(doc, str(n, "slug")))
	}
	h.WriteString("<div class='footer'>Derived from source.json &middot; std-doc v2 &middot; JSON canonical, HTML rendered</div>")
	h.WriteString("</main>")
	h.WriteString("</div></body></html>")
	return h.String()
}

func optStyleTag(css string) string {
	if css == "" {
		return ""
	}
	return "<style>" + css + "</style>"
}

func renderNodeWithLayout(n, doc *wire.OrderedMap, reg *registry.Registry, styleRoot string, lib *library.Library, def *LayoutDef) string {
	slug := str(n, "slug")
	num := str(n, "_number")
	nid, nanchor := anchor(slug)

	nblocks := adaptNode(n)
	if tb, isTmpl, terr := expandTemplatedNode(n, lib); isTmpl {
		if terr != nil {
			nblocks = templateErrorBlock(slug, terr)
		} else {
			nblocks = tb
		}
	}
	headerBlocks := toStreamBlocks(list(n, "header_blocks"))
	asideBlocks := toStreamBlocks(list(n, "aside_blocks"))
	views := list(n, "views")
	viewBlockLists := make([][]streamBlock, len(views))
	for i, vv := range views {
		if v, ok := omap(vv); ok {
			viewBlockLists[i] = toStreamBlocks(list(v, "blocks"))
		}
	}

	allBlocks := make([]streamBlock, 0, len(headerBlocks)+len(nblocks)+len(asideBlocks))
	allBlocks = append(allBlocks, headerBlocks...)
	allBlocks = append(allBlocks, nblocks...)
	allBlocks = append(allBlocks, asideBlocks...)
	for _, vb := range viewBlockLists {
		allBlocks = append(allBlocks, vb...)
	}

	assignCanvasBoardIDs(allBlocks, slug)
	assignBandAnchorIDs(allBlocks, slug)

	tocBlocks := make([]streamBlock, 0, len(headerBlocks)+len(nblocks))
	tocBlocks = append(tocBlocks, headerBlocks...)
	tocBlocks = append(tocBlocks, nblocks...)
	for _, vb := range viewBlockLists {
		tocBlocks = append(tocBlocks, vb...)
	}
	atlasTargets, atlasItems := buildAtlasAnchors(tocBlocks, n, slug)

	palMap, _ := get(doc, "palette").(*wire.OrderedMap)
	pal := palette.New(palMap)
	ctx := makeCtxWithLib(doc, reg, pal, lib)
	if len(atlasTargets) > 0 {
		ctx.Registry = &anchoredRegistry{inner: reg, targets: atlasTargets}
	}

	headerHTML := renderBlocks(headerBlocks, ctx, reg)
	asideHTML := renderBlocks(asideBlocks, ctx, reg)
	bodyHTML := renderBlocks(nblocks, ctx, reg)
	tabBarHTML, tabPanelsHTML, hasTabs := buildTabs(n, bodyHTML, viewBlockLists, ctx, reg)

	tocAsideHTML := renderOnThisPage(n, tocBlocks)
	tocNavHTML := renderTOCNav(n, doc, tocBlocks, slug, false)
	atlasJumpHTML := renderAtlasJump(atlasItems)

	baseCSS := styleRoot + "\n" + lib.BodyCSS
	if def.CSS != "" {
		baseCSS += "\n" + def.CSS
	}
	suiteBar := renderSuiteBar(doc)
	if suiteBar != "" {
		baseCSS += "\n" + suiteBarCSS
	}
	pcss := pal.CSS()
	icss := collectBlockCSS(allBlocks, reg)
	var ucss string
	if lib != nil {
		ucss = collectUtilityCSS(bodyHTML+headerHTML+asideHTML+tabPanelsHTML, loadUtilityCSS(lib.UtilityCSSJSON))
	}
	tcss := themeSwitcherCSS(bodyHTML+headerHTML+asideHTML+tabPanelsHTML, lib)

	rawTitle := str(n, "title")
	title := rawTitle
	h1num := "<span class='h1num'>" + esc(num) + "</span>"
	shellStyle := ""
	if def.NavMode == "pager" {
		title = pagerNumPrefixRe.ReplaceAllString(title, "")
		h1num = ""
		shellStyle = pagerShellStyle(doc, slug, false)
	}
	titleBlock := "<h1 id='" + nid + "' data-cf-anchor='" + esc(nanchor) + "'>" + h1num + esc(title) + "</h1>"
	if truthy(get(n, "tagline")) {
		titleBlock += "<p class='tagline'>" + richText(str(n, "tagline")) + "</p>"
	}

	breadcrumbHTML := renderBreadcrumbForDoc(n, doc)
	pagerTopHTML := renderPagerTop(doc, slug, false)
	pagerNavHTML := renderPagerNav(doc, slug)
	footerHTML := "<div class='footer'>Derived from source.json &middot; std-doc v2 &middot; JSON canonical, HTML rendered</div>"
	// Pager-spine preservation: when a doc-level pager tour overrides a single
	// stop into another layout (e.g. tabbed, split, atlas, guide), preserve the
	// tour's top progress bar (pagerbar) and bottom Back/Next + Arrow-key bar
	// (pagernav) so a guided tour can never dead-end on a shapeshifted stop.
	docIsPager := isPager(doc) || resolveLayout(nil, doc) == "pager"
	if docIsPager && def.NavMode != "pager" {
		baseCSS += "\n" + pagerBarNavCSS
		if !astHasSlot(def.NodeShell, "pager_top") {
			breadcrumbHTML = pagerTopHTML + breadcrumbHTML
		}
		if !astHasSlot(def.NodeShell, "pager_nav") {
			footerHTML = pagerNavHTML + footerHTML
		}
	}
	scriptTag := ""
	if def.Script != "" {
		scriptTag = "<script>" + def.Script + "</script>"
	}

	shellCtx := &template.Ctx{
		Slots: map[string]string{
			"sidebar_nav":   renderNav(doc, slug, false),
			"top_nav":       renderTopNav(doc, slug, false),
			"search_box":    renderSearchBox(),
			"breadcrumb":    breadcrumbHTML,
			"title_block":   titleBlock,
			"header_blocks": headerHTML,
			"body":          bodyHTML,
			"aside_blocks":  asideHTML,
			"toc_aside":     tocAsideHTML,
			"toc_nav":       tocNavHTML,
			"atlas_jump":    atlasJumpHTML,
			"tab_bar":       tabBarHTML,
			"tab_panels":    tabPanelsHTML,
			"pager_top":     pagerTopHTML,
			"pager_nav":     pagerNavHTML,
			"footer":        footerHTML,
			"script_tag":    scriptTag,
		},
	}

	shellData := wire.NewOrderedMap()
	shellData.Set("doc_title", getOr(doc, "title", "Doc"))
	shellData.Set("page_title", rawTitle)
	shellData.Set("page_tagline", str(n, "tagline"))
	shellData.Set("page_status", str(n, "status"))
	shellData.Set("page_updated", str(n, "updated"))
	shellData.Set("page_slug", slug)
	shellData.Set("page_number", num)
	shellData.Set("has_header_blocks", len(headerBlocks) > 0)
	shellData.Set("has_aside_blocks", len(asideBlocks) > 0)
	shellData.Set("has_toc_aside", tocAsideHTML != "")
	shellData.Set("has_toc_nav", tocNavHTML != "")
	shellData.Set("has_atlas_jump", atlasJumpHTML != "")
	shellData.Set("has_tabs", hasTabs)
	shellData.Set("is_index", false)

	var h strings.Builder
	h.WriteString("<!doctype html><html><head><meta charset='utf-8'>" +
		"<meta name='viewport' content='width=device-width,initial-scale=1'>" +
		"<title>" + esc(rawTitle) + "</title><style>" + baseCSS + "</style>" +
		optStyleTag(pcss) + optStyleTag(icss) + optStyleTag(ucss) + optStyleTag(tcss) +
		"<script src='search-index.js' defer></script>" +
		"<script>" + lib.SearchJS + "</script>" +
		"<script>" + lib.NavScrollJS + "</script></head><body>" + suiteBar)

	if len(def.NodeShell) > 0 {
		rendered, rerr := template.Render(def.NodeShell, shellData, shellCtx)
		if rerr != nil {
			h.WriteString("<div class='std-doc-error'>" + esc(rerr.Error()) + "</div>")
		} else {
			h.WriteString(rendered)
		}
		if scriptTag != "" && !astHasSlot(def.NodeShell, "script_tag") {
			h.WriteString(scriptTag)
		}
	} else {
		shellCls := def.ShellClass
		if shellCls == "" {
			shellCls = "shell"
		}
		navHTML := navForMode(def.NavMode, doc, slug, false)
		h.WriteString("<div class='" + esc(shellCls) + "'" + shellStyle + ">" + navHTML + "<main class='wrap'>")
		if def.NavMode == "pager" {
			h.WriteString(pagerTopHTML)
		} else {
			h.WriteString(breadcrumbHTML)
		}
		h.WriteString(titleBlock)
		h.WriteString(headerHTML)
		h.WriteString(bodyHTML)
		if def.NavMode == "pager" {
			h.WriteString(pagerNavHTML)
		}
		h.WriteString(footerHTML)
		h.WriteString("</main>")
		if len(def.AfterMain) > 0 {
			afterHTML, aerr := template.Render(def.AfterMain, shellData, shellCtx)
			if aerr != nil {
				h.WriteString("<div class='std-doc-error'>" + esc(aerr.Error()) + "</div>")
			} else {
				h.WriteString(afterHTML)
			}
		}
		h.WriteString("</div>")
		h.WriteString(scriptTag)
	}
	h.WriteString("</body></html>")
	return h.String()
}

// renderOnThisPage builds the reference layout's third column. It is DERIVED —
// the label list comes from collectTOCLabels, which walks the SAME adapted
// block stream the page body renders (sections[].name, unchanged, plus any
// band.label/band.title at any depth) — so nothing is authored twice and the
// aside cannot drift from the page it indexes. Emitted only in reference mode;
// every other layout never calls it, which is what keeps the strangler proof
// intact. A doc with no band collects nothing from step 2, so its aside is
// byte-identical to before this function grew a second source.
func renderOnThisPage(n *wire.OrderedMap, nblocks []streamBlock) string {
	labels := collectTOCLabels(n, nblocks)
	status := str(n, "status")
	updated := str(n, "updated")
	// An aside with nothing in it is chrome, not information.
	if len(labels) == 0 && status == "" && updated == "" {
		return ""
	}
	var h strings.Builder
	h.WriteString("<aside class='otp'>")
	if len(labels) > 0 {
		h.WriteString("<div class='otp-head'>On this page</div><ul class='otp-list'>")
		for _, l := range labels {
			h.WriteString("<li><a href='#" + esc(l.Anchor) + "'>" + esc(l.Text) + "</a></li>")
		}
		h.WriteString("</ul>")
	}
	if status != "" || updated != "" {
		h.WriteString("<dl class='otp-meta'>")
		if status != "" {
			h.WriteString("<dt>Status</dt><dd>" + esc(status) + "</dd>")
		}
		if updated != "" {
			h.WriteString("<dt>Updated</dt><dd>" + esc(updated) + "</dd>")
		}
		h.WriteString("</dl>")
	}
	h.WriteString("</aside>")
	return h.String()
}

func renderIndex(doc *wire.OrderedMap, reg *registry.Registry, styleRoot string, lib *library.Library) string {
	if isPager(doc) {
		if r, _ := get(doc, "root").(*wire.OrderedMap); r != nil && len(list(r, "blocks")) > 0 {
			if def, ok, err := LoadLayout(lib, "pager"); ok && err == nil {
				return renderIndexWithLayout(doc, reg, styleRoot, lib, def)
			}
		}
		return renderIndexPager(doc, styleRoot, lib)
	}
	if resolved := resolveLayout(nil, doc); resolved != "" {
		if def, ok, err := LoadLayout(lib, resolved); ok && err == nil {
			return renderIndexWithLayout(doc, reg, styleRoot, lib, def)
		}
	}
	r, _ := get(doc, "root").(*wire.OrderedMap)
	title := getOr(doc, "title", "Doc")
	var h strings.Builder
	h.WriteString(head(title, doc, "", true, styleRoot, lib))
	h.WriteString("<h1>" + esc(title) + "</h1>")
	if r != nil {
		// root.summary is PROSE — same CHOICE, same reversibility as node tagline.
		if truthy(get(r, "summary")) {
			h.WriteString("<p class='tagline'>" + richText(str(r, "summary")) + "</p>")
		}
		if rootBlocks := toStreamBlocks(list(r, "blocks")); len(rootBlocks) > 0 {
			assignCanvasBoardIDs(rootBlocks, "index")
			assignBandAnchorIDs(rootBlocks, "index")
			palMap, _ := get(doc, "palette").(*wire.OrderedMap)
			pal := palette.New(palMap)
			ctx := makeCtxWithLib(doc, reg, pal, lib)
			if pcss := pal.CSS(); pcss != "" {
				h.WriteString("<style>" + pcss + "</style>")
			}
			if bcss := collectBlockCSS(rootBlocks, reg); bcss != "" {
				h.WriteString("<style>" + bcss + "</style>")
			}
			rootBody := renderBlocks(rootBlocks, ctx, reg)
			if lib != nil {
				if ucss := collectUtilityCSS(rootBody, loadUtilityCSS(lib.UtilityCSSJSON)); ucss != "" {
					h.WriteString("<style>" + ucss + "</style>")
				}
			}
			if tcss := themeSwitcherCSS(rootBody, lib); tcss != "" {
				h.WriteString("<style>" + tcss + "</style>")
			}
			h.WriteString(rootBody)
		}
		// Hero: the index DRAWS the doc's architecture (root.diagrams) right after
		// the summary — so a data-derived doc opens with a picture, not a list
		// (Covenant II). Mirrors renderNode's diagram path exactly, via the same
		// synthetic "diagrams" block + collectBlockCSS, for byte-parity of style.
		if len(list(r, "diagrams")) > 0 {
			hero := []streamBlock{{Type: "diagrams", Data: r}}
			palMap, _ := get(doc, "palette").(*wire.OrderedMap)
			ctx := makeCtxWithLib(doc, reg, palette.New(palMap), lib)
			if css := collectBlockCSS(hero, reg); css != "" {
				h.WriteString("<style>" + css + "</style>")
			}
			h.WriteString(renderBlocks(hero, ctx, reg))
		}
		if facets, _ := get(r, "facets").(*wire.OrderedMap); facets != nil && facets.Len() > 0 {
			h.WriteString("<div class='facets'>")
			for _, k := range facets.Keys() {
				v, _ := facets.Get(k)
				h.WriteString("<div class='facet'><div class='label'>" + esc(k) + "</div><p>" + esc(v) + "</p></div>")
			}
			h.WriteString("</div>")
		}
	}
	roots := buildTree(doc)
	if r == nil || !truthy(get(r, "hide_outline")) {
		h.WriteString("<h2>Contents</h2>")
		h.WriteString(renderOutline(roots, 0))
	}
	all := list(doc, "_all")
	h.WriteString("<div class='footer'>" + itoa(len(all)) + " nodes &middot; generated " +
		esc(get(doc, "generated_date")) + "</div>")
	h.WriteString("</main></div></body></html>")
	return h.String()
}

func renderIndexWithLayout(doc *wire.OrderedMap, reg *registry.Registry, styleRoot string, lib *library.Library, def *LayoutDef) string {
	r, _ := get(doc, "root").(*wire.OrderedMap)
	title := getOr(doc, "title", "Doc")
	palMap, _ := get(doc, "palette").(*wire.OrderedMap)
	pal := palette.New(palMap)
	ctx := makeCtxWithLib(doc, reg, pal, lib)

	var bodyB strings.Builder
	var heroBlocks []streamBlock
	if r != nil {
		if rootBlocks := toStreamBlocks(list(r, "blocks")); len(rootBlocks) > 0 {
			assignCanvasBoardIDs(rootBlocks, "index")
			assignBandAnchorIDs(rootBlocks, "index")
			bodyB.WriteString(renderBlocks(rootBlocks, ctx, reg))
			heroBlocks = append(heroBlocks, rootBlocks...)
		}
		if len(list(r, "diagrams")) > 0 {
			diagBlocks := []streamBlock{{Type: "diagrams", Data: r}}
			bodyB.WriteString(renderBlocks(diagBlocks, ctx, reg))
			heroBlocks = append(heroBlocks, diagBlocks...)
		}
		if facets, _ := get(r, "facets").(*wire.OrderedMap); facets != nil && facets.Len() > 0 {
			bodyB.WriteString("<div class='facets'>")
			for _, k := range facets.Keys() {
				v, _ := facets.Get(k)
				bodyB.WriteString("<div class='facet'><div class='label'>" + esc(k) + "</div><p>" + esc(v) + "</p></div>")
			}
			bodyB.WriteString("</div>")
		}
	}
	roots := buildTree(doc)
	if def.NavMode != "pager" && (r == nil || !truthy(get(r, "hide_outline"))) {
		bodyB.WriteString("<h2>Contents</h2>")
		bodyB.WriteString(renderOutline(roots, 0))
	}
	bodyHTML := bodyB.String()

	titleBlock := "<h1>" + esc(title) + "</h1>"
	tagline := ""
	if r != nil && truthy(get(r, "summary")) {
		tagline = str(r, "summary")
		titleBlock += "<p class='tagline'>" + richText(tagline) + "</p>"
	}

	baseCSS := styleRoot + "\n" + lib.BodyCSS
	if def.CSS != "" {
		baseCSS += "\n" + def.CSS
	}
	suiteBar := renderSuiteBar(doc)
	if suiteBar != "" {
		baseCSS += "\n" + suiteBarCSS
	}
	pcss := pal.CSS()
	icss := collectBlockCSS(heroBlocks, reg)
	var ucss string
	if lib != nil {
		ucss = collectUtilityCSS(bodyHTML, loadUtilityCSS(lib.UtilityCSSJSON))
	}
	tcss := themeSwitcherCSS(bodyHTML, lib)

	all := list(doc, "_all")
	footerHTML := "<div class='footer'>" + itoa(len(all)) + " nodes &middot; generated " +
		esc(get(doc, "generated_date")) + "</div>"
	if def.NavMode == "pager" {
		footerHTML = "<div class='footer'>" + itoa(len(all)) + " pages &middot; generated " +
			esc(get(doc, "generated_date")) + "</div>"
	}

	pagerTopHTML := renderPagerTop(doc, "", true)
	pagerNavHTML := renderIndexPagerNav(doc)
	tocNavHTML := renderTOCNav(nil, doc, nil, "", true)
	scriptTag := ""
	if def.Script != "" {
		scriptTag = "<script>" + def.Script + "</script>"
	}

	shellStyle := ""
	if def.NavMode == "pager" {
		shellStyle = pagerShellStyle(doc, "", true)
	}

	shellCtx := &template.Ctx{
		Slots: map[string]string{
			"sidebar_nav":   renderNav(doc, "", true),
			"top_nav":       renderTopNav(doc, "", true),
			"search_box":    renderSearchBox(),
			"breadcrumb":    "",
			"title_block":   titleBlock,
			"header_blocks": "",
			"body":          bodyHTML,
			"aside_blocks":  "",
			"toc_aside":     "",
			"toc_nav":       tocNavHTML,
			"atlas_jump":    "",
			"tab_bar":       "",
			"tab_panels":    "",
			"pager_top":     pagerTopHTML,
			"pager_nav":     pagerNavHTML,
			"footer":        footerHTML,
			"script_tag":    scriptTag,
		},
	}

	shellData := wire.NewOrderedMap()
	shellData.Set("doc_title", title)
	shellData.Set("page_title", title)
	shellData.Set("page_tagline", tagline)
	shellData.Set("page_status", "")
	shellData.Set("page_updated", "")
	shellData.Set("page_slug", "")
	shellData.Set("page_number", "")
	shellData.Set("has_header_blocks", false)
	shellData.Set("has_aside_blocks", false)
	shellData.Set("has_toc_aside", false)
	shellData.Set("has_toc_nav", tocNavHTML != "")
	shellData.Set("has_atlas_jump", false)
	shellData.Set("has_tabs", false)
	shellData.Set("is_index", true)

	var h strings.Builder
	h.WriteString("<!doctype html><html><head><meta charset='utf-8'>" +
		"<meta name='viewport' content='width=device-width,initial-scale=1'>" +
		"<title>" + esc(title) + "</title><style>" + baseCSS + "</style>" +
		optStyleTag(pcss) + optStyleTag(icss) + optStyleTag(ucss) + optStyleTag(tcss) +
		"<script src='search-index.js' defer></script>" +
		"<script>" + lib.SearchJS + "</script>" +
		"<script>" + lib.NavScrollJS + "</script></head><body>" + suiteBar)

	if len(def.IndexShell) > 0 {
		rendered, rerr := template.Render(def.IndexShell, shellData, shellCtx)
		if rerr != nil {
			h.WriteString("<div class='std-doc-error'>" + esc(rerr.Error()) + "</div>")
		} else {
			h.WriteString(rendered)
		}
		if scriptTag != "" && !astHasSlot(def.IndexShell, "script_tag") {
			h.WriteString(scriptTag)
		}
	} else {
		shellCls := def.ShellClass
		if shellCls == "" {
			shellCls = "shell"
		}
		navHTML := navForMode(def.NavMode, doc, "", true)
		h.WriteString("<div class='" + esc(shellCls) + "'" + shellStyle + ">" + navHTML + "<main class='wrap'>")
		if def.NavMode == "pager" {
			h.WriteString(pagerTopHTML)
		}
		h.WriteString(titleBlock)
		h.WriteString(bodyHTML)
		if def.NavMode == "pager" {
			h.WriteString(pagerNavHTML)
		}
		h.WriteString(footerHTML)
		h.WriteString("</main></div>")
		h.WriteString(scriptTag)
	}
	h.WriteString("</body></html>")
	return h.String()
}

// anchorAttr is the core-owned ` data-cf-change="<id>"` attribute (with a
// leading space) for a block declaring an anchor, else "" (page.anchor_attr).
func anchorAttr(block any) string {
	b, ok := block.(*wire.OrderedMap)
	if !ok {
		return ""
	}
	a := get(b, "anchor")
	if !truthy(a) {
		return ""
	}
	return ` data-cf-change="` + wire.HTMLEscape(wire.PyStr(a)) + `"`
}

// RenderStandalone renders a layout:page doc into one bespoke page through the
// library + page atoms (core.page.render_page). Returns (html, filename).
func RenderStandalone(doc *wire.OrderedMap, lib *library.Library) (string, string, error) {
	reg, err := buildPageRegistry(lib)
	if err != nil {
		return "", "", err
	}
	palMap, _ := get(doc, "palette").(*wire.OrderedMap)
	pal := palette.New(palMap)
	var sanFn func(string) (string, error)
	if lib != nil && len(lib.HTMLWhitelistJSON) > 0 {
		if pol, err := sanitize.LoadPolicy(lib.HTMLWhitelistJSON); err == nil {
			sanFn = func(s string) (string, error) {
				return sanitize.Sanitize(s, pol, sanitize.ModeServe)
			}
		}
	}
	ctx := &template.Ctx{
		Palette:        pal,
		Registry:       reg,
		Anchor:         anchor,
		RenderEvidence: renderEvidence,
		AnchorAttr:     anchorAttr,
		RichText:       richText,
		RichTextCode:   richTextCode,
		RichInline:     richInlineFormat,
		SanitizeHTML:   sanFn,
		Doc:            doc,
	}
	title := getOr(doc, "title", "doc")
	theme := lib.Theme(str(doc, "theme"))
	extra := ""
	if truthy(get(doc, "page_css")) {
		extra = str(doc, "page_css")
	}
	var body []string
	pageBlocks := list(doc, "blocks")
	var pageStream []streamBlock
	for _, bv := range pageBlocks {
		b, _ := omap(bv)
		pageStream = append(pageStream, streamBlock{Type: str(b, "type"), Data: b})
	}
	assignCanvasBoardIDs(pageStream, getOr(doc, "slug", "page"))
	for _, bv := range pageBlocks {
		b, _ := omap(bv)
		s, _ := reg.Render(str(b, "type"), b, ctx)
		body = append(body, s)
	}
	suiteBar := renderSuiteBar(doc)
	suiteCSS := ""
	if suiteBar != "" {
		suiteCSS = "\n" + suiteBarCSS
	}
	bodyStr := strings.Join(body, "\n")
	tcss := themeSwitcherCSS(bodyStr, lib)
	if tcss != "" {
		tcss = "\n" + tcss
	}
	page := "<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n" +
		"<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n" +
		"<title>" + wire.HTMLEscape(title) + "</title>\n<style>\n" + theme + extra + suiteCSS + tcss + "\n</style>\n" +
		"</head>\n<body>\n" + suiteBar + "<div class=\"wrap\">\n\n" +
		bodyStr +
		"\n</div>\n</body>\n</html>\n"
	name := getOr(doc, "slug", "")
	if name == "" {
		name = "index"
	}
	if err := validateSafeSlug(name); err != nil {
		return "", "", err
	}
	return page, name + ".html", nil
}

// Publish renders a doc-tree into {filename: html} (publish.build). style picks
// the :root token block; "" uses the default (techno-dark).
func Publish(doc *wire.OrderedMap, style string, lib *library.Library) (map[string]string, error) {
	if style == "" {
		style = library.DefaultStyle
	}
	styleRoot, err := lib.Style(style)
	if err != nil {
		return nil, err
	}
	reg, err := buildRegistry(lib)
	if err != nil {
		return nil, err
	}
	rememberSearchLib(doc, lib)
	buildTree(doc)
	for _, nv := range list(doc, "_all") {
		n, _ := omap(nv)
		if err := validateSafeSlug(str(n, "slug")); err != nil {
			return nil, err
		}
	}
	// LAYER 2 pre-run gate: a node that names a missing template, or omits a
	// field the template requires, fails HERE with a message naming the gap —
	// before a single page is rendered. The discoverability defect this layer
	// exists to kill is precisely a capability that fails silently instead.
	if err := validateTemplates(doc, lib); err != nil {
		return nil, err
	}
	// In pager mode synthetic group nodes aren't tour stops (no content, no
	// left-nav to anchor), so they get no page — the tour is exactly the cover +
	// real content pages. (publish.build)
	skipGroups := isPager(doc) || resolveLayout(nil, doc) == "pager"
	pages := map[string]string{}
	for _, nv := range list(doc, "_all") {
		n, _ := omap(nv)
		if skipGroups && truthy(get(n, "is_group")) {
			continue
		}
		slug := str(n, "slug")
		if err := validateSafeSlug(slug); err != nil {
			return nil, err
		}
		pages[slug+".html"] = renderNode(n, doc, reg, styleRoot, lib)
	}
	pages["index.html"] = renderIndex(doc, reg, styleRoot, lib)
	return pages, nil
}

// validateSafeSlug ensures a node slug can only ever resolve to a single plain
// filename segment inside the output directory — even under `publish --no-lint`.
func validateSafeSlug(slug string) error {
	if slug == "" {
		return fmt.Errorf("invalid slug %q: must not be empty", slug)
	}
	for _, r := range slug {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("invalid slug %q: contains control character or null byte", slug)
		}
	}
	if strings.ContainsAny(slug, "/\\:") || strings.Contains(slug, "..") || slug == "." {
		return fmt.Errorf("invalid slug %q: path traversal or separator is not permitted", slug)
	}
	if filepath.IsAbs(slug) || filepath.Base(slug) != slug || filepath.Clean(slug) != slug {
		return fmt.Errorf("invalid slug %q: must be a single plain filename segment", slug)
	}
	return nil
}

// themeSwitcherCSS returns self-contained [data-style="..."] CSS rules for all
// shipped voices when htmlBody contains a theme-switcher control, so voice
// switching works offline over file:// and in frozen bundles without /lib/style-lock.css.
func themeSwitcherCSS(htmlBody string, lib *library.Library) string {
	if lib == nil {
		return ""
	}
	if !(strings.Contains(htmlBody, "class='tsw-wrap'") ||
		strings.Contains(htmlBody, `class="tsw-wrap"`) ||
		strings.Contains(htmlBody, "class='theme-switcher'") ||
		strings.Contains(htmlBody, `class="theme-switcher"`) ||
		strings.Contains(htmlBody, "data-style-switcher")) {
		return ""
	}
	if lib.Root != "" {
		if b, err := os.ReadFile(filepath.Join(lib.Root, "lib", "style-lock.css")); err == nil && len(b) > 0 {
			return strings.TrimSpace(string(b))
		}
	}
	if len(lib.Styles) == 0 {
		return ""
	}
	names := make([]string, 0, len(lib.Styles))
	for k := range lib.Styles {
		names = append(names, k)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, name := range names {
		css := lib.Styles[name]
		if idx := strings.Index(css, ":root{"); idx >= 0 {
			rest := css[idx+len(":root{"):]
			if end := strings.IndexByte(rest, '}'); end >= 0 {
				b.WriteString("[data-style=\"" + name + "\"]{" + rest[:end] + "}\n")
			}
		}
	}
	b.WriteString("[data-style]:not([data-style=\"custom\"]):not([data-style=\"_page\"]){font-family:var(--sans);}\n")
	b.WriteString("html[data-style]:not([data-style=\"custom\"]):not([data-style=\"_page\"]) body{background:radial-gradient(120% 90% at var(--sky, 0%) 0%, var(--surface2) 0%, var(--bg) 62%);color:var(--text);}\n")
	b.WriteString("html[data-style]:not([data-style=\"custom\"]):not([data-style=\"_page\"]) h1{background:linear-gradient(90deg, var(--text), var(--glow));-webkit-background-clip:text;background-clip:text;color:transparent;}\n")
	b.WriteString("html[data-style]:not([data-style=\"custom\"]):not([data-style=\"_page\"]) kbd,html[data-style]:not([data-style=\"custom\"]):not([data-style=\"_page\"]) code{background:var(--surface2);border-color:var(--border);color:var(--text);}\n")
	return strings.TrimSpace(b.String())
}
