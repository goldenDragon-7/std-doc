package palette

import (
	"strings"
	"testing"

	"stddoc/internal/wire"
)

func build(t *testing.T, js string) *Palette {
	t.Helper()
	m, err := wire.ParseOrderedJSON([]byte(js))
	if err != nil {
		t.Fatal(err)
	}
	return New(m)
}

func TestCSSDeclaredOrder(t *testing.T) {
	p := build(t, `{"captain":{"label":"Captain","color":"#e0b341"},"eic":{"label":"Editor","color":"#4f9cf9"}}`)
	want := ":root{--ent-captain:#e0b341;--ent-eic:#4f9cf9;}"
	if got := p.CSS(); got != want {
		t.Errorf("CSS = %q, want %q", got, want)
	}
}

func TestEmptyPaletteNoRoot(t *testing.T) {
	p := New(nil)
	if got := p.CSS(); got != "" {
		t.Errorf("empty palette CSS = %q, want empty", got)
	}
}

func TestMissingColorInherits(t *testing.T) {
	p := build(t, `{"x":{"label":"X"}}`)
	if got := p.CSS(); got != ":root{--ent-x:inherit;}" {
		t.Errorf("CSS = %q", got)
	}
}

func TestVarAndUndeclaredLoud(t *testing.T) {
	p := build(t, `{"captain":{"color":"#fff"}}`)
	if v, err := p.Var("captain"); err != nil || v != "var(--ent-captain)" {
		t.Errorf("Var(captain) = %q, %v", v, err)
	}
	if _, err := p.Var("ghost"); err == nil {
		t.Error("Var(ghost) should be a loud PaletteError")
	}
}

func TestExpandChips(t *testing.T) {
	p := build(t, `{"captain":{"color":"#fff"}}`)
	got, err := p.ExpandChips("hi {{ent:captain}}Cap & co{{/}} <end>")
	if err != nil {
		t.Fatal(err)
	}
	if want := "hi <span class='ent-chip' style='--c:var(--ent-captain);background:color-mix(in srgb, var(--c) 18%, transparent);border:1px solid var(--c);color:var(--c);padding:.05em .45em;border-radius:.7em;font-weight:600'>Cap &amp; co</span> &lt;end&gt;"; got != want {
		t.Errorf("ExpandChips =\n%q\nwant\n%q", got, want)
	}
}

func TestSecurity_BUGW2_2_UnsafeKeyAndColorRejected(t *testing.T) {
	// 1. Unsafe palette keys cannot break out of var(--ent-...) or :root{...}.
	badKeys := []string{
		"bad;}</style><script>alert(1)</script>",
		"bad key",
		"bad:key",
		"bad'key",
		"bad\"key",
	}
	for _, k := range badKeys {
		spec := wire.NewOrderedMap()
		ent := wire.NewOrderedMap()
		ent.Set("color", "#fff")
		spec.Set(k, ent)
		p := New(spec)
		if css := p.CSS(); css != "" {
			t.Errorf("CSS() must skip unsafe key %q, got %q", k, css)
		}
		if _, err := p.Var(k); err == nil {
			t.Errorf("Var(%q) must return an error", k)
		}
		if _, err := p.Color(k); err == nil {
			t.Errorf("Color(%q) must return an error", k)
		}
		if errs := p.Validate(); len(errs) == 0 {
			t.Errorf("Validate() must flag unsafe key %q", k)
		}
	}

	// 2. Unsafe CSS color values cannot inject CSS/HTML.
	badColors := []string{
		"#fff;}</style><script>alert(1)</script>",
		"red;background:url(https://evil.test/x)",
		"url(https://evil.test/track)",
		"URL(https://evil.test/track)",
		"url (https://evil.test/track)",
		"expression(alert(1))",
		"@import 'https://evil.test/x.css'",
		"javascript:alert(1)",
		"red/*comment*/",
		"red\"onclick=\"alert(1)",
		"red'onload='alert(1)",
		"red\\3b",
		"red\ncolor:blue",
		"red\rcolor:blue",
		"red{color:blue}",
		"<script>alert(1)</script>",
		"red)",
	}
	for _, col := range badColors {
		spec := wire.NewOrderedMap()
		ent := wire.NewOrderedMap()
		ent.Set("color", col)
		spec.Set("evil", ent)
		p := New(spec)
		css := p.CSS()
		if css != "" {
			t.Errorf("CSS() must skip unsafe color %q, got %q", col, css)
		}
		if _, err := p.Color("evil"); err == nil {
			t.Errorf("Color() must reject unsafe color %q", col)
		}
		if errs := p.Validate(); len(errs) == 0 {
			t.Errorf("Validate() must flag unsafe color %q", col)
		}
	}

	// 3. Mixed palette keeps valid entries and drops only unsafe ones.
	mixed := build(t, `{"ok":{"color":"#22d3ee"},"bad;x":{"color":"#fff"},"badcol":{"color":"red;}</style><script>alert(1)</script>"}}`)
	if got := mixed.CSS(); got != ":root{--ent-ok:#22d3ee;}" {
		t.Errorf("mixed CSS = %q, want :root{--ent-ok:#22d3ee;}", got)
	}
	if strings.Contains(mixed.CSS(), "<script") || strings.Contains(mixed.CSS(), "bad;x") {
		t.Errorf("mixed CSS leaked unsafe content: %q", mixed.CSS())
	}

	// 4. Positive controls: all legitimate CSS color formats pass.
	goodColors := []struct {
		key, color string
	}{
		{"hex3", "#fff"},
		{"hex6", "#e0b341"},
		{"hex8", "#22d3ee80"},
		{"named", "rebeccapurple"},
		{"rgb", "rgb(10, 20, 30)"},
		{"rgba", "rgba(10, 20, 30, 0.5)"},
		{"hsl", "hsl(120, 50%, 50%)"},
		{"hsla", "hsla(120, 50%, 50%, 0.5)"},
		{"oklch", "oklch(0.48 0.145 254)"},
		{"oklch_alpha", "oklch(0.7 0.15 200 / 80%)"},
		{"mix", "color-mix(in srgb, var(--c) 18%, transparent)"},
		{"varref", "var(--glow)"},
	}
	for _, tc := range goodColors {
		spec := wire.NewOrderedMap()
		ent := wire.NewOrderedMap()
		ent.Set("color", tc.color)
		spec.Set(tc.key, ent)
		p := New(spec)
		if errs := p.Validate(); len(errs) != 0 {
			t.Errorf("positive control %s (%q) failed Validate: %v", tc.key, tc.color, errs)
		}
		want := ":root{--ent-" + tc.key + ":" + tc.color + ";}"
		if got := p.CSS(); got != want {
			t.Errorf("positive control %s CSS = %q, want %q", tc.key, got, want)
		}
		if c, err := p.Color(tc.key); err != nil || c != tc.color {
			t.Errorf("positive control %s Color = %q, err=%v", tc.key, c, err)
		}
	}
}
