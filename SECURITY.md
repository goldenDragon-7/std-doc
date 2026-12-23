# Security Policy

## Supported Versions

| Version | Supported | Notes |
|---|---|---|
| `0.18.x` | Yes | Current release line receiving security fixes |
| `< 0.18` | No | Please upgrade to the latest `0.18.x` release |

---

## Reporting a Vulnerability

**Please do not report security vulnerabilities through public GitHub issues.**

Report suspected vulnerabilities privately via **GitHub Security Advisories**:

- <https://github.com/goldenDragon-7/std-doc/security/advisories/new>

Please include:

1. A clear description of the vulnerability and affected component (`stddoc` CLI, `go/pkg/stddocserve`, `go/internal/sanitize`, `go/internal/gate`, `feedback.js`, `style-lock.js`, or `codraw`).
2. Minimal reproduction steps or a proof-of-concept `source.json` / HTTP request.
3. The `stddoc version` and platform (`OS` / `arch`) tested.

You can expect an acknowledgment within **72 hours** and status updates as a fix is validated and released.

---

## Threat Model & Security Architecture

`std-doc` is designed as a **local-first, zero-network-at-read-time** living document engine:

1. **Loopback-First Server Binding (`127.0.0.1` Default):**
   - `stddoc daemon` and `stddoc serve` bind strictly to `127.0.0.1` by default.
   - Non-loopback exposure requires explicit operator opt-in (`--bind-all`).
2. **Same-Host / Loopback CORS & CSRF Resistance:**
   - `stddocserve` never emits `Access-Control-Allow-Origin: *`.
   - Cross-origin state-mutating requests from foreign origins are rejected with `403 Forbidden`.
3. **Path Confinement & Read-Only Input Overlay:**
   - File resolution enforces `filepath.EvalSymlinks` confinement within the mounted directory and `Recursive=false` traversal checks; `--no-lint` refuses path-traversal slugs.
   - Runtime feedback and co-drawing state are stored in an out-of-tree state overlay (`~/.config/stddoc/state/<slug>/`) so read-only mounted document directories are never mutated.
4. **Sanitization, Freeze Gate & Sandbox CSP:**
   - `go/internal/sanitize` strips dangerous HTML/SVG/CSS payloads (`<script>`, event-handler attributes, `javascript:` / unsafe `src`/`href`/`action` URIs, CSS hex-escape and comment bypasses).
   - `go/internal/gate` runs an HTML5 tokenizer + CSS escape/comment normalizer over frozen documents (`stddoc freeze`) to enforce **zero remote CDNs, zero remote fonts, and zero external network references**.
   - Served HTML and SVG documents, as well as embedded interactive canvas surfaces, run under opaque-origin sandbox CSP (`sandbox allow-scripts allow-forms allow-popups allow-popups-to-escape-sandbox;` without `allow-same-origin`), `Cross-Origin-Opener-Policy: same-origin`, `Referrer-Policy: no-referrer`, `X-Content-Type-Options: nosniff`, loopback `Host` validation, and per-document HMAC-SHA256 tokens (`X-StdDoc-Token`) for sandboxed callbacks.
5. **Resource & Concurrency Bounds:**
   - HTTP servers enforce `ReadHeaderTimeout` (Slowloris mitigation), bounded POST request bodies (`413 Payload Too Large`), SSE CR/LF injection rejection, and mutex-guarded atomic file writes.
