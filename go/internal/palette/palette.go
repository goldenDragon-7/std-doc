// Package palette compiles a doc's named-entity palette to CSS custom
// properties and resolves references to var(--ent-<key>). Port of
// contract: wire-spec §5.
//
// Referencing an undeclared entity is a LOUD error (PaletteError) — a typo must
// never silently render a colorless component.
package palette

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"stddoc/internal/wire"
)

// PaletteError is returned when a primitive references an entity not in the
// declared palette.
type PaletteError struct {
	Key      string
	Declared []string
}

func (e *PaletteError) Error() string {
	return fmt.Sprintf("unknown palette entity %q; declared: %v", e.Key, e.Declared)
}

// Palette is an insertion-ordered set of named entities, each {label, color}.
type Palette struct {
	spec *wire.OrderedMap // key -> *wire.OrderedMap{label,color}
}

// New builds a Palette from the root.palette object (may be nil/empty).
func New(spec *wire.OrderedMap) *Palette {
	if spec == nil {
		spec = wire.NewOrderedMap()
	}
	return &Palette{spec: spec}
}

// Has reports whether key is declared.
func (p *Palette) Has(key string) bool {
	_, ok := p.spec.Get(key)
	return ok
}

// Keys returns declared entity keys in insertion order.
func (p *Palette) Keys() []string { return p.spec.Keys() }

func (p *Palette) entity(key string) (*wire.OrderedMap, error) {
	v, ok := p.spec.Get(key)
	if !ok {
		declared := append([]string(nil), p.spec.Keys()...)
		sort.Strings(declared) // Python reports sorted(self.spec)
		return nil, &PaletteError{Key: key, Declared: declared}
	}
	ent, _ := v.(*wire.OrderedMap)
	return ent, nil
}

// Color returns the entity's color (default "" when absent), matching
// Palette.color() in the reference. Returns an error if the key or color is unsafe.
func (p *Palette) Color(key string) (string, error) {
	if !IsSafeKey(key) {
		return "", fmt.Errorf("unsafe palette entity key %q", key)
	}
	ent, err := p.entity(key)
	if err != nil {
		return "", err
	}
	col := omStr(ent, "color", "")
	if col != "" && !IsSafeColor(col) {
		return "", fmt.Errorf("unsafe palette color %q for entity %q", col, key)
	}
	return col, nil
}

// Label returns the entity's label, defaulting to the key (Palette.label()).
func (p *Palette) Label(key string) (string, error) {
	if !IsSafeKey(key) {
		return "", fmt.Errorf("unsafe palette entity key %q", key)
	}
	ent, err := p.entity(key)
	if err != nil {
		return "", err
	}
	return omStr(ent, "label", key), nil
}

// Var returns the CSS reference var(--ent-<key>); loud if undeclared or unsafe.
func (p *Palette) Var(key string) (string, error) {
	if !IsSafeKey(key) {
		return "", fmt.Errorf("unsafe palette entity key %q", key)
	}
	if _, err := p.entity(key); err != nil {
		return "", err
	}
	return "var(--ent-" + key + ")", nil
}

// CSS compiles the palette to :root{--ent-<key>:<color>;...} in declared order.
// An empty palette (or one with no valid safe entries) yields "" (no stray :root block).
// Missing color -> inherit. Unsafe keys or unsafe CSS colors are skipped.
func (p *Palette) CSS() string {
	if p.spec.Len() == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(":root{")
	count := 0
	for _, k := range p.spec.Keys() {
		if !IsSafeKey(k) {
			continue
		}
		v, _ := p.spec.Get(k)
		ent, _ := v.(*wire.OrderedMap)
		col := "inherit"
		if ent != nil {
			if raw, has := ent.Get("color"); has && raw != nil {
				s := omStr(ent, "color", "")
				if s != "" {
					if !IsSafeColor(s) {
						continue
					}
					col = s
				}
			}
		}
		b.WriteString("--ent-")
		b.WriteString(k)
		b.WriteByte(':')
		b.WriteString(col)
		b.WriteByte(';')
		count++
	}
	if count == 0 {
		return ""
	}
	b.WriteString("}")
	return b.String()
}

// Validate checks every declared palette key and color for CSS/HTML safety.
func (p *Palette) Validate() []string {
	if p == nil || p.spec.Len() == 0 {
		return nil
	}
	var errs []string
	for _, k := range p.spec.Keys() {
		if !IsSafeKey(k) {
			errs = append(errs, fmt.Sprintf("unsafe palette entity key %q (must match ^[A-Za-z0-9_-]+$)", k))
			continue
		}
		v, _ := p.spec.Get(k)
		ent, _ := v.(*wire.OrderedMap)
		if ent != nil {
			if raw, has := ent.Get("color"); has && raw != nil {
				s := omStr(ent, "color", "")
				if s != "" && !IsSafeColor(s) {
					errs = append(errs, fmt.Sprintf("unsafe palette color %q for entity %q", s, k))
				}
			}
		}
	}
	return errs
}

var safeKeyPat = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// IsSafeKey reports whether key matches ^[A-Za-z0-9_-]+$ so it cannot break out
// of var(--ent-...) or CSS custom property declarations.
func IsSafeKey(key string) bool {
	return safeKeyPat.MatchString(key)
}

// IsSafeColor reports whether a palette color value is safe to emit inside a
// CSS custom property declaration. Rejects HTML/CSS breakout characters,
// comments, and active constructs (url(, expression(, @import, javascript:).
func IsSafeColor(color string) bool {
	c := strings.TrimSpace(color)
	if c == "" || strings.HasPrefix(c, "@") {
		return false
	}
	if strings.ContainsAny(c, "<>;{}\"'\\:") {
		return false
	}
	if strings.Contains(c, "/*") || strings.Contains(c, "*/") {
		return false
	}
	depth := 0
	var compact strings.Builder
	compact.Grow(len(c))
	for _, r := range c {
		if r < 0x20 || r == 0x7f {
			return false
		}
		if r == '(' {
			depth++
		} else if r == ')' {
			depth--
			if depth < 0 {
				return false
			}
		}
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'):
		case r == '#' || r == '(' || r == ')' || r == ',' || r == '.' || r == '%' || r == '/' || r == '_' || r == '+' || r == '-' || r == ' ':
		default:
			return false
		}
		if r != ' ' {
			compact.WriteRune(r)
		}
	}
	if depth != 0 {
		return false
	}
	low := strings.ToLower(c)
	compLow := strings.ToLower(compact.String())
	for _, bad := range []string{"url(", "expression(", "@import", "javascript:", "vbscript:", "-moz-binding", "behavior:"} {
		if strings.Contains(low, bad) || strings.Contains(compLow, bad) {
			return false
		}
	}
	return true
}

var chipPat = regexp.MustCompile(`(?s)\{\{ent:([A-Za-z0-9_-]+)\}\}(.*?)\{\{/\}\}`)

// ExpandChips expands inline {{ent:key}}label{{/}} markup into colored chip
// spans. Surrounding text and labels are HTML-escaped; an undeclared entity is
// a loud PaletteError. Port of expand_chips().
func (p *Palette) ExpandChips(text string) (string, error) {
	var out strings.Builder
	pos := 0
	for _, m := range chipPat.FindAllStringSubmatchIndex(text, -1) {
		out.WriteString(wire.HTMLEscape(text[pos:m[0]]))
		key := text[m[2]:m[3]]
		label := text[m[4]:m[5]]
		v, err := p.Var(key)
		if err != nil {
			return "", err
		}
		out.WriteString("<span class='ent-chip' style='--c:" + v + ";" +
			"background:color-mix(in srgb, var(--c) 18%, transparent);" +
			"border:1px solid var(--c);color:var(--c);" +
			"padding:.05em .45em;border-radius:.7em;font-weight:600'>" +
			wire.HTMLEscape(label) + "</span>")
		pos = m[1]
	}
	out.WriteString(wire.HTMLEscape(text[pos:]))
	return out.String(), nil
}

func omStr(m *wire.OrderedMap, key, def string) string {
	if m == nil {
		return def
	}
	if v, ok := m.Get(key); ok {
		if s, ok := v.(string); ok {
			return s
		}
		return wire.PyStr(v)
	}
	return def
}
