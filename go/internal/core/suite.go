package core

import (
	"strings"

	"stddoc/internal/template"
	"stddoc/internal/wire"
)

// suiteBarCSS styles the optional cross-kit suite navigation bar.
// Uses position:relative (normal document flow at top of <body>) so sticky
// .topnav (top:0) and .ltab-bar-wrap (top:50px) never collide or overlap.
// Zero backticks (ARM 3) and zero oklch (guardrail).
const suiteBarCSS = `
.cf-suite-bar{position:relative;z-index:45;display:flex;align-items:center;gap:12px;flex-wrap:wrap;min-height:34px;padding:6px 18px;background:color-mix(in oklab,var(--surface) 92%,var(--bg));border-bottom:1px solid var(--border);font-family:var(--sans);font-size:12px;line-height:1.3}
.cf-sb-brand{font-family:var(--mono);font-size:11px;font-weight:700;letter-spacing:.12em;text-transform:uppercase;color:var(--glow);text-decoration:none;white-space:nowrap;padding-right:10px;border-right:1px solid var(--border)}
.cf-sb-brand:hover{text-decoration:none;opacity:.9}
.cf-sb-links{display:flex;align-items:center;gap:6px;flex-wrap:wrap}
.cf-sb-link{color:var(--text-dim);text-decoration:none;padding:3px 9px;border-radius:999px;border:1px solid transparent;transition:color .15s,border-color .15s,background .15s;white-space:nowrap}
.cf-sb-link:hover{color:var(--glow);background:color-mix(in oklab,var(--glow) 8%,transparent);text-decoration:none}
.cf-sb-link.active{color:var(--glow);font-weight:600;border-color:color-mix(in oklab,var(--glow) 40%,var(--border));background:color-mix(in oklab,var(--glow) 12%,var(--surface))}
@media (prefers-reduced-motion: reduce){.cf-sb-link{transition:none}}
@media (forced-colors: active){.cf-suite-bar{background:Canvas;border-bottom:1px solid CanvasText}.cf-sb-link.active{outline:2px solid Highlight}}
@media print{.cf-suite-bar{display:none !important}}
`

// renderSuiteBar emits the optional top-of-body cross-kit navigation bar when
// doc.suite.items is non-empty. Returns "" when absent or empty so existing
// docs remain 100% byte-identical (A0-5).
func renderSuiteBar(doc *wire.OrderedMap) string {
	if doc == nil {
		return ""
	}
	suite, ok := omap(get(doc, "suite"))
	if !ok || suite == nil {
		return ""
	}
	items := list(suite, "items")
	if len(items) == 0 {
		return ""
	}
	current := str(suite, "current")
	var links strings.Builder
	count := 0
	for _, iv := range items {
		it, ok := omap(iv)
		if !ok || it == nil {
			continue
		}
		label := str(it, "label")
		href := str(it, "href")
		if label == "" || href == "" {
			continue
		}
		safeHref, err := template.ValidateHref(href)
		if err != nil || safeHref == "" {
			continue
		}
		id := str(it, "id")
		cls := "cf-sb-link"
		aria := ""
		if current != "" && id == current {
			cls += " active"
			aria = " aria-current='page'"
		}
		links.WriteString("<a class='" + cls + "' href='" + safeHref + "'" + aria + ">" + esc(label) + "</a>")
		count++
	}
	if count == 0 {
		return ""
	}
	var h strings.Builder
	h.WriteString("<nav class='cf-suite-bar' aria-label='Documentation suite'>")
	if brand := str(suite, "brand"); brand != "" {
		if brandHref := str(suite, "brand_href"); brandHref != "" {
			if safeBrandHref, err := template.ValidateHref(brandHref); err == nil && safeBrandHref != "" {
				h.WriteString("<a class='cf-sb-brand' href='" + safeBrandHref + "'>" + esc(brand) + "</a>")
			} else {
				h.WriteString("<span class='cf-sb-brand'>" + esc(brand) + "</span>")
			}
		} else {
			h.WriteString("<span class='cf-sb-brand'>" + esc(brand) + "</span>")
		}
	}
	h.WriteString("<div class='cf-sb-links'>" + links.String() + "</div>")
	h.WriteString("</nav>")
	return h.String()
}
