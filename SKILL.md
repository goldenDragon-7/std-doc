---
name: std-doc
description: Write a living document — a standalone HTML doc the reader can talk to. They select a sentence and leave a comment; you edit the document back in place and it reloads with a walkthrough of what changed. Bundles the writing method, the visual style, a stdlib-only server, and the reply protocol behind one trigger. Optionally derive a multi-page doc from a canonical JSON doc-tree (source.json) that auto-rebakes and freezes to a portable snapshot. Trigger phrases — "write a living document", "make this a living doc", "/std-doc", "create a standard doc", "make a std-doc", "std-doc this", "a standard document", "draft a proposal I can comment on", "turn this into a doc I can talk to", "make a data-derived doc", "a doc-tree I can ship as frozen pages".
---

# std-doc — the Living-Document Standard

A *living document* is the default shape for anything worth a reader's attention:
a single self-contained HTML page, served locally, that the reader can **talk
to**. They select a sentence, pick an element, or leave a page note; the comment
lands in a local inbox; you (the agent) read it, edit the page in place, and the
page reloads and walks them through exactly what changed. No chat round-trip —
the document *is* the conversation.

This skill is self-contained, agent-agnostic, and MIT-licensed (compatible with
Claude Code, Gemini CLI / Antigravity, Codex, Grok, Cursor, GitHub Copilot, and
any tool supporting the open Agent Skills `SKILL.md` format). It depends on
nothing but the single `stddoc` Go binary (one static executable, no runtime) and
a browser. Everything it needs is in this directory.

## When to invoke

The reader says any of:
- "write a living document" / "make this a living doc" / "/std-doc"
- **"create a standard doc" / "make a std-doc" / "std-doc this" / "a standard document"** (it's the name — take it)
- "draft a proposal I can comment on" / "turn this into a doc I can talk to"
- "I want to be able to select text and comment on it"

**First run / "introduce yourself" / "give me the tour" / "I'm new"** → don't
explain, *show*: serve **Meet std-doc** (the onboarding) in `style-interview/demo/`
(`stddoc serve style-interview/demo/published`) and let them meet a living
document by talking to one. It's the warmest door, and the fastest way to
understand the whole tool.

If they hand you existing static HTML and only want commenting (no authoring),
you can skip straight to **Move 3 (Serve)** — the engine works on any folder of
`*.html`.

## Move 0 — Model (optional: data-derived docs)

Most living documents are a single hand-authored page. But when a document is
*structured* — many pages over one knowledge base, or a shallow narrative over a
deep evidence base — author a canonical **`source.json`** doc-tree first and let
the HTML be **100% derived**. Strictly additive: no `source.json` → std-doc
behaves exactly as below (hand-authored single page).

The win is a **forcing function**: a publisher that renders a *complete* page
from JSON alone proves the JSON had everything; the HTML can't drift because it's
regenerated, never edited. Four capabilities fall out: (1) JSON-as-source-of-
truth, (2) multi-page + auto-generated nav, (3) auto-rebake on every change,
(4) freeze to a portable server-free snapshot + `.zip`. A fifth additive
`evidence` drill-down layer renders as collapsed `<details>`.

> **Go-only.** The engine is the single `stddoc` Go binary (`go/cmd/stddoc`,
> built from `go/`); the multi-document HTTP host lives in pure-Go stdlib-only
> `go/pkg/stddocserve`; the library is **data** in `go/stddoc-lib/`. There is no
> Python in this package anymore. The commands below are the whole surface:
> `publish · lint · freeze · serve · daemon · unmount · ls · status · inject · roll · graduate · primitives · templates · bundle-codraw · version`.
> (`primitives` lists all 98 registered primitives; `templates` lists all 14 pluggable JSON layout shells — 11 standalone + 3 pager-echo —
> see `examples/visual-dictionary/`, `examples/primitive-gallery/`, and `examples/layer2-templates/` live.)

```bash
stddoc publish source.json published --style nordic-frost --layout tabbed  # derive HTML from JSON + select layout
stddoc publish source.json published --overlay ~/prefs.css # + inline reader-preference CSS (survives freeze)
stddoc lint    source.json                                 # validate schema + rendered checks (tabs, empty cells)
stddoc daemon  start                                       # start single-host loopback daemon (127.0.0.1:33333)
stddoc serve   published [--slug name] [--standalone]      # mount into live host (or run isolated with --standalone)
stddoc unmount <slug>                                      # detach a mounted doc from the live host
stddoc freeze  published                                   # portable server-free snapshot + .zip (0 external refs)
stddoc status  [slug|published]                            # which comments are open · answered · declined
stddoc graduate <slug|published> [--version v3]            # shed a comment round cleanly and keep the doc live
stddoc ls                                                  # every mounted doc / live std-doc server on this machine
stddoc inject  published                                   # (re)inject the widget without starting a server
stddoc primitives [--count]                                # list all 98 registered primitives (91 templates.json keys)
stddoc templates [--count] [--json]                        # list all 14 pluggable JSON layout templates (layouts/*.json)
```

`publish` only renders the pages — `serve` injects the comment widget. A published
dir is not comment-ready until `serve` runs, so open the **serve URL**, not the
published HTML directly.

Contract: **`protocol/doctree-schema.md`**; worked tree:
**`examples/data-derived-example/source.json`**. **Multi-page note:** all pages
share one `feedback/` dir, so when you reply set the change's `page` (see
`protocol/responding.md`) — that's what makes History click-to-navigate across
pages. Moves 1–2 still govern the *prose inside* nodes; Moves 3–4 are unchanged.

**Style preference (remembering a reader's default).** Nine named styles ship:
six WCAG AA OKLCH voices — `nordic-frost` (crisp light), `executive-ivory` (warm
ivory light), `lumen-indigo` (bright indigo light), `editorial-ink` (warm
print-inspired light), `obsidian-signal` (deep dark slate), and `studio-slate`
(balanced dark slate) — plus three classic voices (`techno-dark` default,
`parchment-light`, `playful`). `publish --style <name>` picks one, and
`theme-switcher` lets readers switch live across all 9 voices in the browser.
Precedence: **`--style` flag › `STDDOC_STYLE` env › `techno-dark`** —
so a reader can set `STDDOC_STYLE=nordic-frost` once for a persistent default. And if
they ever say *"make `<style>` my default,"* **record it as a one-line note in
their user or agent instructions file** (e.g. `Default std-doc style: nordic-frost`
in `~/.claude/CLAUDE.md`, `~/.gemini/GEMINI.md`, `~/.codex/AGENTS.md`, or your
agent's persistent preferences file — or export `STDDOC_STYLE=<style>` in their
shell profile) and honor it
on every publish thereafter. That note is where a per-reader preference lives —
the skill has no other persistent state.

**14 Pluggable JSON Layout Templates, 98 Primitives & 11 Worked Examples.**
Fourteen drop-in JSON page layout shells live in `go/stddoc-lib/layouts/*.json` — 5 modern workspace shells (`tabbed`, `atlas`, `dashboard`, `split`, `guide`), 6 classic/editorial shells (`reference`, `pager`, `left-nav`, `no-nav`, `top-nav`, `hero`), and 3 `pager-echo` shells (`pager-tabbed`, `pager-split`, `pager-atlas`). Drop a new `<name>.json` into `layouts/` with zero Go recompilation, discover via `stddoc templates`, select via `stddoc publish --layout <name>` (or `STDDOC_LAYOUT` or per-node `"layout"`), and compose `header_blocks`, `aside_blocks`, and `views[]`. For backward-compatible structured blueprints, `go/stddoc-lib/page_templates.json` (`16` content-slot recipes) remains fully supported (`"template": "<name>"`). Browse all **98** primitives (89 declarative + 1 chrome + 8 structural), **14** JSON layouts (11 standalone covered in `ex-*` + 3 `pager-echo` in `style-interview/demo/`), and **11** real-world example apps (`ex-*.html`, exercising 11/11 standalone layouts and 98/98 primitives in the wild) live in **`examples/visual-dictionary/`** (and `examples/layer2-templates/`). All modern native HTML/CSS primitives require zero external scripts and pass `freeze` cleanly. Search indexing is derived automatically from `templates.json` — no manual field allowlist to maintain.

**Bring your own style (Dialect-A CSS tokens & custom HTML).** The nine named styles are not a cap. Drop any `<name>.css` into `stddoc-lib/styles/` (a `:root{…}` token block — copy `parchment-light.css` or `nordic-frost.css` and change the values) and `publish --style <name>` uses it; point `STDDOC_LIB` at your own library copy to keep a client style out of the shipped tree. Use the SAME Dialect-A token names the pages and widgets consume:

- **Surfaces & borders:** `--bg` (page canvas), `--surface` (card / `.cf-q` / `.cf-whisper` background), `--surface2` (elevated surface / `<select>` & `.cf-whisper-text` field background), `--border` (hairlines & borders)
- **Ink hierarchy:** `--text` (primary), `--text-2` (secondary / `.cf-q label`), `--text-dim` (metadata / labels), `--text-faint` (placeholders / quiet captions)
- **Accent & typography:** `--glow`, `--glow-dim`, `--accent-ink` (optional ink over `--glow`; falls back to `--bg` then `--surface`), `--mono`, `--sans`
- **Semantic hues:** `--amber`, `--green`, `--red`, `--purple`, `--lavender`, `--gold`
- **Inline whisper hooks (optional overrides):** `--cf-whisper-bg`, `--cf-whisper-border`, `--cf-whisper-text`, `--cf-whisper-accent`, `--cf-whisper-accent-ink`, `--cf-whisper-field-bg`, `--cf-whisper-field-bg-focus`, `--cf-whisper-field-border`

**Serving custom light-mode HTML via `stddoc serve`.** Hand-authored pages without `data-style-default` default to `techno-dark` in `style-lock.js`. For a custom-styled HTML page (especially light mode), stamp `<html data-style-default="custom">` and define `--surface` and `--text` (plus `--bg`, `--surface2`, `--border`, `--glow` as desired) in `:root`. Embedded `.cf-q` controls and `.cf-whisper` automatically inherit your palette and contrast safely even if only `--surface` and `--text` are set, while `#claude-feedback-root` keeps the floating feedback drawer self-contained in dark mode. `--overlay` remains the right tool for a few reader-preference rules on top of an existing style.

## The four moves

Writing a living document is four moves, in order. Each has a bundled reference
file with the full detail; the essentials are inline here.

### Move 1 — Method: write it top-down by dependency

Don't write a wish-list bottom-up ("here's what we have, here's what we could
add"). Write **top-down by descent**: start with the single artifact the reader
will *look at* — the one screen, the one line that matters — then at every layer
ask *"for this to exist, what must be true the layer below?"* until you hit ground
you already stand on. The forward build order is that chain reversed.

The endpoint is the **forcing function**: every layer beneath it is conscripted
by the line above, so you never have to *argue* for the prerequisites — the top
line visibly demands them. The proof of the proposal is the unwind itself.

Seven beats (the skeleton has a block for each):
1. **The one-sentence ask** — concrete, human, what-they-get (not "a system").
2. **The method box** — state that the endpoint is the forcing function.
3. **Layer 0 — render the endpoint** in colour; list its hard properties (each
   property secretly names a prerequisite).
4. **The descent** — the vertical stack, each layer joined by `↑ cannot … without`;
   tag every layer `net-new` or `reuse`; light the bottom layer green: *HERE*.
5. **The diagrams** — one per load-bearing idea (six idioms; see Move 2).
6. **Fold it forward** — the same chain as a build table, Phase 0…N; call out
   reuse vs the honest first brick.
7. **The calls** — end on the 1–3 decisions that are genuinely the reader's to
   make; mark them `◀ YOUR CALL`; commit your own lean first, then invite override.

Two honesty rules: separate `net-new` from `reuse` ruthlessly (trust comes from
*not* rebuilding what exists), and name the one unglamorous gotcha out loud as its
own layer. Full detail: **`method/prd-by-descent.md`**.

The method and the interactivity fit like puzzle pieces: a descent doc *ends in
calls and arguable cells* — questions that already have a home in the page. Write
the doc so its open decisions are sitting there waiting to be clicked.

### Move 2 — Style: make it consistent

One dark dense-report dialect, a fixed palette, six diagram idioms. **Never invent
a hue** — paste the `:root` block from the skeleton verbatim and use colour to
*mean* something, consistently:

| Hue | Means |
|-----|-------|
| green | already built · "we stand here" · a passing test |
| red | the gap · the missing piece · the root-cause column |
| gold | the tender/relational lane · held, not actioned |
| lavender/purple | a question · a call · "◀ YOUR CALL" |
| cyan | the spine · the endpoint · the primary action |
| blue | a second "built" axis (sits beside green without clashing) |

The six diagram idioms (each is one CSS block in the skeleton): **descent** (a
dependency stack), **two-column compare** (root cause: bad vs good), **spectrum**
(a missing axis as a gradient with 3 named stops), **decision matrix** (the
showpiece — rows × cols → a verdict; argue by the *shape* of the colour),
**three axes** (two things you compute, one you never have), **seam/pipeline** (a
flow with a step that has teeth).

Layer 0 must show a **live render of the actual artifact**, not a description —
colour and absence are both tools. Full palette, all six idioms, and the
copy-from skeleton: **`style/styleguide.md`** + **`style/skeleton.html`**.

### Move 3 — Serve: make the page listen

The `stddoc` binary does it all in one process. **`stddoc serve <dir>`** injects a
`<link>`/`<script>` pair into every `*.html` (idempotent) and creates
`feedback/inbox.jsonl` + `feedback/history.json`, serves the pages over HTTP
(accepts the comment POST, exposes `/info`), **and** writes the presence
heartbeat — the old inject + server + watch jobs folded into one command. The
client (`go/stddoc-lib/lib/feedback.{js,css}`) is the floating 💬:
select-to-comment, polls `history.json`, auto-reloads on a new batch.

One command launches an isolated per-folder server (inject + serve + heartbeat):

```bash
<skill-dir>/setup.sh <your-doc-dir> [port]   # wraps `stddoc serve --standalone`
```

*(Where `<skill-dir>` is wherever you installed std-doc — e.g. `~/.claude/skills/std-doc`,
`~/.gemini/skills/std-doc`, `~/.codex/skills/std-doc`, `.agents/skills/std-doc`, or
a local checkout.)*

It injects, picks a free port (33333+), and prints the `http://127.0.0.1:…`
URL and `<your-doc-dir>/feedback/inbox.jsonl` path. The server **keeps
serving after `setup.sh` exits** and stays up for **24 hours past the last
touch** — a page load or an edit to the doc. Open the **`http://127.0.0.1:…`**
URL, *not* the `file://` one (only the served copy listens). Direct equivalent:

```bash
stddoc daemon start                                 # start single-host loopback daemon (127.0.0.1:33333)
stddoc serve <dir> --slug <name> --note "<label>"   # mount into active host -> /d/<name>/
stddoc serve <dir> --standalone --port 33333        # isolated single-doc server (--recursive for subfolders)
```

**Single-host discovery & read-only overlay (v0.15.0+).** Unless `--standalone` is
passed, `stddoc serve` discovers a live multi-doc host in strict order —
`STDDOC_HOST_URL` → an embedding host-gateway discovery file → `~/.config/stddoc/daemon.json`
(verified via `GET /health`), or auto-starts the local daemon — mounts the
directory at `/d/<slug>/`, lists it on the Hub Dashboard (`/`), and stores
feedback/codraw state in an out-of-tree overlay (`~/.config/stddoc/state/<slug>/`)
so the document directory is never mutated (even on `0555` read-only mounts).
The daemon binds `127.0.0.1` by default (opt-in `--bind-all`) and streams live
`reload`, `feedback`, and `presence` updates over SSE at `/d/<slug>/events`.
Use `stddoc daemon status`, `stddoc daemon stop`, and `stddoc unmount <slug>` to
manage mounts.

In `--standalone` mode, `--port` is a **preference, not a claim**: the server force-checks it by binding
(atomic — no lsof race), and if it's busy it **advances to the next free port**,
prints the real URL, and writes the chosen port to `<dir>/feedback/.port` as a
small JSON state marker — `{"port":…, "state":"serving", …}` while it's up, and
`{"state":"stopped", "reason":…, "stopped_at":…}` after it exits, so the address
outlives the process and a reader can see *why* a doc went dark without grepping
a log. So concurrent docs never stomp each other on 33333/33334. Pass `--strict-port` to
fail instead of advancing (when you need an exact port); `--port-scan N` bounds
how far it climbs (default 50).

Then **arm a reactive watcher** on the inbox — this is the load-bearing step;
without it you are just collecting comments nobody reads. `stddoc serve` reports
truthful presence via `feedback/watcher.json` (`idle` / `ts: 0` when no watcher
heartbeat is running, or a live heartbeat when `--note "<your session>"` or
`--standalone` is active) and serves strong `ETag` headers so edits trigger
sub-second client reloads — so you only need a non-polling watcher that wakes
your agent whenever a new line lands in `inbox.jsonl`:

- **Claude Code (`Monitor` tool — persistent stream):**
  ```text
  Monitor (persistent, long timeout) on:
    tail -n 0 -F <state_dir>/feedback/inbox.jsonl | grep --line-buffered .
  ```
- **Gemini CLI / Antigravity, Codex, Grok, Cursor, Copilot, or any background-task agent (one-shot reactive wake — re-arm after replying):**
  ```zsh
  # zsh (macOS default) — exits immediately on the first new line with zero orphan tail:
  coproc tail -n 0 -F "<state_dir>/feedback/inbox.jsonl" 2>/dev/null; tp=$!; IFS= read -r -p line; kill "$tp" 2>/dev/null; wait "$tp" 2>/dev/null; printf '%s\n' "$line"
  ```
  ```bash
  # bash 4+ (Linux / Homebrew bash):
  coproc INBOX { tail -n 0 -F "<state_dir>/feedback/inbox.jsonl" 2>/dev/null; }; IFS= read -r line <&"${INBOX[0]}"; kill "$INBOX_PID" 2>/dev/null; wait "$INBOX_PID" 2>/dev/null; printf '%s\n' "$line"
  ```
  Or use your agent's native streaming background-command / file-watcher tool on
  `tail -n 0 -F "<state_dir>/feedback/inbox.jsonl" | grep --line-buffered .`.
  *(Avoid `tail -n 0 -F … | head -n 1` for one-shot wakes on macOS/BSD: `tail`
  does not receive `SIGPIPE` until a second write arrives, so line 1 hangs. The
  `coproc` pattern above exits cleanly on line 1.)*

Use the exact **`[stddoc] inbox:` `<state_dir>/feedback/inbox.jsonl`** path printed by `stddoc serve` for mounted docs (for example, `~/.config/stddoc/state/<slug>/feedback/inbox.jsonl`, or the embedding host-gateway's configured state directory); only `--standalone` (and `setup.sh`) writes `<dir>/feedback/inbox.jsonl`.

The heartbeat is what tells the reader's page **you're home**: a fresh beat
lights the presence dot on the floating 💬 button and shows `"agent watching"`
in the pending-feedback banner while a batch is in flight — and it **suppresses
the false "Still waiting" warning** that otherwise fires when your reply just
hasn't landed *yet*.

Do not poll in a loop — let the inbox watcher wake you when a new line arrives.
Gotchas that *will* bite are in **`protocol/responding.md`** and below.

### Pre-ship checklist (before you call it done)

```
- [ ] Open in a browser — verify it renders (the only honest check)
- [ ] If embedding Mermaid: author it dark-safe — the 3 silent traps are in
      protocol/mermaid-gotchas.md:
- [ ]   …strip emoji from  subgraph id["…"]  labels
- [ ]   …flatten  \n  inside pipe edge labels  |…|
- [ ]   …convert Bootstrap classDefs to dark-mode values + set themeVariables
- [ ] Diagram-card + fullscreen pan-zoom is AUTOMATIC: author a .diagram-card with a
      .mermaid block; `stddoc serve` serves vendored `/lib/vendor/svg-pan-zoom.min.js`
      locally (zero CDN for pan-zoom; `mermaid-gotchas.md` Feature 4). No copy-paste.
- [ ] If embedding Mermaid: open the served page and confirm ZERO bomb icons, all readable, fullscreen works
- [ ] To freeze: `stddoc freeze <dir>` — d2 diagrams bake in-process (no tool needed);
      Mermaid diagrams need the Mermaid CLI (npm i -g @mermaid-js/mermaid-cli), and freeze
      refuses (won't ship broken) if a diagram can't be baked
- [ ] For verification & regression checks: run `make test-tour` (real-Chrome First-Run Tour walker), `make test-feedback-ux` (real-Chrome History & Out-for-feedback UX), `make test-pillars` (62-check 7-pillar adversarial suite), `make test-pillars-selftest`, and `stddoc lint source.json`
- [ ] To explore or verify the full 5-space self-reference suite locally: `make serve-kit` (mounts all 83 connected pages on `http://127.0.0.1:33333`)
- [ ] If you rewrote the HTML after a prior serve: re-run `stddoc serve <dir>` (re-injects);
      for a data-derived doc, re-run `stddoc publish`
```

### Move 4 — Respond: reply inside the page

When your inbox watcher fires, read the full inbox entry (`cat <state_dir>/feedback/inbox.jsonl` for mounted docs, or `cat <dir>/feedback/inbox.jsonl` for `--standalone`
— newest line is last) for the exact ids. Each comment carries `id`, `type`,
`quote`/`text_snippet`, `comment`, and an `anchor.cf_id` that is assigned at
page-load and is **not** in your file — locate the spot by the **`quote` text**,
never by `cf_id`.

Two-part reply:

**Part A — edit the HTML.** Make the change they asked for and wrap the changed
region in an anchor: `<… data-cf-change="ch-<slug>">…</…>`. One anchor per change.

**Part B — append a batch to `history.json`** (newest last; the file starts as
`[]`, keep it a valid array):

```json
{
  "batch_id": "b-<slug>",
  "timestamp": "<ISO 8601>",
  "comments": [{ "id": "<cf_id from inbox>", "comment": "echoed back", "quote": "selected text", "created_at": "<ISO 8601 from inbox comment>" }],
  "changes": [{
    "id": "ch-<slug>",
    "in_response_to": ["<cf_id from inbox>"],
    "anchor": "ch-<slug>",
    "title": "short, concrete — shows in the walkthrough",
    "description": "longer prose for the record (hidden in UI)"
  }]
}
```

`in_response_to` must contain the comment's `id` (that clears the "processing…"
banner); `created_at` on each echoed comment is recommended so History shows the
exact time the reader attached it (gracefully backfilled from `inbox.jsonl` if
omitted); `anchor` must equal a `data-cf-change` you actually placed. The page
polls `history.json`, sees the new `batch_id`, reloads (scroll preserved), and
walks the reader to each change. If you used a one-shot `coproc` watcher, re-arm
it right away for the next comment.

Promptness is the soul of it: answer the comment that's there (even a test comment
deserves a real in-doc reply — that *is* the proof the loop works); act in the
document first, chat second; make the change visible (a green panel, a re-coloured
cell); be warm and specific in the `title`; batch coherently; and when they answer
a call, *commit* — restyle the chosen option as decided. Full etiquette:
**`protocol/responding.md`**.

### Structured controls — when the answer is multiple-choice

A lot of feedback is really *"which of these?"*. Instead of asking the reader to
type prose, the doc author can embed a **control** — a `radio`, `checkbox`, or
`select` — and the reader answers by *picking*. The selection lands in the inbox
as a structured `control` comment (`value` / `label` / `choices`) you read
directly, with no language to parse. Authoring is pure markup:

```html
<div class="cf-q" data-cf-control="radio"
     data-cf-id="deploy-first" data-cf-prompt="Which surface ships first?">
  <label><input type="radio" value="dashboard"> Dashboard</label>
  <label><input type="radio" value="api"> API</label>
</div>
```

The library wires the control + a "submit answer" button and styles it from the
Dialect-A palette (`--surface`, `--surface2`, `--border`, `--text`, `--text-2`,
`--text-dim`, `--text-faint`, `--glow`, `--bg`, `--accent-ink` — falling back to
`currentColor` / `inherit` on custom light pages with `<html data-style-default="custom">`,
nothing to copy). To reply, read `value` and **lock the choice in** —
anchor on the control's `data-cf-id` (it's a real id in the HTML, unlike runtime
`cf_id`s). Authoring idiom: **`style/styleguide.md` §6**; the `control` inbox
shape + reply: **`protocol/responding.md`**; worked example:
**`examples/structured-controls/`**.

### Multiplayer Edition — cross-host live collaboration

`go/pkg/stddocserve` exposes two zero-dependency hooks (`Host.OnFeedback` and
`Host.PublishEvent`) plus the `presence-bar` UI primitive so an embedding P2P
host gateway can layer signed multiplayer sessions on top of mounted living
documents (`/stddoc/api/v1/mp/*` and MCP verbs `stddoc__share`, `stddoc__join`,
`stddoc__members`):

1. **Mount on the host:** `stddoc serve <dir> --slug <slug>` (auto-discovers
   an active host gateway or local daemon) or `stddoc__mount`.
2. **Share & mint an invite:** `stddoc__share` or `POST /stddoc/api/v1/mp/share`
   with `slug`, `role` (`commenter` default, or `owner` / `editor` / `reader`),
   `ttl_hours` (default `24`, max `168`), `max_uses` (`1..64`, enforced
   host-side), and `relays`. Returns a single-doc `stddoc-invite:...` capability
   link (`stddoc-invite/1`, scoped to `channel_prefix = doc:<id>`).
3. **Join on a peer host:** `stddoc__join` or `POST /stddoc/api/v1/mp/join` with
   `invite` and display `name` (optional `slug`/`dir`). The peer verifies the
   host-signed capability, proves invite possession without exposing the invite
   secret over the relay, mirrors the doc into `<state_root>/mirrors/<slug>`
   (auto-chunking snapshots >40 KiB), and mounts it locally at
   `http://127.0.0.1:<port>/stddoc/d/<slug>/`.
4. **Collaborate live:** Browser comments post to `/d/<slug>/feedback` →
   `Host.OnFeedback` signs and replicates over the relay → peers verify RBAC and
   trigger SSE `reload`/`feedback` walkthrough updates. Presence heartbeats
   (`GET/POST /stddoc/api/v1/mp/presence`) stream into `presence-bar` over SSE.
5. **Manage RBAC & revoke:** `stddoc__members` or `GET/POST /stddoc/api/v1/mp/members`
   (`action`: `list` | `set_role` | `revoke`). `reader` is strictly read-only;
   `revoke` persists to `members.jsonl` and rejects future comments/joins with
   `member_revoked`.

Worked guide with payloads and security model: **`examples/multiplayer-quickstart/`**.

## Gotchas (these will bite)

- **A doc's life is measured in touches, not in shells.** `serve` stays up for
  **24 hours after the last touch**, where a touch is a page load *or* an edit to
  the served files. An open tab polls, so a reader keeps it alive for free; so
  does an author editing with no tab open. `--idle-timeout N` sets a different
  window, `--idle-timeout 0` means never exit.
- **The server outlives the thing that started it — on purpose.** It used to run
  a parent-death watchdog by default, which meant `setup.sh`, `nohup … &`, and an
  agent's `run_in_background` all killed the doc ~5s after launching it, usually
  before the reader had clicked the link. Parentage says nothing about whether
  anyone wants the document. If you *do* want a doc that dies with the session
  that made it, ask for it: `--exit-with-parent`.
- **macOS has no `setsid`.** Don't reach for it — and you don't need it. A plain
  `&` or `run_in_background` is enough now that the server no longer kills itself
  when orphaned.
- **`history.json` is append-only** — append, never prepend or overwrite. The
  client walks from the end to find the latest batch.
- **`anchor.cf_id` is runtime-only** — assigned at page load, not in your file.
  Locate edits by the `quote` text.
- Injected tags reference `/lib/feedback.css` + `/lib/feedback.js`, which the
  server routes to this skill's `go/stddoc-lib/lib/`. Pages only show the widget when
  opened *through* the server — `file://` renders the page but no widget.
- **Mermaid dark-theme traps** — three *silent* parse/render bombs (emoji in
  `subgraph` labels, `\n` in pipe edge labels, Bootstrap `classDef` colors on a
  dark theme), each yielding the bomb icon with no useful error. Author them out
  (the three rules are in the pre-ship checklist above) and confirm zero bombs in a
  browser. `stddoc serve` also wires a drop-in **pan-zoom viewer** (scrollable card +
  fullscreen wheel-zoom/drag-pan) for complex diagrams. Full details + copy-paste
  code: **`protocol/mermaid-gotchas.md`**.
- **Injected tags are wiped by full HTML rewrites** — the feedback widget tags live
  *in* the HTML, so regenerating a page from scratch silently strips them. Re-run
  `stddoc serve <dir>` after any hand-rewrite (it re-injects). (For data-derived
  docs, `stddoc publish` re-wires the widget on every run; this only bites hand-rewrites.)

## Lifecycle (when a doc earns a durable home)

An ad-hoc doc can live and die with the session. A doc worth keeping earns a
**durable home** — its canonical `source.json` versioned into a git repo, so
every revision is a room you can walk back into (Covenant V). Two verbs:

```bash
# roll — snapshot the canonical JSON into a versioned git home (commits the version)
stddoc roll source.json --slug <slug> --git-home <git-url-or-path> [--graduate-dir published]

# graduate — shed the current comment round on a mounted slug or directory and keep the doc live
stddoc graduate <slug|dir> [--version v3]
```

`roll` writes a timestamped, named version of the **JSON** into the git home and
commits it (unless `--no-commit`); `--versions-dir` sets where versions land, and
`--graduate-dir` lets you graduate in the same step. `graduate` advances a served
doc to a clean comment round *without tearing it down* — the prior batches stay
in `history.json`, the inbox starts fresh. **JSON is the artifact that travels to
the git home, never the derived HTML** (Covenant I). Every version is a room; the
git home is the archive of rooms.

To bring an archived doc back, re-`publish` from its versioned `source.json` and
`serve` the result — the JSON is canon, so the page rebuilds from it. Keep a
`PROPOSED vs RUNNING` banner distinct from the liveness stamp — `◉ LIVE` means
"the server is up," not "the system this doc describes is live."

## Files in this skill

```
std-doc/                          # install in .agents/skills/std-doc, ~/.claude/skills/std-doc, ~/.gemini/skills/std-doc, etc.
├── SKILL.md                      # this file
├── LICENSE                       # MIT
├── setup.sh                      # inject + serve (24h touch-based lifetime, macOS-safe)
├── method/
│   └── prd-by-descent.md         # Move 1 — the writing method, full
├── style/
│   ├── styleguide.md             # Move 2 — palette + 6 diagram idioms
│   └── skeleton.html             # copy-from starter: every piece live
├── protocol/
│   ├── responding.md             # Move 4 — reply etiquette + schemas (+ control comment, page field)
│   ├── doctree-schema.md         # Move 0 — the source.json doc-tree contract
│   └── mermaid-gotchas.md        # dark-theme Mermaid traps + fixes + pan-zoom viewer
├── go/                          # the engine — one static binary, built from here
│   ├── cmd/stddoc/              # the CLI: publish · lint · freeze · serve · daemon · unmount · ls · status · inject · roll · graduate · primitives · templates · bundle-codraw · version
│   ├── pkg/stddocserve/         # pure-Go stdlib-only multi-doc HTTP host + SSE + OnFeedback hook + 152 KiB embedded_lib fallback
│   ├── internal/                # renderer CORE + serve / gate / palette / template / d2
│   └── stddoc-lib/              # the library as DATA (no code to ship)
│       ├── templates.json       # 91 raw keys (98 listed primitives incl. 8 structural + showcase)
│       ├── layouts/             # 14 pluggable JSON page layout shells (11 standalone + 3 pager-echo; zero Go recompilation)
│       ├── page_templates.json  # 16 backward-compatible content-slot recipes
│       ├── primitive_css.json · page_atoms.json
│       ├── lib/                 # assets served at /lib/*
│       │   ├── feedback.{js,css}        # comments + controls + presence + threaded history
│       │   ├── mermaid.{css,js}         # diagram-card + fullscreen pan-zoom (served mode)
│       │   ├── vendor/svg-pan-zoom.min.js  # served locally at /lib/vendor/ & inlined into frozen diagram docs
│       ├── styles/              # 9 named styles (6 WCAG AA OKLCH + 3 classic)
│       └── themes/
└── examples/
    ├── visual-dictionary/        # interactive walkthrough, 98-primitive dictionary & 11 worked ex-* apps (11/11 layouts, 98/98 prims)
    ├── hello-living-doc/         # a served, worked single-page example
    ├── structured-controls/      # radio / checkbox / select, answered by picking
    ├── data-derived-example/     # a worked source.json doc-tree (Move 0)
    ├── starter-no-nav/           # copy-from starter: layout:"no-nav"
    ├── starter-hero/             # copy-from starter: layout:"hero"
    ├── primitive-gallery/        # EVERY primitive, live, source.json beside each
    ├── layer2-templates/         # all 16 canonical Layer-2 page templates, published live
    └── multiplayer-quickstart/   # single-host daemon, Go embedding, and Multiplayer Edition guide
```
