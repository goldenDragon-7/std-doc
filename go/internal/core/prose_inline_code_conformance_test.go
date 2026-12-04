package core

// prose_inline_code_conformance_test.go — the ATTESTER's minted fixture guard
// for gitea #10 (attester-std-doc-stage3-r1, 2026-11-05).
//
// WHY THIS EXISTS, in XO master-purr's words (2026-11-05 23:30 PST):
//
//	"A conformance suite with no fixture for the behaviour you just changed
//	 cannot regress when someone changes it back. Have the attester mint it as
//	 part of attestation so the author is not the one who defines what counts
//	 as passing."
//
// Builder-10's own ❓ named exactly this hole: the one-line fix
// (go/stddoc-lib/templates.json — prose's `esc` op -> `rich`) shifted ZERO
// conformance pages, because not one of the 17 prose blocks in the entire
// golden corpus contained a backtick or a newline — the only two inputs where
// `rich` diverges from `esc`. So the whole golden-master strangler proof was
// structurally blind to the change: someone could flip `rich` back to `esc`
// tomorrow and all 85 goldens would stay byte-identical. Green on everything.
//
// conformance/cases/prose-inline-code/ closes that. Its goldens are the first
// in the corpus whose bytes DEPEND on prose taking the rich path, so
// TestConformanceCases_ByteIdentical now fails if the op is reverted.
//
// This file adds the second half: a SEMANTIC assertion. Byte-identity alone
// would let a future hand "fix" a RED by re-seeding the goldens from whatever
// the renderer happens to emit — which is how a regression launders itself into
// a new baseline. These markers say what the fixture is FOR in the language of
// reader-visible intent, so re-goldening cannot quietly redefine passing.
//
// PROVEN RED (MEASURED by the attester, scratch worktree at ce6465f with
// templates.json's one op reverted rich -> esc, go test -count=1):
//
//	--- FAIL: TestProseInlineCodeFixtureIntent
//	    prose_inline_code_conformance_test.go:NN: prose-rich.html: authored `type`
//	    must render as an inline <code> chip, not a literal backtick — gitea #10
//	--- FAIL: TestConformanceCases_ByteIdentical/prose-inline-code

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"stddoc/internal/library"
	"stddoc/internal/wire"
)

func TestProseInlineCodeFixtureIntent(t *testing.T) {
	root := repoRoot(t)
	lib, err := library.Load(filepath.Join(root, "go", "stddoc-lib"))
	if err != nil {
		t.Fatalf("load library: %v", err)
	}
	caseDir := filepath.Join(root, "conformance", "cases", "prose-inline-code")
	raw, err := os.ReadFile(filepath.Join(caseDir, "input.json"))
	if err != nil {
		t.Fatalf("read input.json: %v", err)
	}
	doc, err := wire.ParseOrderedJSON(raw)
	if err != nil {
		t.Fatalf("parse input.json: %v", err)
	}
	pages, err := Publish(doc, "", lib)
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	page, ok := pages["prose-rich.html"]
	if !ok {
		t.Fatalf("fixture did not render prose-rich.html; got pages %v", proseFixturePageNames(pages))
	}

	// 1. A backticked span becomes an inline <code> chip. This is the whole
	//    point of #10: a human who types a backtick in prose MEANS a code chip.
	for _, want := range []string{">type</code>", ">templates.json</code>", ">prose</code>"} {
		if !strings.Contains(page, want) {
			t.Errorf("prose-rich.html: authored backticked span must render as an inline "+
				"<code> chip (missing %q) — gitea #10", want)
		}
	}

	// 2. No literal backtick survives into the reader's page. The defect's
	//    reader-visible signature was the backtick itself.
	if strings.Contains(page, "`type`") || strings.Contains(page, "`prose`") {
		t.Error("prose-rich.html: literal backtick characters must NOT reach the reader — gitea #10")
	}

	// 3. prose gets the WHOLE richText contract, not just code spans — the same
	//    superset callout.body already enjoyed.
	if !strings.Contains(page, `<a href="https://example.com/t">the tracker</a>`) {
		t.Error("prose-rich.html: an authored markdown link must render as an anchor — gitea #10")
	}

	// 4. THE SAFETY HALF, and the reason this fixture is not just a feature
	//    cheer: moving prose off a guaranteed-escaping `esc` op onto a
	//    markup-emitting `rich` op must NOT turn the most-used text primitive
	//    in the library into an HTML injection surface. source.json is often
	//    machine-generated or third-party-authored.
	if strings.Contains(page, "<b>angle brackets</b>") {
		t.Error("prose-rich.html: raw authored HTML must stay ESCAPED on the rich path — " +
			"esc->rich must not open an injection surface")
	}
	if !strings.Contains(page, "&lt;b&gt;angle brackets&lt;/b&gt;") {
		t.Error("prose-rich.html: authored angle brackets must arrive escaped AND visible, not dropped")
	}
}

func proseFixturePageNames(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
