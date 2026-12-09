package stddocserve

import (
	"embed"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// embeddedLibFS holds the lightweight (~152 KiB) client runtime assets
// (feedback.{css,js}, style-lock.{css,js}, mermaid.{css,js}, frozen-panzoom.js,
// vendor/svg-pan-zoom.min.js) so any embedder (such as cf-serve) that mounts
// stddocserve.Host without explicitly setting Config.LibDir still serves
// interactive data-cf-control widgets, commenting, style-lock, and Mermaid
// with zero 404s.
//
// When Config.LibDir IS configured on disk, disk assets always take precedence
// (preserving pluggable runtime overrides and the larger Excalidraw codraw/
// bundle). Byte-for-byte parity with go/stddoc-lib/lib/ is enforced by
// TestEmbeddedLibMatchesCanonicalStddocLib.
//
//go:embed embedded_lib/*.css embedded_lib/*.js embedded_lib/vendor/*.js
var embeddedLibFS embed.FS

func (h *Host) serveEmbeddedLib(w http.ResponseWriter, r *http.Request, rel string) bool {
	norm := strings.ReplaceAll(rel, "\\", "/")
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return false
		}
	}
	cleaned := path.Clean("/" + norm)
	cleaned = strings.TrimPrefix(cleaned, "/")
	if cleaned == "" || cleaned == "." || strings.HasPrefix(cleaned, "..") {
		return false
	}
	data, err := fs.ReadFile(embeddedLibFS, "embedded_lib/"+cleaned)
	if err != nil {
		return false
	}
	ct := mime.TypeByExtension(filepath.Ext(cleaned))
	if ct == "" {
		ct = http.DetectContentType(data)
	}
	h.commonHeaders(w, r)
	w.Header().Set("Content-Type", ct)
	w.Header().Set("ETag", computeETag(data))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
	return true
}

// resolveLibDir normalizes Config.LibDir or discovers STDDOC_LIB if unset.
// Accepts either `<stddoc-lib>/lib` or `<stddoc-lib>` (auto-descending into
// `/lib` when feedback.js lives there).
func resolveLibDir(raw string) string {
	cand := strings.TrimSpace(raw)
	if cand == "" {
		cand = strings.TrimSpace(os.Getenv("STDDOC_LIB"))
	}
	if cand == "" {
		return ""
	}
	if fi, err := os.Stat(filepath.Join(cand, "feedback.js")); err == nil && !fi.IsDir() {
		return cand
	}
	sub := filepath.Join(cand, "lib")
	if fi, err := os.Stat(filepath.Join(sub, "feedback.js")); err == nil && !fi.IsDir() {
		return sub
	}
	// Caller passed an explicit directory (e.g. test temp lib dir) — keep it as-is.
	return strings.TrimSpace(raw)
}
