# Macro Overview

## When you reach for this template
**The reader has never seen this landscape and needs to orient, not
investigate.** Use this for a cross-cutting taxonomy — "here are the seven
planes of the platform," "here are the three autonomics," a system-of-systems
map. The reader's posture is survey mode, not scrutiny mode.

Don't reach for this for a single system's deep-dive (→ Domain/System
Reference or Findings Report). Architecture-vs-capability is NOT the divider
between this family and the others. **Scope and posture are the divider** —
many things classified, reader orienting → this family; one thing deep, reader
scrutinizing → Findings Report / Reference.

## The document's shape

| # | Section | What it's FOR |
|---|---|---|
| 1 | Hero | Names the landscape being surveyed |
| 1.5 | Stamp | Document-header signature block (role + date + caption) — direct match for Dialect B's `header.top` right-side stamp |
| 2 | Lede prose | States explicitly that this is orientation, not audit — sets reader expectation before the classification starts |
| 3 | Legend | Declares the semantic vocabulary (temperature kinds) BEFORE using it (Vocabulary rule: always state the legend before using color kinds) |
| 3.5 | Pattern header | A framed chapter-opening h2 (era + title + descriptor) — marks where the classification section actually begins, distinct from the hero's page-opening statement |
| 4 | Panels (the members) | One `panel` per named thing being classified, `kind` = its temperature — the REAL Dialect B component, not a substitute (see below) |
| 5 | Phase strip | If the landscape has a lifecycle/sequence dimension, show it as phases, each temperature-colored |
| 6 | Compare (frozen vs evolving) | The paired-opposition pattern again, but here classifying stability, not right/wrong |
| 7 | Closing prose | States explicitly why the classification matters — what a reader should trust vs double-check |

## Primitives used

| Section | Primitive | Notes |
|---|---|---|
| Hero | `hero` | |
| Stamp | `stamp` | landed on main (`7822635`) mid-survey — `roles[].kind` is palette-referenced same as everything else; caught my own documented gotcha live (used `"accent"` without declaring it, got the loud error banner, added it to the palette block, fixed) |
| Legend | `legend` | direct match for the temperature swatch legend (`legend` / `.swatch`) |
| Pattern header | `pattern-header` | landed in batch-3 (`e01ee4d`). Fields: `era`+`title`+`desc` for framed section headers |
| Members | `panel` | `kind` (palette-referenced, same `palette_var` mechanism as `callout`/`tag`) landed in `d25d2d9` — renders a real `--ent-hot`/`--ent-warm`/`--ent-cold` border color |
| Lifecycle | `phase-strip` | batch-1 primitive, `kind` per phase — direct match for Dialect B's `phase-strip` + 7 temperature-colored `phase` cards |
| Stability | `compare` | reused from the findings-report family, but classifying stability not correctness |

## Worked example

`source.json` in this directory. Published and **rendered clean** — zero
`std-doc-error` markers, `stddoc lint` clean.

## Composition notes

- Uses `panel.kind` (added in `d25d2d9`) and `pattern-header` (`e01ee4d`) in
  the worked example above.
- Uses `cardgrid` for responsive multi-panel grids alongside `phase-strip` for
  sequential lifecycle stages.

## Anti-patterns

- **Treating this like a findings report.** No `callout` with a verdict, no
  `decisionmatrix`. If you catch yourself wanting to say "and X is broken,"
  that content belongs in a Findings Report about X specifically — link to it,
  don't inline it here.
- **Skipping the legend.** Always declare the temperature vocabulary before
  using `hot`/`cold`/etc. as card colors so readers don't have to
  reverse-engineer your color scheme.
- **One giant card grid with no lifecycle dimension.** If the landscape has an
  inherent sequence (arm → idle → wake, or plane 1 → plane 7), a flat grid
  loses it. Use `phase-strip` when order matters, `cardgrid` when it doesn't.
