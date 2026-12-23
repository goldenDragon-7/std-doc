package stddocserve

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestB2AndB5_OverlayHistoryMergeAndCorruptResilience(t *testing.T) {
	dir := makeDocDir(t, "hist-overlay", "<p>history</p>")
	dirFB := filepath.Join(dir, "feedback")
	if err := os.MkdirAll(dirFB, 0o755); err != nil {
		t.Fatal(err)
	}
	dirHist := `[{"batch_id":"b2","note":"from-dir-dup"},{"batch_id":"b3","note":"from-dir"}]`
	if err := os.WriteFile(filepath.Join(dirFB, "history.json"), []byte(dirHist), 0o644); err != nil {
		t.Fatal(err)
	}

	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	m, err := h.Mount(MountOptions{Dir: dir, Slug: "hist-overlay"})
	if err != nil {
		t.Fatal(err)
	}
	stateHist := `[{"batch_id":"b1","note":"from-state"},{"batch_id":"b2","note":"from-state-wins"}]`
	if err := os.WriteFile(filepath.Join(m.StateDir, "feedback", "history.json"), []byte(stateHist), 0o644); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	// B2: Merge StateDir + Dir, deduplicating by batch_id while preserving order.
	resp, err := http.Get(ts.URL + "/d/hist-overlay/feedback/history.json")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET history.json status=%d", resp.StatusCode)
	}
	var batches []map[string]any
	if err := json.Unmarshal(body, &batches); err != nil {
		t.Fatalf("GET history.json invalid JSON: %v\nbody=%s", err, string(body))
	}
	if len(batches) != 3 {
		t.Fatalf("want 3 merged unique batches, got %d: %s", len(batches), string(body))
	}
	if batches[0]["batch_id"] != "b1" || batches[1]["batch_id"] != "b2" || batches[2]["batch_id"] != "b3" {
		t.Fatalf("unexpected batch order/dedup: %v", batches)
	}
	if batches[1]["note"] != "from-state-wins" {
		t.Fatalf("expected StateDir batch b2 to win dedup, got %v", batches[1])
	}

	// B5 case 1: Corrupt StateDir history.json is ignored cleanly while Dir history survives.
	if err := os.WriteFile(filepath.Join(m.StateDir, "feedback", "history.json"), []byte("{corrupt-history-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	resp2, err := http.Get(ts.URL + "/d/hist-overlay/feedback/history.json")
	if err != nil {
		t.Fatal(err)
	}
	body2, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("GET history.json with corrupt state status=%d", resp2.StatusCode)
	}
	var batches2 []map[string]any
	if err := json.Unmarshal(body2, &batches2); err != nil {
		t.Fatalf("corrupt state leaked raw bytes: %v body=%q", err, string(body2))
	}
	if len(batches2) != 2 || batches2[0]["batch_id"] != "b2" || batches2[1]["batch_id"] != "b3" {
		t.Fatalf("expected fallback to valid Dir history, got %s", string(body2))
	}

	// B5 case 2: Both files corrupt -> returns clean "[]".
	if err := os.WriteFile(filepath.Join(dirFB, "history.json"), []byte("{corrupt-dir-too"), 0o644); err != nil {
		t.Fatal(err)
	}
	resp3, err := http.Get(ts.URL + "/d/hist-overlay/feedback/history.json")
	if err != nil {
		t.Fatal(err)
	}
	body3, _ := io.ReadAll(resp3.Body)
	resp3.Body.Close()
	if strings.TrimSpace(string(body3)) != "[]" {
		t.Fatalf("expected [] when all history files corrupt, got %q", string(body3))
	}
}

func TestB3_TruthfulWatcherJSON(t *testing.T) {
	dir := makeDocDir(t, "watch-doc", "<p>watcher</p>")
	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	m, err := h.Mount(MountOptions{Dir: dir, Slug: "watch-doc", Note: "my-note"})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	// 1. No watcher.json on disk -> must honestly report idle / watching:false / ts:0.
	resp, err := http.Get(ts.URL + "/d/watch-doc/feedback/watcher.json")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	var w map[string]any
	if err := json.Unmarshal(body, &w); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if w["status"] != "idle" || w["watching"] != false || w["ts"] != float64(0) || w["note"] != "my-note" || w["stale_after_s"] != float64(WatcherStaleSeconds) {
		t.Fatalf("expected truthful idle watcher response, got %s", string(body))
	}

	// 2. Corrupt watcher.json on disk -> still falls back to idle/ts:0.
	stateWatcher := filepath.Join(m.StateDir, "feedback", "watcher.json")
	if err := os.WriteFile(stateWatcher, []byte("{corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	respCorrupt, err := http.Get(ts.URL + "/d/watch-doc/feedback/watcher.json")
	if err != nil {
		t.Fatal(err)
	}
	corruptBody, _ := io.ReadAll(respCorrupt.Body)
	respCorrupt.Body.Close()
	if !strings.Contains(string(corruptBody), `"status":"idle"`) {
		t.Fatalf("corrupt watcher.json should fall back to idle, got %s", string(corruptBody))
	}

	// 3. Valid watcher.json in Mount.Dir (overlay fallback when StateDir invalid/absent).
	dirFB := filepath.Join(dir, "feedback")
	_ = os.MkdirAll(dirFB, 0o755)
	if err := os.WriteFile(filepath.Join(dirFB, "watcher.json"), []byte(`{"status":"serving","ts":1700000111,"pid":42}`), 0o644); err != nil {
		t.Fatal(err)
	}
	respDir, err := http.Get(ts.URL + "/d/watch-doc/feedback/watcher.json")
	if err != nil {
		t.Fatal(err)
	}
	dirBody, _ := io.ReadAll(respDir.Body)
	respDir.Body.Close()
	var wDir map[string]any
	if err := json.Unmarshal(dirBody, &wDir); err != nil {
		t.Fatal(err)
	}
	if wDir["status"] != "serving" || wDir["ts"] != float64(1700000111) {
		t.Fatalf("expected Dir watcher fallback preserved, got %s", string(dirBody))
	}

	// 4. Valid watcher.json in StateDir takes precedence and preserves real ts & status.
	if err := os.WriteFile(stateWatcher, []byte(`{"status":"watching","ts":1700000999,"pid":777}`), 0o644); err != nil {
		t.Fatal(err)
	}
	respState, err := http.Get(ts.URL + "/d/watch-doc/feedback/watcher.json")
	if err != nil {
		t.Fatal(err)
	}
	stateBody, _ := io.ReadAll(respState.Body)
	respState.Body.Close()
	var wState map[string]any
	if err := json.Unmarshal(stateBody, &wState); err != nil {
		t.Fatal(err)
	}
	if wState["status"] != "watching" || wState["ts"] != float64(1700000999) {
		t.Fatalf("expected StateDir watcher preserved, got %s", string(stateBody))
	}
}

func TestB4_PingEmitsPingNotPresence(t *testing.T) {
	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	dir := makeDocDir(t, "ping-doc", "<p>ping</p>")
	if _, err := h.Mount(MountOptions{Dir: dir, Slug: "ping-doc"}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/d/ping-doc/events", nil)
	sseResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer sseResp.Body.Close()

	br := bufio.NewReader(sseResp.Body)
	readEvent := func() (string, string) {
		t.Helper()
		var ev, data string
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				t.Fatalf("read SSE: %v", err)
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				if ev != "" || data != "" {
					return ev, data
				}
				continue
			}
			if strings.HasPrefix(line, "event:") {
				ev = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			} else if strings.HasPrefix(line, "data:") {
				data = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			}
		}
	}

	if ev0, _ := readEvent(); ev0 != "connected" {
		t.Fatalf("want connected, got %q", ev0)
	}

	postResp, err := http.Post(ts.URL+"/d/ping-doc/ping", "application/json", strings.NewReader(`{"tab":"t1"}`))
	if err != nil {
		t.Fatal(err)
	}
	postResp.Body.Close()
	if postResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /ping status=%d", postResp.StatusCode)
	}

	ev1, data1 := readEvent()
	if ev1 != "ping" {
		t.Fatalf("POST /ping emitted event %q (data=%s); MUST emit \"ping\", NEVER \"presence\"", ev1, data1)
	}
}

func TestB6_CorruptManifestQuarantineAndSlugValidation(t *testing.T) {
	stateRoot := t.TempDir()
	manifestPath := filepath.Join(stateRoot, "mounts.json")
	corruptBytes := []byte("{corrupt-manifest-json")
	if err := os.WriteFile(manifestPath, corruptBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// Corrupt manifest must not fail startup; must quarantine and initialize empty.
	h, err := NewHost(Config{StateRoot: stateRoot, LibDir: makeFakeLibDir(t)})
	if err != nil {
		t.Fatalf("NewHost with corrupt manifest failed: %v", err)
	}
	if len(h.List()) != 0 {
		t.Fatalf("expected 0 mounts after corrupt manifest recovery, got %d", len(h.List()))
	}
	if _, err := os.Stat(manifestPath); !os.IsNotExist(err) {
		t.Fatalf("expected original corrupt mounts.json to be renamed away")
	}
	matches, _ := filepath.Glob(filepath.Join(stateRoot, "mounts.json.corrupt-*"))
	if len(matches) != 1 {
		t.Fatalf("expected 1 quarantined mounts.json.corrupt-* file, got %v", matches)
	}
	gotCorrupt, _ := os.ReadFile(matches[0])
	if !bytes.Equal(gotCorrupt, corruptBytes) {
		t.Fatalf("quarantined file bytes mismatch: %q", string(gotCorrupt))
	}

	// Valid manifest with invalid/empty slugs alongside a valid slug.
	validDir := makeDocDir(t, "valid-doc", "<p>ok</p>")
	badDir := makeDocDir(t, "bad-doc", "<p>bad</p>")
	mf := manifestFile{
		SchemaVersion: 1,
		Mounts: []Mount{
			{Slug: "valid-doc", Dir: validDir, ReadOnlyOverlay: true},
			{Slug: "../escape", Dir: badDir, ReadOnlyOverlay: true},
			{Slug: "bad/slug", Dir: badDir, ReadOnlyOverlay: true},
			{Slug: "", Dir: badDir, ReadOnlyOverlay: true},
			{Slug: "NotSanitized", Dir: badDir, ReadOnlyOverlay: true},
			{Slug: "!!!", Dir: badDir, ReadOnlyOverlay: true},
		},
	}
	raw, _ := json.Marshal(mf)
	if err := os.WriteFile(manifestPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	h2, err := NewHost(Config{StateRoot: stateRoot, LibDir: makeFakeLibDir(t)})
	if err != nil {
		t.Fatalf("NewHost with mixed-slug manifest failed: %v", err)
	}
	list := h2.List()
	if len(list) != 1 || list[0].Slug != "valid-doc" {
		t.Fatalf("expected only valid-doc restored, got %+v", list)
	}
}

func TestB7_CORSAndCrossOriginMountProtection(t *testing.T) {
	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	dir := makeDocDir(t, "cors-doc", "<p>cors</p>")
	if _, err := h.Mount(MountOptions{Dir: dir, Slug: "cors-doc"}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h.Handler())
	defer ts.Close()
	tsURL, _ := url.Parse(ts.URL)
	tsPort := tsURL.Port()

	doReq := func(method, path, origin, hostHeader, body string) *http.Response {
		t.Helper()
		var rBody io.Reader
		if body != "" {
			rBody = strings.NewReader(body)
		}
		req, err := http.NewRequest(method, ts.URL+path, rBody)
		if err != nil {
			t.Fatal(err)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if hostHeader != "" {
			req.Host = hostHeader
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// 1. No Origin header -> no ACAO emitted, GET and POST succeed.
	rNoOrig := doReq(http.MethodGet, "/api/v1/mounts", "", "", "")
	rNoOrig.Body.Close()
	if acao := rNoOrig.Header.Get("Access-Control-Allow-Origin"); acao != "" {
		t.Fatalf("no-origin GET must not emit ACAO, got %q", acao)
	}

	// 2. Allowed same-port loopback origins echo exact origin + Vary: Origin (never "*").
	allowedCases := []struct {
		origin string
		host   string
	}{
		{"http://127.0.0.1:" + tsPort, ""},
		{"http://localhost:" + tsPort, ""},
		{"http://[::1]:" + tsPort, ""},
	}
	for _, tc := range allowedCases {
		resp := doReq(http.MethodGet, "/api/v1/mounts", tc.origin, tc.host, "")
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("allowed origin %q GET status=%d", tc.origin, resp.StatusCode)
		}
		if got := resp.Header.Get("Access-Control-Allow-Origin"); got != tc.origin {
			t.Fatalf("origin %q: ACAO=%q, want exact echo", tc.origin, got)
		}
		if gotVary := resp.Header.Get("Vary"); !strings.Contains(gotVary, "Origin") {
			t.Fatalf("origin %q: Vary=%q missing Origin", tc.origin, gotVary)
		}

		opt := doReq(http.MethodOptions, "/d/cors-doc/feedback", tc.origin, tc.host, "")
		opt.Body.Close()
		if opt.StatusCode != http.StatusNoContent {
			t.Fatalf("allowed origin %q OPTIONS status=%d, want 204", tc.origin, opt.StatusCode)
		}
		if got := opt.Header.Get("Access-Control-Allow-Origin"); got != tc.origin {
			t.Fatalf("OPTIONS origin %q: ACAO=%q", tc.origin, got)
		}
	}

	// Same-host tailnet origin succeeds when BindAll=true (non-loopback mode).
	hBindAll, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t), BindAll: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hBindAll.Mount(MountOptions{Dir: dir, Slug: "cors-doc"}); err != nil {
		t.Fatal(err)
	}
	tsBindAll := httptest.NewServer(hBindAll.Handler())
	defer tsBindAll.Close()
	baReq, _ := http.NewRequest(http.MethodGet, tsBindAll.URL+"/api/v1/mounts", nil)
	baReq.Host = "my-doc-host.ts.net:9906"
	baReq.Header.Set("Origin", "https://my-doc-host.ts.net:9906")
	baResp, err := http.DefaultClient.Do(baReq)
	if err != nil {
		t.Fatal(err)
	}
	baResp.Body.Close()
	if baResp.StatusCode != http.StatusOK || baResp.Header.Get("Access-Control-Allow-Origin") != "https://my-doc-host.ts.net:9906" {
		t.Fatalf("BindAll same-host GET status=%d ACAO=%q", baResp.StatusCode, baResp.Header.Get("Access-Control-Allow-Origin"))
	}

	// 3. SSE endpoints also must NOT emit "*" and must echo/omit per applyCORS.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	sseReqEvil, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/d/cors-doc/events", nil)
	sseReqEvil.Header.Set("Origin", "https://evil.example")
	sseEvilResp, err := http.DefaultClient.Do(sseReqEvil)
	if err != nil {
		t.Fatal(err)
	}
	sseEvilResp.Body.Close()
	if acao := sseEvilResp.Header.Get("Access-Control-Allow-Origin"); acao != "" {
		t.Fatalf("SSE evil origin must not emit ACAO, got %q", acao)
	}

	sseReqAll, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/events", nil)
	sseReqAll.Header.Set("Origin", "http://localhost:"+tsPort)
	sseAllResp, err := http.DefaultClient.Do(sseReqAll)
	if err != nil {
		t.Fatal(err)
	}
	sseAllResp.Body.Close()
	if acao := sseAllResp.Header.Get("Access-Control-Allow-Origin"); acao != "http://localhost:"+tsPort {
		t.Fatalf("SSE /api/v1/events allowed origin ACAO=%q", acao)
	}

	// 4. Disallowed origins (including cross-port loopback): no ACAO on GET, 403 on OPTIONS and all mutating methods.
	disallowed := []string{
		"https://evil.example",
		"http://evil.localhost.example",
		"http://127.0.0.1.evil.example",
		"http://localhost:5173",
		"https://127.0.0.1:" + tsPort,
		"null",
	}
	for _, badOrigin := range disallowed {
		g := doReq(http.MethodGet, "/api/v1/mounts", badOrigin, "", "")
		g.Body.Close()
		if acao := g.Header.Get("Access-Control-Allow-Origin"); acao != "" {
			t.Fatalf("disallowed origin %q GET emitted ACAO=%q", badOrigin, acao)
		}

		opt := doReq(http.MethodOptions, "/api/v1/mounts", badOrigin, "", "")
		opt.Body.Close()
		if opt.StatusCode != http.StatusForbidden {
			t.Fatalf("disallowed origin %q OPTIONS status=%d, want 403", badOrigin, opt.StatusCode)
		}
		if acao := opt.Header.Get("Access-Control-Allow-Origin"); acao != "" {
			t.Fatalf("disallowed origin %q OPTIONS emitted ACAO=%q", badOrigin, acao)
		}

		for _, mc := range []struct {
			method string
			path   string
			body   string
		}{
			{http.MethodPost, "/api/v1/mounts", `{"dir":"` + dir + `","slug":"pwn"}`},
			{http.MethodPost, "/d/cors-doc/feedback", `{"comments":[{"id":"x","comment":"evil"}]}`},
			{http.MethodPut, "/d/cors-doc/board/b1/scene", `{"elements":[]}`},
			{http.MethodDelete, "/api/v1/mounts/cors-doc", ""},
			{http.MethodPatch, "/api/v1/mounts/cors-doc", `{}`},
		} {
			resp := doReq(mc.method, mc.path, badOrigin, "", mc.body)
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("disallowed origin %q %s %s status=%d, want 403 (body=%s)", badOrigin, mc.method, mc.path, resp.StatusCode, string(b))
			}
			if acao := resp.Header.Get("Access-Control-Allow-Origin"); acao != "" {
				t.Fatalf("disallowed origin %q %s emitted ACAO=%q", badOrigin, mc.method, acao)
			}
			if !strings.Contains(string(b), "cross-origin write forbidden") {
				t.Fatalf("expected cross-origin write forbidden JSON, got %s", string(b))
			}
		}
	}

	// Verify mount and inbox were NOT mutated by disallowed cross-origin writes.
	if _, ok := h.Get("cors-doc"); !ok {
		t.Fatalf("cors-doc was unexpectedly unmounted")
	}
	if _, ok := h.Get("pwn"); ok {
		t.Fatalf("pwn mount was unexpectedly created")
	}
	if entries, _ := h.ReadInbox("cors-doc"); len(entries) != 0 {
		t.Fatalf("expected 0 inbox entries after rejected cross-origin POST, got %d", len(entries))
	}
}

func TestB8_SymlinkEscapeRefused(t *testing.T) {
	outside := t.TempDir()
	secretPath := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secretPath, []byte("TOP-SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	outsideSub := filepath.Join(outside, "sub")
	if err := os.MkdirAll(outsideSub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outsideSub, "index.html"), []byte("<html><body>outside-dir</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	docDir := makeDocDir(t, "sym-doc", "<p>safe</p>")
	if err := os.Symlink(secretPath, filepath.Join(docDir, "escape.txt")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if err := os.Symlink(outsideSub, filepath.Join(docDir, "escape-dir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(docDir, "index.html"), filepath.Join(docDir, "inside-link.html")); err != nil {
		t.Fatal(err)
	}

	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Mount(MountOptions{Dir: docDir, Slug: "sym-doc", Recursive: true}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	for _, esc := range []string{"/d/sym-doc/escape.txt", "/d/sym-doc/escape-dir/", "/d/sym-doc/escape-dir/index.html"} {
		resp, err := http.Get(ts.URL + esc)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("GET %s status=%d, want 403 Forbidden (body=%q)", esc, resp.StatusCode, string(b))
		}
		if strings.Contains(string(b), "TOP-SECRET") || strings.Contains(string(b), "outside-dir") {
			t.Fatalf("symlink escape leaked outside file content!")
		}
	}

	// Positive control: symlink staying inside mount root succeeds.
	okResp, err := http.Get(ts.URL + "/d/sym-doc/inside-link.html")
	if err != nil {
		t.Fatal(err)
	}
	okBody, _ := io.ReadAll(okResp.Body)
	okResp.Body.Close()
	if okResp.StatusCode != http.StatusOK || !strings.Contains(string(okBody), "safe") {
		t.Fatalf("in-root symlink failed: status=%d", okResp.StatusCode)
	}
}

func TestB9_RecursiveFalseEnforced(t *testing.T) {
	docDir := makeDocDir(t, "rec-doc", "<p>root</p>")
	subDir := filepath.Join(docDir, "sub")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "hidden.html"), []byte("<html><body>hidden</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "index.html"), []byte("<html><body>sub-index</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Mount(MountOptions{Dir: docDir, Slug: "flat-doc", Recursive: false}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Mount(MountOptions{Dir: docDir, Slug: "deep-doc", Recursive: true}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	// Recursive: false allows root, refuses subdirectory paths with 404.
	rRoot, err := http.Get(ts.URL + "/d/flat-doc/")
	if err != nil {
		t.Fatal(err)
	}
	rRoot.Body.Close()
	if rRoot.StatusCode != http.StatusOK {
		t.Fatalf("flat root status=%d, want 200", rRoot.StatusCode)
	}
	for _, blocked := range []string{"/d/flat-doc/sub/hidden.html", "/d/flat-doc/sub/", "/d/flat-doc/sub"} {
		resp, err := http.Get(ts.URL + blocked)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("GET %s with Recursive=false status=%d, want 404", blocked, resp.StatusCode)
		}
	}

	// Positive control: Recursive: true serves subdirectory files.
	for _, allowed := range []string{"/d/deep-doc/sub/hidden.html", "/d/deep-doc/sub/"} {
		resp, err := http.Get(ts.URL + allowed)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s with Recursive=true status=%d, want 200", allowed, resp.StatusCode)
		}
	}
}

func TestB29_ConcurrentFeedbackHammerAndCorruptInboxLines(t *testing.T) {
	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	dir := makeDocDir(t, "hammer-doc", "<p>hammer</p>")
	m, err := h.Mount(MountOptions{Dir: dir, Slug: "hammer-doc"})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	const workers = 20
	const perWorker = 10
	var wg sync.WaitGroup
	errs := make(chan error, workers*perWorker)

	for w := 0; w < workers; w++ {
		w := w
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < perWorker; j++ {
				id := fmt.Sprintf("w%d-c%d", w, j)
				payload := fmt.Sprintf(`{"page_url":"index.html","comments":[{"id":%q,"comment":"msg %s"}]}`, id, id)
				resp, err := http.Post(ts.URL+"/d/hammer-doc/feedback", "application/json", strings.NewReader(payload))
				if err != nil {
					errs <- err
					return
				}
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					errs <- fmt.Errorf("worker %d post %d status=%d", w, j, resp.StatusCode)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	entries, err := h.ReadInbox("hammer-doc")
	if err != nil {
		t.Fatalf("ReadInbox: %v", err)
	}
	if len(entries) != workers*perWorker {
		t.Fatalf("want %d inbox entries, got %d", workers*perWorker, len(entries))
	}

	// Verify zero torn lines in raw inbox.jsonl.
	inboxPath := filepath.Join(m.StateDir, "feedback", "inbox.jsonl")
	raw, err := os.ReadFile(inboxPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != workers*perWorker {
		t.Fatalf("want %d lines in inbox.jsonl, got %d", workers*perWorker, len(lines))
	}
	for i, ln := range lines {
		var obj map[string]any
		if err := json.Unmarshal([]byte(ln), &obj); err != nil {
			t.Fatalf("line %d corrupt: %v (%q)", i, err, ln)
		}
	}

	// Append a corrupt trailing line and verify ReadInbox, Status, and HTTP /api/v1/inbox stay resilient (200 OK).
	f, err := os.OpenFile(inboxPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("{corrupt-trailing-line\nnull\n")
	_ = f.Close()

	entriesAfter, err := h.ReadInbox("hammer-doc")
	if err != nil {
		t.Fatalf("ReadInbox with corrupt trailing line failed: %v", err)
	}
	if len(entriesAfter) != workers*perWorker {
		t.Fatalf("expected %d valid entries preserved, got %d", workers*perWorker, len(entriesAfter))
	}
	st, err := h.Status("hammer-doc")
	if err != nil {
		t.Fatalf("Status with corrupt trailing line failed: %v", err)
	}
	if st.Total != workers*perWorker {
		t.Fatalf("Status.Total=%d, want %d", st.Total, workers*perWorker)
	}
	apiResp, err := http.Get(ts.URL + "/api/v1/inbox/hammer-doc")
	if err != nil {
		t.Fatal(err)
	}
	apiResp.Body.Close()
	if apiResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/inbox/hammer-doc with corrupt line status=%d, want 200", apiResp.StatusCode)
	}
}

func TestB30_StrongETagAndSubSecondChangeWithIdenticalMtime(t *testing.T) {
	docDir := makeDocDir(t, "etag-doc", "<p>version A</p>")
	idxPath := filepath.Join(docDir, "index.html")
	fixedTime := time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC)
	if err := os.Chtimes(idxPath, fixedTime, fixedTime); err != nil {
		t.Fatal(err)
	}

	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Mount(MountOptions{Dir: docDir, Slug: "etag-doc"}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	getResp, err := http.Get(ts.URL + "/d/etag-doc/index.html")
	if err != nil {
		t.Fatal(err)
	}
	getResp.Body.Close()
	etagGet1 := getResp.Header.Get("ETag")
	if len(etagGet1) != 18 || !strings.HasPrefix(etagGet1, `"`) || !strings.HasSuffix(etagGet1, `"`) {
		t.Fatalf("expected strong quoted 16-hex ETag, got %q", etagGet1)
	}

	headResp, err := http.Head(ts.URL + "/d/etag-doc/index.html")
	if err != nil {
		t.Fatal(err)
	}
	headResp.Body.Close()
	etagHead1 := headResp.Header.Get("ETag")
	if etagHead1 != etagGet1 {
		t.Fatalf("HEAD ETag %q != GET ETag %q", etagHead1, etagGet1)
	}

	// Rewrite with different content of identical length AND reset mtime identically.
	v2 := "<!doctype html><html><head><title>etag-doc</title></head><body><h1>etag-doc</h1><p>version B</p></body></html>"
	if err := os.WriteFile(idxPath, []byte(v2), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(idxPath, fixedTime, fixedTime); err != nil {
		t.Fatal(err)
	}

	headResp2, err := http.Head(ts.URL + "/d/etag-doc/index.html")
	if err != nil {
		t.Fatal(err)
	}
	headResp2.Body.Close()
	etagHead2 := headResp2.Header.Get("ETag")
	if etagHead2 == "" || etagHead2 == etagHead1 {
		t.Fatalf("expected ETag to change despite identical mtime; before=%q after=%q", etagHead1, etagHead2)
	}

	getResp2, err := http.Get(ts.URL + "/d/etag-doc/index.html")
	if err != nil {
		t.Fatal(err)
	}
	getResp2.Body.Close()
	if got := getResp2.Header.Get("ETag"); got != etagHead2 {
		t.Fatalf("GET ETag %q != HEAD ETag %q after edit", got, etagHead2)
	}
}
