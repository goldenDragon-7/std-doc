// search.go — the build-time full-text index (PRD P0-2, issue #14).
//
// One entry per non-group node, each with per-section anchors (so a hit
// deep-links to the exact region) and a flattened lowercased text blob. The
// shape mirrors what stddoc-lib/search.js consumes: entry.url/.title/.number/
// .text and section.anchor/.number/.name/.text (slug carried for parity).
//
// Issue #14 fix (DERIVED, never hand-listed): searchable block text is derived
// directly by walking each primitive's template AST in lib.TemplatesJSON
// (collecting `esc`/`rich`/`richcode`/`richinline` operands that appear in HTML
// text context, outside <tag ...> attributes, and recursing through `each`,
// `each_pairs`, and `compose`). Structural/layout keys are explicitly excluded
// so layout tokens never pollute search, while author-written `mermaid`/`ascii`
// source is explicitly pinned as included. Adding a new primitive to
// templates.json makes it searchable on day one with zero Go edits.
package core

import (
	"bytes"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"sync"

	"stddoc/internal/library"
	"stddoc/internal/template"
	"stddoc/internal/wire"
)

// SearchSection is one section anchor inside a node entry.
type SearchSection struct {
	Anchor string `json:"anchor"`
	Number string `json:"number"`
	Name   string `json:"name"`
	Text   string `json:"text"`
}

// SearchEntry is one indexed node (publish.py search_index out[] element).
type SearchEntry struct {
	Slug     string          `json:"slug"`
	URL      string          `json:"url"`
	Number   string          `json:"number"`
	Title    string          `json:"title"`
	Sections []SearchSection `json:"sections"`
	Text     string          `json:"text"`
}

// excludedSearchKeys is the explicit, documented structural/layout exclusion
// partition (C3 pre-probe Part 2 & Part 3). Operands that appear inside HTML
// opening tags (<... attr='...'>) are ALREADY auto-excluded by tag-state
// tracking; this set guards against structural/layout tokens ever polluting the
// index even if emitted outside an attribute.
//
// Pinned IN-SCOPE: `mermaid` and `ascii` source text ARE indexed so authors and
// readers can search symbols/filenames inside diagrams.
var excludedSearchKeys = map[string]bool{
	"align":       true,
	"gap":         true,
	"w":           true,
	"n":           true,
	"across":      true,
	"min":         true,
	"variant":     true,
	"control":     true,
	"placeholder": true,
	"slug":        true,
	"cls":         true,
	"span":        true,
	"mode":        true,
	"pct":         true,
	"open":        true,
	"at":          true,
	"type":        true,
	"tone":        true,
	"style":       true,
	"color":       true,
	"bg":          true,
	"border":      true,
	"icon":        true,
	"href":        true,
	"src":         true,
	"svg":         true,
	"side":        true,
	"swatch":      true,
	"facet":       true,
	"alt":         true,
	"@index":      true,
	"_number":     true,
}

func isExcludedSearchPath(path string) bool {
	if path == "" || excludedSearchKeys[path] {
		return true
	}
	if strings.HasPrefix(path, "@root.") {
		tail := strings.TrimPrefix(path, "@root.")
		if excludedSearchKeys[tail] || tail == "id" || tail == "control" {
			return true
		}
	}
	if i := strings.LastIndexByte(path, '.'); i >= 0 {
		leaf := path[i+1:]
		if excludedSearchKeys[leaf] {
			return true
		}
	}
	return false
}

// SearchSchema holds parsed template ASTs derived from lib.TemplatesJSON for
// data-driven block text extraction.
type SearchSchema struct {
	templates map[string][]any
	textKeys  map[string][]string
}

// DeriveSearchSchema parses templatesJSON into a reusable SearchSchema.
func DeriveSearchSchema(templatesJSON []byte) (*SearchSchema, error) {
	if len(templatesJSON) == 0 {
		return nil, nil
	}
	tmpls, err := template.LoadTemplates(templatesJSON)
	if err != nil {
		return nil, err
	}
	s := &SearchSchema{
		templates: tmpls,
		textKeys:  make(map[string][]string, len(tmpls)),
	}
	for name, ast := range tmpls {
		seen := map[string]bool{}
		collectTemplateTextKeys(ast, false, seen)
		if len(seen) > 0 {
			keys := make([]string, 0, len(seen))
			for k := range seen {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			s.textKeys[name] = keys
		}
	}
	return s, nil
}

// DeriveSearchKeys returns the derived map of primitive -> sorted text-bearing
// template operands discovered from templatesJSON.
func DeriveSearchKeys(templatesJSON []byte) (map[string][]string, error) {
	s, err := DeriveSearchSchema(templatesJSON)
	if err != nil || s == nil {
		return nil, err
	}
	out := make(map[string][]string, len(s.textKeys))
	for k, v := range s.textKeys {
		cp := make([]string, len(v))
		copy(cp, v)
		out[k] = cp
	}
	return out, nil
}

// scanHTMLTagState advances whether the template cursor is currently inside an
// HTML opening tag (<tag ...>) versus text content (>...<).
func scanHTMLTagState(s string, inTag bool) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '<':
			inTag = true
		case '>':
			inTag = false
		}
	}
	return inTag
}

var textOps = []string{"esc", "rich", "richcode", "richinline"}

func collectTemplateTextKeys(node any, inTag bool, out map[string]bool) bool {
	switch x := node.(type) {
	case string:
		return scanHTMLTagState(x, inTag)
	case []any:
		for _, el := range x {
			inTag = collectTemplateTextKeys(el, inTag, out)
		}
		return inTag
	case map[string]any:
		for _, op := range textOps {
			if raw, ok := x[op]; ok {
				if p, isStr := raw.(string); isStr && !inTag && !isExcludedSearchPath(p) {
					out[p] = true
				}
				return inTag
			}
		}
		if _, ok := x["each"]; ok {
			collectTemplateTextKeys(x["body"], inTag, out)
			return inTag
		}
		if _, ok := x["each_pairs"]; ok {
			collectTemplateTextKeys(x["body"], inTag, out)
			return inTag
		}
		if _, ok := x["if"]; ok {
			collectTemplateTextKeys(x["then"], inTag, out)
			collectTemplateTextKeys(x["else"], inTag, out)
			return inTag
		}
	}
	return inTag
}

// --- race-safe doc->lib association so core.SearchIndex(doc) after
// core.Publish(doc, style, lib) automatically uses lib.TemplatesJSON without
// requiring callers (such as cmdPublish) to change signature.

var (
	searchLibMu   sync.RWMutex
	docSearchLibs = map[*wire.OrderedMap]*library.Library{}
	lastSearchLib *library.Library
)

func rememberSearchLib(doc *wire.OrderedMap, lib *library.Library) {
	if lib == nil {
		return
	}
	searchLibMu.Lock()
	defer searchLibMu.Unlock()
	if len(docSearchLibs) > 256 {
		docSearchLibs = map[*wire.OrderedMap]*library.Library{}
	}
	if doc != nil {
		docSearchLibs[doc] = lib
	}
	lastSearchLib = lib
}

func lookupSearchLib(doc *wire.OrderedMap) *library.Library {
	searchLibMu.RLock()
	defer searchLibMu.RUnlock()
	if doc != nil {
		if lib, ok := docSearchLibs[doc]; ok && lib != nil {
			return lib
		}
	}
	return lastSearchLib
}

// SearchIndex builds the full-text index for a doc-tree. Backward-compatible
// entry point: automatically uses the Library associated with doc by Publish/
// Lint when available so cmdPublish indexes every primitive via TemplatesJSON.
func SearchIndex(doc *wire.OrderedMap) []SearchEntry {
	return SearchIndexWithLib(doc, lookupSearchLib(doc))
}

// SearchIndexWithLib builds the full-text index using lib.TemplatesJSON to
// derive every searchable block field automatically (and expanding Layer-2
// templated nodes when lib ships page_templates.json).
func SearchIndexWithLib(doc *wire.OrderedMap, lib *library.Library) []SearchEntry {
	buildTree(doc)
	var schema *SearchSchema
	if lib != nil && len(lib.TemplatesJSON) > 0 {
		schema, _ = DeriveSearchSchema(lib.TemplatesJSON)
	}
	var out []SearchEntry
	for _, nv := range list(doc, "_all") {
		n, ok := omap(nv)
		if !ok || truthy(get(n, "is_group")) {
			continue
		}
		num := str(n, "_number")
		slug := str(n, "slug")
		var secs []SearchSection
		for j, sv := range list(n, "sections") {
			s, ok := omap(sv)
			if !ok {
				continue
			}
			sid, _ := anchor(slug, j+1)
			number := "§" + itoa(j+1)
			if num != "" {
				number = num + " §" + itoa(j+1)
			}
			secs = append(secs, SearchSection{
				Anchor: sanitizeSearchAttr(sid),
				Number: number,
				Name:   str(s, "name"),
				Text:   sectionText(s),
			})
		}
		out = append(out, SearchEntry{
			Slug:     slug,
			URL:      sanitizeSearchURL(slug + ".html"),
			Number:   num,
			Title:    navLabel(str(n, "title")),
			Sections: secs,
			Text:     nodeTextWithSchema(n, lib, schema),
		})
	}
	if r, ok := omap(get(doc, "root")); ok {
		var parts []string
		parts = appendNonEmpty(parts, getOr(doc, "title", "Doc"), str(r, "title"), str(r, "subtitle"), str(r, "summary"))
		for _, bv := range list(r, "blocks") {
			if b, ok := omap(bv); ok {
				extractBlockText(b, schema, &parts, 0)
			}
		}
		for _, dv := range list(r, "diagrams") {
			if d, ok := omap(dv); ok {
				parts = appendNonEmpty(parts, str(d, "caption"), str(d, "title"), str(d, "ascii"), str(d, "mermaid"))
			}
		}
		if facets, ok := get(r, "facets").(*wire.OrderedMap); ok && facets != nil {
			for _, k := range facets.Keys() {
				v, _ := facets.Get(k)
				parts = appendNonEmpty(parts, k, wire.PyStr(v))
			}
		}
		out = append(out, SearchEntry{
			Slug:     "index",
			URL:      "index.html",
			Number:   "",
			Title:    navLabel(getOr(doc, "title", "Doc")),
			Sections: []SearchSection{},
			Text:     strings.ToLower(strings.Join(parts, " ")),
		})
	}
	return out
}

// sanitizeSearchURL percent-encodes characters that could break out of
// href='...' in search.js (', ", <, >, \, whitespace, control chars) and
// neutralizes dangerous URI schemes (javascript:, data:, vbscript:).
func sanitizeSearchURL(raw string) string {
	s := sanitizeSearchAttr(raw)
	low := strings.ToLower(s)
	for _, bad := range []string{"javascript:", "data:", "vbscript:", "file:", "blob:"} {
		if strings.HasPrefix(low, bad) {
			return "#"
		}
	}
	return s
}

func sanitizeSearchAttr(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch {
		case c == '\'':
			b.WriteString("%27")
		case c == '"':
			b.WriteString("%22")
		case c == '<':
			b.WriteString("%3C")
		case c == '>':
			b.WriteString("%3E")
		case c == '\\':
			b.WriteString("%5C")
		case c <= 0x20 || c == 0x7f:
			b.WriteString("%20")
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// MarshalSearchIndex serializes the index the way publish.py did:
// json.dumps(..., ensure_ascii=False) — no HTML-escaping of < > &, so prose in
// the text blobs survives verbatim. (Go's default Marshal escapes them.)
func MarshalSearchIndex(entries []SearchEntry) ([]byte, error) {
	if entries == nil {
		entries = []SearchEntry{}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(entries); err != nil {
		return nil, err
	}
	// Encode appends a trailing newline; strip it to match json.dumps.
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// nodeTextWithSchema flattens a node's prose, sections, diagrams, and blocks
// (including Layer-2 templated nodes and composed sub-blocks) into one
// lowercased search blob.
func nodeTextWithSchema(n *wire.OrderedMap, lib *library.Library, schema *SearchSchema) string {
	var parts []string
	parts = appendNonEmpty(parts, str(n, "title"), str(n, "tagline"))

	// Layer-2 templated nodes assemble primitive blocks via page_templates.json;
	// expand and index those blocks with the exact same derived AST walker.
	if str(n, "template") != "" && lib != nil {
		if tb, isTmpl, err := expandTemplatedNode(n, lib); isTmpl && err == nil {
			for _, sb := range tb {
				if sb.Data != nil {
					extractBlockText(sb.Data, schema, &parts, 0)
				}
			}
			indexExtraLayoutBlocks(n, schema, &parts)
			return strings.ToLower(strings.Join(parts, " "))
		}
	}

	for _, sv := range list(n, "sections") {
		s, ok := omap(sv)
		if !ok {
			continue
		}
		parts = appendNonEmpty(parts, str(s, "name"), str(s, "summary"))
		for _, iv := range list(s, "items") {
			it, ok := omap(iv)
			if !ok {
				continue
			}
			parts = appendNonEmpty(parts, str(it, "name"), str(it, "desc"))
		}
	}

	// Node-level diagrams (mermaid/ascii pinned IN-SCOPE per C3 pre-probe).
	for _, dv := range list(n, "diagrams") {
		d, ok := omap(dv)
		if !ok {
			continue
		}
		parts = appendNonEmpty(parts, str(d, "caption"), str(d, "title"), str(d, "ascii"), str(d, "mermaid"))
	}

	// Authored blocks[] — derived from lib.TemplatesJSON + hand-coded extractors.
	for _, bv := range list(n, "blocks") {
		b, ok := omap(bv)
		if !ok {
			continue
		}
		extractBlockText(b, schema, &parts, 0)
	}
	indexExtraLayoutBlocks(n, schema, &parts)

	return strings.ToLower(strings.Join(parts, " "))
}

func indexExtraLayoutBlocks(n *wire.OrderedMap, schema *SearchSchema, parts *[]string) {
	for _, key := range []string{"header_blocks", "aside_blocks"} {
		for _, bv := range list(n, key) {
			if b, ok := omap(bv); ok {
				extractBlockText(b, schema, parts, 0)
			}
		}
	}
	for _, vv := range list(n, "views") {
		v, ok := omap(vv)
		if !ok {
			continue
		}
		*parts = appendNonEmpty(*parts, str(v, "label"), str(v, "title"), str(v, "badge"))
		for _, bv := range list(v, "blocks") {
			if b, ok := omap(bv); ok {
				extractBlockText(b, schema, parts, 0)
			}
		}
	}
}

type searchFrame map[string]any

func resolveSearchPath(path string, env []searchFrame) any {
	if path == "" {
		return nil
	}
	toks := strings.Split(path, ".")
	head, rest := toks[0], toks[1:]

	var val any
	found := false
	for _, f := range env {
		if v, ok := f[head]; ok {
			val = v
			found = true
			break
		}
	}
	if !found {
		for _, f := range env {
			if obj, ok := f["@item"]; ok {
				if om, ok2 := obj.(*wire.OrderedMap); ok2 {
					val, _ = om.Get(head)
				}
				break
			}
		}
	}
	for _, t := range rest {
		if val == nil {
			return nil
		}
		switch cur := val.(type) {
		case *wire.OrderedMap:
			val, _ = cur.Get(t)
		case []any:
			idx, err := strconv.Atoi(t)
			if err != nil || idx < 0 || idx >= len(cur) {
				return nil
			}
			val = cur[idx]
		default:
			return nil
		}
	}
	return val
}

func extractBlockText(block *wire.OrderedMap, schema *SearchSchema, parts *[]string, depth int) {
	if block == nil || depth > maxWalkDepth {
		return
	}
	typ := str(block, "type")
	if schema != nil {
		if tmpl, ok := schema.templates[typ]; ok {
			env := []searchFrame{{"@item": block, "@root": block}}
			walkTemplateForText(tmpl, env, false, schema, parts, depth)
			return
		}
	}

	// Hand-coded primitives (not in templates.json) or nil-schema fallback.
	switch typ {
	case "diagram":
		*parts = appendNonEmpty(*parts, str(block, "title"), str(block, "caption"), str(block, "source"))
	case "diagrams":
		for _, dv := range list(block, "diagrams") {
			if d, ok := omap(dv); ok {
				*parts = appendNonEmpty(*parts, str(d, "caption"), str(d, "title"), str(d, "ascii"), str(d, "mermaid"))
			}
		}
	case "swimlane":
		*parts = appendNonEmpty(*parts, str(block, "title"), str(block, "caption"))
		for _, lv := range list(block, "lanes") {
			if l, ok := omap(lv); ok {
				*parts = appendNonEmpty(*parts, str(l, "name"), str(l, "title"), str(l, "label"))
				for _, iv := range list(l, "items") {
					switch it := iv.(type) {
					case string:
						*parts = appendNonEmpty(*parts, it)
					case *wire.OrderedMap:
						*parts = appendNonEmpty(*parts, str(it, "name"), str(it, "label"), str(it, "text"), str(it, "desc"))
					}
				}
			}
		}
	case "statetrack":
		*parts = appendNonEmpty(*parts, str(block, "title"), str(block, "caption"))
		for _, sv := range list(block, "states") {
			if s, ok := omap(sv); ok {
				*parts = appendNonEmpty(*parts, str(s, "name"), str(s, "label"), str(s, "desc"), str(s, "note"))
			}
		}
	case "tree":
		*parts = appendNonEmpty(*parts, str(block, "title"), str(block, "caption"))
		if root, ok := omap(get(block, "root")); ok {
			walkTreeNodeText(root, parts, depth+1)
		}
	default:
		if schema == nil {
			// Safe fallback when SearchIndex(doc) is called with no Library at all.
			walkFallbackBlockText(block, parts, depth+1)
		}
	}
}

func walkTemplateForText(node any, env []searchFrame, inTag bool, schema *SearchSchema, parts *[]string, depth int) bool {
	if depth > maxWalkDepth {
		return inTag
	}
	switch x := node.(type) {
	case string:
		return scanHTMLTagState(x, inTag)
	case []any:
		for _, el := range x {
			inTag = walkTemplateForText(el, env, inTag, schema, parts, depth)
		}
		return inTag
	case map[string]any:
		for _, op := range textOps {
			if raw, ok := x[op]; ok {
				if p, isStr := raw.(string); isStr && !inTag && !isExcludedSearchPath(p) {
					if v := resolveSearchPath(p, env); v != nil {
						if s := wire.PyStr(v); s != "" {
							*parts = append(*parts, s)
						}
					}
				}
				return inTag
			}
		}
		if raw, ok := x["each"]; ok {
			if p, isStr := raw.(string); isStr {
				if items, ok2 := resolveSearchPath(p, env).([]any); ok2 {
					for _, item := range items {
						subEnv := append([]searchFrame{{"@item": item}}, env...)
						walkTemplateForText(x["body"], subEnv, inTag, schema, parts, depth+1)
					}
				}
			}
			return inTag
		}
		if raw, ok := x["each_pairs"]; ok {
			if p, isStr := raw.(string); isStr {
				if om, ok2 := resolveSearchPath(p, env).(*wire.OrderedMap); ok2 && om != nil {
					for _, k := range om.Keys() {
						v, _ := om.Get(k)
						subEnv := append([]searchFrame{{"@key": k, "@val": v}}, env...)
						walkTemplateForText(x["body"], subEnv, inTag, schema, parts, depth+1)
					}
				}
			}
			return inTag
		}
		if _, ok := x["if"]; ok {
			walkTemplateForText(x["then"], env, inTag, schema, parts, depth)
			walkTemplateForText(x["else"], env, inTag, schema, parts, depth)
			return inTag
		}
		if raw, ok := x["compose"]; ok {
			if p, isStr := raw.(string); isStr {
				val := resolveSearchPath(p, env)
				switch v := val.(type) {
				case []any:
					for _, el := range v {
						if child, ok2 := omap(el); ok2 {
							extractBlockText(child, schema, parts, depth+1)
						}
					}
				case *wire.OrderedMap:
					extractBlockText(v, schema, parts, depth+1)
				}
			}
			return inTag
		}
	}
	return inTag
}

func walkTreeNodeText(n *wire.OrderedMap, parts *[]string, depth int) {
	if n == nil || depth > maxWalkDepth {
		return
	}
	*parts = appendNonEmpty(*parts, str(n, "label"), str(n, "name"), str(n, "title"), str(n, "desc"), str(n, "note"))
	for _, cv := range list(n, "children") {
		if c, ok := omap(cv); ok {
			walkTreeNodeText(c, parts, depth+1)
		}
	}
}

func walkFallbackBlockText(v any, parts *[]string, depth int) {
	if depth > maxWalkDepth {
		return
	}
	switch x := v.(type) {
	case *wire.OrderedMap:
		if x == nil {
			return
		}
		for _, k := range x.Keys() {
			if isExcludedSearchPath(k) {
				continue
			}
			val, _ := x.Get(k)
			switch vv := val.(type) {
			case string:
				*parts = appendNonEmpty(*parts, vv)
			default:
				walkFallbackBlockText(vv, parts, depth+1)
			}
		}
	case []any:
		for _, el := range x {
			switch vv := el.(type) {
			case string:
				*parts = appendNonEmpty(*parts, vv)
			default:
				walkFallbackBlockText(vv, parts, depth+1)
			}
		}
	}
}

// sectionText flattens one section's prose (publish._section_text).
func sectionText(s *wire.OrderedMap) string {
	var parts []string
	parts = appendNonEmpty(parts, str(s, "name"), str(s, "summary"))
	for _, iv := range list(s, "items") {
		it, ok := omap(iv)
		if !ok {
			continue
		}
		parts = appendNonEmpty(parts, str(it, "name"), str(it, "desc"))
	}
	return strings.ToLower(strings.Join(parts, " "))
}

func appendNonEmpty(parts []string, vals ...string) []string {
	for _, v := range vals {
		if v != "" {
			parts = append(parts, v)
		}
	}
	return parts
}
