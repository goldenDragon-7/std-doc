// Package library loads the engine's verbatim data (the primitive/style/theme
// library) from a data directory at RUNTIME — it is data, not code, and is
// fully replaceable. The frozen binary is the engine only; a stranger can
// delete our defaults in stddoc-lib/ and supply their own wholesale. Reading
// these files is no different in trust from reading the source.json the engine
// already reads (bounded interpreter, no eval/network/shell).
//
// The Library struct mirrors the old go:embed assets package field-for-field so
// every byte of output stays identical: the 17 templates, the per-primitive CSS
// dump, the body CSS, the named-style :root files, the page atoms, the two
// inline JS blobs, and the inline themes.
package library

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DefaultStyle mirrors publish.DEFAULT_STYLE.
const DefaultStyle = "techno-dark"

// Library holds the loaded data the renderer needs. Fields mirror the old
// assets package exactly so consumers (template.LoadTemplates, json.Unmarshal)
// are fed identical bytes.
type Library struct {
	TemplatesJSON      []byte            // templates.json — raw
	PageAtomsJSON      []byte            // page_atoms.json — raw
	PrimitiveCSSJSON   []byte            // primitive_css.json — raw
	DiagramEnginesJSON []byte            // diagram_engines.json — raw; OPTIONAL (nil if absent, so older library trees still load)
	HTMLWhitelistJSON  []byte            // html_whitelist.json — raw; OPTIONAL (nil if absent). The sanitizer policy for the `html` bounded-value primitive; absent means the html primitive refuses to render rather than emitting ungated author HTML.
	UtilityCSSJSON     []byte            // utility_css.json — raw; OPTIONAL (nil if absent). The utility layer: tone/spacing modifiers bound to palette tokens, emitted only for classes a page actually uses.
	PageTemplatesJSON  []byte            // page_templates.json — raw; OPTIONAL (nil if absent). LAYER 2: named page templates that assemble primitives from a friendly JSON data shape. A node naming an unknown template is a loud error; a doc that names none is byte-identical to the pre-template engine.
	BodyCSS            string            // body.css — raw
	SearchJS           string            // search.js — raw
	NavScrollJS        string            // nav_scroll.js — raw
	Styles             map[string]string // styles/*.css — trimmed, keyed by basename w/o .css
	Themes             map[string]string // themes/*.css — raw, keyed by basename w/o .css
	FlintSVGs          map[string]string // flint/*.svg — pre-rendered freeze-clean Vega-Lite charts, keyed by basename w/o .svg (underscores); OPTIONAL (engine #3, Slice 0 catalog)
	Layouts            map[string][]byte // layouts/*.json — OPTIONAL, keyed by basename w/o .json; pluggable page layout templates
	Root               string            // the directory this library was loaded from — for self-diagnosing errors
}

// Style returns the :root token block for a named style, trimmed exactly as the
// reference's load_style() does (file.read().strip()).
func (l *Library) Style(name string) (string, error) {
	if s, ok := l.Styles[name]; ok {
		return s, nil
	}
	avail := make([]string, 0, len(l.Styles))
	for k := range l.Styles {
		avail = append(avail, k)
	}
	sort.Strings(avail)
	return "", fmt.Errorf("unknown style %q; available: %s", name, strings.Join(avail, ", "))
}

// Theme returns the inline theme stylesheet for a layout:page doc
// (core.page.load_theme): the file's raw bytes, or "" if the theme is absent.
func (l *Library) Theme(name string) string {
	return l.Themes[name]
}

// LayoutNames returns sorted names of installed JSON layout templates.
func (l *Library) LayoutNames() []string {
	if l == nil || len(l.Layouts) == 0 {
		return nil
	}
	names := make([]string, 0, len(l.Layouts))
	for k := range l.Layouts {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// Load reads the full default library from root: templates.json, page_atoms.json,
// primitive_css.json, body.css, search.js, nav_scroll.js, styles/*.css, and
// themes/*.css. Pure runtime — a missing required file is a loud error naming
// the path, never a silent fallback.
func Load(root string) (*Library, error) {
	lib := &Library{
		Root:      root,
		Styles:    map[string]string{},
		Themes:    map[string]string{},
		FlintSVGs: map[string]string{},
		Layouts:   map[string][]byte{},
	}

	var err error
	if lib.TemplatesJSON, err = readBytes(root, "templates.json"); err != nil {
		return nil, err
	}
	if lib.PageAtomsJSON, err = readBytes(root, "page_atoms.json"); err != nil {
		return nil, err
	}
	if lib.PrimitiveCSSJSON, err = readBytes(root, "primitive_css.json"); err != nil {
		return nil, err
	}
	// diagram_engines.json — OPTIONAL. The best-engine-per-type routing table
	// (the diagram team's vetted standard). Absent in older library trees; a
	// nil value simply means the diagram primitive falls back to its built-in
	// default routing, so a missing file must never fail Load (backward-compat +
	// the byte-identical strangler proof for pre-existing pages).
	if b, rerr := os.ReadFile(filepath.Join(root, "diagram_engines.json")); rerr == nil {
		lib.DiagramEnginesJSON = b
	}
	// utility_css.json — OPTIONAL, same backward-compat contract as above. The
	// utility layer (tone/spacing modifiers bound to palette tokens). Absent in
	// older library trees; nil simply means no utility CSS is ever emitted,
	// which is byte-identical to the pre-utility engine.
	if b, rerr := os.ReadFile(filepath.Join(root, "utility_css.json")); rerr == nil {
		lib.UtilityCSSJSON = b
	}
	// page_templates.json — OPTIONAL, same backward-compat contract. Layer 2's
	// named assembly templates. Absent in older library trees; nil simply means
	// no `template` key can resolve, and a doc that names none renders through the
	// identical pre-template path (the strangler proof).
	if b, rerr := os.ReadFile(filepath.Join(root, "page_templates.json")); rerr == nil {
		lib.PageTemplatesJSON = b
	}
	// html_whitelist.json — OPTIONAL to LOAD, mandatory to USE. Absent simply
	// means an older library tree; the html primitive then refuses loudly
	// rather than emitting author HTML through no gate at all.
	if b, rerr := os.ReadFile(filepath.Join(root, "html_whitelist.json")); rerr == nil {
		lib.HTMLWhitelistJSON = b
	}
	if lib.BodyCSS, err = readString(root, "body.css"); err != nil {
		return nil, err
	}
	if lib.SearchJS, err = readString(root, "search.js"); err != nil {
		return nil, err
	}
	if lib.NavScrollJS, err = readString(root, "nav_scroll.js"); err != nil {
		return nil, err
	}

	// styles/*.css — trimmed (str.strip semantics). Required dir.
	stylesDir := filepath.Join(root, "styles")
	styleFiles, err := os.ReadDir(stylesDir)
	if err != nil {
		return nil, fmt.Errorf("library: reading styles dir %s: %w", stylesDir, err)
	}
	for _, f := range styleFiles {
		// Skip dirs, non-.css, and dotfiles — e.g. macOS AppleDouble "._*.css"
		// cruft that survives a careless tar would otherwise register a junk
		// style key and silently pollute the library.
		if f.IsDir() || strings.HasPrefix(f.Name(), ".") || !strings.HasSuffix(f.Name(), ".css") {
			continue
		}
		b, rerr := os.ReadFile(filepath.Join(stylesDir, f.Name()))
		if rerr != nil {
			return nil, fmt.Errorf("library: reading style %s: %w", f.Name(), rerr)
		}
		key := strings.TrimSuffix(f.Name(), ".css")
		lib.Styles[key] = trimSpace(string(b))
	}

	// themes/*.css — raw bytes, optional (absent theme => "" via Theme()).
	themesDir := filepath.Join(root, "themes")
	themeFiles, terr := os.ReadDir(themesDir)
	if terr == nil {
		for _, f := range themeFiles {
			// Same dotfile guard as styles (AppleDouble "._*.css" cruft).
			if f.IsDir() || strings.HasPrefix(f.Name(), ".") || !strings.HasSuffix(f.Name(), ".css") {
				continue
			}
			b, rerr := os.ReadFile(filepath.Join(themesDir, f.Name()))
			if rerr != nil {
				return nil, fmt.Errorf("library: reading theme %s: %w", f.Name(), rerr)
			}
			key := strings.TrimSuffix(f.Name(), ".css")
			lib.Themes[key] = string(b)
		}
	} else if !os.IsNotExist(terr) {
		return nil, fmt.Errorf("library: reading themes dir %s: %w", themesDir, terr)
	}

	// flint/*.svg — the pre-rendered Vega-Lite chart catalog (engine #3, Slice 0),
	// keyed by basename w/o .svg. OPTIONAL: absent in older library trees, so a
	// missing dir must never fail Load. The diagram primitive embeds a named
	// chart's SVG directly, so an author can `dtype: histogram` instead of pasting
	// markup. Each SVG is freeze-clean (0 external refs) by construction.
	flintDir := filepath.Join(root, "flint")
	flintFiles, ferr := os.ReadDir(flintDir)
	if ferr == nil {
		for _, f := range flintFiles {
			// Same dotfile guard as styles/themes (AppleDouble "._*.svg" cruft).
			if f.IsDir() || strings.HasPrefix(f.Name(), ".") || !strings.HasSuffix(f.Name(), ".svg") {
				continue
			}
			b, rerr := os.ReadFile(filepath.Join(flintDir, f.Name()))
			if rerr != nil {
				return nil, fmt.Errorf("library: reading flint svg %s: %w", f.Name(), rerr)
			}
			key := strings.TrimSuffix(f.Name(), ".svg")
			lib.FlintSVGs[key] = string(b)
		}
	} else if !os.IsNotExist(ferr) {
		return nil, fmt.Errorf("library: reading flint dir %s: %w", flintDir, ferr)
	}

	// layouts/*.json — OPTIONAL dir so older --plugins trees still load.
	// Skips dotfiles (e.g. macOS AppleDouble "._*.json" cruft).
	layoutsDir := filepath.Join(root, "layouts")
	layoutFiles, lerr := os.ReadDir(layoutsDir)
	if lerr == nil {
		for _, f := range layoutFiles {
			if f.IsDir() || strings.HasPrefix(f.Name(), ".") || !strings.HasSuffix(f.Name(), ".json") {
				continue
			}
			b, rerr := os.ReadFile(filepath.Join(layoutsDir, f.Name()))
			if rerr != nil {
				return nil, fmt.Errorf("library: reading layout %s: %w", f.Name(), rerr)
			}
			key := strings.TrimSuffix(f.Name(), ".json")
			lib.Layouts[key] = b
		}
	} else if !os.IsNotExist(lerr) {
		return nil, fmt.Errorf("library: reading layouts dir %s: %w", layoutsDir, lerr)
	}

	return lib, nil
}

func readBytes(root, name string) ([]byte, error) {
	p := filepath.Join(root, name)
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, fmt.Errorf("library: required file missing: %s: %w", p, err)
	}
	return b, nil
}

func readString(root, name string) (string, error) {
	b, err := readBytes(root, name)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// trimSpace replicates Python str.strip() for the ASCII whitespace that appears
// in these files (space, tab, newline, carriage return, form feed, vertical tab).
func trimSpace(s string) string {
	isSpace := func(b byte) bool {
		return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v'
	}
	i, j := 0, len(s)
	for i < j && isSpace(s[i]) {
		i++
	}
	for j > i && isSpace(s[j-1]) {
		j--
	}
	return s[i:j]
}
