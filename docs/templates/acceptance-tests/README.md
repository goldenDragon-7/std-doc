# Acceptance tests for the container axis (band/row/grid + tabs)

These acceptance tests validate the container vocabulary (`tabs`, `band`, `row`,
`grid`) against realistic multi-section architecture documents rather than
synthetic toy fixtures.

This directory is prep work done AHEAD of containers landing, so the test can
start the moment they do, instead of costing a round-trip on "which document,
which tabs, what content." If the container design shifts before it lands,
this analysis is still valid — it's a corpus fact, not an implementation bet.

## RESULT — Test 1, first pass: `tabs` (already on main) already passes this

**Before the container axis (band/row/grid) even landed**, I tested whether
the EXISTING `tabs` primitive (batch-1, already on `main`, `id`+`tabs[].label`+
`tabs[].content`) could hold the personality-report's 7 heterogeneous panels —
the sharpest test I designed below, unmodified. Result:
`docs/templates/acceptance-tests/personality-report-tabs.json`, published to
`personality-report-tabs-published/` — **MEASURED zero `std-doc-error`
markers**, all 7 tab labels render (`Overview`…`For the strategist`), and
EVERY heterogeneous content type inside a tab renders correctly: `callout`+
`cardgrid` together, `table-list`, a second `cardgrid`, `flow`, a real
`finding` block (including its `richcode` citation — `<code>configs/workspace.md</code>`
rendered inside a tab, not just at top level), `compare`, and `kv`.

**This means container composition is already proven at the rendering level.** The
authoring issue was never "tabs can't hold arbitrary content" — it is
"authoring a document as `tabs` at the top level means opting OUT of the
`sections`/numbered-§-card structural path entirely, by hand, one document at
a time." That is an authoring-ergonomics tradeoff rather than a rendering
capability limitation.

**Test 2 (dual-view derivation, gap #4) and the harder edges of Test 1**
(nested containers, band/row/grid specifically, TOC behavior with a
tabbed top-level) are still open — this result covers the `tabs`-only case,
which happened to be testable immediately with what was already on `main`.

## RESULT — Test 1, second pass: band/row/grid, first try, clean pass

`cf4e980` ("the page layout language — band/row/grid, and the end of the
straightjacket") landed on `main`. Rebuilt the SAME 7-section structure as
`personality-report-tabs.json`, this time as `layout:"reference"` with one
`band` per section instead of one `tabs` panel — a genuinely different
container axis (spatial/scrollable-with-TOC, not selective/switchable) —
using `row` for the two-column "Design verdict" comparison and `grid` for
the "Subsystems" two-panel layout.

**Artifact**: `personality-report-bands.json` /
`personality-report-bands-published/`. **MEASURED, first attempt, zero
fixes needed**:

- Zero `std-doc-error` markers, `stddoc lint` clean.
- The `reference` layout's TOC aside correctly lists all 7 bands **in
  document order**, with working anchors (`#t-band-1` … `#t-band-7`,
  labels `OVERVIEW` … `FOR THE STRATEGIST`) — this is the exact TOC-fix
  behavior the design doc promised (`protocol/primitives.md:~800`), and it
  held on a real (reconstructed) corpus document, not just the design's own
  fixture.
- `row` emitted real `grid-template-columns:1fr 1fr` CSS — a genuine
  spatial container, confirmed by grepping the rendered style attribute,
  not inferred from absence of errors.
- `grid` emitted real `grid-template-columns:repeat(2,1fr)` CSS.
- The `finding` block's `richcode` citation (`` `configs/workspace.md:12` ``)
  rendered correctly as a real `<code>` chip NESTED two levels deep inside
  a `band`'s `content` stream — confirming leaf primitives and containers
  compose cleanly, not just container-of-container.

**Verdict on container composition**: with BOTH `tabs` (selective) and
`band`/`row`/`grid` (spatial) now confirmed against a real 7-section document,
**heterogeneous container composition is proven**. What remains is authoring
ergonomics (restructuring an existing `sections`-based doc into containers is
manual).

## Still open

**Test 2** (dual-view derivation) is more of an authoring-workflow question
than a container-rendering one (see its section below).

## Test 1 — `personality-report` (7 heterogeneous views)

**Why this document**: it represents a report whose top-level content is
genuinely 7 mutually-exclusive views, not one linear scroll — a shape that
cannot be reproduced by stacking linear sections without flattening its tabs.

**The 7 tabs, verbatim**:

| # | `data-tab` | Label | Content shape | Primitives (once contained in a tab) |
|---|---|---|---|---|
| 1 | `overview` | Overview | thesis + stats + component list | `callout`, `stats-bar`/`badges`, `cardgrid` |
| 2 | `files` | Files inventoried | flat list with counts | `table-list` |
| 3 | `subsystems` | Subsystems | 8 cards, each a `<dl>` of key:value facts | `cardgrid` outer, `kv` per card |
| 4 | `flows` | Data flows | 3 numbered flows, each a `<pre>` trace | `flow` or `code` per flow |
| 5 | `findings` | Findings | severity-grouped findings | `finding` (×N, this is EXACTLY what `finding` was built for) |
| 6 | `verdict` | Design verdict | works-well / smells pair + one-sentence summary | `compare`, `verdict-box` |
| 7 | `questions` | For the strategist | open questions | `kv` or `prose` |

**What the test proves or disproves**: can a container hold 7 heterogeneous
sub-trees (a card grid, a flat list, a nested card-of-kv structure, N finding
blocks, a compare pair) and switch between them, OR does the container only
support homogeneous repeated content (which would mean tabs solve the
*navigation* problem but not the *heterogeneous composition* problem this
document actually needs)? **This is the sharpest test available in the whole
corpus** — if this document reproduces cleanly, the container design is
sound for the general case, not just the easy one.

**Pre-staged content mapping**: `docs/templates/acceptance-tests/personality-report-tabs.json`
(WRITE THIS when containers land — field shapes below are already decided
from the corpus read above, so authoring it is mechanical, not exploratory).

## Test 2 — dual-view derivation

**Why this document**: it is the exact pair `docs/templates/captain-synthesis-brief/`
and `docs/templates/detective-findings-report/` model — a full findings report
paired with an executive synthesis brief over the SAME underlying investigation.
Today, authoring both views means maintaining two separate `source.json` trees
with no shared source of truth.

**What the test proves or disproves**: whether `docs/templates/detective-findings-report/`
and `docs/templates/captain-synthesis-brief/`'s worked examples (same underlying
cron-substrate investigation, same facts, two different presentations) could be
derived from ONE shared node instead of two independently-authored ones. If yes:
a real workflow improvement, measurable in reduced duplication. If no (the two
views need genuinely different authorial judgment about what to cut, not just a
different template) — that's a valid, useful negative result too, and worth
stating plainly rather than forcing a "yes."

## Verification protocol

1. Rebuild Test 1 first (the multi-section container composition case).
2. Publish, open the rendered output, and inspect all 7 views side by side.
3. Report specifically what rendered correctly, what didn't, and whether any
   issue is in the container primitive itself or in document composition.
4. Only then attempt Test 2.
