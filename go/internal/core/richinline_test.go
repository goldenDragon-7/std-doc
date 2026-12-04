package core

import (
	"strings"
	"testing"

	"stddoc/internal/template"
	"stddoc/internal/wire"
)

func TestRichInlineFormat_FormattingAndSafety(t *testing.T) {
	cases := []struct {
		name      string
		in        string
		wantParts []string
		forbid    []string
	}{
		{
			name:      "bold italic code and safe links",
			in:        "Ship **bold**, *italic*, `go test -race`, [web](https://example.com/a), [anchor](#sec-1), and [rel](guide.html).",
			wantParts: []string{"<strong>bold</strong>", "<em>italic</em>", "<code>go test -race</code>", `<a href="https://example.com/a">web</a>`, `<a href="#sec-1">anchor</a>`, `<a href="guide.html">rel</a>`},
		},
		{
			name:      "escapes raw html everywhere",
			in:        `<script>alert(1)</script> **<b>x</b>** *<i>y</i>* ` + "`<span>z</span>`",
			wantParts: []string{"&lt;script&gt;alert(1)&lt;/script&gt;", "<strong>&lt;b&gt;x&lt;/b&gt;</strong>", "<em>&lt;i&gt;y&lt;/i&gt;</em>", "<code>&lt;span&gt;z&lt;/span&gt;</code>"},
			forbid:    []string{"<script>", "<b>", "<i>", "<span>"},
		},
		{
			name:      "blocks unsafe link schemes",
			in:        "[xss](javascript:alert(1)) [data](data:text/html,hi) [vb](vbscript:run) [proto](//evil.example/x)",
			wantParts: []string{"[xss](javascript:alert(1))", "[data](data:text/html,hi)", "[vb](vbscript:run)", "[proto](//evil.example/x)"},
			forbid:    []string{"<a href="},
		},
		{
			name:      "code spans protect inner markers",
			in:        "`**not bold** *not italic* [not](https://example.com)`",
			wantParts: []string{"<code>**not bold** *not italic* [not](https://example.com)</code>"},
			forbid:    []string{"<strong>", "<em>", "<a href="},
		},
		{
			name:      "unpaired delimiters stay literal",
			in:        "2 * 3 = 6 and **open and `tick",
			wantParts: []string{"2 * 3 = 6 and **open and `tick"},
			forbid:    []string{"<em>", "<strong>", "<code>"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := richInlineFormat(tc.in)
			for _, w := range tc.wantParts {
				if !strings.Contains(got, w) {
					t.Errorf("richInlineFormat(%q) = %q; missing %q", tc.in, got, w)
				}
			}
			for _, f := range tc.forbid {
				if strings.Contains(got, f) {
					t.Errorf("richInlineFormat(%q) = %q; must not contain %q", tc.in, got, f)
				}
			}
		})
	}
}

func TestTemplateRichInlineOp(t *testing.T) {
	tmpl, err := template.DecodeNodes([]byte(`["<p>", {"richinline": "body", "default": "fallback"}, "</p>"]`))
	if err != nil {
		t.Fatalf("DecodeNodes: %v", err)
	}
	data := wire.NewOrderedMap()
	data.Set("body", "Use **strict** *types* and `ctx.RichInline` ([ref](https://example.com) / [bad](javascript:alert(1)))")

	ctx := &template.Ctx{RichInline: richInlineFormat}
	got, err := template.Render(tmpl.([]any), data, ctx)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	for _, want := range []string{
		"<strong>strict</strong>",
		"<em>types</em>",
		"<code>ctx.RichInline</code>",
		`<a href="https://example.com">ref</a>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rendered %q missing %q", got, want)
		}
	}
	if strings.Contains(got, "href=\"javascript:") {
		t.Errorf("unsafe javascript: href leaked into %q", got)
	}

	// Fallback when Ctx.RichInline is nil must escape safely.
	gotNil, err := template.Render(tmpl.([]any), data, &template.Ctx{})
	if err != nil {
		t.Fatalf("Render(nil RichInline): %v", err)
	}
	if strings.Contains(gotNil, "<strong>") {
		t.Errorf("nil RichInline should fall back to Esc, got %q", gotNil)
	}
}
