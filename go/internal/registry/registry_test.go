package registry

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"stddoc/internal/template"
	"stddoc/internal/wire"
)

func TestRegistry_RegisterRenderAndInspect(t *testing.T) {
	r := New()
	if r.Has("prose") {
		t.Fatal("empty registry must not report prose")
	}
	if r.CSS("prose") != "" {
		t.Fatal("unregistered CSS must be empty")
	}

	r.Register("zeta", func(b *wire.OrderedMap, ctx *template.Ctx) (string, error) {
		return "<div>zeta</div>", nil
	}, ".z{color:red}")
	r.Register("alpha", func(b *wire.OrderedMap, ctx *template.Ctx) (string, error) {
		v, _ := b.Get("msg")
		return "<p>" + wire.Esc(v) + "</p>", nil
	}, ".a{color:blue}")

	if !r.Has("alpha") || !r.Has("zeta") {
		t.Fatal("registered types must report Has=true")
	}
	if got := r.Types(); !reflect.DeepEqual(got, []string{"alpha", "zeta"}) {
		t.Errorf("Types() = %v, want sorted [alpha zeta]", got)
	}
	if got := r.CSS("alpha"); got != ".a{color:blue}" {
		t.Errorf("CSS(alpha) = %q", got)
	}

	blk := wire.NewOrderedMap()
	blk.Set("msg", "hello <world>")
	out, err := r.Render("alpha", blk, &template.Ctx{})
	if err != nil {
		t.Fatalf("Render(alpha) returned unexpected error: %v", err)
	}
	if out != "<p>hello &lt;world&gt;</p>" {
		t.Errorf("Render(alpha) = %q", out)
	}
}

func TestRegistry_UnknownAndErrorBoundary(t *testing.T) {
	r := New()
	out, err := r.Render("missing'type", wire.NewOrderedMap(), &template.Ctx{})
	if err != nil {
		t.Fatalf("unknown type must become error block with nil error, got %v", err)
	}
	if !strings.Contains(out, "std-doc-error") || !strings.Contains(out, "unknown type") {
		t.Errorf("expected std-doc-error unknown type block, got %q", out)
	}
	if !strings.Contains(out, "missing\\&#x27;type") {
		t.Errorf("expected repr-escaped type name in error block, got %q", out)
	}

	r.Register("boom", func(*wire.OrderedMap, *template.Ctx) (string, error) {
		return "", errors.New("<script>alert(1)</script>")
	}, "")
	out2, err := r.Render("boom", wire.NewOrderedMap(), &template.Ctx{})
	if err != nil {
		t.Fatalf("failing primitive must become error block with nil error, got %v", err)
	}
	if !strings.Contains(out2, "std-doc-error") || !strings.Contains(out2, "primitive raised") {
		t.Errorf("expected std-doc-error primitive raised block, got %q", out2)
	}
	if strings.Contains(out2, "<script>") {
		t.Errorf("error block leaked unescaped <script>: %q", out2)
	}
	if !strings.Contains(out2, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Errorf("error detail must be HTML-escaped, got %q", out2)
	}
}

func TestRegistry_ValidatorsAndVariantCSS(t *testing.T) {
	r := New()
	if fs := r.Validate("prose", wire.NewOrderedMap()); fs != nil {
		t.Errorf("unregistered validator must return nil, got %v", fs)
	}
	if fn := r.VariantCSS("tree"); fn != nil {
		t.Errorf("unregistered VariantCSS must be nil")
	}

	r.RegisterValidator("prose", func(*wire.OrderedMap) []Finding {
		return []Finding{{Level: "warn", Message: "first"}}
	})
	fs1 := r.Validate("prose", wire.NewOrderedMap())
	if len(fs1) != 1 || fs1[0].Message != "first" {
		t.Fatalf("first validator findings = %v", fs1)
	}

	// RegisterValidator replaces prior validator.
	r.RegisterValidator("prose", func(b *wire.OrderedMap) []Finding {
		if _, ok := b.Get("bad"); ok {
			return []Finding{{Level: "error", Slug: "s", Message: "bad field"}}
		}
		return nil
	})
	if fs := r.Validate("prose", wire.NewOrderedMap()); len(fs) != 0 {
		t.Errorf("expected replacement validator to pass valid block, got %v", fs)
	}
	bad := wire.NewOrderedMap()
	bad.Set("bad", true)
	fs2 := r.Validate("prose", bad)
	if len(fs2) != 1 || fs2[0].Level != "error" || fs2[0].Message != "bad field" {
		t.Errorf("expected replacement validator error, got %v", fs2)
	}

	r.RegisterVariantCSS("tree", func(b *wire.OrderedMap) string {
		if _, ok := b.Get("collapse"); ok {
			return ".tree-collapse{display:none}"
		}
		return ""
	})
	tb := wire.NewOrderedMap()
	tb.Set("collapse", true)
	if got := r.VariantCSS("tree")(tb); got != ".tree-collapse{display:none}" {
		t.Errorf("VariantCSS = %q", got)
	}
}
