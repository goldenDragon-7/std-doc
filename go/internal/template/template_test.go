package template

import (
	"encoding/json"
	"os"
	"testing"

	"stddoc/internal/wire"
)

// blockToOMap re-encodes a decoded test block into source-data shape
// (*wire.OrderedMap), the way real source.json arrives.
func blockToOMap(t *testing.T, block any) *wire.OrderedMap {
	t.Helper()
	raw, err := json.Marshal(block)
	if err != nil {
		t.Fatal(err)
	}
	m, err := wire.ParseOrderedJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// TestBatteryParity proves the interpreter reproduces the Python engine's bytes
// for hero / decisionmatrix / descent — the three hardest shapes (interpolation,
// nested iteration, look-ahead + reduction). Goldens seeded from the reference.
func TestBatteryParity(t *testing.T) {
	tmplRaw, err := os.ReadFile("../../stddoc-lib/templates.json")
	if err != nil {
		t.Fatal(err)
	}
	templates, err := LoadTemplates(tmplRaw)
	if err != nil {
		t.Fatal(err)
	}
	batRaw, err := os.ReadFile("testdata/battery.json")
	if err != nil {
		t.Fatal(err)
	}
	var battery []struct {
		Type     string `json:"type"`
		Block    any    `json:"block"`
		Expected string `json:"expected"`
	}
	if err := json.Unmarshal(batRaw, &battery); err != nil {
		t.Fatal(err)
	}
	ctx := &Ctx{}
	for i, c := range battery {
		tmpl, ok := templates[c.Type]
		if !ok {
			t.Fatalf("no template %q", c.Type)
		}
		got, err := Render(tmpl, blockToOMap(t, c.Block), ctx)
		if err != nil {
			t.Fatalf("[%d %s] render error: %v", i, c.Type, err)
		}
		if got != c.Expected {
			t.Errorf("[%d %s] drift:\n got: %q\nwant: %q", i, c.Type, got, c.Expected)
		}
	}
}

// TestScopeRuleNoFallthrough pins the load-bearing rule: a
// bare field resolves against the nearest @item only, never the parent scope.
func TestScopeRuleNoFallthrough(t *testing.T) {
	data := blockToOMap(t, map[string]any{
		"name": "outer",
		"rows": []any{map[string]any{"label": "inner"}},
	})
	// `each` over rows; inside, bare `name` is absent on the inner item and must
	// render EMPTY (not "outer"). `@root.name` reaches outward explicitly.
	tmpl := []any{
		map[string]any{
			"each": "rows",
			"body": []any{
				"[", map[string]any{"esc": "label"},
				"|", map[string]any{"esc": "name"}, // bare -> empty (no fall-through)
				"|", map[string]any{"esc": "@root.name"}, // explicit -> "outer"
				"]",
			},
		},
	}
	got, err := Render(tmpl, data, &Ctx{})
	if err != nil {
		t.Fatal(err)
	}
	if want := "[inner||outer]"; got != want {
		t.Errorf("scope rule: got %q, want %q", got, want)
	}
}

// TestEachLookahead exercises @first/@last/@next/@index in a join.
func TestEachLookahead(t *testing.T) {
	data := blockToOMap(t, map[string]any{"xs": []any{"a", "b", "c"}})
	tmpl := []any{map[string]any{
		"each": "xs", "join": ",",
		"body": []any{
			map[string]any{"esc": "@index"}, ":", map[string]any{"esc": "@item"},
			map[string]any{"if": map[string]any{"truthy": "@last"}, "then": []any{"$"}},
		},
	}}
	got, err := Render(tmpl, data, &Ctx{})
	if err != nil {
		t.Fatal(err)
	}
	if want := "0:a,1:b,2:c$"; got != want {
		t.Errorf("each lookahead: got %q, want %q", got, want)
	}
}

// TestLookupAndDefault covers closed-table lookup (trusted token, not escaped),
// upper flag, and the loud miss.
func TestLookupAndDefault(t *testing.T) {
	data := blockToOMap(t, map[string]any{"s": "live"})
	tmpl := []any{map[string]any{
		"lookup": "s", "upper": true,
		"table": map[string]any{"LIVE": "b-live"}, "default": "b-wip",
	}}
	got, _ := Render(tmpl, data, &Ctx{})
	if got != "b-live" {
		t.Errorf("lookup upper: got %q", got)
	}
	// miss -> default
	miss := blockToOMap(t, map[string]any{"s": "other"})
	got2, _ := Render(tmpl, miss, &Ctx{})
	if got2 != "b-wip" {
		t.Errorf("lookup default: got %q", got2)
	}
}

// TestRichInlineOp verifies the opt-in richinline op routes to Ctx.RichInline
// and falls back safely to Esc when nil, leaving rich/richcode untouched.
func TestRichInlineOp(t *testing.T) {
	data := blockToOMap(t, map[string]any{"body": "<b>raw</b> **bold**"})
	tmpl := []any{map[string]any{"richinline": "body", "default": "def"}}
	gotNil, err := Render(tmpl, data, &Ctx{})
	if err != nil {
		t.Fatal(err)
	}
	if gotNil != "&lt;b&gt;raw&lt;/b&gt; **bold**" {
		t.Errorf("richinline nil fallback: got %q", gotNil)
	}
	called := false
	gotFn, err := Render(tmpl, data, &Ctx{RichInline: func(s string) string {
		called = true
		return "[RI:" + s + "]"
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !called || gotFn != "[RI:<b>raw</b> **bold**]" {
		t.Errorf("richinline custom hook: called=%v got=%q", called, gotFn)
	}
}

func TestSafeHTMLOp(t *testing.T) {
	data := blockToOMap(t, map[string]any{"svg": "<svg><rect/></svg>"})
	tmpl := []any{map[string]any{"safe_html": "svg"}}
	gotNil, err := Render(tmpl, data, &Ctx{})
	if err != nil {
		t.Fatal(err)
	}
	if gotNil != "&lt;svg&gt;&lt;rect/&gt;&lt;/svg&gt;" {
		t.Errorf("safe_html nil fallback must escape: got %q", gotNil)
	}
	gotSan, err := Render(tmpl, data, &Ctx{SanitizeHTML: func(s string) (string, error) {
		return s, nil
	}})
	if err != nil || gotSan != "<svg><rect/></svg>" {
		t.Errorf("safe_html with sanitizer: got=%q err=%v", gotSan, err)
	}
}

// TestSlotOp proves {"slot": "<name>"} reads ONLY from Ctx.Slots (emitting
// trusted HTML verbatim), returns "" when absent, and NEVER falls back to
// untrusted user data carrying a matching key.
func TestSlotOp(t *testing.T) {
	data := blockToOMap(t, map[string]any{
		"main":    "<script>alert(1)</script>",
		"missing": "UNTRUSTED_MISSING",
	})
	tmpl := []any{
		"[", map[string]any{"slot": "main"}, "|",
		map[string]any{"slot": "missing"}, "]",
	}

	got, err := Render(tmpl, data, &Ctx{
		Slots: map[string]string{
			"main": "<main>trusted</main>",
		},
	})
	if err != nil {
		t.Fatalf("Render slot op: %v", err)
	}
	if want := "[<main>trusted</main>|]"; got != want {
		t.Errorf("slot op: got %q, want %q", got, want)
	}

	// Nil Slots must also emit "" and never read user data.
	gotNil, err := Render(tmpl, data, &Ctx{})
	if err != nil {
		t.Fatalf("Render slot op (nil Slots): %v", err)
	}
	if gotNil != "[|]" {
		t.Errorf("slot op nil Slots: got %q, want %q", gotNil, "[|]")
	}
}

func TestSafeHrefOpAndValidateHref(t *testing.T) {
	tmpl := []any{"<a href='", map[string]any{"safe_href": "href"}, "'>x</a>"}

	for _, bad := range []string{
		"javascript:alert(1)",
		"JaVaScRiPt:alert(1)",
		"java\tscript:alert(1)",
		"java\nscript:alert(1)",
		"\x01javascript:alert(1)",
		"vbscript:msgbox(1)",
		"data:text/html,<script>alert(1)</script>",
		"data:image/png;base64,iVBORw0KGgo=",
		"//evil.example/pwn",
	} {
		data := blockToOMap(t, map[string]any{"href": bad})
		if got, err := Render(tmpl, data, &Ctx{}); err == nil {
			t.Errorf("safe_href must reject %q, got %q", bad, got)
		}
	}

	for _, good := range []string{
		"#section-1",
		"guide.html",
		"../self-doc/index.html",
		"https://example.com/a?x=1&y=2",
		"http://localhost:8747/",
		"mailto:team@example.com",
	} {
		data := blockToOMap(t, map[string]any{"href": good})
		got, err := Render(tmpl, data, &Ctx{})
		if err != nil {
			t.Errorf("positive control %q failed: %v", good, err)
		}
		if got == "" {
			t.Errorf("positive control %q rendered empty", good)
		}
	}
}
