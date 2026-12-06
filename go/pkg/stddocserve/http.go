package stddocserve

import (
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Handler returns the http.Handler serving the Hub Dashboard, shared /lib assets,
// JSON Control API (/api/v1/...), health check (/health), and all path-scoped
// mounted document routes (/d/<slug>/...).
func (h *Host) Handler() http.Handler {
	return http.HandlerFunc(h.serveHTTP)
}

func (h *Host) commonHeaders(w http.ResponseWriter) {
	hdr := w.Header()
	hdr.Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
	hdr.Set("Pragma", "no-cache")
	hdr.Set("Expires", "0")
	hdr.Set("Access-Control-Allow-Origin", "*")
}

func (h *Host) writeJSON(w http.ResponseWriter, status int, payload any) {
	body, _ := json.Marshal(payload)
	body = append(body, '\n')
	h.commonHeaders(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(body)))
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (h *Host) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		h.commonHeaders(w)
		w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.WriteHeader(http.StatusNoContent)
		return
	}

	p := r.URL.Path
	switch {
	case p == "" || p == "/":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		body := renderHubHTML(h.List(), h.basePrefix)
		h.commonHeaders(w)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(body)))
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(body)
		}
		return

	case p == "/favicon.ico":
		w.WriteHeader(http.StatusNoContent)
		return

	case p == "/health":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		libSource := "embedded"
		if h.cfg.LibDir != "" {
			libSource = "disk"
		}
		h.writeJSON(w, http.StatusOK, map[string]any{
			"status":      "ok",
			"service":     "stddoc-host",
			"mounts":      len(h.List()),
			"base_prefix": h.basePrefix,
			"lib_source":  libSource,
		})
		return

	case strings.HasPrefix(p, "/lib/"):
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		rel := strings.TrimPrefix(p, "/lib/")
		if h.cfg.LibDir != "" {
			cleaned := filepath.Clean("/" + strings.ReplaceAll(rel, "\\", "/"))
			cleaned = strings.TrimPrefix(cleaned, string(filepath.Separator))
			if cleaned != "" && cleaned != "." && !strings.HasPrefix(cleaned, "..") {
				if fi, err := os.Stat(filepath.Join(h.cfg.LibDir, cleaned)); err == nil && !fi.IsDir() {
					h.serveStaticFile(w, r, h.cfg.LibDir, rel, false, "")
					return
				}
			}
		}
		if h.serveEmbeddedLib(w, r, rel) {
			return
		}
		http.Error(w, "404 not found", http.StatusNotFound)
		return

	case strings.HasPrefix(p, "/vendor/"):
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		if h.cfg.LibDir == "" {
			http.Error(w, "404 codraw vendor dir not configured", http.StatusNotFound)
			return
		}
		vendorRoot := filepath.Join(h.cfg.LibDir, "codraw", "vendor")
		rel := strings.TrimPrefix(p, "/vendor/")
		// Excalidraw's bundled codraw-bundle.js resolves dynamic locale chunks
		// relative to /vendor/ (e.g. /vendor/locales/en-*.js), while the vendored
		// locale files live under excalidraw-0.18.1/locales/.
		if strings.HasPrefix(rel, "locales/") {
			if _, err := os.Stat(filepath.Join(vendorRoot, filepath.FromSlash(rel))); os.IsNotExist(err) {
				vendorRoot = filepath.Join(vendorRoot, "excalidraw-0.18.1")
			}
		}
		h.serveStaticFile(w, r, vendorRoot, rel, false, "")
		return

	case strings.HasPrefix(p, "/api/v1/"):
		h.handleAPI(w, r)
		return

	case strings.HasPrefix(p, "/d/"):
		h.handleDoc(w, r)
		return

	default:
		h.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "not found"})
	}
}

func (h *Host) handleAPI(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path

	switch {
	case p == "/api/v1/mounts":
		switch r.Method {
		case http.MethodGet:
			mounts := h.List()
			h.writeJSON(w, http.StatusOK, map[string]any{
				"ok":     true,
				"count":  len(mounts),
				"mounts": mounts,
			})
		case http.MethodPost:
			var req MountOptions
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				h.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
				return
			}
			m, err := h.Mount(req)
			if err != nil {
				h.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			h.writeJSON(w, http.StatusOK, map[string]any{
				"ok":    true,
				"mount": m,
			})
		default:
			h.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		}
		return

	case strings.HasPrefix(p, "/api/v1/mounts/"):
		slug := strings.TrimPrefix(p, "/api/v1/mounts/")
		slug = strings.Trim(slug, "/")
		if slug == "" || strings.Contains(slug, "/") {
			h.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid slug"})
			return
		}
		switch r.Method {
		case http.MethodGet:
			m, ok := h.Get(slug)
			if !ok {
				h.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "mount not found"})
				return
			}
			h.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "mount": m})
		case http.MethodDelete:
			if err := h.Unmount(slug); err != nil {
				if errors.Is(err, ErrMountNotFound) {
					h.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": err.Error()})
					return
				}
				h.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			h.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "unmounted": slug})
		default:
			h.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		}
		return

	case strings.HasPrefix(p, "/api/v1/status/"):
		if r.Method != http.MethodGet {
			h.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		slug := strings.Trim(strings.TrimPrefix(p, "/api/v1/status/"), "/")
		st, err := h.Status(slug)
		if err != nil {
			if errors.Is(err, ErrMountNotFound) {
				h.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			h.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		h.writeJSON(w, http.StatusOK, st)
		return

	case strings.HasPrefix(p, "/api/v1/inbox/"):
		if r.Method != http.MethodGet {
			h.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		slug := strings.Trim(strings.TrimPrefix(p, "/api/v1/inbox/"), "/")
		entries, err := h.ReadInbox(slug)
		if err != nil {
			if errors.Is(err, ErrMountNotFound) {
				h.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			h.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		h.writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"slug":    slug,
			"count":   len(entries),
			"entries": entries,
		})
		return

	case p == "/api/v1/events":
		h.handleAllEvents(w, r)
		return

	case strings.HasPrefix(p, "/api/v1/events/"):
		if r.Method != http.MethodPost {
			h.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		slug := strings.Trim(strings.TrimPrefix(p, "/api/v1/events/"), "/")
		if _, ok := h.Get(slug); !ok {
			h.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "mount not found"})
			return
		}
		var body struct {
			Event string `json:"event"`
			Data  any    `json:"data"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			h.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		if body.Event == "" {
			body.Event = "reload"
		}
		delivered := h.PublishEvent(slug, body.Event, body.Data)
		h.writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"slug":      slug,
			"event":     body.Event,
			"delivered": delivered,
		})
		return

	default:
		h.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "unknown api endpoint"})
	}
}

func (h *Host) handleDoc(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/d/")
	if trimmed == "" {
		h.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "slug required"})
		return
	}
	slash := strings.IndexByte(trimmed, '/')
	if slash < 0 {
		// Redirect /d/<slug> -> /d/<slug>/ so relative links resolve inside the mount.
		if _, ok := h.Get(trimmed); !ok {
			h.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "mount not found"})
			return
		}
		http.Redirect(w, r, h.basePrefix+"/d/"+trimmed+"/", http.StatusMovedPermanently)
		return
	}

	slug := trimmed[:slash]
	rest := trimmed[slash:]

	m, ok := h.Get(slug)
	if !ok {
		h.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "mount not found"})
		return
	}

	// Board routes: /d/<slug>/board/<boardID>/...
	if strings.HasPrefix(rest, "/board/") {
		h.handleBoard(w, r, m, rest)
		return
	}

	switch {
	case rest == "/events":
		h.handleEvents(w, r, slug)
		return

	case rest == "/info":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		h.writeJSON(w, http.StatusOK, map[string]any{
			"slug":              m.Slug,
			"artifact_dir":      m.Dir,
			"state_dir":         m.StateDir,
			"feedback_dir":      filepath.Join(m.StateDir, "feedback"),
			"lib_dir":           h.cfg.LibDir,
			"pages":             m.Pages,
			"note":              m.Note,
			"read_only_overlay": m.ReadOnlyOverlay,
			"unread_count":      m.UnreadCount,
			"url":               m.URL,
		})
		return

	case rest == "/ping":
		if r.Method != http.MethodPost {
			h.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if payload == nil {
			payload = map[string]any{}
		}
		now := time.Now().UTC()
		payload["slug"] = slug
		payload["ts"] = now.Unix()
		h.touchMount(slug)
		h.PublishEvent(slug, "presence", payload)
		h.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "slug": slug, "ts": now.Unix()})
		return

	case rest == "/feedback":
		if r.Method != http.MethodPost {
			h.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		var data map[string]any
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
			h.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		now := time.Now()
		data["received_at"] = float64(now.UnixNano()) / 1e9
		data["received_iso"] = now.Format("2006-01-02T15:04:05")
		line, _ := json.Marshal(data)

		fbDir := filepath.Join(m.StateDir, "feedback")
		if err := os.MkdirAll(fbDir, 0o755); err != nil {
			h.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "write failed"})
			return
		}
		inbox := filepath.Join(fbDir, "inbox.jsonl")
		f, err := os.OpenFile(inbox, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			h.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "write failed"})
			return
		}
		_, werr1 := f.Write(line)
		_, werr2 := f.Write([]byte("\n"))
		cerr := f.Close()
		if werr1 != nil || werr2 != nil || cerr != nil {
			h.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "write failed"})
			return
		}
		h.touchMount(slug)
		h.PublishEvent(slug, "feedback", data)
		if cb := h.OnFeedback; cb != nil {
			cb(slug, append([]byte(nil), line...))
		}
		h.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return

	case rest == "/mark-seen":
		if r.Method != http.MethodPost {
			h.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		var data any
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
			data = map[string]any{}
		}
		body, _ := json.MarshalIndent(data, "", "  ")
		_ = os.WriteFile(filepath.Join(m.StateDir, "feedback", "lastseen.json"), body, 0o644)
		h.touchMount(slug)
		h.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return

	case rest == "/feedback/history.json":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		body := readMountHistory(m)
		h.commonHeaders(w)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(body)))
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(body)
		}
		return

	case rest == "/feedback/watcher.json":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		h.writeJSON(w, http.StatusOK, map[string]any{
			"status":        "serving",
			"ts":            time.Now().Unix(),
			"pid":           os.Getpid(),
			"note":          m.Note,
			"stale_after_s": WatcherStaleSeconds,
		})
		return

	default:
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		rel := strings.TrimPrefix(rest, "/")
		h.serveStaticFile(w, r, m.Dir, rel, true, slug)
	}
}

func readMountHistory(m *Mount) []byte {
	stateHist := filepath.Join(m.StateDir, "feedback", "history.json")
	if b, err := os.ReadFile(stateHist); err == nil {
		trimmed := strings.TrimSpace(string(b))
		if trimmed != "" && trimmed != "[]" {
			return b
		}
	}
	if m.ReadOnlyOverlay && m.Dir != m.StateDir {
		dirHist := filepath.Join(m.Dir, "feedback", "history.json")
		if b, err := os.ReadFile(dirHist); err == nil && strings.TrimSpace(string(b)) != "" {
			return b
		}
	}
	return []byte("[]")
}

func (h *Host) serveStaticFile(w http.ResponseWriter, r *http.Request, rootDir, rel string, allowInject bool, slug string) {
	base, err := filepath.Abs(rootDir)
	if err != nil {
		http.Error(w, "404 not found", http.StatusNotFound)
		return
	}
	target := filepath.Join(base, filepath.Clean("/"+rel))
	if target != base && !strings.HasPrefix(target, base+string(os.PathSeparator)) {
		http.Error(w, "403 forbidden", http.StatusForbidden)
		return
	}
	info, err := os.Stat(target)
	if err != nil {
		http.Error(w, "404 not found", http.StatusNotFound)
		return
	}
	if info.IsDir() {
		target = filepath.Join(target, "index.html")
		info, err = os.Stat(target)
		if err != nil || info.IsDir() {
			http.Error(w, "404 not found", http.StatusNotFound)
			return
		}
	}
	body, err := os.ReadFile(target)
	if err != nil {
		http.Error(w, "404 not found", http.StatusNotFound)
		return
	}

	if allowInject && strings.EqualFold(filepath.Ext(target), ".html") {
		body = injectHTML(body, h.basePrefix, slug)
	}

	ct := mime.TypeByExtension(filepath.Ext(target))
	if ct == "" {
		ct = "application/octet-stream"
	}
	ct = withCharset(ct)
	h.commonHeaders(w)
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Last-Modified", info.ModTime().UTC().Format(http.TimeFormat))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(body)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}
