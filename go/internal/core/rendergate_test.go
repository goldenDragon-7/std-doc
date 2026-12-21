package core

import (
	"strings"
	"testing"

	"stddoc/internal/registry"
)

// TestRenderGateAuthoredVsRendered is the C1 gate's own proven-RED harness
// (gitea #11 #12, redirects #13).
//
// The defect this guards is not any one primitive — it is that std-doc had NO
// instrument comparing AUTHORED intent to RENDERED output. `stddoc lint`
// printed "clean ✓" exit 0 on a doc whose reader got an error box where the
// author's content should have been, AND on a clean control: byte-identical
// verdicts, an instrument that could not fail.
//
// So this test's control arm is load-bearing. It is not padding. A gate that
// only ever fires is as dark as one that never does; the pair (fires on broken,
// silent on clean) is the only thing that proves the instrument discriminates.
//
// The probe fixture is the strategist's committed reproducer
// (briefs/fixtures/stage-2-silent-divergence-probe.json), inlined here so the
// test is hermetic and cannot be silently decoupled from its fixture file.
const (
	// probe: callout with an undeclared palette entity (#12) + a table row in
	// the {"cells": [...]} shape that emits zero <td> (#11) + prose carrying an
	// authored inline-code marker (#10).
	gateProbeDoc = `{"title":"Probe","nodes":[{"slug":"a","title":"A","tagline":"tag with ` + "`code`" + `",
"blocks":[
 {"type":"prose","text":"prose with ` + "`code`" + ` here"},
 {"type":"callout","kind":"glow","title":"C","body":"quote"},
 {"type":"table","columns":["x","y"],"groups":[{"rows":[{"cells":["a","b"]}]}]}
]}]}`

	// control: the same doc shape with nothing wrong. MUST stay clean.
	gateControlDoc = `{"title":"Probe","nodes":[{"slug":"a","title":"A","tagline":"tag",
"blocks":[{"type":"prose","text":"plain"}]}]}`

	// mutant: the control with ONE field flipped — a table whose rows are the
	// CORRECT array shape. Proves ARM 2 fires on the shape, not on tables.
	gateMutantGoodDoc = `{"title":"Mutant","nodes":[{"slug":"a","title":"A","tagline":"tag",
"blocks":[{"type":"table","columns":["x","y"],"groups":[{"rows":[["a","b"]]}]}]}]}`

	// mutant-bad: the same doc with that one field flipped back to the broken
	// {"cells": [...]} shape. The gate MUST notice the single-field difference.
	gateMutantBadDoc = `{"title":"Mutant","nodes":[{"slug":"a","title":"A","tagline":"tag",
"blocks":[{"type":"table","columns":["x","y"],"groups":[{"rows":[{"cells":["a","b"]}]}]}]}]}`
)

func renderGate(t *testing.T, src string) []registry.Finding {
	t.Helper()
	fs, err := LintRendered(parseDoc(t, src), loadLib(t))
	if err != nil {
		t.Fatalf("LintRendered: %v", err)
	}
	return fs
}

// ARM 1 + ARM 2 + ARM 3 must all fire on the probe.
func TestRenderGateREDOnProbe(t *testing.T) {
	fs := renderGate(t, gateProbeDoc)

	// ARM 1 — #12: an undeclared palette entity became an in-band error box
	// that replaced the author's callout. Nothing else in the pipeline can see
	// this: the registry's error boundary returns a nil error on purpose.
	arm1 := findingBy(fs, "render error box reached the page")
	if arm1 == nil {
		t.Errorf("ARM 1 (#12 render-error-box) did NOT fire — gate is dark. findings: %v", fs)
	} else if arm1.Level != "error" {
		t.Errorf("ARM 1 must be an ERROR (content the reader can never recover), got %q", arm1.Level)
	} else if !strings.Contains(arm1.Message, "glow") {
		t.Errorf("ARM 1 must name the actual failure, not just its count; got %q", arm1.Message)
	}

	// ARM 2 — #11: one authored row, zero rendered cells.
	arm2 := findingBy(fs, "authored row(s) with 0 cells")
	if arm2 == nil {
		t.Errorf("ARM 2 (#11 empty-table-row) did NOT fire — gate is dark. findings: %v", fs)
	} else if arm2.Level != "error" {
		t.Errorf("ARM 2 must be an ERROR (the reader got an empty table), got %q", arm2.Level)
	}

	// ARM 3 — #10: an authored inline-code marker reached the reader as a
	// literal backtick. WARN by design: the wiring fix is another lane's, and a
	// hard failure here would fight that fix instead of guarding it.
	arm3 := findingBy(fs, "literal backtick")
	if arm3 == nil {
		t.Errorf("ARM 3 (#10 literal-backtick) did NOT fire — gate is dark. findings: %v", fs)
	} else if arm3.Level != "warn" {
		t.Errorf("ARM 3 must be a WARN so it cannot fight the #10 fix, got %q", arm3.Level)
	}

	// ARM 3 reports once per doc, not once per page.
	if n := countBy(fs, "literal backtick"); n != 1 {
		t.Errorf("ARM 3 must report ONCE per doc, got %d findings", n)
	}
}

// The control arm — this is what makes the gate an instrument rather than an
// alarm. If this ever fails, the gate has started crying wolf on clean docs and
// authors will learn to ignore it.
func TestRenderGateGREENOnControl(t *testing.T) {
	fs := renderGate(t, gateControlDoc)
	if len(fs) != 0 {
		t.Errorf("control doc must be clean (0 of 3 arms RED); got %d finding(s): %v", len(fs), fs)
	}
}

// Single-field discrimination: flip one field and the verdict must flip with it.
// This is the arm that would catch a gate wired to something incidental (the
// presence of a table, the doc's title) rather than to the actual defect.
func TestRenderGateNoticesOneFlippedField(t *testing.T) {
	good := renderGate(t, gateMutantGoodDoc)
	if len(good) != 0 {
		t.Errorf("correct row shape must be clean; got %d finding(s): %v", len(good), good)
	}

	bad := renderGate(t, gateMutantBadDoc)
	if findingBy(bad, "authored row(s) with 0 cells") == nil {
		t.Errorf("flipping ONE field to the broken row shape must RED the gate; got %v", bad)
	}

	// And the two verdicts must actually differ — the exact failure the
	// strategist proved against the old lint, asserted so it cannot return.
	if len(good) == len(bad) {
		t.Errorf("gate produced indistinguishable verdicts for correct vs broken "+
			"row shape (%d vs %d findings) — that is a DARK INSTRUMENT, which is "+
			"strictly worse than no instrument", len(good), len(bad))
	}
}

// countBy counts findings whose message contains substr.
func countBy(fs []registry.Finding, substr string) int {
	n := 0
	for i := range fs {
		if strings.Contains(fs[i].Message, substr) {
			n++
		}
	}
	return n
}

// ---------------------------------------------------------------------------
// ARM 2.b — PARTIAL cell loss. Invented by attester-std-doc-stage3-r1 on the
// round-1 attest of this gate (briefs/attestation-stage3-r1-2026-11-05.md).
//
// The original ARM 2 counted <tr> and <td> over an ENTIRE <tbody> and fired
// only when rows > 0 && cells == 0 — it could see only TOTAL loss. A group
// mixing one correct row with one {"cells":[...]} row drops the broken row's
// content, but the GOOD row's <td>s hold the whole-tbody count above zero, so
// the gate stayed silent and publish exited 0 "clean". That is the exact #11
// class this gate exists to end, and it is the LIKELIER authoring mistake:
// appending one row to a working table is how the broken shape gets in.
//
// Both arms are kept. 2.b does not replace 2 — a gate that caught only the new
// shape would be the same mistake in a new place.
const gatePartialLossDoc = `{"title":"Partial","nodes":[{"slug":"a","title":"A",
"blocks":[{"type":"table","columns":["x","y"],"groups":[{"rows":[
  ["good1","good2"],
  {"cells":["lost1","lost2"]}
]}]}]}]}`

func TestRenderGateREDOnPartialCellLoss(t *testing.T) {
	// First prove the content really IS lost — otherwise there is nothing to
	// catch and the arm would be theatre.
	pages, err := Publish(parseDoc(t, gatePartialLossDoc), "", loadLib(t))
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	reached := false
	for _, p := range pages {
		if strings.Contains(p, "lost1") {
			reached = true
		}
	}
	if reached {
		t.Fatalf("fixture invalid: 'lost1' DID reach the reader, so there is no loss to detect")
	}

	fs := renderGate(t, gatePartialLossDoc)
	if findingBy(fs, "dropped") == nil {
		t.Errorf("ARM 2.b (partial cell loss) did NOT fire — one authored row's "+
			"content was silently dropped while the gate reported %d finding(s): %v",
			len(fs), fs)
	}
}

// TestRenderGateRuleIsPerRowNotTotals locks in WHY ARM 2 counts per row.
//
// The remedy for the partial-loss gap was first described as "count cells per
// <tr>, fire on cells < rows". The second half of that does not hold, and this
// test is the measurement that says so: on the attester's own 2-column fixture
// the good row contributes 2 <td> and the dropped row contributes 0, giving
// rows=2 cells=2 — so `cells < rows` is FALSE and a gate built on it would have
// stayed dark on the very case it was written to catch.
//
// This exists so nobody "simplifies" the per-row walk back into a totals
// comparison. A dark patch for a dark instrument would be the funnel's own
// mistake repeating one level up.
func TestRenderGateRuleIsPerRowNotTotals(t *testing.T) {
	pages, err := Publish(parseDoc(t, gatePartialLossDoc), "", loadLib(t))
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	checked := 0
	for name, p := range pages {
		for _, tb := range tableBodies(p) {
			if !strings.Contains(tb, "<tr") {
				continue
			}
			checked++
			totalRows := strings.Count(tb, "<tr")
			totalCells := strings.Count(tb, "<td")
			zeroCellRows := 0
			for _, r := range splitRows(tb) {
				if !strings.Contains(r, "<td") {
					zeroCellRows++
				}
			}
			if totalCells < totalRows {
				t.Errorf("%s: premise changed — 'cells < rows' now fires (rows=%d cells=%d); "+
					"re-derive the rule before trusting either form", name, totalRows, totalCells)
			}
			if zeroCellRows == 0 {
				t.Errorf("%s: per-row rule found no zero-cell row, but content IS dropped here", name)
			}
		}
	}
	if checked == 0 {
		t.Fatal("measured nothing — no rendered <tbody> with rows was found, so this test proved nothing")
	}
}

// ---------------------------------------------------------------------------
// ARM 2.c — cells that SURVIVE as <td> but arrive EMPTY.
//
// Invented by attester-std-doc-stage3-r2 and carried forward as its own clause.
// ARM 2 and 2.b both decide at ROW level ("this <tr> has zero <td>"), so they
// are blind to cell-level loss: a decisionmatrix row whose cells are authored
// as bare strings (the primitive reads {"text":…}) renders its <td>s present
// and blank. The row has its cells, the cells have nothing in them, and the
// table looks complete to everyone except the reader who needed the content.
const (
	dmCellsAsStrings = `{"title":"X","nodes":[{"slug":"a","title":"A","blocks":[
{"type":"decisionmatrix","columns":["c1","c2"],"rows":[
 {"label":"L","cells":["CELLLOSTA","CELLLOSTB"]}
]}]}]}`

	dmCellsCorrect = `{"title":"X","nodes":[{"slug":"a","title":"A","blocks":[
{"type":"decisionmatrix","columns":["c1","c2"],"rows":[
 {"label":"L","cells":[{"text":"CELLKEPTA","verdict":"have"},{"text":"CELLKEPTB","verdict":"miss"}]}
]}]}]}`
)

func TestRenderGateREDOnEmptySurvivingCells(t *testing.T) {
	// Step 1 — prove the loss is real before asserting anything about the gate.
	bad, err := Publish(parseDoc(t, dmCellsAsStrings), "", loadLib(t))
	if err != nil {
		t.Fatalf("Publish(bad): %v", err)
	}
	for _, p := range bad {
		if strings.Contains(p, "CELLLOSTA") {
			t.Skip("premise changed: bare-string decisionmatrix cells now reach the " +
				"reader, so there is no silent loss for ARM 2.c to catch")
		}
	}

	// Step 2 — the control must KEEP its content, or the comparison is void.
	good, err := Publish(parseDoc(t, dmCellsCorrect), "", loadLib(t))
	if err != nil {
		t.Fatalf("Publish(good): %v", err)
	}
	kept := false
	for _, p := range good {
		if strings.Contains(p, "CELLKEPTA") {
			kept = true
		}
	}
	if !kept {
		t.Fatal("control: the correct cell shape did NOT reach the reader — comparison void")
	}

	// Step 3 — the measurement.
	if fs := renderGate(t, dmCellsAsStrings); findingBy(fs, "rendered EMPTY") == nil {
		t.Errorf("ARM 2.c did NOT fire — every authored cell was dropped while the "+
			"<td>s survived. Gate reported %d finding(s): %v", len(fs), fs)
	}

	// Step 4 — the control, held as hard as the RED arm.
	if fsg := renderGate(t, dmCellsCorrect); len(fsg) != 0 {
		t.Errorf("control decisionmatrix must be clean; got %d finding(s): %v", len(fsg), fsg)
	}
}

// A deliberately blank cell is LEGAL authoring and must not fire ARM 2.c.
// Without this, the arm would cry wolf on every table with an intentional gap —
// and a gate that cries wolf gets ignored, which is the same failure as a dark
// one arriving by the opposite road.
func TestRenderGateAllowsDeliberatelyBlankCell(t *testing.T) {
	const blankOnPurpose = `{"title":"X","nodes":[{"slug":"a","title":"A","blocks":[
{"type":"table","columns":["x","y"],"groups":[{"rows":[["present",""]]}]}
]}]}`
	if fs := renderGate(t, blankOnPurpose); len(fs) != 0 {
		t.Errorf("a deliberately blank cell is legal authoring and must stay clean; "+
			"got %d finding(s): %v", len(fs), fs)
	}
}

// Issue #26: <pre class='diagram'>...</pre> (ascii primitive) legitimately holds
// literal backticks and must NOT trip ARM 3, while stray backticks outside diagram
// blocks MUST still fail ARM 3 RED.
func TestRenderGateARM3MasksDiagramPre(t *testing.T) {
	const asciiOnlyDoc = `{"title":"Diag","nodes":[{"slug":"a","title":"A","blocks":[
{"type":"ascii","ascii":"+---+\n| ` + "`box`" + ` |\n+---+"}
]}]}`
	if fs := renderGate(t, asciiOnlyDoc); findingBy(fs, "literal backtick") != nil {
		t.Errorf("ARM 3 false-positived on literal backticks inside <pre class='diagram'>: %v", fs)
	}

	const asciiPlusStrayDoc = `{"title":"DiagStray","nodes":[{"slug":"a","title":"A","tagline":"tag with ` + "`stray`" + `","blocks":[
{"type":"ascii","ascii":"+---+\n| ` + "`box`" + ` |\n+---+"}
]}]}`
	if fs := renderGate(t, asciiPlusStrayDoc); findingBy(fs, "literal backtick") == nil {
		t.Errorf("ARM 3 did NOT fire on stray backtick outside <pre class='diagram'>: %v", fs)
	}
}
