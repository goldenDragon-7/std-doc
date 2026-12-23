# Contributing to std-doc

Thank you for contributing to **std-doc**! This guide covers building, testing, and the invariants every pull request must preserve.

---

## Development Prerequisites

- **Go** `1.26+` (pure-Go core module under `go/` — `CGO_ENABLED=0` compatible, zero `cgo` dependencies)
- **Bash / POSIX shell** (for conformance and verification scripts)
- **Node.js** `20+` and **Chrome/Chromium** *(optional, only for real-browser harnesses `make test-tour`, `make test-feedback-ux`, and `make test-pillars`)*

---

## Quick Start

```bash
# Build the stddoc binary
make build

# Run the pure-Go test suite with the race detector
(cd go && go test -race ./...)

# Run the 91-page golden-master conformance gate
bash conformance/run_go.sh

# Smoke-build, publish, and run Chrome tour/feedback suites (when Chrome is installed)
make verify
```

---

## Architectural Invariants

1. **91-Page Golden Conformance (`conformance/cases/`):**
   - All **91** existing conformance pages are byte-identical golden fixtures (`shasum` `d4be48daebbd273eecea769e6f272964054b41c8`).
   - Do not modify `conformance/cases/` or alter renderer output for legacy primitives/styles in ways that break existing golden HTML bytes.
2. **Embedded Client Runtime Byte-Parity (`go/pkg/stddocserve/embedded_lib/`):**
   - `go/pkg/stddocserve` embeds a `~152 KiB` fallback copy of `go/stddoc-lib/lib/` so embedding hosts serve interactive pages with zero 404s even when `LibDir` is empty.
   - Any change to `go/stddoc-lib/lib/{feedback,style-lock,mermaid}.{js,css}`, `frozen-panzoom.js`, or `vendor/svg-pan-zoom.min.js` **must** be synced byte-for-byte to `go/pkg/stddocserve/embedded_lib/` (enforced by `TestEmbeddedLibMatchesCanonicalStddocLib`).
3. **Freeze Means Frozen:**
   - Frozen HTML documents (`stddoc freeze`) must contain zero remote CDNs, zero remote fonts, and zero external scripts (`go/internal/gate`).
4. **Zero-cgo Core Boundary:**
   - The `go/` module must compile cleanly with `CGO_ENABLED=0` across `darwin/{arm64,amd64}`, `linux/{amd64,arm64}`, and `windows/amd64`.
5. **Layout & Primitive Coverage:**
   - New primitives and JSON layouts under `go/stddoc-lib/` should include unit tests and exercise cleanly in `examples/visual-dictionary/` (`TestExampleLibrary_CoversAllTemplatesAndAllPrimitivesInTheWild`).

---

## Pull Request Process

1. Fork and create a focused branch from `main`.
2. Ensure `(cd go && go test -race ./...)` and `bash conformance/run_go.sh` pass cleanly.
3. Keep PRs scoped, include regression tests for bug fixes (prefer proving the test fails before the fix and passes after), and update `CHANGELOG.md` under `[Unreleased]` for user-visible changes.
4. All contributions are licensed under the **MIT License** (`LICENSE`, inbound = outbound).
