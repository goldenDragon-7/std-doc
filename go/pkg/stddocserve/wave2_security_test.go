package stddocserve

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWave2_BUG5_NullAndInvalidJSONRejected(t *testing.T) {
	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	dir := makeDocDir(t, "w2-null", "<p>hello</p>")
	m, err := h.Mount(MountOptions{Dir: dir, Slug: "w2-null"})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	// Seed a board scene first so we can verify invalid/null JSON never wipes it.
	putSeed, _ := http.NewRequest(http.MethodPut, ts.URL+"/d/w2-null/board/b1/scene", strings.NewReader(`{"elements":[{"id":"keep"}]}`))
	seedResp, err := http.DefaultClient.Do(putSeed)
	if err != nil {
		t.Fatal(err)
	}
	seedResp.Body.Close()
	if seedResp.StatusCode != http.StatusOK {
		t.Fatalf("seed board PUT status=%d", seedResp.StatusCode)
	}

	for _, body := range []string{"null", "{not-json", "[]"} {
		resp, err := http.Post(ts.URL+"/d/w2-null/feedback", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("POST /feedback body=%q status=%d, want 400 (resp=%s)", body, resp.StatusCode, string(raw))
		}
		if !strings.Contains(string(raw), `"invalid JSON object"`) {
			t.Fatalf("POST /feedback body=%q unexpected error payload=%s", body, string(raw))
		}

		for _, method := range []string{http.MethodPost, http.MethodPut} {
			req, _ := http.NewRequest(method, ts.URL+"/d/w2-null/board/b1/scene", strings.NewReader(body))
			bResp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			bRaw, _ := io.ReadAll(bResp.Body)
			bResp.Body.Close()
			if bResp.StatusCode != http.StatusBadRequest {
				t.Fatalf("%s /board/b1/scene body=%q status=%d, want 400 (resp=%s)", method, body, bResp.StatusCode, string(bRaw))
			}
		}
	}

	// Verify inbox remained empty and board scene kept its elements.
	if entries, _ := h.ReadInbox("w2-null"); len(entries) != 0 {
		t.Fatalf("expected 0 inbox entries after rejected feedback, got %d", len(entries))
	}
	sceneBytes, err := os.ReadFile(filepath.Join(m.StateDir, "codraw", "b1.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(sceneBytes), `"keep"`) {
		t.Fatalf("board scene wiped after invalid/null JSON: %s", string(sceneBytes))
	}
}

func TestWave2_BUG6_BodySizeLimits413(t *testing.T) {
	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	dir := makeDocDir(t, "w2-size", "<p>size</p>")
	if _, err := h.Mount(MountOptions{Dir: dir, Slug: "w2-size"}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	over4MiB := `{"comments":[{"text":"` + strings.Repeat("a", 4<<20+1024) + `"}]}`
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/d/w2-size/feedback"},
		{http.MethodPost, "/d/w2-size/mark-seen"},
		{http.MethodPost, "/api/v1/mounts"},
		{http.MethodPost, "/api/v1/events/w2-size"},
		{http.MethodPost, "/d/w2-size/board/b1/feedback"},
	} {
		req, _ := http.NewRequest(tc.method, ts.URL+tc.path, strings.NewReader(over4MiB))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("%s %s status=%d, want 413 (body=%s)", tc.method, tc.path, resp.StatusCode, string(raw))
		}
		if !strings.Contains(string(raw), `"request body too large"`) {
			t.Fatalf("%s %s unexpected 413 body=%s", tc.method, tc.path, string(raw))
		}
	}

	// Codraw scene allows up to 16 MiB, rejects > 16 MiB with 413.
	over16MiB := `{"elements":[{"id":"` + strings.Repeat("b", 16<<20+1024) + `"}]}`
	for _, method := range []string{http.MethodPost, http.MethodPut} {
		req, _ := http.NewRequest(method, ts.URL+"/d/w2-size/board/b1/scene", strings.NewReader(over16MiB))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("%s /board/b1/scene oversize status=%d, want 413 (body=%s)", method, resp.StatusCode, string(raw))
		}
	}

	// Positive control: valid payload under 4 MiB succeeds.
	okResp, err := http.Post(ts.URL+"/d/w2-size/feedback", "application/json", strings.NewReader(`{"comments":[{"id":"c1","comment":"ok"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	okResp.Body.Close()
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("positive control POST /feedback status=%d, want 200", okResp.StatusCode)
	}
}

func TestWave2_BUG7_SSEEventInjectionPrevented(t *testing.T) {
	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	dir := makeDocDir(t, "w2-sse", "<p>sse</p>")
	if _, err := h.Mount(MountOptions{Dir: dir, Slug: "w2-sse"}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	// 1. HTTP POST /api/v1/events/<slug> rejects CR/LF and unsafe event names with 400.
	for _, badEv := range []string{
		"reload\nevent: pwn",
		"reload\r\ndata: evil",
		"bad event",
		"bad:event",
		"a/b",
	} {
		payload, _ := json.Marshal(map[string]any{"event": badEv, "data": map[string]any{"ok": true}})
		resp, err := http.Post(ts.URL+"/api/v1/events/w2-sse", "application/json", strings.NewReader(string(payload)))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("POST /api/v1/events/w2-sse event=%q status=%d, want 400", badEv, resp.StatusCode)
		}
	}

	// Positive control: valid token event name succeeds.
	okResp, err := http.Post(ts.URL+"/api/v1/events/w2-sse", "application/json", strings.NewReader(`{"event":"custom_ev.1-a","data":{"msg":"ok"}}`))
	if err != nil {
		t.Fatal(err)
	}
	okResp.Body.Close()
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("valid event POST status=%d, want 200", okResp.StatusCode)
	}

	// 2. Publisher boundary: PublishEvent strips CR/LF in eventType and collapses CR/LF in Data.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/d/w2-sse/events", nil)
	sseResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer sseResp.Body.Close()

	br := bufio.NewReader(sseResp.Body)
	readRawFrame := func() []string {
		t.Helper()
		var lines []string
		for {
			ln, err := br.ReadString('\n')
			if err != nil {
				t.Fatalf("read SSE: %v", err)
			}
			ln = strings.TrimRight(ln, "\r\n")
			if ln == "" {
				if len(lines) > 0 {
					return lines
				}
				continue
			}
			lines = append(lines, ln)
		}
	}
	// Consume initial connected frame.
	_ = readRawFrame()

	h.PublishEvent("w2-sse", "note\r\nevent: injected\r\ndata: pwn", map[string]any{
		"raw": "line1\nline2\r\nline3",
	})
	lines := readRawFrame()
	if len(lines) != 2 {
		t.Fatalf("expected exactly 2 lines (event + data) with zero injected frames, got %d: %q", len(lines), lines)
	}
	if !strings.HasPrefix(lines[0], "event: ") || strings.Contains(strings.TrimPrefix(lines[0], "event: "), " ") {
		t.Fatalf("unexpected event line: %q", lines[0])
	}
	if strings.Contains(lines[0], "\n") || strings.Contains(lines[0], "\r") {
		t.Fatalf("CR/LF leaked into event line: %q", lines[0])
	}
	if !strings.HasPrefix(lines[1], "data: ") || strings.ContainsAny(lines[1], "\r\n") {
		t.Fatalf("unexpected data line: %q", lines[1])
	}
}

func TestWave2_BUG9_InjectUsesLocalSvgPanZoom(t *testing.T) {
	raw := []byte(`<!doctype html><html><head><title>m</title></head><body><div class="mermaid">graph TD; A-->B;</div></body></html>`)

	outRoot := string(injectHTML(raw, "", "m-doc"))
	if strings.Contains(outRoot, "cdn.jsdelivr.net/npm/svg-pan-zoom") {
		t.Fatalf("injectHTML still contains svg-pan-zoom CDN URL:\n%s", outRoot)
	}
	if !strings.Contains(outRoot, `<script src="/lib/vendor/svg-pan-zoom.min.js"></script>`) {
		t.Fatalf("injectHTML missing local /lib/vendor/svg-pan-zoom.min.js:\n%s", outRoot)
	}

	outPrefix := string(injectHTML(raw, "/stddoc", "m-doc"))
	if !strings.Contains(outPrefix, `<script src="/stddoc/lib/vendor/svg-pan-zoom.min.js"></script>`) {
		t.Fatalf("injectHTML with BasePrefix missing prefixed /stddoc/lib/vendor/svg-pan-zoom.min.js:\n%s", outPrefix)
	}

	// Pre-injected /lib/vendor/svg-pan-zoom.min.js is also rewritten when BasePrefix != "".
	preInjected := []byte(`<!doctype html><html><head><script src="/lib/vendor/svg-pan-zoom.min.js"></script><link rel="stylesheet" href="/lib/mermaid.css"></head><body><div class="mermaid">graph TD; A-->B;</div></body></html>`)
	outRewritten := string(injectHTML(preInjected, "/stddoc", "m-doc"))
	if !strings.Contains(outRewritten, `src="/stddoc/lib/vendor/svg-pan-zoom.min.js"`) {
		t.Fatalf("pre-injected svg-pan-zoom path not rewritten for prefix:\n%s", outRewritten)
	}
}

func TestWave2_BUG14_SlugCodrawFeedbackAndSymlinkConfinement(t *testing.T) {
	libDir := makeFakeLibDir(t)
	outside := t.TempDir()
	secretHTML := filepath.Join(outside, "secret.html")
	if err := os.WriteFile(secretHTML, []byte("SECRET-CODRAW-OUTSIDE"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Replace codraw/index.html with a symlink pointing outside codrawRoot.
	codrawIdx := filepath.Join(libDir, "codraw", "index.html")
	_ = os.Remove(codrawIdx)
	symlinkSupported := os.Symlink(secretHTML, codrawIdx) == nil

	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: libDir, BasePrefix: "/stddoc"})
	if err != nil {
		t.Fatal(err)
	}
	docDir := makeDocDir(t, "w2-14", "<p>ok</p>")
	if _, err := h.Mount(MountOptions{Dir: docDir, Slug: "w2-14"}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/stddoc/", http.StripPrefix("/stddoc", h.Handler()))
	ts := httptest.NewServer(mux)
	defer ts.Close()

	// 1. Empty or '/'-containing slugs on status, inbox, and events return 400 Bad Request.
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/stddoc/api/v1/status/"},
		{http.MethodGet, "/stddoc/api/v1/status/a/b"},
		{http.MethodGet, "/stddoc/api/v1/inbox/"},
		{http.MethodGet, "/stddoc/api/v1/inbox/a/b"},
		{http.MethodPost, "/stddoc/api/v1/events/"},
		{http.MethodPost, "/stddoc/api/v1/events/a/b"},
	} {
		req, _ := http.NewRequest(tc.method, ts.URL+tc.path, strings.NewReader(`{}`))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s %s status=%d, want 400", tc.method, tc.path, resp.StatusCode)
		}
	}

	// 2. Codraw feedback rejects invalid/null JSON and missing/non-string/empty text with 400 (never "<nil>").
	for _, badBody := range []string{"{bad", "null", `{}`, `{"text":null}`, `{"text":123}`, `{"text":"   "}`} {
		resp, err := http.Post(ts.URL+"/stddoc/d/w2-14/board/b1/feedback", "application/json", strings.NewReader(badBody))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("POST board feedback body=%q status=%d, want 400", badBody, resp.StatusCode)
		}
	}
	// Positive control: valid string text succeeds.
	okFB, err := http.Post(ts.URL+"/stddoc/d/w2-14/board/b1/feedback", "application/json", strings.NewReader(`{"text":"nice diagram"}`))
	if err != nil {
		t.Fatal(err)
	}
	okFB.Body.Close()
	if okFB.StatusCode != http.StatusOK {
		t.Fatalf("valid board feedback status=%d, want 200", okFB.StatusCode)
	}

	// 3. Codraw index.html symlink escape refused with 403 when BasePrefix != "".
	if symlinkSupported {
		escResp, err := http.Get(ts.URL + "/stddoc/d/w2-14/board/b1/")
		if err != nil {
			t.Fatal(err)
		}
		escBody, _ := io.ReadAll(escResp.Body)
		escResp.Body.Close()
		if escResp.StatusCode != http.StatusForbidden {
			t.Fatalf("symlinked codraw index.html status=%d, want 403 (body=%q)", escResp.StatusCode, string(escBody))
		}
		if strings.Contains(string(escBody), "SECRET-CODRAW-OUTSIDE") {
			t.Fatalf("symlinked codraw index.html leaked outside file")
		}

		// Positive control: real file inside codrawRoot serves 200.
		_ = os.Remove(codrawIdx)
		if err := os.WriteFile(codrawIdx, []byte(`<script src="/vendor/codraw-bundle.js"></script>`), 0o644); err != nil {
			t.Fatal(err)
		}
		okIdx, err := http.Get(ts.URL + "/stddoc/d/w2-14/board/b1/")
		if err != nil {
			t.Fatal(err)
		}
		okBody, _ := io.ReadAll(okIdx.Body)
		okIdx.Body.Close()
		if okIdx.StatusCode != http.StatusOK || !strings.Contains(string(okBody), "/stddoc/vendor/codraw-bundle.js") {
			t.Fatalf("valid codraw index.html failed: status=%d body=%q", okIdx.StatusCode, string(okBody))
		}
	}
}

func TestWave2_Blocker3_MarkSeenAndCodrawPersistenceErrors(t *testing.T) {
	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	dir := makeDocDir(t, "w2-b3", "<p>hello</p>")
	m, err := h.Mount(MountOptions{Dir: dir, Slug: "w2-b3"})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	// 1. Malformed JSON and null on /mark-seen return 400 and preserve lastseen.json.
	lastseenPath := filepath.Join(m.StateDir, "feedback", "lastseen.json")
	if err := os.WriteFile(lastseenPath, []byte(`{"seen_ts":42}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"{bad", "null", "[]"} {
		resp, err := http.Post(ts.URL+"/d/w2-b3/mark-seen", "application/json", strings.NewReader(bad))
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("POST /mark-seen body=%q status=%d, want 400 (resp=%s)", bad, resp.StatusCode, string(raw))
		}
		if !strings.Contains(string(raw), `"invalid JSON object"`) {
			t.Fatalf("POST /mark-seen body=%q unexpected error=%s", bad, string(raw))
		}
		got, err := os.ReadFile(lastseenPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != `{"seen_ts":42}` {
			t.Fatalf("lastseen.json clobbered on bad body %q: got %q", bad, string(got))
		}
	}

	// Positive controls: empty body and valid JSON object succeed with 200.
	emptyResp, err := http.Post(ts.URL+"/d/w2-b3/mark-seen", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	emptyResp.Body.Close()
	if emptyResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /mark-seen empty body status=%d, want 200", emptyResp.StatusCode)
	}
	okResp, err := http.Post(ts.URL+"/d/w2-b3/mark-seen", "application/json", strings.NewReader(`{"seen_ts":99}`))
	if err != nil {
		t.Fatal(err)
	}
	okResp.Body.Close()
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /mark-seen valid body status=%d, want 200", okResp.StatusCode)
	}
	if got, err := os.ReadFile(lastseenPath); err != nil || !strings.Contains(string(got), "99") {
		t.Fatalf("lastseen.json not updated on valid POST: err=%v got=%q", err, string(got))
	}

	// 2. Read-only (0555) state dirs cause /mark-seen, codraw /feedback, and codraw /scene to return 500.
	// Seed board b1 first so codraw/b1.json exists and codraw/ directory is already created.
	getSeed, err := http.Get(ts.URL + "/d/w2-b3/board/b1/scene")
	if err != nil {
		t.Fatal(err)
	}
	getSeed.Body.Close()
	if getSeed.StatusCode != http.StatusOK {
		t.Fatalf("seed GET board/b1/scene status=%d", getSeed.StatusCode)
	}

	fbDir := filepath.Join(m.StateDir, "feedback")
	codrawDir := filepath.Join(m.StateDir, "codraw")
	t.Cleanup(func() {
		_ = os.Chmod(fbDir, 0o755)
		_ = os.Chmod(codrawDir, 0o755)
	})
	if err := os.Chmod(fbDir, 0o555); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(codrawDir, 0o555); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"mark_seen_ro", http.MethodPost, "/d/w2-b3/mark-seen", `{"seen_ts":100}`},
		{"codraw_feedback_ro", http.MethodPost, "/d/w2-b3/board/b1/feedback", `{"text":"cannot persist"}`},
		{"codraw_scene_ro", http.MethodPost, "/d/w2-b3/board/b1/scene", `{"elements":[{"id":"e1"}]}`},
	} {
		req, _ := http.NewRequest(tc.method, ts.URL+tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusInternalServerError {
			t.Fatalf("%s: status=%d, want 500 (body=%s)", tc.name, resp.StatusCode, string(raw))
		}
		if !strings.Contains(string(raw), `"ok":false`) {
			t.Fatalf("%s: expected ok:false in 500 payload, got %s", tc.name, string(raw))
		}
	}
}
