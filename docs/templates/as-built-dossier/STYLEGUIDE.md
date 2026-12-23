# As-Built Architecture Dossier

## When you reach for this template
**Multiple people are about to go investigate different parts of ONE system
independently, and need to start from the same picture.** Use this when you
are the phase-1 orientation document that precedes N parallel deep-dives —
a canonical orientation for the subsystem investigators. It is the single
document every subsequent Findings Report in the set will cite back to.

Don't reach for this for a single system (→ Domain/System Reference), and
don't reach for it as a substitute for the individual subsystem reports it
precedes — it deliberately stays shallow per-subsystem so N investigators can
go deep without duplicating each other's context.

## The document's shape

| # | Section | What it's FOR |
|---|---|---|
| 1 | Hero | States the system AND its purpose as a multi-reader orientation doc |
| 2 | Stat row | Scale before detail — lane count, marquee-finding count, axioms under review |
| 3 | Lede prose | Explicit statement of why this doc exists (shared starting picture, not N independent reconstructions) |
| 4 | Marquee findings callout | The 1-3 things every lane detective needs to know before they start, regardless of which lane they own |
| 5 | Lane card grid | One card per lane/component, entity-colored — this is the map every lane report will assume the reader has seen |
| 6 | Pipeline/flow | The cross-lane flow(s) that touch more than one lane — write path, read path |
| 6.5 | Seam diagram | Draws WHERE lanes touch and WHY it's risky — the seams table (§9) states facts, the diagram shows the shared wrong assumption visually, which a table of two rows cannot |
| 7 | ADR inventory | Decisions already made, with status — so a lane detective doesn't re-litigate them |
| 8 | System-level verdict box | The one axiom/invariant that the WHOLE system depends on, and its current health |
| 9 | Cross-lane seams table | Where two lanes touch, and the risk at that seam — this is where lane detectives should coordinate rather than duplicate |
| 10 | Open questions | Handed to the strategist, same as the findings-report family |

## Primitives used

| Section | Primitive | Notes |
|---|---|---|
| Hero | `hero` | |
| Stats | `stats-bar` | |
| Marquee findings | `callout` | |
| Lane grid | `cardgrid` | now with `cards[].owner` (`4e74d6d`) — a real owner-identity slot distinct from `title`/`body`, not the `eyebrow` workaround this template originally used. Confirmed rendering as its own `.ec-owner` element, not folded into the eyebrow. |
| Pipeline | `flow` | lint suggested `pipeline`; kept `flow` for the same reason as the other families — this is a narrated trace, not a phase tracker |
| Seam diagram | `mermaid` | a dashed edge marks the seam-risk itself as distinct from a real call — added in the depth pass, see below |
| ADR inventory | `table` | lint suggested `statusboard` for the status column — checked, and `statusboard` is actually a different shape (entity × environment matrix, see `p-statusboard` gallery example), not a fit for a flat decision-list. Plain `table` was correct here; noting this so the next author doesn't waste the lint round-trip |
| System verdict | `verdict-box` | |
| Cross-lane seams | `table` | |
| Open questions | `prose` | |

## Worked example

`source.json` in this directory (3 lanes, not 10 — enough to prove the shape
without a huge JSON), now with a `mermaid` seam diagram added in a depth
pass per the project conventions §3 Covenant II. Published and **rendered clean** — zero
`std-doc-error` markers, `stddoc lint` clean (2 non-blocking suggestions,
both addressed above).

## Anti-patterns

- **Going deep on any one lane inside the dossier.** An orientation dossier
  must stay at overview depth — if a lane card's `body` needs more than one
  sentence, that content belongs in the lane's own Findings Report, not here.
- **Skipping the marquee-findings callout.** Without it, every lane detective
  independently re-discovers the same system-wide gotcha (here: cron's
  durability assumption) and reports it N times instead of once, shared, up
  front.
- **No cross-lane seams table.** This is the section most often missing in
  the corpus's near-misses — without it, two lane detectives can each
  correctly diagnose their own lane and still miss that the SEAM between them
  is where the real risk lives.

## Provenance & composition notes

- Built for multi-subsystem phase-1 orientation ("The 10 lanes", write/read
  pipelines, ADR inventory, system-level invariant verdict, cross-lane seams,
  and open questions handed to the technical lead).
- `cardgrid.owner` (`4e74d6d`) gives each card a dedicated owner label, used in
  this template's worked example above.
- Companion pattern: this dossier's lane cards are what
  `captain-synthesis-brief`'s "Cross-lane pointers" closing section points
  back to — the two families work together across a multi-lane investigation.
