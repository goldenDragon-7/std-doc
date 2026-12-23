package stddocserve

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Handler returns the http.Handler serving the Hub Dashboard, shared /lib assets,
// JSON Control API (/api/v1/...), health check (/health), and all path-scoped
// mounted document routes (/d/<slug>/...).
func (h *Host) Handler() http.Handler {
	base := http.HandlerFunc(h.serveHTTP)
	if h.cfg.DisableSandbox {
		return base
	}
	return WithSecurity(base, SecurityConfig{
		BindAll:        h.cfg.BindAll,
		LoopbackPortFn: h.effectiveLoopbackPort,
		Secret:         h.sandboxSecret,
		Classify:       classifyHostRequest,
	})
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch:
		return true
	default:
		return false
	}
}

func isMaxBytesError(err error) bool {
	var maxErr *http.MaxBytesError
	return errors.As(err, &maxErr)
}

func isValidSSEEventName(name string) bool {
	if name == "" {
		return true
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return true
}

func (h *Host) isAllowedOrigin(origin string, r *http.Request) bool {
	if r == nil {
		return false
	}
	effPort := h.effectiveLoopbackPort()
	if effPort == "" {
		if addr, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok && addr != nil && addr.Port > 0 {
			if addr.IP == nil || addr.IP.IsLoopback() {
				effPort = strconv.Itoa(addr.Port)
			}
		}
	}
	return isAllowedOriginForRequest(origin, r.Host, h.cfg.BindAll, effPort)
}

func (h *Host) applyCORS(w http.ResponseWriter, r *http.Request) {
	if r == nil {
		return
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return
	}
	if h.isAllowedOrigin(origin, r) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Vary", "Origin")
	}
}

func computeETag(body []byte) string {
	sum := sha256.Sum256(body)
	return fmt.Sprintf(`"%x"`, sum[:8])
}

func (h *Host) commonHeaders(w http.ResponseWriter, r *http.Request) {
	hdr := w.Header()
	hdr.Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
	hdr.Set("Pragma", "no-cache")
	hdr.Set("Expires", "0")
	SetBaseSecurityHeaders(hdr)
	h.applyCORS(w, r)
}

func (h *Host) writeJSON(w http.ResponseWriter, r *http.Request, status int, payload any) {
	body, _ := json.Marshal(payload)
	body = append(body, '\n')
	h.commonHeaders(w, r)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(body)))
	w.WriteHeader(status)
	if r == nil || r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}

func (h *Host) serveHTTP(w http.ResponseWriter, r *http.Request) {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if r.Method == http.MethodOptions {
		if h.cfg.DisableSandbox && origin != "" && !h.isAllowedOrigin(origin, r) {
			h.writeJSON(w, r, http.StatusForbidden, map[string]any{"ok": false, "error": "cross-origin write forbidden"})
			return
		}
		h.commonHeaders(w, r)
		w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-StdDoc-Token")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if h.cfg.DisableSandbox && origin != "" && !h.isAllowedOrigin(origin, r) && isMutatingMethod(r.Method) {
		h.writeJSON(w, r, http.StatusForbidden, map[string]any{"ok": false, "error": "cross-origin write forbidden"})
		return
	}

	p := r.URL.Path
	switch {
	case p == "" || p == "/":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.writeJSON(w, r, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		body := renderHubHTML(h.List(), h.basePrefix)
		h.commonHeaders(w, r)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(body)))
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(body)
		}
		return

	case p == "/favicon.ico":
		SetBaseSecurityHeaders(w.Header())
		w.WriteHeader(http.StatusNoContent)
		return

	case p == "/health":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.writeJSON(w, r, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		libSource := "embedded"
		if h.cfg.LibDir != "" {
			libSource = "disk"
		}
		h.writeJSON(w, r, http.StatusOK, map[string]any{
			"status":      "ok",
			"service":     "stddoc-host",
			"mounts":      len(h.List()),
			"base_prefix": h.basePrefix,
			"lib_source":  libSource,
		})
		return

	case strings.HasPrefix(p, "/lib/"):
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.writeJSON(w, r, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		rel := strings.TrimPrefix(p, "/lib/")
		if h.cfg.LibDir != "" {
			cleaned := filepath.Clean("/" + strings.ReplaceAll(rel, "\\", "/"))
			cleaned = strings.TrimPrefix(cleaned, string(filepath.Separator))
			if cleaned != "" && cleaned != "." && !strings.HasPrefix(cleaned, "..") {
				if fi, err := os.Stat(filepath.Join(h.cfg.LibDir, cleaned)); err == nil && !fi.IsDir() {
					h.serveStaticFile(w, r, h.cfg.LibDir, rel, false, "", true)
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
			h.writeJSON(w, r, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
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
		h.serveStaticFile(w, r, vendorRoot, rel, false, "", true)
		return

	case strings.HasPrefix(p, "/api/v1/"):
		h.handleAPI(w, r)
		return

	case strings.HasPrefix(p, "/d/"):
		h.handleDoc(w, r)
		return

	default:
		h.writeJSON(w, r, http.StatusNotFound, map[string]any{"ok": false, "error": "not found"})
	}
}

func (h *Host) handleAPI(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path

	switch {
	case p == "/api/v1/mounts":
		switch r.Method {
		case http.MethodGet:
			mounts := h.List()
			h.writeJSON(w, r, http.StatusOK, map[string]any{
				"ok":     true,
				"count":  len(mounts),
				"mounts": mounts,
			})
		case http.MethodPost:
			r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
			var req MountOptions
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				if isMaxBytesError(err) {
					h.writeJSON(w, r, http.StatusRequestEntityTooLarge, map[string]any{"ok": false, "error": "request body too large"})
					return
				}
				h.writeJSON(w, r, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
				return
			}
			m, err := h.Mount(req)
			if err != nil {
				h.writeJSON(w, r, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			h.writeJSON(w, r, http.StatusOK, map[string]any{
				"ok":    true,
				"mount": m,
			})
		default:
			h.writeJSON(w, r, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		}
		return

	case strings.HasPrefix(p, "/api/v1/mounts/"):
		slug := strings.TrimPrefix(p, "/api/v1/mounts/")
		slug = strings.Trim(slug, "/")
		if slug == "" || strings.Contains(slug, "/") {
			h.writeJSON(w, r, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid slug"})
			return
		}
		switch r.Method {
		case http.MethodGet:
			m, ok := h.Get(slug)
			if !ok {
				h.writeJSON(w, r, http.StatusNotFound, map[string]any{"ok": false, "error": "mount not found"})
				return
			}
			h.writeJSON(w, r, http.StatusOK, map[string]any{"ok": true, "mount": m})
		case http.MethodDelete:
			if err := h.Unmount(slug); err != nil {
				if errors.Is(err, ErrMountNotFound) {
					h.writeJSON(w, r, http.StatusNotFound, map[string]any{"ok": false, "error": err.Error()})
					return
				}
				h.writeJSON(w, r, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			h.writeJSON(w, r, http.StatusOK, map[string]any{"ok": true, "unmounted": slug})
		default:
			h.writeJSON(w, r, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		}
		return

	case strings.HasPrefix(p, "/api/v1/status/"):
		if r.Method != http.MethodGet {
			h.writeJSON(w, r, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		slug := strings.Trim(strings.TrimPrefix(p, "/api/v1/status/"), "/")
		if slug == "" || strings.Contains(slug, "/") {
			h.writeJSON(w, r, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid slug"})
			return
		}
		st, err := h.Status(slug)
		if err != nil {
			if errors.Is(err, ErrMountNotFound) {
				h.writeJSON(w, r, http.StatusNotFound, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			h.writeJSON(w, r, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		h.writeJSON(w, r, http.StatusOK, st)
		return

	case strings.HasPrefix(p, "/api/v1/inbox/"):
		if r.Method != http.MethodGet {
			h.writeJSON(w, r, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		slug := strings.Trim(strings.TrimPrefix(p, "/api/v1/inbox/"), "/")
		if slug == "" || strings.Contains(slug, "/") {
			h.writeJSON(w, r, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid slug"})
			return
		}
		entries, err := h.ReadInbox(slug)
		if err != nil {
			if errors.Is(err, ErrMountNotFound) {
				h.writeJSON(w, r, http.StatusNotFound, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			h.writeJSON(w, r, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		h.writeJSON(w, r, http.StatusOK, map[string]any{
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
			h.writeJSON(w, r, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		slug := strings.Trim(strings.TrimPrefix(p, "/api/v1/events/"), "/")
		if slug == "" || strings.Contains(slug, "/") {
			h.writeJSON(w, r, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid slug"})
			return
		}
		if _, ok := h.Get(slug); !ok {
			h.writeJSON(w, r, http.StatusNotFound, map[string]any{"ok": false, "error": "mount not found"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
		var body struct {
			Event string `json:"event"`
			Data  any    `json:"data"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			if isMaxBytesError(err) {
				h.writeJSON(w, r, http.StatusRequestEntityTooLarge, map[string]any{"ok": false, "error": "request body too large"})
				return
			}
			h.writeJSON(w, r, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		if !isValidSSEEventName(body.Event) {
			h.writeJSON(w, r, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid event name"})
			return
		}
		if body.Event == "" {
			body.Event = "reload"
		}
		delivered := h.PublishEvent(slug, body.Event, body.Data)
		h.writeJSON(w, r, http.StatusOK, map[string]any{
			"ok":        true,
			"slug":      slug,
			"event":     body.Event,
			"delivered": delivered,
		})
		return

	default:
		h.writeJSON(w, r, http.StatusNotFound, map[string]any{"ok": false, "error": "unknown api endpoint"})
	}
}

func (h *Host) handleDoc(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/d/")
	if trimmed == "" {
		h.writeJSON(w, r, http.StatusNotFound, map[string]any{"ok": false, "error": "slug required"})
		return
	}
	slash := strings.IndexByte(trimmed, '/')
	if slash < 0 {
		// Redirect /d/<slug> -> /d/<slug>/ so relative links resolve inside the mount.
		if _, ok := h.Get(trimmed); !ok {
			h.writeJSON(w, r, http.StatusNotFound, map[string]any{"ok": false, "error": "mount not found"})
			return
		}
		http.Redirect(w, r, h.basePrefix+"/d/"+trimmed+"/", http.StatusMovedPermanently)
		return
	}

	slug := trimmed[:slash]
	rest := trimmed[slash:]

	m, ok := h.Get(slug)
	if !ok {
		h.writeJSON(w, r, http.StatusNotFound, map[string]any{"ok": false, "error": "mount not found"})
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
			h.writeJSON(w, r, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		h.writeJSON(w, r, http.StatusOK, map[string]any{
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
			h.writeJSON(w, r, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil && isMaxBytesError(err) {
			h.writeJSON(w, r, http.StatusRequestEntityTooLarge, map[string]any{"ok": false, "error": "request body too large"})
			return
		}
		if payload == nil {
			payload = map[string]any{}
		}
		now := time.Now().UTC()
		payload["slug"] = slug
		payload["ts"] = now.Unix()
		h.touchMount(slug)
		h.PublishEvent(slug, "ping", payload)
		h.writeJSON(w, r, http.StatusOK, map[string]any{"ok": true, "slug": slug, "ts": now.Unix()})
		return

	case rest == "/feedback":
		if r.Method != http.MethodPost {
			h.writeJSON(w, r, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
		var data map[string]any
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
			if isMaxBytesError(err) {
				h.writeJSON(w, r, http.StatusRequestEntityTooLarge, map[string]any{"ok": false, "error": "request body too large"})
				return
			}
			h.writeJSON(w, r, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid JSON object"})
			return
		}
		if data == nil {
			h.writeJSON(w, r, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid JSON object"})
			return
		}
		now := time.Now()
		data["received_at"] = float64(now.UnixNano()) / 1e9
		data["received_iso"] = now.Format("2006-01-02T15:04:05")
		line, _ := json.Marshal(data)

		fbDir := filepath.Join(m.StateDir, "feedback")
		if err := os.MkdirAll(fbDir, 0o755); err != nil {
			h.writeJSON(w, r, http.StatusInternalServerError, map[string]any{"ok": false, "error": "write failed"})
			return
		}
		inbox := filepath.Join(fbDir, "inbox.jsonl")
		payloadLine := append(append([]byte(nil), line...), '\n')
		h.inboxMu.Lock()
		f, err := os.OpenFile(inbox, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		var werr, cerr error
		if err == nil {
			_, werr = f.Write(payloadLine)
			cerr = f.Close()
		}
		h.inboxMu.Unlock()
		if err != nil || werr != nil || cerr != nil {
			h.writeJSON(w, r, http.StatusInternalServerError, map[string]any{"ok": false, "error": "write failed"})
			return
		}
		h.touchMount(slug)
		h.PublishEvent(slug, "feedback", data)
		if cb := h.OnFeedback; cb != nil {
			cb(slug, append([]byte(nil), line...))
		}
		h.writeJSON(w, r, http.StatusOK, map[string]any{"ok": true})
		return

	case rest == "/mark-seen":
		if r.Method != http.MethodPost {
			h.writeJSON(w, r, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
		var data map[string]any
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
			if isMaxBytesError(err) {
				h.writeJSON(w, r, http.StatusRequestEntityTooLarge, map[string]any{"ok": false, "error": "request body too large"})
				return
			}
			if !errors.Is(err, io.EOF) {
				h.writeJSON(w, r, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid JSON object"})
				return
			}
			data = map[string]any{}
		}
		if data == nil {
			h.writeJSON(w, r, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid JSON object"})
			return
		}
		body, err := json.MarshalIndent(data, "", "  ")
		if err != nil {
			h.writeJSON(w, r, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		fbDir := filepath.Join(m.StateDir, "feedback")
		if err := os.MkdirAll(fbDir, 0o755); err != nil {
			h.writeJSON(w, r, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if err := writeFileAtomic(filepath.Join(fbDir, "lastseen.json"), body, 0o644); err != nil {
			h.writeJSON(w, r, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		h.touchMount(slug)
		h.writeJSON(w, r, http.StatusOK, map[string]any{"ok": true})
		return

	case rest == "/feedback/history.json":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.writeJSON(w, r, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		body := readMountHistory(m)
		h.commonHeaders(w, r)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(body)))
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(body)
		}
		return

	case rest == "/feedback/watcher.json":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.writeJSON(w, r, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		if body, ok := readMountWatcher(m); ok {
			h.commonHeaders(w, r)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(body)))
			w.WriteHeader(http.StatusOK)
			if r.Method != http.MethodHead {
				_, _ = w.Write(body)
			}
			return
		}
		h.writeJSON(w, r, http.StatusOK, map[string]any{
			"status":        "idle",
			"watching":      false,
			"ts":            0,
			"note":          m.Note,
			"stale_after_s": WatcherStaleSeconds,
		})
		return

	default:
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.writeJSON(w, r, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		rel := strings.TrimPrefix(rest, "/")
		h.serveStaticFile(w, r, m.Dir, rel, true, slug, m.Recursive)
	}
}

func parseHistoryBatches(path string) []map[string]any {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var arr []map[string]any
	if err := json.Unmarshal(b, &arr); err == nil {
		out := make([]map[string]any, 0, len(arr))
		for _, item := range arr {
			if item != nil {
				out = append(out, item)
			}
		}
		return out
	}
	var one map[string]any
	if err := json.Unmarshal(b, &one); err == nil && one != nil {
		return []map[string]any{one}
	}
	return nil
}

func readMountHistory(m *Mount) []byte {
	paths := []string{filepath.Join(m.StateDir, "feedback", "history.json")}
	if m.ReadOnlyOverlay && m.Dir != m.StateDir {
		paths = append(paths, filepath.Join(m.Dir, "feedback", "history.json"))
	}
	merged := []map[string]any{}
	seen := map[string]bool{}
	for _, p := range paths {
		for _, batch := range parseHistoryBatches(p) {
			if id, ok := batch["batch_id"].(string); ok && id != "" {
				if seen[id] {
					continue
				}
				seen[id] = true
			}
			merged = append(merged, batch)
		}
	}
	out, err := json.Marshal(merged)
	if err != nil {
		return []byte("[]")
	}
	return out
}

func readMountWatcher(m *Mount) ([]byte, bool) {
	paths := []string{filepath.Join(m.StateDir, "feedback", "watcher.json")}
	if m.ReadOnlyOverlay && m.Dir != m.StateDir {
		paths = append(paths, filepath.Join(m.Dir, "feedback", "watcher.json"))
	}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var parsed map[string]any
		if json.Unmarshal(b, &parsed) == nil && parsed != nil {
			return b, true
		}
	}
	return nil, false
}

func (h *Host) serveStaticFile(w http.ResponseWriter, r *http.Request, rootDir, rel string, allowInject bool, slug string, recursive bool) {
	base, err := filepath.Abs(rootDir)
	if err != nil {
		http.Error(w, "404 not found", http.StatusNotFound)
		return
	}
	cleanedRel := strings.TrimPrefix(filepath.ToSlash(filepath.Clean("/"+rel)), "/")
	if !recursive && strings.Contains(cleanedRel, "/") {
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
	realRoot, err := filepath.EvalSymlinks(base)
	if err != nil {
		http.Error(w, "404 not found", http.StatusNotFound)
		return
	}
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		http.Error(w, "404 not found", http.StatusNotFound)
		return
	}
	if realTarget != realRoot && !strings.HasPrefix(realTarget, realRoot+string(filepath.Separator)) {
		http.Error(w, "403 forbidden", http.StatusForbidden)
		return
	}
	if info.IsDir() {
		if !recursive && cleanedRel != "" && cleanedRel != "." {
			http.Error(w, "404 not found", http.StatusNotFound)
			return
		}
		target = filepath.Join(target, "index.html")
		info, err = os.Stat(target)
		if err != nil || info.IsDir() {
			http.Error(w, "404 not found", http.StatusNotFound)
			return
		}
		realTarget, err = filepath.EvalSymlinks(target)
		if err != nil {
			http.Error(w, "404 not found", http.StatusNotFound)
			return
		}
		if realTarget != realRoot && !strings.HasPrefix(realTarget, realRoot+string(filepath.Separator)) {
			http.Error(w, "403 forbidden", http.StatusForbidden)
			return
		}
	}
	body, err := os.ReadFile(realTarget)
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
	if !h.cfg.DisableSandbox && slug != "" && isHTMLContentType(ct) {
		body = InjectSandboxBridgeHTML(body, h.basePrefix, slug, h.SlugToken(slug), false)
	}
	h.commonHeaders(w, r)
	if !h.cfg.DisableSandbox && IsSandboxDocContentType(ct) {
		SetSandboxHeaders(w.Header())
	} else {
		SetBaseSecurityHeaders(w.Header())
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Last-Modified", info.ModTime().UTC().Format(http.TimeFormat))
	w.Header().Set("ETag", computeETag(body))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(body)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}
