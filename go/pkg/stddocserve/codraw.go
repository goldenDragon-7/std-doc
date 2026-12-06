package stddocserve

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (h *Host) boardDir(m *Mount) string {
	if m.ReadOnlyOverlay {
		return filepath.Join(m.StateDir, "codraw")
	}
	return filepath.Join(m.StateDir, "feedback")
}

func sanitizeBoardID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "default"
	}
	var out strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			out.WriteRune(r)
		}
	}
	if out.Len() == 0 {
		return "default"
	}
	return out.String()
}

func (h *Host) boardScenePath(m *Mount, boardID string) string {
	return filepath.Join(h.boardDir(m), sanitizeBoardID(boardID)+".json")
}

func (h *Host) boardFeedbackPath(m *Mount, boardID string) string {
	return filepath.Join(h.boardDir(m), sanitizeBoardID(boardID)+"-feedback.jsonl")
}

func seedBoardSceneLocked(scenePath string, m *Mount, boardID string) error {
	if _, err := os.Stat(scenePath); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(scenePath), 0o755); err != nil {
		return err
	}
	if m != nil && m.Dir != "" {
		safeID := sanitizeBoardID(boardID)
		candidates := []string{
			filepath.Join(m.Dir, "feedback", "canvas-"+safeID+"-scene.json"),
			filepath.Join(m.Dir, "codraw", safeID+".json"),
			filepath.Join(m.Dir, "feedback", safeID+".json"),
		}
		for _, cand := range candidates {
			raw, err := os.ReadFile(cand)
			if err != nil {
				continue
			}
			var parsed map[string]any
			if err := json.Unmarshal(raw, &parsed); err != nil || parsed == nil {
				continue
			}
			tmp := fmt.Sprintf("%s.seed.tmp.%d", scenePath, time.Now().UnixNano())
			if err := os.WriteFile(tmp, raw, 0o644); err != nil {
				return err
			}
			return os.Rename(tmp, scenePath)
		}
	}
	empty := map[string]any{
		"type":     "excalidraw",
		"version":  2,
		"source":   "codraw-studio",
		"elements": []any{},
		"files":    map[string]any{},
		"appState": map[string]any{"theme": "dark", "viewBackgroundColor": "#ffffff"},
		"_rev":     0,
		"_author":  "agent",
	}
	b, err := json.MarshalIndent(empty, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(scenePath, b, 0o644)
}

func readBoardScene(path string) (map[string]any, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func toIntLoose(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return int(i)
		}
	}
	return 0
}

// handleBoard serves /d/<slug>/board/<boardID>/... routes with isolated
// per-document, per-board scene storage under <StateDir>/codraw/<boardID>.json.
func (h *Host) handleBoard(w http.ResponseWriter, r *http.Request, m *Mount, rest string) {
	trimmed := strings.TrimPrefix(rest, "/board/")
	if trimmed == "" || trimmed == rest {
		h.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "board id required"})
		return
	}
	slash := strings.IndexByte(trimmed, '/')
	if slash < 0 {
		// Redirect /d/<slug>/board/<id> -> /d/<slug>/board/<id>/ so relative ./scene works.
		target := h.basePrefix + "/d/" + m.Slug + "/board/" + trimmed + "/"
		http.Redirect(w, r, target, http.StatusMovedPermanently)
		return
	}
	boardID := sanitizeBoardID(trimmed[:slash])
	boardRest := trimmed[slash:]

	scenePath := h.boardScenePath(m, boardID)
	feedbackPath := h.boardFeedbackPath(m, boardID)

	h.boardMu.Lock()
	seedErr := seedBoardSceneLocked(scenePath, m, boardID)
	h.boardMu.Unlock()
	if seedErr != nil {
		h.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": seedErr.Error()})
		return
	}

	switch {
	case r.Method == http.MethodGet && (boardRest == "/scene" || strings.HasPrefix(boardRest, "/scene?")):
		h.boardMu.Lock()
		scene, err := readBoardScene(scenePath)
		h.boardMu.Unlock()
		if err != nil {
			h.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		h.writeJSON(w, http.StatusOK, scene)
		return

	case (r.Method == http.MethodPut || r.Method == http.MethodPost) && (boardRest == "/scene" || strings.HasPrefix(boardRest, "/scene?")):
		var incoming map[string]any
		if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
			h.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		if incoming == nil {
			incoming = map[string]any{}
		}
		h.boardMu.Lock()
		rev := 1
		if cur, err := readBoardScene(scenePath); err == nil {
			rev = toIntLoose(cur["_rev"]) + 1
		}
		incoming["_rev"] = rev
		if _, ok := incoming["_author"]; !ok {
			incoming["_author"] = "human"
		}
		b, err := json.MarshalIndent(incoming, "", "  ")
		if err == nil {
			tmp := fmt.Sprintf("%s.tmp.%d", scenePath, time.Now().UnixNano())
			if werr := os.WriteFile(tmp, b, 0o644); werr == nil {
				err = os.Rename(tmp, scenePath)
			} else {
				err = werr
			}
		}
		h.boardMu.Unlock()
		if err != nil {
			h.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		h.touchMount(m.Slug)
		h.PublishEvent(m.Slug, "board", map[string]any{"board": boardID, "_rev": rev})
		h.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "_rev": rev, "board": boardID})
		return

	case r.Method == http.MethodPost && (boardRest == "/feedback" || strings.HasPrefix(boardRest, "/feedback?")):
		var msg map[string]any
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			msg = map[string]any{}
		}
		entry := map[string]any{
			"ts":    time.Now().Format("2006-01-02T15:04:05"),
			"text":  strings.TrimSpace(fmt.Sprint(msg["text"])),
			"ref":   msg["ref"],
			"rev":   msg["rev"],
			"board": boardID,
		}
		if b, err := json.Marshal(entry); err == nil {
			if f, ferr := os.OpenFile(feedbackPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); ferr == nil {
				_, _ = f.Write(append(b, '\n'))
				_ = f.Close()
			}
		}
		h.touchMount(m.Slug)
		h.PublishEvent(m.Slug, "feedback", entry)
		h.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "board": boardID})
		return

	case r.Method == http.MethodGet || r.Method == http.MethodHead:
		if h.cfg.LibDir == "" {
			http.Error(w, "404 codraw runtime unavailable", http.StatusNotFound)
			return
		}
		codrawRoot := filepath.Join(h.cfg.LibDir, "codraw")
		rel := strings.TrimPrefix(boardRest, "/")
		if rel == "" {
			rel = "index.html"
		}
		if rel == "index.html" && h.basePrefix != "" {
			raw, err := os.ReadFile(filepath.Join(codrawRoot, "index.html"))
			if err != nil {
				http.Error(w, "404 codraw index unavailable", http.StatusNotFound)
				return
			}
			body := []byte(strings.ReplaceAll(string(raw), `"/vendor/`, `"`+h.basePrefix+`/vendor/`))
			h.commonHeaders(w)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(body)))
			w.WriteHeader(http.StatusOK)
			if r.Method != http.MethodHead {
				_, _ = w.Write(body)
			}
			return
		}
		h.serveStaticFile(w, r, codrawRoot, rel, false, "")
		return

	default:
		h.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
	}
}
