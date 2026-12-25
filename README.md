# std-doc

**A document you can talk to.**

std-doc turns a plain idea into a single self-contained web page — and then lets
the reader *answer back*. They select a sentence, leave a comment, and the page
reloads having changed, walking them through exactly what's different. No chat
window, no round-trip, no app to log into. **The document is the conversation.**

It's one Go binary — no runtime to install, no network, and the **frozen page
reaches out to nothing**, ever. The engine is stdlib-only, and its D2 diagrams
render **in-process** with zero external tooling.

Two things are honestly optional, and only at *authoring* time: **Mermaid** and
**live Flint** charts bake through a small JavaScript toolchain when you publish
or freeze (mermaid's `mmdc`; Node + Vega-Lite for Flint). The reader who views or
freezes the page never needs them — and there's a **zero-dependency path for the
whole chart family**: name a Flint chart and the binary embeds a pre-rendered,
freeze-clean SVG, no Node in sight. Honest map, not a tidy one: pure-Go in-process
(D2) for structure; an optional JS bake (Mermaid, live Flint) when you want it;
and a no-toolchain embed for the 34-chart quantitative family either way.

You download it, point it at a folder of pages, and it serves them live — driven
by any coding agent (Claude Code, Gemini CLI / Antigravity, Codex, Grok, Cursor,
GitHub Copilot) via the open Agent Skills format, or directly from the command
line.

---

## Why it exists

Most documents lose information the moment they go flat. A decision matrix's
*shape* is part of the argument; a spectrum's *gradient* is part of the argument;
the green that means "we stand here" is part of the argument. A wall of sentences
keeps the words and drops all of that.

std-doc keeps it. Color means things, and we use color to mean them. Every
load-bearing idea earns a diagram. The result costs the reader **fewer tokens to
understand, and fewer questions to ask** — great design is just efficiency you can
see. Diagrams ship *inside* the page as inline SVG, rendered in-process, so a
frozen doc reaches out to nothing.

---

## Install

std-doc is agent-agnostic: one static Go binary plus a self-contained `SKILL.md`.
Install the binary once, then wire the skill into whichever coding agent(s) you
use — or drive the CLI directly with no agent at all ([`STANDALONE.md`](STANDALONE.md)).

### 1. Get the `stddoc` binary

**Option A — Clone and build from source (needs Go):**

```bash
git clone https://github.com/goldenDragon-7/std-doc.git ~/src/std-doc
cd ~/src/std-doc && make build      # builds ./go/stddoc alongside ./go/stddoc-lib/
```

**Option B — Grab a pre-built release tarball:**

Prefer not to build from source? Download a release tarball from
[Releases](https://github.com/goldenDragon-7/std-doc/releases/latest) — a single
`stddoc` binary plus its `stddoc-lib/`, for macOS (Apple Silicon / Intel), Linux,
and Windows.

**macOS releases are Developer ID signed and Apple-notarized.** Both pre-built
macOS tarballs (`stddoc-darwin-arm64.tar.gz` and `stddoc-darwin-amd64.tar.gz`)
are signed with hardened runtime and notarized by Apple — no Gatekeeper
quarantine workaround is needed on first run.

To verify your download against the published checksums (attached to each
release as `SHA256SUMS.txt`):

```bash
shasum -a 256 -c SHA256SUMS.txt
```

### 2. Wire `SKILL.md` into your coding agent

Clone or symlink this repo into your agent's skills directory (if you use more
than one agent, build once and symlink the same checkout into each):

| Agent / Environment | Skill Path | Notes |
|---|---|---|
| **Claude Code** | `~/.claude/skills/std-doc` | Global user skill (or `.claude/skills/std-doc` per repo) |
| **Gemini CLI / Antigravity** | `~/.gemini/skills/std-doc` or `.agents/skills/std-doc` | Supports both user-level `~/.gemini/skills/` and open `.agents/skills/` |
| **OpenAI Codex** | `~/.codex/skills/std-doc` or `.agents/skills/std-doc` | Standard `SKILL.md` discovery |
| **Grok / Cursor / GitHub Copilot** | `.agents/skills/std-doc` | Open Agent Skills layout, or point your agent instructions at `SKILL.md` |
| **Standalone CLI (no agent)** | Any directory on `PATH` | Follow [`STANDALONE.md`](STANDALONE.md) |

```bash
# Example: symlink one built checkout into whichever agent(s) you use
mkdir -p ~/.claude/skills && ln -s ~/src/std-doc ~/.claude/skills/std-doc   # Claude Code
mkdir -p ~/.gemini/skills && ln -s ~/src/std-doc ~/.gemini/skills/std-doc   # Gemini CLI / Antigravity
mkdir -p ~/.codex/skills  && ln -s ~/src/std-doc ~/.codex/skills/std-doc    # Codex
mkdir -p .agents/skills   && ln -s ~/src/std-doc .agents/skills/std-doc     # Agent Skills (Grok, Cursor, Copilot, multi-agent repos)
```

Then just talk to your coding agent: **`/std-doc`**, *"write a living document"*,
or *"turn this into a doc I can talk to."* `SKILL.md` carries the trigger phrases
and the four moves; your agent drives the `stddoc` binary for you.

**First time?** Say **`/std-doc` and ask it to introduce you** (or *"give me the
tour"*) — it'll walk you through **Meet std-doc** (the onboarding) in `style-interview/`,
the warmest way to meet what a living document is.

---

## The 60-second first run

In your coding agent, say **`/std-doc`** (or *"turn this into a doc I can talk
to"*). Your agent writes the doc, publishes it, serves it, hands you a
`http://127.0.0.1:33333/…` URL, and watches the inbox. **Select any sentence and
leave a comment** — your agent edits the doc and it reloads, walking you through
exactly what changed. That loop — comment → edit → reload-with-walkthrough — *is*
std-doc.

New here? Just say *"introduce yourself"* — it'll open with **Meet std-doc**.
Driving `stddoc` directly from your terminal without an agent? Start with
[`STANDALONE.md`](STANDALONE.md).

---

## What's new

### v0.18.3

- **Developer ID Signed & Apple-Notarized macOS Releases:** Pre-built `darwin-arm64` and `darwin-amd64` binaries are now Developer ID signed (hardened runtime + secure timestamp) and Apple-notarized — zero Gatekeeper quarantine workaround needed on first run, with post-sign `SHA256SUMS.txt` verification.
- **Agent-Agnostic & Multispecies Setup Docs:** Universal binary installation and side-by-side Agent Skills setup across Claude Code, Gemini CLI / Antigravity, OpenAI Codex, Grok, Cursor, GitHub Copilot, and standalone CLI (`STANDALONE.md`), plus cross-agent reactive `inbox.jsonl` watching guidance.
- **Cross-Platform CI Fix (`flintbake_test.go`):** Preserved system `PATH` and added `set -e` in the fake `node` test wrapper so `TestRenderer_Timeout` passes reliably on both `ubuntu-latest` and `macos-latest`.

### v0.18.1

- **Light-Mode `style-lock.js` (`?style=` Override & `prefers-color-scheme: light` Support):** `style-lock.js` (both canonical `go/stddoc-lib/lib/style-lock.js` and embedded `go/pkg/stddocserve/embedded_lib/style-lock.js`) now resolves theme precedence cleanly: (1) non-persistent `?style=<name>` URL query parameter override (never polluting `localStorage`), (2) per-document `localStorage` pick, (3) document-published `data-style-default` / pre-stamped `data-style`, (4) live OS `(prefers-color-scheme: light)` detection falling back to `parchment-light` with a `matchMedia` `change` listener when system-derived, and (5) `techno-dark` default.
- **Light-Mode Contrast & Embedding Fixes:** Fixes light-mode feedback drawer/rail contrast classes across `feedback.css` and `style-lock.css`, updates Dialect-A skill guidance and daemon mount owner headers, and adds Node VM unit tests (`style_lock_test.go`) covering full precedence, transient query overrides, and live OS color-scheme transitions.

### v0.18.0

- **Feedback History UX (`YOU` Timestamps & Immediate Out-for-Feedback Zone):** Both `YOU` and `REPLY` rows display consistent local `YYYY-MM-DD HH:MM:SS` `<time>` timestamps (retroactively backfilling existing `history.json` entries from `/api/v1/inbox/<slug>`, standalone `inbox.jsonl`, or comment ID epoch). Clicking Submit immediately moves queued comments to an amber **Out for feedback** section at the top of History above an `ANSWERED HISTORY` divider (with History tab badge, multi-batch accumulation, partial-reply graduation, and reload persistence). Includes mobile 375px panel fit, per-document style-lock scoping, pager `--accent` preservation, and standalone/frozen `theme-switcher` CSS.
- **7-Pillar Pre-Alpha Adversarial Harness (`make test-pillars`, `make test-feedback-ux`):** Parallel 7-pillar suite (`62` checks across cleanroom packaging, overlay/lifecycle/presence, security/sanitizer/CORS/freeze-gate, dynamic CLI surface, 14×9 layout/voice & D2/search/fuzz, live-Chrome UX/mobile/controls/tour, and 60-POST concurrency/Slowloris/FIFO chaos) with a strict `0/1/2/3` exit contract, JSON scorecard, and detector-level `--selftest` positive controls (requires Node 18+ and Chrome / `CHROME_BIN` for browser harnesses).
- **Security, Server, Freeze & CLI Hardening (49 Verified Fixes):** Loopback/same-host CORS + `403` foreign-write blocking, `EvalSymlinks` confinement & `Recursive=false` enforcement, `--no-lint` slug path-traversal refusal, SVG/canvas/CSS hex-escape & comment sanitization, `onclick` attribute-breakout elimination, `safe_src`/`safe_href`/`action`/`palette` validation, HTML5 tokenizer + CSS escape/comment freeze gate, truthful `watcher.json` presence, `Dir`+`StateDir` `history.json` overlay merging & corrupt-state recovery, mutex+atomic `inbox.jsonl` writes + atomic `graduate`, `413` body limits & `5s` `ReadHeaderTimeout` (Slowloris), SSE CR/LF rejection, strong `ETag` sub-second reload, mounted-slug `stddoc graduate`, `15/15` CLI subcommand parity & unknown-flag refusal, local vendored `svg-pan-zoom` serving, and `freeze` nested subdir HTML + local asset preservation.

### v0.17.0 & Earlier Highlights

- **98 Primitives (`templates.json` + 8 structural + 1 chrome):** 91 raw keys in `templates.json` (**98** listed by `stddoc primitives`: 89 declarative authorable + 1 `showcase` chrome + 8 structural Go primitives), including 27 zero-CDN modern native HTML/CSS primitives (`radial-gauge`, `stacked-bar`, `bar-chart`, `heat-matrix`, `slide-drawer`, `filter-table`, `audit-checklist`, `doc-banner`, `scorecard`, `trace-log`, `layer-stack`, `scroll-progress`, `formula-card`, `task-launcher`, `figure-frame`, `citation-list`, `theme-switcher`, `accordion`, `popover-note`, `dialog-detail`, `bento-grid`, `metric-strip`, `evidence-matrix`, `changelog`, `diff-view`, `arch-card`, and `presence-bar`), plus opt-in inline formatting (`richinline`).
- **14 Pluggable JSON Layout Templates (`go/stddoc-lib/layouts/*.json`):** Zero-recompilation outer page shells — **11 standalone layouts** (`tabbed`, `atlas`, `dashboard`, `split`, `guide`, `reference`, `pager`, `left-nav`, `no-nav`, `top-nav`, `hero`) plus **3 pager-echo templates** (`pager-tabbed`, `pager-split`, `pager-atlas`) that widen guided `pager` tour stops into tabs, split-panes, or wide architecture canvases while keeping the tour's sky, progress dots, and `Back`/`Next` flow unbroken. Supports `stddoc templates`, `stddoc publish --layout <name>`, per-node `"layout"` overrides, and `header_blocks` / `aside_blocks` / `views[]`. (`page_templates.json` with its `16` content-slot recipes remains supported for backward-compatible structured blueprints.)
- **Deterministic Real-Chrome First-Run Tour Gate (`make test-tour`):** Every release runs [scripts/test-first-run-tour.mjs](scripts/test-first-run-tour.mjs) against the freshly compiled binary in real headless Chrome — walking all 12 tour stops forward and backward via clicks and `ArrowRight`/`ArrowLeft`, verifying tabs/filters/lightboxes/presence/RBAC and zero foreign chrome, and proving RED on a planted dead-end page (`--self-test`).
- **11 Worked Examples (`examples/visual-dictionary/`):** Open `examples/visual-dictionary/published/walkthrough.html` to switch across all 9 styles live, search the 109-entry catalog (98 primitives + 11 JSON layouts), explore 8 tabbed primitive dictionary chapters (`prim-*.html`), and click through all **11** real-world example applications (`ex-*.html`) exercising **11/11** JSON Layout Templates and **98/98** primitives in the wild.
- **9 Visual Styles (6 WCAG AA OKLCH + 3 classic):** `nordic-frost`, `executive-ivory`, `obsidian-signal`, `lumen-indigo`, `studio-slate`, and `editorial-ink`, alongside `techno-dark`, `parchment-light`, and `playful` (`stddoc publish --style nordic-frost`), all switchable live via `theme-switcher`.
- **Derived search & structural lint:** Search indexing is derived directly from `templates.json` (zero manual field lists), CSS tabs scale up to 24 with CSS-derived lint thresholds, and rendered lint catches accidental empty table cells.
- **Unified 5-Space Self-Reference Suite (`make serve-kit`):** One command launches the single-host daemon and mounts 83 connected pages across five sibling spaces linked by a top Suite Bar — the `1440px` `dashboard` Top Entrance (`/d/self-doc/`), 12-stop echo-template First-Run Tour (`/d/meet-std-doc/`), multi-board pre-seeded Excalidraw Co-Draw Studio (`/d/codraw-demo/`), Living Visual Dictionary & 98/98 Example Library (`/d/visual-dictionary/`), and Multiplayer Quickstart (`/d/multiplayer-quickstart/`).
- **Embedded Client Runtime Fallback (`go/pkg/stddocserve`):** Pure-Go stdlib `embed.FS` fallback bundles the ~152 KiB interactive client runtime (`feedback.{css,js}`, `style-lock.{css,js}`, `mermaid.{css,js}`, `frozen-panzoom.js`, `vendor/svg-pan-zoom.min.js`) directly inside `pkg/stddocserve`, so any embedding host serves interactive pages zero-404 even without an on-disk `LibDir`.
- **Single-host multi-doc daemon & embeddable Go host:** One lightweight loopback process per user (`stddoc daemon start|status|stop`) serving multiple mounted documents behind a Hub Dashboard (`/`), path-scoped `/d/<slug>/` routes, out-of-tree read-only state overlays (never mutating mounted doc folders), and live SSE (`/d/<slug>/events`) — powered by the zero-dependency `go/pkg/stddocserve` package.
- **Multiplayer Edition architecture & hooks:** Built-in `Host.OnFeedback` and `Host.PublishEvent` SSE hooks plus the `presence-bar` primitive connect cleanly to an embedding P2P host gateway for signed Ed25519 invites, 4-role RBAC, live peer presence, and cross-host reload.

---

## Single-host daemon & Multiplayer Edition

### Single-host multi-document serving

Run one local daemon on `127.0.0.1:33333` and mount as many living documents as you like:

```bash
stddoc daemon start                                         # start the single-user loopback host (127.0.0.1:33333)
stddoc serve ./published --slug design-review --note "RFC"  # mount into the live host -> http://127.0.0.1:33333/d/design-review/
stddoc ls                                                   # list every mounted doc on the Hub Dashboard
stddoc status design-review                                 # open / answered / declined comments
stddoc graduate design-review --version v1                  # shed a comment round cleanly and keep the doc live
stddoc unmount design-review                                # detach a mounted document
stddoc daemon stop                                          # stop cleanly (mounts persist in state/mounts.json)
```

Mounted document directories are **never written to** by default — feedback (`inbox.jsonl`, `history.json`) and co-drawing boards live in `~/.config/stddoc/state/<slug>/`, so even read-only (`0555`) folders serve cleanly. Need the classic isolated one-off server instead? Pass `stddoc serve ./published --standalone --port 33333`.

### Using Multiplayer Edition

Multiplayer Edition layers signed peer-to-peer collaboration over `go/pkg/stddocserve` using an embedding P2P host gateway (which mounts the host at `/stddoc/` and exposes `/stddoc/api/v1/mp/*` and the `stddoc__share` / `stddoc__join` / `stddoc__members` MCP tools):

1. **Mount on the host:** `stddoc serve ./published --slug design-review` (auto-discovers a live host via `STDDOC_HOST_URL`, an embedding host-gateway discovery file, or `~/.config/stddoc/daemon.json`) or `stddoc__mount`.
2. **Mint an expiring Ed25519 invite:** Call `stddoc__share` or `POST /stddoc/api/v1/mp/share` with `{"slug":"design-review","role":"commenter","ttl_hours":24,"max_uses":5}` to receive a single-doc `stddoc-invite:...` link (default TTL 24h, max 7 days, 1–64 uses enforced host-side).
3. **Join on a peer host:** Call `stddoc__join` or `POST /stddoc/api/v1/mp/join` with `{"invite":"stddoc-invite:...","name":"maya"}`. The peer verifies the host-signed capability, proves invite possession without sending the invite secret over the relay, pulls the document snapshot (automatically chunked above 40 KiB), and mounts a local browser mirror at `http://127.0.0.1:<port>/stddoc/d/<slug>/`.
4. **Collaborate live:** Browser comments trigger `Host.OnFeedback`, sign and replicate over the relay, and push SSE `reload`/`feedback` and `presence` updates (`GET/POST /stddoc/api/v1/mp/presence`) straight into connected tabs and `presence-bar` strips.
5. **Manage RBAC & revoke:** Call `stddoc__members` or `GET/POST /stddoc/api/v1/mp/members` (`action`: `list` | `set_role` | `revoke`) across four roles — `owner`, `editor`, `commenter` (default), and strictly read-only `reader`. Revocations persist in `members.jsonl` and reject subsequent comments/joins with `member_revoked`.

Walk through the full worked guide (including HTTP payloads, Go embedding, and security details) in **`examples/multiplayer-quickstart/`**.

---

## Where to go next

- **`style-interview/`** — the onboarding tutorial. Twelve short pages that teach the
  voice, modern primitives, drop-in JSON templates, co-drawing, and Multiplayer by *being* the thing they describe. Start here; it's the warmest door.
- **`SKILL.md`** — the full how-to: the four moves, CLI commands, cross-agent inbox watching, styles, single-host daemon, and Multiplayer workflow.
- **`STANDALONE.md`** — CLI-only quickstart and command reference for driving `stddoc` directly from a terminal with no AI agent required.
- **`self-doc/`** — std-doc documented as a std-doc. It self-hosts; read it served.
- **`examples/`** — worked, runnable docs: **`visual-dictionary`** (interactive walkthrough, 8 tabbed chapters for 98 primitives, 11 JSON layout template examples `ex-*.html` exercising 11/11 layouts and 98/98 primitives in the wild, and live 9-style switcher), `hello-living-doc`, `structured-controls`, `data-derived-example`, `primitive-gallery`, `layer2-templates` (backward-compatible `page_templates.json` content-slot recipes), and `multiplayer-quickstart` (single-host daemon + Multiplayer Edition guide).

---

## License

MIT — see [LICENSE](LICENSE), [NOTICE](NOTICE), and `THIRD_PARTY_NOTICES.md` (included in release packages when applicable).

---

*Given freely. There's no hook in it — that's the point.*
