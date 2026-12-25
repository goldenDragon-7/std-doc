# Changelog

All notable changes to **std-doc** are documented in this file.

## [v0.18.3] — 2026-12-25

### Signed & Notarized macOS Releases
- **Developer ID Signed & Apple-Notarized macOS Binaries:** Pre-built `stddoc-darwin-arm64.tar.gz` and `stddoc-darwin-amd64.tar.gz` binaries are now signed with hardened runtime and secure timestamp and notarized by Apple, removing the previous first-run Gatekeeper quarantine workaround and documenting `shasum -a 256 -c SHA256SUMS.txt` verification in `README.md`.

### Multispecies Agent Docs & CI Reliability
- **Agent-Agnostic & Multispecies Docs (`README.md`, `SKILL.md`, `setup.sh`):** Updated installation and workflow documentation for Claude Code, Gemini CLI / Antigravity, OpenAI Codex, Grok, Cursor, GitHub Copilot, and standalone CLI (`STANDALONE.md`), aligned presence prose with `feedback.js` (`agent watching`), and documented cross-agent reactive `inbox.jsonl` watching.
- **CI `flintbake_test.go` PATH Fix:** Preserved system `PATH` (falling back to `/bin:/usr/bin`) and enabled `set -e` in `installFakeNode` so fake `node` test wrappers reliably resolve `sleep` and `cat` on both `ubuntu-latest` and `macos-latest` runners.

---

## [v0.18.2] — 2026-12-22

### Security & Sandbox Parity
- **Loopback-by-default `--standalone` mode:** `stddoc serve <dir> --standalone` now binds `127.0.0.1` by default (matching daemon mode), requiring explicit `--bind-all` to expose `0.0.0.0`, and prints the active bind address on startup.
- **Unified Sandbox Security Middleware (`pkg/stddocserve` & `internal/serve`):** Added loopback `Host:` guard (`421 Misdirected Request`) blocking DNS rebinding, strict `Origin` / `Sec-Fetch-Site` guard (`403`) on mutating routes, per-slug HMAC-SHA256 tokens (`X-StdDoc-Token` / `?stddoc_token=`) persisted in a `0600` `O_NOFOLLOW`/`O_EXCL` key file under the state directory, universal `Content-Security-Policy: sandbox allow-scripts allow-forms allow-popups allow-popups-to-escape-sandbox;` (without `allow-same-origin`), `Cross-Origin-Opener-Policy: same-origin`, `Referrer-Policy: no-referrer`, `X-Content-Type-Options: nosniff`, and an opaque-origin browser bridge shim.
- **Feedback UX & Draft Preservation (`feedback.js`):** Preserves user drafts in composer/pending state on `403` token expiry with an actionable reload prompt, guards against duplicate whisper submissions, and adds optional host-aware recipient pill & delivery receipt display (cleanly hidden in standalone mode).

### Stranger Experience & Cross-Platform Portability
- **CLI Help (`stddoc --help`, `-h`, `help`):** Prints complete command usage and exits `0`.
- **Fixed `./setup.sh` & `STANDALONE.md`:** `setup.sh` passes `--standalone`, parses JSON `.port` markers cleanly, and adds `ss`/Python/`curl` fallbacks when `lsof` is absent; `STANDALONE.md` documents both single-daemon and `--standalone` flows plus all 9 shipped styles.
- **Self-Contained Public `Makefile` & Linux Conformance:** Moved maintainer-only targets into `Makefile.internal`, shipped `LICENSE`, `NOTICE`, and `THIRD_PARTY_NOTICES.md` inside all 5 platform binary tarballs, replaced BSD-only `sed -i ''` in `conformance/run_go.sh` for Linux portability, fixed the `TestCanvasPixelGate_BoundTextUsesRequestedFont` headless Chrome temp-dir teardown race, and cleaned broken doc links.

### Governance, Licensing & Public Readiness
- Restored unmodified canonical OSI MIT text in `LICENSE` (`Copyright (c) 2026 goldenDragon-7`) and standardized copyright notices across `NOTICE`, `feedback.js`, `feedback.css`, and `codraw/LICENSE`.
- Restored BSD-2-Clause license header on vendored `svg-pan-zoom.min.js` (canonical and embedded copies).
- Added SIL Open Font License 1.1 (`OFL-1.1.txt`) for bundled Excalidraw font families (`Assistant`, `Cascadia Code`, `Excalifont`, `Virgil`).
- Added comprehensive `THIRD_PARTY_NOTICES.md` auditing all 21 compiled Go module dependencies (explicitly electing FTL for `github.com/golang/freetype` and Apache-2.0 for `DOMPurify` v3.4.14 / `google/pprof`) and all vendored JS/CSS/font assets.
- Added `SECURITY.md`, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, `CHANGELOG.md`, GitHub issue/PR templates, Dependabot config, and GitHub Actions CI workflow (`.github/workflows/ci.yml`).
- Hardened release `preflight.sh` and `postflight.sh` gates to verify canonical MIT `LICENSE`, binary tarball `LICENSE`/`NOTICE` inclusion, and public bundle hygiene.

---

## [v0.18.1] — 2026-12-22

- **Light-Mode `style-lock.js` (`?style=` Override & `prefers-color-scheme: light` Support):** Resolved style precedence cleanly (`?style=` transient URL override -> per-document `localStorage` -> `data-style-default` / `data-style` -> live OS `prefers-color-scheme: light` fallback to `parchment-light` with `matchMedia` listener -> `techno-dark` default).
- **Light-Mode Contrast & Embedding Fixes:** Fixed light-mode feedback drawer/rail contrast classes in `feedback.css` and `style-lock.css`, updated Dialect-A skill docs and daemon mount owner headers, and added `style_lock_test.go` Node VM coverage.

## [v0.18.0] — 2026-12-10

- **Feedback History UX (`YOU` Timestamps & Immediate Out-for-Feedback Zone):** Added local `YYYY-MM-DD HH:MM:SS` `<time>` stamps on both `YOU` and `REPLY` rows with retroactive inbox backfill, and moved newly submitted comments into an amber **Out for feedback** section above `ANSWERED HISTORY` with History badge, multi-batch accumulation, partial-reply graduation, mobile 375px panel fit, and per-document `style-lock` scoping.
- **7-Pillar Pre-Alpha Adversarial Harness (`make test-pillars`, `make test-feedback-ux`):** Parallel 7-pillar suite (`62` checks across packaging, server lifecycle/presence, security/sanitizer/CORS/freeze-gate, CLI parity, 14x9 layout/voice & D2/search/fuzz, live-Chrome UX/mobile/controls/tour, and concurrency/Slowloris chaos) with detector `--selftest` positive controls and `scripts/check-tests-wired.sh`.
- **Security, Server, Freeze & CLI Hardening (49 Verified Fixes):** Loopback/same-host CORS + `403` foreign-write blocking, `EvalSymlinks` confinement & `Recursive=false`, `--no-lint` slug path-traversal refusal, SVG/canvas/CSS sanitization, HTML5 tokenizer + CSS escape/comment freeze gate, truthful `watcher.json` presence, `Dir`+`StateDir` `history.json` overlay merging, atomic `inbox.jsonl` writes and `graduate`, `413` body limits, `5s` `ReadHeaderTimeout`, SSE CR/LF rejection, strong `ETag` polling reloads, local vendored `/lib/vendor/svg-pan-zoom.min.js`, and nested subdirectory `freeze` preservation.

## [v0.17.0] — 2026-12-09

- **Pager Echo JSON Templates (`pager-tabbed`, `pager-split`, `pager-atlas`):** Added 3 echo shells for guided `pager` tour stops while keeping progress dots and `Back`/`Next` keyboard flow unbroken.
- **Deterministic Real-Chrome First-Run Tour Gate (`make test-tour`):** Added `scripts/test-first-run-tour.mjs` walking all 12 Meet std-doc stops forward/backward with `--self-test` red-arm proof.

## [v0.16.0] — 2026-12-08

- **Unified 5-Space Suite (`make serve-kit`):** Mounted 83 connected pages across Top Entrance (`1440px` `dashboard`), 12-stop First-Run Tour, Co-Draw Studio, Living Visual Dictionary (`98/98` primitives + `11/11` layouts), and Multiplayer Quickstart.
- **Embedded Client Runtime Fallback (`go/pkg/stddocserve/embedded_lib/`):** Pure-Go `embed.FS` fallback for ~152 KiB interactive runtime so embedding hosts serve zero-404 even without an on-disk `LibDir`.

## [v0.15.0] — 2026-12-05

- **Modern Web UI & OKLCH Visual Styles:** Added 6 WCAG AA OKLCH styles (`nordic-frost`, `executive-ivory`, `obsidian-signal`, `lumen-indigo`, `studio-slate`, `editorial-ink`), 27 zero-CDN HTML/CSS primitives, and 16 Layer-2 page templates (`go/stddoc-lib/page_templates.json`).
- **Single-Host Multi-Doc Daemon (`go/pkg/stddocserve`):** Exportable pure-Go router, Hub Dashboard, `/d/<slug>/` scoping, out-of-tree read-only state overlay, SSE multiplexing (`/api/v1/events`), and Multiplayer Edition `Host.OnFeedback` / `Host.PublishEvent` hooks.
- **Derived Search & Render Lint:** Derived search indexing directly from `templates.json`, CSS-derived reveal-ladder lint threshold, and empty table-cell render checks.

## [v0.10.0] — 2026-08-15

- Added `canvas` primitive with local Excalidraw-based co-drawing surface (`codraw`).

## [v0.9.8] — 2026-08-12

- Extended evidence vocabulary (`MEASURED`, `CALCULATED`, `CITED`, `INFERRED`, `ESTIMATED`, `SPECULATIVE`), prose inline links, and `.port` state marker.

## [v0.9.7] — 2026-07-29

- Background server lifecycle improvements (`serve` persists cleanly across shell invocations).

## [v0.9.5] — 2026-07-17

- Separated maintainer-only targets into `Makefile.internal` (excluded from public bundle).

## [v0.9.4] — 2026-07-05

- Deterministic per-document default port selection so concurrent docs avoid collisions on port `33333`.

## [v0.9.3beta] — 2026-06-30

- Multi-author commenter attribution in History and streamlined feedback anchor payloads.

## [v0.9.2beta] — 2026-06-20

- Restored `freeze` + search index sidecars, hardened external-ref freeze gate, and added behavioral self-tests.

## [v0.9.0-beta] — 2026-06-18

- Initial Go release splitting skill-driven usage (`README.md`) and standalone binary usage (`STANDALONE.md`), backed by the 85+ page conformance suite (`python-reference-v1` parity).
