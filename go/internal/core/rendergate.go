package core

import (
	"html"
	"regexp"
	"sort"
	"strings"

	"stddoc/internal/library"
	"stddoc/internal/registry"
	"stddoc/internal/wire"
)

// LintRendered is the authored-vs-rendered gate (cluster C1, gitea #11/#12/#13).
//
// It exists because std-doc had no instrument anywhere comparing AUTHORED intent
// to RENDERED output. Conformance proves "byte-identical to last time"; Lint
// proves "the JSON typechecks". Neither asks the only question the reader cares
// about: *did the reader get what the author wrote?* Every defect of that shape
// — a raised block becoming an in-band error box, a row shape yielding zero
// cells, an inline-code marker surviving as a literal backtick — was therefore
// publishable with a `clean ✓` exit 0.
//
// This is deliberately NOT part of Lint(). Lint() carries a hard, documented
// invariant that it never renders (see its doc comment), and that invariant is
// load-bearing — lint must not be able to change output. So the render-truth
// pass is a separate function, rendered once via Publish, with its findings
// merged by the CALLER (cmdLint / cmdPublish) into the same exit-code decision.
//
// Three arms, each with its own level, chosen by whether the defect is a
// content LOSS the reader can never recover (error) or a cosmetic survival the
// reader can still read through (warn):
//
//	ARM 1   render-error-box  ERROR — a std-doc render error replaced authored content
//	ARM 2   empty-table       ERROR — EVERY authored row rendered with zero cells
//	ARM 2.b partial-row-loss  ERROR — SOME authored rows rendered with zero cells
//	ARM 2.c empty-cells       ERROR — surviving <td>s rendered EMPTY in excess of authored blanks
//	ARM 3   literal-backtick  WARN  — authored inline-code marker reached the reader
//
// ARM 2.b is kept distinct from ARM 2 rather than folded into it. Total loss
// gives the reader a visibly empty table they will report; partial loss gives
// them a table that LOOKS complete and is quietly missing rows, which is worse
// and is the likelier authoring mistake. Both get their own message so the
// author is told which one they are looking at.
//
// ARM 3 is a warn on purpose: a literal backtick in prose is legal authoring,
// the underlying wiring defect (#10) is owned by another lane, and a gate that
// hard-fails on it would fight that fix rather than guard it. It checks only
// authored-intent-vs-rendered, so it goes quiet the moment #10 lands.
func LintRendered(doc *wire.OrderedMap, lib *library.Library) ([]registry.Finding, error) {
	// Compute the AUTHORED half of ARM 3 before rendering. Publish decorates
	// the tree it is handed (it can introduce a back-reference, which a naive
	// walk follows forever — MEASURED as a stack overflow), so "what did the
	// author ask for" must be read off the pristine doc, not the post-render one.
	authoredCode := authoredInlineCode(doc)

	// ARM 2.c's authored half, read off the pristine doc for the same reason:
	// how many cells did the author DELIBERATELY leave blank? Any rendered
	// empty cell beyond that count is content the reader lost.
	authoredBlankCells := countAuthoredBlankCells(doc)

	pages, err := Publish(doc, "", lib)
	if err != nil {
		return nil, err
	}

	var out []registry.Finding
	var backtickPages []string
	for _, name := range sortedKeys(pages) {
		page := pages[name]
		slug := strings.TrimSuffix(name, ".html")

		// ARM 1 — a render error box reached the page. The registry's error
		// boundary turns a raised block into visible in-band HTML and returns a
		// nil error, so nothing upstream can observe it. This is the only place
		// that asks.
		if n := strings.Count(page, "std-doc-error"); n > 0 {
			for _, msg := range renderErrorMessages(page) {
				out = append(out, errf(slug, "render error box reached the page: %s", msg))
			}
		}

		// ARM 2 — a rendered <table> carrying authored rows but zero cells. A
		// <tr> inside <tbody> proves a row WAS authored; zero <td> proves every
		// cell of it was dropped. (A table with no authored rows renders an
		// empty <tbody> with no <tr> at all, so this cannot false-positive on
		// a legitimately row-less table.)
		for i, tbl := range tableBodies(page) {
			rows := splitRows(tbl)
			if len(rows) == 0 {
				continue
			}
			dropped := 0
			for _, r := range rows {
				if !strings.Contains(r, "<td") {
					dropped++
				}
			}
			switch {
			case dropped == 0:
				// every authored row reached the reader with cells
			case dropped == len(rows):
				out = append(out, errf(slug,
					"table #%d rendered %d authored row(s) with 0 cells — "+
						"the reader got an empty table (check the row shape: "+
						"rows must be arrays, not {\"cells\": [...]})", i+1, len(rows)))
			default:
				out = append(out, errf(slug,
					"table #%d silently dropped %d of %d authored row(s) — "+
						"those rows rendered with 0 cells while the others rendered "+
						"normally, so the table LOOKS fine and the content is gone "+
						"(check the row shape: rows must be arrays, not "+
						"{\"cells\": [...]})", i+1, dropped, len(rows)))
			}
		}

		// ARM 2.c — the cells SURVIVED as <td> elements but came out EMPTY.
		// Found by attester-std-doc-stage3-r2: a decisionmatrix row whose cells
		// are authored as bare strings (the primitive reads {"text":…}) renders
		// its <td>s present and blank. ARM 2/2.b both decide at ROW level ("this
		// <tr> has zero <td>"), so cell-level loss is invisible to them: the row
		// has its cells, the cells have nothing in them, and the table looks
		// complete to everyone except the reader who needed the content.
		//
		// The rule is a COUNT COMPARISON, not "an empty <td> is bad" — an author
		// is allowed to leave a cell blank on purpose. Only blank cells IN EXCESS
		// of the blanks the author actually wrote are a loss.
		if blank := countBlankCells(page); blank > authoredBlankCells {
			out = append(out, errf(slug,
				"%d table cell(s) rendered EMPTY while the author wrote only %d "+
					"blank cell(s) — the <td>s survived but their content did not, "+
					"so the table looks complete and the text is gone (check the "+
					"cell shape against the primitive: e.g. decisionmatrix cells "+
					"must be {\"text\": …}, not bare strings)",
				blank, authoredBlankCells))
		}

		// ARM 3 — an authored inline-code marker survived into the reader's
		// page as a literal backtick. Authored-intent-vs-rendered only: we warn
		// solely when the SOURCE actually asked for inline code (a paired
		// backtick span) AND a literal backtick reached the rendered output.
		// Mask <pre class='diagram'>...</pre> blocks (ascii primitive) first so
		// legitimate literal backticks inside ASCII diagrams do not false-positive.
		if authoredCode && strings.Contains(reDiagramPre.ReplaceAllString(page, ""), "`") {
			backtickPages = append(backtickPages, slug)
		}
	}

	// ARM 3 reports ONCE per doc, naming the affected pages. The defect is one
	// wiring bug, not one bug per page; N identical warnings would be noise
	// that trains authors to skim past the gate.
	if len(backtickPages) > 0 {
		out = append(out, warnf(backtickPages[0],
			"authored inline-code marker rendered as a literal backtick on "+
				"%d page(s) [%s] — the reader sees ` instead of <code> (gitea #10)",
			len(backtickPages), strings.Join(backtickPages, " ")))
	}
	return out, nil
}

// renderErrorMessages extracts the human-readable text of each std-doc render
// error box, so the finding names the actual failure rather than just its count.
var reRenderError = regexp.MustCompile(
	`(?s)<div class='std-doc-error'[^>]*>(.*?)</div>`)

var reDiagramPre = regexp.MustCompile(
	`(?s)<pre\b[^>]*class\s*=\s*['"][^'"]*\bdiagram\b[^'"]*['"][^>]*>.*?</pre>`)

func renderErrorMessages(page string) []string {
	var out []string
	for _, m := range reRenderError.FindAllStringSubmatch(page, -1) {
		txt := strings.TrimSpace(html.UnescapeString(m[1]))
		txt = strings.ReplaceAll(txt, "\n", " ")
		if txt != "" {
			out = append(out, txt)
		}
	}
	if len(out) == 0 {
		out = append(out, "(unparsed error box)")
	}
	return out
}

// tableBodies returns the inner HTML of every rendered <tbody>. Scanning the
// body (not the whole table) keeps the header's <th> row out of the row count.
func tableBodies(page string) []string {
	var out []string
	rest := page
	for {
		i := strings.Index(rest, "<tbody")
		if i < 0 {
			return out
		}
		open := strings.Index(rest[i:], ">")
		if open < 0 {
			return out
		}
		start := i + open + 1
		j := strings.Index(rest[start:], "</tbody>")
		if j < 0 {
			return out
		}
		out = append(out, rest[start:start+j])
		rest = rest[start+j:]
	}
}

// countBlankCells counts rendered <td> elements whose visible content is empty.
// "Visible" means after stripping tags and whitespace: a cell holding only a
// <span> wrapper with no text is still blank to the reader.
func countBlankCells(page string) int {
	n := 0
	for _, tbody := range tableBodies(page) {
		for _, cell := range splitCells(tbody) {
			if visibleText(cell) == "" {
				n++
			}
		}
	}
	return n
}

// splitCells returns the inner HTML of every <td> in a rendered <tbody>.
func splitCells(tbody string) []string {
	var out []string
	rest := tbody
	for {
		i := strings.Index(rest, "<td")
		if i < 0 {
			return out
		}
		open := strings.Index(rest[i:], ">")
		if open < 0 {
			return out
		}
		start := i + open + 1
		j := strings.Index(rest[start:], "</td>")
		if j < 0 {
			return out
		}
		out = append(out, rest[start:start+j])
		rest = rest[start+j:]
	}
}

// visibleText strips tags and entities and returns what the reader can read.
func visibleText(frag string) string {
	var b strings.Builder
	depth := 0
	for _, r := range frag {
		switch {
		case r == '<':
			depth++
		case r == '>':
			if depth > 0 {
				depth--
			}
		case depth == 0:
			b.WriteRune(r)
		}
	}
	txt := html.UnescapeString(b.String())
	return strings.TrimSpace(strings.ReplaceAll(txt, "\u00a0", " "))
}

// countAuthoredBlankCells counts cells the AUTHOR deliberately left blank, so
// ARM 2.c can subtract them and only report blanks it did not ask for.
//
// A "cell" is an element of a `cells` array, or an element of a row array, in
// any block carrying rows. A cell is blank when its text is empty: for a bare
// string that is the string itself; for an object it is the first of
// text/label/name that is present. An object with NO text-bearing key at all is
// NOT counted as authored-blank — it may legitimately render a glyph or badge
// from other fields, and guessing otherwise would make this arm cry wolf.
func countAuthoredBlankCells(doc *wire.OrderedMap) int {
	n := 0
	forEachAuthoredCell(doc, 0, func(cell any) {
		switch c := cell.(type) {
		case string:
			if strings.TrimSpace(c) == "" {
				n++
			}
		case *wire.OrderedMap:
			for _, k := range []string{"text", "label", "name"} {
				if v, ok := c.Get(k); ok {
					if sv, isStr := v.(string); isStr && strings.TrimSpace(sv) == "" {
						n++
					}
					return
				}
			}
		}
	})
	return n
}

// forEachAuthoredCell visits every authored table cell in the doc-tree. Depth
// is bounded for the same cyclic-tree reason as walkStrings.
func forEachAuthoredCell(v any, depth int, fn func(any)) {
	if depth > maxWalkDepth {
		return
	}
	switch t := v.(type) {
	case []any:
		for _, e := range t {
			forEachAuthoredCell(e, depth+1, fn)
		}
	case *wire.OrderedMap:
		if t == nil {
			return
		}
		if rowsVal, ok := t.Get("rows"); ok {
			if rows, isArr := rowsVal.([]any); isArr {
				for _, row := range rows {
					switch r := row.(type) {
					case []any: // row authored as a bare array of cells
						for _, c := range r {
							fn(c)
						}
					case *wire.OrderedMap:
						if cv, hasCells := r.Get("cells"); hasCells {
							if cells, isArr2 := cv.([]any); isArr2 {
								for _, c := range cells {
									fn(c)
								}
							}
						}
					}
				}
			}
		}
		for _, k := range t.Keys() {
			val, _ := t.Get(k)
			forEachAuthoredCell(val, depth+1, fn)
		}
	}
}

// splitRows returns the inner HTML of every <tr> in a rendered <tbody>.
//
// ARM 2 must count cells PER ROW, not over the whole body. The first version of
// this gate counted <tr> and <td> across the entire <tbody> and fired only when
// the total cell count was zero, so it could see only TOTAL loss. A group
// mixing one correct row with one {"cells":[...]} row drops the broken row's
// content while the GOOD row's <td>s hold the whole-body count above zero —
// the gate stayed silent, publish exited 0, and the table LOOKED fine. That gap
// was found by attester-std-doc-stage3-r1 on the round-1 attest, and it is the
// likelier authoring mistake than total loss: appending one row to a working
// table is exactly how the broken shape gets introduced.
//
// Note the rule is "a row with zero cells", NOT "total cells < total rows".
// The latter was the remedy as first described, and it does not hold: for the
// 2-column fixture above, one good row (2 <td>) plus one dropped row gives
// cells=2, rows=2, so cells < rows is FALSE and the arm would stay dark on the
// very case it was written for. Per-row zero is column-count-independent.
func splitRows(tbody string) []string {
	var out []string
	parts := strings.Split(tbody, "<tr")
	for i, p := range parts {
		if i == 0 {
			continue // text before the first <tr> is not a row
		}
		out = append(out, p)
	}
	return out
}

// authoredInlineCode reports whether the SOURCE doc asks for inline code
// anywhere — a paired backtick span in any string value. This is the "authored
// intent" half of ARM 3; without it a stray backtick in rendered CSS or script
// would warn on a doc that never asked for inline code.
func authoredInlineCode(doc *wire.OrderedMap) bool {
	found := false
	walkStrings(doc, 0, func(s string) {
		if found {
			return
		}
		if i := strings.Index(s, "`"); i >= 0 && strings.Contains(s[i+1:], "`") {
			found = true
		}
	})
	return found
}

// walkStrings visits every string value reachable in a parsed doc-tree.
//
// depth is a hard bound, not a style choice: a doc-tree is not guaranteed
// acyclic (Publish can decorate a node with a back-reference to its parent),
// and an unbounded walk over a cyclic tree overflows the stack and kills the
// process. maxWalkDepth is far deeper than any legal authored nesting, so the
// bound can only ever be hit by a cycle.
const maxWalkDepth = 64

func walkStrings(v any, depth int, fn func(string)) {
	if depth > maxWalkDepth {
		return
	}
	switch t := v.(type) {
	case string:
		fn(t)
	case []any:
		for _, e := range t {
			walkStrings(e, depth+1, fn)
		}
	case *wire.OrderedMap:
		if t == nil {
			return
		}
		for _, k := range t.Keys() {
			val, _ := t.Get(k)
			walkStrings(val, depth+1, fn)
		}
	}
}

// sortedKeys gives LintRendered a stable, page-ordered finding sequence so its
// output is reproducible run to run.
func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
