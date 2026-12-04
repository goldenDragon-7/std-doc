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

You download it, point it at a folder of pages, and it serves them live.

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

Clone this repo into your Claude skills directory and build the binary once:

```bash
git clone <this-repo> ~/.claude/skills/std-doc
cd ~/.claude/skills/std-doc && make build      # builds the stddoc binary (needs Go)
```

Then just talk to Claude: **`/std-doc`**, *"write a living document"*, or *"turn
this into a doc I can talk to."* `SKILL.md` carries the trigger phrases and the
four moves; Claude drives the `stddoc` binary for you.

**First time?** Say **`/std-doc` and ask it to introduce you** (or *"give me the
tour"*) — it'll walk you through **Meet std-doc** (the onboarding) in `style-interview/`,
the warmest way to meet what a living document is.

### Or grab a pre-built binary

Prefer not to build from source? Download a release tarball from
[Releases](https://github.com/goldenDragon-7/std-doc/releases/latest) — a single
`stddoc` binary plus its `stddoc-lib/`, for macOS (Apple Silicon / Intel), Linux,
and Windows.

**macOS first run — the binaries are not yet code-signed.** If you download via a
browser, macOS quarantines the file and Gatekeeper will block it with a *"cannot
be opened / malware"* warning on first launch. It's not malware — it's just
unsigned. Clear the quarantine flag once and it runs normally:

```bash
# point it at the extracted folder — clears the binary AND stddoc-lib/
xattr -dr com.apple.quarantine ./stddoc-darwin-arm64/
```

Or, in Finder: right-click `stddoc` → **Open** → **Open** (you only confirm once).
Linux and Windows builds have no such prompt. *(Signed builds are coming; until
then, this one-time step is expected.)*

---

## The 60-second first run

In Claude, say **`/std-doc`** (or *"turn this into a doc I can talk to"*). Claude
writes the doc, publishes it, serves it, hands you a `http://127.0.0.1:33333/…`
URL, and watches the inbox. **Select any sentence and leave a comment** — Claude
edits the doc and it reloads, walking you through exactly what changed. That loop
— comment → edit → reload-with-walkthrough — *is* std-doc.

New here? Just say *"introduce yourself"* — it'll open with **Meet std-doc**.

---

## What's new in v0.15.0

- **Modern zero-CDN Web UI library:** 74 declarative keys in `templates.json` (81 listed by `stddoc primitives`, including 10 new zero-CDN native HTML/CSS primitives: `accordion`, `popover-note`, `dialog-detail`, `bento-grid`, `metric-strip`, `evidence-matrix`, `changelog`, `diff-view`, `arch-card`, and `presence-bar`), plus opt-in inline formatting (`richinline`).
- **8 canonical Layer-2 page templates:** `decision-board`, `rfc-decision`, `architecture-review`, `runbook`, `status-report`, `detective-findings`, `onboarding-tour`, and `release-dossier` — see `examples/layer2-templates/`.
- **5 built-in visual styles (including 2 OKLCH voices):** `techno-dark`, `parchment-light`, `playful`, `editorial-ink`, and `studio-slate` (`stddoc publish --style studio-slate`).
- **Derived search & structural lint:** Search indexing is derived directly from `templates.json` (zero manual field lists), CSS tabs scale up to 24 with CSS-derived lint thresholds, and rendered lint catches accidental empty table cells.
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
stddoc unmount design-review                                # detach a mounted document
stddoc daemon stop                                          # stop cleanly (mounts persist in state/mounts.json)
```

Mounted document directories are **never written to** by default — feedback (`inbox.jsonl`, `history.json`) and co-drawing boards live in `~/.config/stddoc/state/<slug>/`, so even read-only (`0555`) folders serve cleanly. Need the classic isolated one-off server instead? Pass `stddoc serve ./published --standalone --port 33333`.

### Using Multiplayer Edition

Multiplayer Edition layers signed peer-to-peer collaboration over `go/pkg/stddocserve` using an embedding P2P host gateway (which mounts the host at `/stddoc/` and exposes `/stddoc/api/v1/mp/*` and the `stddoc__share` / `stddoc__join` / `stddoc__members` MCP tools):

1. **Mount on the host:** `stddoc serve ./published --slug design-review` (auto-discovers the live host via `STDDOC_HOST_URL` → `~/.config/stddoc/cf-serve.json` → `~/.config/stddoc/daemon.json`) or `stddoc__mount`.
2. **Mint an expiring Ed25519 invite:** Call `stddoc__share` or `POST /stddoc/api/v1/mp/share` with `{"slug":"design-review","role":"commenter","ttl_hours":24,"max_uses":5}` to receive a single-doc `stddoc-invite:...` link (default TTL 24h, max 7 days, 1–64 uses enforced host-side).
3. **Join on a peer host:** Call `stddoc__join` or `POST /stddoc/api/v1/mp/join` with `{"invite":"stddoc-invite:...","name":"maya"}`. The peer verifies the host-signed capability, proves invite possession without sending the invite secret over the relay, pulls the document snapshot (automatically chunked above 40 KiB), and mounts a local browser mirror at `http://127.0.0.1:<port>/stddoc/d/<slug>/`.
4. **Collaborate live:** Browser comments trigger `Host.OnFeedback`, sign and replicate over the relay, and push SSE `reload`/`feedback` and `presence` updates (`GET/POST /stddoc/api/v1/mp/presence`) straight into connected tabs and `presence-bar` strips.
5. **Manage RBAC & revoke:** Call `stddoc__members` or `GET/POST /stddoc/api/v1/mp/members` (`action`: `list` | `set_role` | `revoke`) across four roles — `owner`, `editor`, `commenter` (default), and strictly read-only `reader`. Revocations persist in `members.jsonl` and reject subsequent comments/joins with `member_revoked`.

Walk through the full worked guide (including HTTP payloads, Go embedding, and security details) in **`examples/multiplayer-quickstart/`**.

---

## Where to go next

- **`style-interview/`** — the onboarding tutorial. Seven short pages that teach the
  voice by *being* the thing they describe. Start here; it's the warmest door.
- **`SKILL.md`** — the full how-to: the four moves, CLI commands, styles, single-host daemon, and Multiplayer workflow.
- **`self-doc/`** — std-doc documented as a std-doc. It self-hosts; read it served.
- **`examples/`** — worked, runnable docs: `hello-living-doc`, `structured-controls`,
  `data-derived-example`, `primitive-gallery`, `layer2-templates` (all 8 canonical page templates), and `multiplayer-quickstart` (single-host daemon + Multiplayer Edition guide).

---

## License

MIT — see `LICENSE`.

---

*Given freely. There's no hook in it — that's the point.*
