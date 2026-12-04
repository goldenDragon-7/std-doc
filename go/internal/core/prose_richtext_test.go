package core

import (
	"strings"
	"testing"
)

// TestProseRendersRichText closes gitea #10: the `prose` primitive — the single
// most-used text-carrying primitive in the whole library — was wired as
// {"esc":"text"} (go/stddoc-lib/templates.json:2), so it bypassed richText
// entirely. Authored inline-code markers reached the reader as LITERAL
// backticks, and markdown links reached them as literal brackets.
//
// Exemplar model: `callout.body`, which uses the `rich` op. Per the
// 2026-09-02 ruling recorded in leaf_gap2_inline_code_test.go
// (TestRichFieldsRenderBackticksAsCode), `rich` renders backticks as inline
// <code> chips — a human who types a backtick in prose MEANS a code chip. The
// same reasoning applies to prose with more force, because prose is where
// humans type most of their backticks.
//
// RED arm (captured before the fix, MEASURED):
//
//	prose_richtext_test.go:NN: prose: a backticked span must become an inline
//	<code> chip — gitea #10. Got literal backticks in the render.
func TestProseRendersRichText(t *testing.T) {
	lib := loadLib(t)
	reg, err := buildRegistry(lib)
	if err != nil {
		t.Fatalf("build registry: %v", err)
	}

	doc := parseDoc(t, `{
		"title": "x",
		"nodes": [{
			"slug": "a", "title": "A",
			"blocks": [{"type": "prose", "text": "the block's `+"`type`"+` field selects the handler"}]
		}]
	}`)
	buildTree(doc)
	n := bySlug(doc, "a")
	h := renderNode(n, doc, reg, "", lib)

	if strings.Contains(h, "`type`") {
		t.Error("prose: literal backtick characters must NOT reach the reader — gitea #10")
	}
	if !strings.Contains(h, "<code") || !strings.Contains(h, ">type</code>") {
		t.Error("prose: a backticked span must become an inline <code> chip — gitea #10")
	}
	// The surrounding prose must still be escaped normally, not swallowed.
	if !strings.Contains(h, "the block&#x27;s") && !strings.Contains(h, "the block's") {
		t.Error("prose: the text OUTSIDE the backtick span must render untouched")
	}
}

// TestProseRendersMarkdownLinks proves the fix brings prose the WHOLE richText
// contract, not just code spans — the same superset `callout` already enjoys.
func TestProseRendersMarkdownLinks(t *testing.T) {
	lib := loadLib(t)
	reg, err := buildRegistry(lib)
	if err != nil {
		t.Fatalf("build registry: %v", err)
	}

	doc := parseDoc(t, `{
		"title": "x",
		"nodes": [{
			"slug": "a", "title": "A",
			"blocks": [{"type": "prose", "text": "see [the tracker](https://example.com/t) for detail"}]
		}]
	}`)
	buildTree(doc)
	n := bySlug(doc, "a")
	h := renderNode(n, doc, reg, "", lib)

	if !strings.Contains(h, `<a href="https://example.com/t">the tracker</a>`) {
		t.Error("prose: a markdown link must render as an anchor — gitea #10")
	}
}
