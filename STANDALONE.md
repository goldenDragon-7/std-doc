# std-doc — standalone binary

std-doc ships as a single self-contained binary with no runtime dependencies.
This page covers using it directly from the command line.

If you want an AI assistant to drive it for you (the usual way), see `README.md` and `SKILL.md`.

---

## Install

Grab a prebuilt binary from the repo's **Releases** — each archive bundles the
binary and its `stddoc-lib/`. Or build from source with `make build` (needs Go).

Keep the binary and `stddoc-lib/` side by side, or point to the lib explicitly:

```bash
export STDDOC_LIB=/path/to/stddoc-lib   # or pass --plugins /path/to/stddoc-lib
chmod +x stddoc
./stddoc version
```

---

## Quick start

### Option A — Single-host daemon mode (default)

`stddoc serve <dir>` auto-starts a single local daemon (`127.0.0.1:33333`),
mounts `<dir>` at `/d/<slug>/`, and keeps all feedback state out-of-tree under
`~/.config/stddoc/state/<slug>/feedback/` so `<dir>` is never mutated:

```bash
./stddoc publish examples/data-derived-example/source.json published
./stddoc serve published --slug my-doc
#   -> [stddoc] open:  http://127.0.0.1:33333/d/my-doc/
#   -> [stddoc] inbox: ~/.config/stddoc/state/my-doc/feedback/inbox.jsonl
```

### Option B — Standalone single-folder mode (`--standalone`)

Pass `--standalone` when you want an isolated per-folder HTTP server serving at
`/index.html` with in-tree `<dir>/feedback/` state:

```bash
./stddoc publish examples/data-derived-example/source.json published
./stddoc serve published --standalone --port 33333
#   -> open http://127.0.0.1:33333/index.html
#   -> inbox at published/feedback/inbox.jsonl
```

`./setup.sh <dir> [port]` wraps `stddoc serve <dir> --standalone` in the
background, verifies `/info` and `/lib/feedback.js`, and prints the exact
`127.0.0.1` URL and `inbox.jsonl` path.

Open the `http://` URL (**not** `file://`) and comment on a sentence. The
comment lands in `inbox.jsonl`; an agent watching that inbox edits the page and
appends to `history.json`; the page auto-reloads with a walkthrough of what
changed.

---

## Commands

| Command | What it does |
|---|---|
| `stddoc publish <source.json> <out>` | Expand a canonical JSON doc-tree into rich HTML pages |
| `stddoc lint <source.json>` | Validate doc-tree schema and rendered checks |
| `stddoc serve <dir>` | Mount `<dir>` into the single-host daemon at `/d/<slug>/` (pass `--standalone` for an isolated per-folder server at `/index.html`) |
| `stddoc daemon <start\|status\|stop>` | Manage the single-user loopback daemon (`127.0.0.1:33333`) |
| `stddoc unmount <slug>` | Detach a mounted document from the live daemon |
| `stddoc ls` | List every mounted doc or live server on this machine |
| `stddoc status [slug\|dir]` | Show open / answered / declined comment counts |
| `stddoc graduate <slug\|dir>` | Shed a comment round and keep the doc live |
| `stddoc freeze <dir> [title]` | Bake to a portable snapshot: render D2 in-process, strip served-only tags, write a sibling `frozen/` dir + `<slug>_frozen_<ts>.zip`, and self-check zero external refs |
| `stddoc inject <dir>` | (Re)inject the feedback widget tags into `*.html` without starting a server |
| `stddoc roll <source.json> --slug <slug>` | Version the canonical JSON into a git home |
| `stddoc primitives` | List all 98 registered primitives |
| `stddoc templates` | List all 14 pluggable JSON layout templates |
| `stddoc bundle-codraw` | Bundle Co-Draw assets alongside a served doc |
| `stddoc version` | Print the binary version |

JSON is the thing you keep in git; HTML is derived from it. Edit the JSON and
re-publish — never patch the generated HTML by hand.

`publish` only renders; `serve` wires the comment widget. Open the **serve URL**,
not the published HTML directly — a published dir isn't comment-ready until
`serve` runs (or `inject` is used).

---

## Style

Pass `--style` to pick a visual theme:

```bash
./stddoc publish examples/data-derived-example/source.json published --style nordic-frost
```

Nine styles ship (6 WCAG AA OKLCH voices + 3 classic voices):

- **WCAG AA OKLCH light:** `nordic-frost`, `executive-ivory`, `lumen-indigo`, `editorial-ink`
- **WCAG AA OKLCH dark:** `obsidian-signal`, `studio-slate`
- **Classic:** `techno-dark` (default), `parchment-light`, `playful`

Set `STDDOC_LIB`, `STDDOC_STYLE`, or `STDDOC_LAYOUT` in your environment to make defaults permanent.
