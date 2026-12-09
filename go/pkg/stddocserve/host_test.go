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
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func makeDocDir(t *testing.T, name, body string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	html := fmt.Sprintf("<!doctype html><html><head><title>%s</title></head><body><h1>%s</h1>%s</body></html>", name, name, body)
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(html), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func makeFakeLibDir(t *testing.T) string {
	t.Helper()
	lib := t.TempDir()
	_ = os.WriteFile(filepath.Join(lib, "feedback.js"), []byte("console.log('feedback');"), 0o644)
	_ = os.WriteFile(filepath.Join(lib, "feedback.css"), []byte("body{}"), 0o644)
	codraw := filepath.Join(lib, "codraw")
	_ = os.MkdirAll(codraw, 0o755)
	_ = os.WriteFile(filepath.Join(codraw, "index.html"), []byte("<html><body>codraw-runtime</body></html>"), 0o644)
	return lib
}

func TestMultiDocFiveConcurrentMountsAndFeedbackIsolation(t *testing.T) {
	stateRoot := t.TempDir()
	libDir := makeFakeLibDir(t)
	h, err := NewHost(Config{StateRoot: stateRoot, LibDir: libDir})
	if err != nil {
		t.Fatalf("NewHost: %v", err)
	}
	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	var slugs []string
	for i := 1; i <= 5; i++ {
		dir := makeDocDir(t, fmt.Sprintf("doc-%d", i), fmt.Sprintf("<p>body %d</p>", i))
		m, err := h.Mount(MountOptions{Dir: dir, Note: fmt.Sprintf("note-%d", i)})
		if err != nil {
			t.Fatalf("Mount %d: %v", i, err)
		}
		slugs = append(slugs, m.Slug)
	}

	if got := len(h.List()); got != 5 {
		t.Fatalf("want 5 mounts, got %d", got)
	}

	// Verify Hub HTML lists all 5 clickable /d/<slug>/ links.
	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	hubBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET / status=%d", resp.StatusCode)
	}
	for _, slug := range slugs {
		wantHref := fmt.Sprintf(`href="/d/%s/"`, slug)
		if !strings.Contains(string(hubBody), wantHref) {
			t.Errorf("hub missing link %s", wantHref)
		}
	}

	// Post isolated feedback to each of the 5 docs and verify zero cross-leakage.
	for i, slug := range slugs {
		payload := map[string]any{
			"page_url": "index.html",
			"comments": []map[string]any{
				{"id": fmt.Sprintf("c-%d", i+1), "comment": fmt.Sprintf("comment for %s", slug), "quote": "body"},
			},
		}
		raw, _ := json.Marshal(payload)
		r, err := http.Post(ts.URL+"/d/"+slug+"/feedback", "application/json", bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("POST feedback %s: %v", slug, err)
		}
		r.Body.Close()
		if r.StatusCode != 200 {
			t.Fatalf("POST feedback %s status=%d", slug, r.StatusCode)
		}
	}

	for i, slug := range slugs {
		entries, err := h.ReadInbox(slug)
		if err != nil {
			t.Fatalf("ReadInbox(%s): %v", slug, err)
		}
		if len(entries) != 1 {
			t.Fatalf("slug %s want 1 inbox entry, got %d", slug, len(entries))
		}
		st, err := h.Status(slug)
		if err != nil {
			t.Fatalf("Status(%s): %v", slug, err)
		}
		if st.Open != 1 || st.Total != 1 || st.Comments[0].ID != fmt.Sprintf("c-%d", i+1) {
			t.Fatalf("slug %s unexpected status: %+v", slug, st)
		}
	}

	// Verify /lib asset serving.
	libResp, err := http.Get(ts.URL + "/lib/feedback.js")
	if err != nil {
		t.Fatalf("GET /lib/feedback.js: %v", err)
	}
	libResp.Body.Close()
	if libResp.StatusCode != 200 {
		t.Fatalf("GET /lib/feedback.js status=%d", libResp.StatusCode)
	}
}

func TestReadOnlyDirOverlayZeroMutation_AndRedArmDisableOverlay(t *testing.T) {
	dir := makeDocDir(t, "ro-doc", `<div data-canvas-board='arch' class='canvas-embed' data-canvas-src='codraw:arch'><iframe class='canvas-frame' src='codraw:arch'></iframe></div>`)
	origHTML, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}

	// Lock directory and file strictly read-only (0555 / 0444).
	if err := os.Chmod(filepath.Join(dir, "index.html"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(dir, 0o755)
		_ = os.Chmod(filepath.Join(dir, "index.html"), 0o644)
	})

	// RED ARM (positive control): disabling overlay on a 0555 dir MUST fail to write!
	hNoOverlay, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t), DisableOverlay: true})
	if err != nil {
		t.Fatalf("NewHost no-overlay: %v", err)
	}
	if _, err := hNoOverlay.Mount(MountOptions{Dir: dir}); err == nil {
		t.Fatalf("RED ARM FAILED: mounting 0555 dir with DisableOverlay=true unexpectedly succeeded")
	}

	// GREEN ARM: default ReadOnlyOverlay=true serves, injects in-memory, accepts feedback,
	// serves history, and stores codraw scene with ZERO mutations to Mount.Dir.
	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t)})
	if err != nil {
		t.Fatalf("NewHost overlay: %v", err)
	}
	m, err := h.Mount(MountOptions{Dir: dir, Slug: "ro-doc"})
	if err != nil {
		t.Fatalf("Mount read-only dir with overlay failed: %v", err)
	}
	if !m.ReadOnlyOverlay {
		t.Fatalf("expected ReadOnlyOverlay=true by default")
	}

	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	// 1. Served HTML has in-memory injected tags and scoped URLs.
	resp, err := http.Get(ts.URL + "/d/ro-doc/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET /d/ro-doc/ status=%d", resp.StatusCode)
	}
	sBody := string(body)
	for _, want := range []string{
		`window.__cfFeedbackUrl="/d/ro-doc/feedback"`,
		`window.__cfHistoryUrl="/d/ro-doc/feedback/history.json"`,
		`window.__cfEventsUrl="/d/ro-doc/events"`,
		`/lib/feedback.js`,
		`/d/ro-doc/board/arch/`,
	} {
		if !strings.Contains(sBody, want) {
			t.Errorf("served HTML missing %q", want)
		}
	}

	// 2. Posting feedback succeeds into overlay StateDir.
	fbPayload := `{"page_url":"index.html","comments":[{"id":"ro-1","comment":"immutable works"}]}`
	fbResp, err := http.Post(ts.URL+"/d/ro-doc/feedback", "application/json", strings.NewReader(fbPayload))
	if err != nil {
		t.Fatal(err)
	}
	fbResp.Body.Close()
	if fbResp.StatusCode != 200 {
		t.Fatalf("POST feedback status=%d", fbResp.StatusCode)
	}

	// 3. Reading history.json succeeds.
	hResp, err := http.Get(ts.URL + "/d/ro-doc/feedback/history.json")
	if err != nil {
		t.Fatal(err)
	}
	hBody, _ := io.ReadAll(hResp.Body)
	hResp.Body.Close()
	if hResp.StatusCode != 200 || strings.TrimSpace(string(hBody)) != "[]" {
		t.Fatalf("GET history.json status=%d body=%q", hResp.StatusCode, string(hBody))
	}

	// 4. Codraw PUT /scene writes into StateDir/codraw/arch.json.
	putReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/d/ro-doc/board/arch/scene", strings.NewReader(`{"elements":[{"id":"box-1"}]}`))
	putResp, err := http.DefaultClient.Do(putReq)
	if err != nil {
		t.Fatal(err)
	}
	putResp.Body.Close()
	if putResp.StatusCode != 200 {
		t.Fatalf("PUT board scene status=%d", putResp.StatusCode)
	}

	// 5. Verify ZERO files created and ZERO byte changes inside the read-only Mount.Dir.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "index.html" {
		t.Fatalf("Mount.Dir mutated! entries=%v", entries)
	}
	afterHTML, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(origHTML, afterHTML) {
		t.Fatalf("index.html inside Mount.Dir was modified")
	}
}

func TestSSEEventDelivery(t *testing.T) {
	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	dir := makeDocDir(t, "sse-doc", "<p>live</p>")
	if _, err := h.Mount(MountOptions{Dir: dir, Slug: "sse-doc"}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/d/sse-doc/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /events: %v", err)
	}
	defer resp.Body.Close()

	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("want text/event-stream, got %q", ct)
	}

	sc := bufio.NewScanner(resp.Body)
	readEvent := func() (string, string) {
		var ev, data string
		for sc.Scan() {
			line := sc.Text()
			if line == "" {
				if ev != "" || data != "" {
					return ev, data
				}
				continue
			}
			if strings.HasPrefix(line, "event: ") {
				ev = strings.TrimPrefix(line, "event: ")
			} else if strings.HasPrefix(line, "data: ") {
				data = strings.TrimPrefix(line, "data: ")
			}
		}
		return ev, data
	}

	// First event: connected handshake.
	ev1, _ := readEvent()
	if ev1 != "connected" {
		t.Fatalf("expected connected event, got %q", ev1)
	}

	// Publish reload event programmatically (also testable via POST /api/v1/events/sse-doc).
	// Wait briefly to ensure subscriber is registered after handshake flush.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if n := h.PublishEvent("sse-doc", "reload", map[string]any{"reason": "rebuilt"}); n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	ev2, data2 := readEvent()
	if ev2 != "reload" || !strings.Contains(data2, `"rebuilt"`) {
		t.Fatalf("expected reload event with rebuilt payload, got event=%q data=%q", ev2, data2)
	}
}

func TestManifestPersistenceAcrossRestart(t *testing.T) {
	stateRoot := t.TempDir()
	libDir := makeFakeLibDir(t)
	dirA := makeDocDir(t, "alpha", "<p>A</p>")
	dirB := makeDocDir(t, "beta", "<p>B</p>")

	h1, err := NewHost(Config{StateRoot: stateRoot, LibDir: libDir})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h1.Mount(MountOptions{Dir: dirA, Note: "first"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h1.Mount(MountOptions{Dir: dirB, Note: "second"}); err != nil {
		t.Fatal(err)
	}

	// Simulate fresh Host restart using same StateRoot.
	h2, err := NewHost(Config{StateRoot: stateRoot, LibDir: libDir})
	if err != nil {
		t.Fatalf("NewHost reload: %v", err)
	}
	mounts := h2.List()
	if len(mounts) != 2 {
		t.Fatalf("expected 2 reloaded mounts, got %d", len(mounts))
	}
	if mounts[0].Slug != "alpha" || mounts[1].Slug != "beta" {
		t.Fatalf("unexpected reloaded slugs: %+v", mounts)
	}
	if mounts[0].Note != "first" || mounts[1].Note != "second" {
		t.Fatalf("notes did not persist across restart: %+v", mounts)
	}
}

func TestLoopbackDefaultAndBindAllOptIn(t *testing.T) {
	hDefault, err := NewHost(Config{StateRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if got := hDefault.ListenAddr(33333); got != "127.0.0.1:33333" {
		t.Fatalf("expected loopback 127.0.0.1:33333, got %q", got)
	}

	hAll, err := NewHost(Config{StateRoot: t.TempDir(), BindAll: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := hAll.ListenAddr(33333); got != "0.0.0.0:33333" {
		t.Fatalf("expected opt-in 0.0.0.0:33333, got %q", got)
	}
}

func TestBasePrefixRewriting(t *testing.T) {
	h, err := NewHost(Config{
		StateRoot:  t.TempDir(),
		LibDir:     makeFakeLibDir(t),
		BasePrefix: "/stddoc",
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := makeDocDir(t, "prefixed", "<p>hello</p>")
	m, err := h.Mount(MountOptions{Dir: dir, Slug: "prefixed"})
	if err != nil {
		t.Fatal(err)
	}
	if m.URL != "/stddoc/d/prefixed/" {
		t.Fatalf("want URL /stddoc/d/prefixed/, got %q", m.URL)
	}

	mux := http.NewServeMux()
	mux.Handle("/stddoc/", http.StripPrefix("/stddoc", h.Handler()))
	ts := httptest.NewServer(mux)
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/stddoc/d/prefixed/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	s := string(body)
	for _, want := range []string{
		`window.__cfFeedbackUrl="/stddoc/d/prefixed/feedback"`,
		`window.__cfHistoryUrl="/stddoc/d/prefixed/feedback/history.json"`,
		`href="/stddoc/lib/feedback.css"`,
		`src="/stddoc/lib/feedback.js"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("prefixed HTML missing %q", want)
		}
	}
}

func TestConcurrentMountUnmountRace(t *testing.T) {
	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		i := i
		dir := makeDocDir(t, fmt.Sprintf("race-%d", i), "<p>r</p>")
		wg.Add(1)
		go func() {
			defer wg.Done()
			slug := fmt.Sprintf("race-%d", i)
			if _, err := h.Mount(MountOptions{Dir: dir, Slug: slug}); err != nil {
				t.Errorf("mount %s: %v", slug, err)
				return
			}
			_, _ = http.Get(ts.URL + "/d/" + slug + "/")
			_, _ = http.Get(ts.URL + "/")
			_, _ = http.Get(ts.URL + "/api/v1/mounts")
			_ = h.PublishEvent(slug, "reload", map[string]any{"i": i})
			if err := h.Unmount(slug); err != nil {
				t.Errorf("unmount %s: %v", slug, err)
			}
		}()
	}
	wg.Wait()
	if got := len(h.List()); got != 0 {
		t.Fatalf("expected 0 mounts after concurrent mount/unmount, got %d", got)
	}
}

func TestOnFeedbackHookAndZeroChromePresenceInjection(t *testing.T) {
	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	var gotSlug string
	var gotPayload []byte
	var mu sync.Mutex
	h.OnFeedback = func(slug string, payload []byte) {
		mu.Lock()
		gotSlug = slug
		gotPayload = append([]byte(nil), payload...)
		mu.Unlock()
	}

	dir := makeDocDir(t, "mp-hook", "<p>hello</p>")
	if _, err := h.Mount(MountOptions{Dir: dir, Slug: "mp-hook"}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	// Single-user HTML carries progressive SSE presence listener but renders
	// zero visible multiplayer DOM chrome unless peers.length > 0 (INV-MP-4).
	resp, err := http.Get(ts.URL + "/d/mp-hook/")
	if err != nil {
		t.Fatal(err)
	}
	htmlBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	htmlStr := string(htmlBytes)
	if !strings.Contains(htmlStr, `addEventListener("presence"`) {
		t.Fatalf("injected HTML missing SSE presence listener")
	}
	if strings.Contains(htmlStr, `<div id="stddoc-mp-presence"`) {
		t.Fatalf("single-user HTML must NOT render visible multiplayer chrome statically")
	}

	// Posting feedback triggers OnFeedback with slug and persisted JSON payload.
	fbResp, err := http.Post(ts.URL+"/d/mp-hook/feedback", "application/json",
		strings.NewReader(`{"page_url":"index.html","comments":[{"id":"cb-1","comment":"hook works"}]}`))
	if err != nil || fbResp.StatusCode != 200 {
		t.Fatalf("POST feedback: err=%v resp=%v", err, fbResp)
	}
	fbResp.Body.Close()

	mu.Lock()
	defer mu.Unlock()
	if gotSlug != "mp-hook" || !strings.Contains(string(gotPayload), `"cb-1"`) {
		t.Fatalf("OnFeedback mismatch: slug=%q payload=%s", gotSlug, string(gotPayload))
	}
}

func TestMultiplexedAllEventsSSEAndDeferredSingleLeaderClient(t *testing.T) {
	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"doc-one", "doc-two"} {
		dir := makeDocDir(t, slug, "<p>"+slug+"</p>")
		if _, err := h.Mount(MountOptions{Dir: dir, Slug: slug}); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	// 1. /favicon.ico returns 204 (no stalling/404 noise).
	favResp, err := http.Get(ts.URL + "/favicon.ico")
	if err != nil {
		t.Fatal(err)
	}
	favResp.Body.Close()
	if favResp.StatusCode != http.StatusNoContent {
		t.Fatalf("favicon status = %d, want 204", favResp.StatusCode)
	}

	// 2. Injected HTML defers EventSource until after window.load and shares one
	//    leader SSE connection over /api/v1/events via navigator.locks + BroadcastChannel.
	pageResp, err := http.Get(ts.URL + "/d/doc-one/")
	if err != nil {
		t.Fatal(err)
	}
	pageBytes, _ := io.ReadAll(pageResp.Body)
	pageResp.Body.Close()
	pageStr := string(pageBytes)
	for _, want := range []string{
		`window.__cfEventsAllUrl="/api/v1/events"`,
		`window.__cfSlug="doc-one"`,
		`addEventListener("load"`,
		`navigator.locks.request`,
		`BroadcastChannel`,
	} {
		if !strings.Contains(pageStr, want) {
			t.Errorf("injected HTML missing %q", want)
		}
	}

	// 3. Single GET /api/v1/events receives multiplexed events for multiple slugs.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	sseResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer sseResp.Body.Close()
	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("SSE /api/v1/events status=%d", sseResp.StatusCode)
	}
	br := bufio.NewReader(sseResp.Body)
	// Read initial connected event.
	readSSEEvent := func() (string, string) {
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
	ev0, data0 := readSSEEvent()
	if ev0 != "connected" || !strings.Contains(data0, `"scope":"all"`) {
		t.Fatalf("expected connected all handshake, got event=%q data=%q", ev0, data0)
	}

	if n := h.PublishEvent("doc-two", "presence", map[string]any{"peers": []map[string]string{{"name": "maya"}}}); n < 1 {
		t.Fatalf("expected PublishEvent delivered>=1, got %d", n)
	}
	ev1, data1 := readSSEEvent()
	if ev1 != "presence" || !strings.Contains(data1, `"slug":"doc-two"`) || !strings.Contains(data1, `"maya"`) {
		t.Fatalf("expected multiplexed doc-two presence event, got event=%q data=%q", ev1, data1)
	}
}

func TestCodrawVendorRoutesAndBasePrefixRewrite(t *testing.T) {
	libDir := makeFakeLibDir(t)
	vendorDir := filepath.Join(libDir, "codraw", "vendor", "excalidraw-0.18.1")
	if err := os.MkdirAll(vendorDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(libDir, "codraw", "index.html"), []byte(`<link href="/vendor/excalidraw-0.18.1/index.css"><script src="/vendor/codraw-bundle.js"></script>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vendorDir, "index.css"), []byte(".excalidraw{color:red}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(vendorDir, "locales"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vendorDir, "locales", "en-TEST.js"), []byte("export default {};"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(libDir, "codraw", "vendor", "codraw-bundle.js"), []byte("window.__ok=1;"), 0o644); err != nil {
		t.Fatal(err)
	}

	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: libDir, BasePrefix: "/stddoc"})
	if err != nil {
		t.Fatal(err)
	}
	dir := makeDocDir(t, "canvas-doc", "<p>canvas</p>")
	if _, err := h.Mount(MountOptions{Dir: dir, Slug: "canvas-doc"}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	// 1. /vendor/ assets serve 200 OK from lib/codraw/vendor/ (including locales/ fallback under excalidraw-0.18.1/locales/).
	for _, path := range []string{"/vendor/excalidraw-0.18.1/index.css", "/vendor/codraw-bundle.js", "/vendor/locales/en-TEST.js"} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || len(body) == 0 {
			t.Fatalf("GET %s: status=%d body=%q", path, resp.StatusCode, string(body))
		}
	}

	// 2. Traversal out of codraw/vendor/ is refused.
	escResp, err := http.Get(ts.URL + "/vendor/../../feedback.js")
	if err != nil {
		t.Fatal(err)
	}
	escResp.Body.Close()
	if escResp.StatusCode == http.StatusOK {
		t.Fatalf("expected path traversal blocked, got 200")
	}

	// 3. Board index.html rewrites /vendor/ under BasePrefix so cf-serve prefix works too.
	idxResp, err := http.Get(ts.URL + "/d/canvas-doc/board/arch/")
	if err != nil {
		t.Fatal(err)
	}
	idxBytes, _ := io.ReadAll(idxResp.Body)
	idxResp.Body.Close()
	idxStr := string(idxBytes)
	if idxResp.StatusCode != http.StatusOK {
		t.Fatalf("GET board index: status=%d", idxResp.StatusCode)
	}
	if !strings.Contains(idxStr, `"/stddoc/vendor/codraw-bundle.js"`) || !strings.Contains(idxStr, `"/stddoc/vendor/excalidraw-0.18.1/index.css"`) {
		t.Fatalf("expected BasePrefix /vendor/ rewrite, got: %s", idxStr)
	}
}

func TestCodrawOverlaySeedsFromPreAuthoredStarterScene(t *testing.T) {
	dir := makeDocDir(t, "codraw-starter", `<div data-canvas-board='tour-canvas' class='canvas-embed' data-canvas-src='codraw:tour-canvas'><iframe class='canvas-frame' src='codraw:tour-canvas'></iframe></div>`)
	starterDir := filepath.Join(dir, "feedback")
	if err := os.MkdirAll(starterDir, 0o755); err != nil {
		t.Fatal(err)
	}
	starterPath := filepath.Join(starterDir, "canvas-tour-canvas-scene.json")
	starterBytes := []byte(`{
  "type": "excalidraw",
  "version": 2,
  "source": "pre-authored",
  "elements": [
    {"id": "el-1", "type": "rectangle", "x": 10, "y": 20, "width": 120, "height": 60},
    {"id": "el-2", "type": "text", "x": 20, "y": 35, "text": "Starter Node"}
  ],
  "appState": {"theme": "dark"},
  "files": {},
  "_rev": 1,
  "_author": "agent"
}`)
	if err := os.WriteFile(starterPath, starterBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// Lock directory strictly read-only (0555 / 0444) to prove overlay zero-mutation.
	if err := os.Chmod(starterPath, 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(starterDir, 0o555); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "index.html"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(dir, 0o755)
		_ = os.Chmod(starterDir, 0o755)
		_ = os.Chmod(starterPath, 0o644)
		_ = os.Chmod(filepath.Join(dir, "index.html"), 0o644)
	})

	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t)})
	if err != nil {
		t.Fatalf("NewHost: %v", err)
	}
	m, err := h.Mount(MountOptions{Dir: dir, Slug: "codraw-starter"})
	if err != nil {
		t.Fatalf("Mount: %v", err)
	}
	if !m.ReadOnlyOverlay {
		t.Fatalf("expected ReadOnlyOverlay=true")
	}

	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	// 1. GET /d/<slug>/board/tour-canvas/scene MUST serve the 2 pre-authored elements (NOT empty []).
	getResp, err := http.Get(ts.URL + "/d/codraw-starter/board/tour-canvas/scene")
	if err != nil {
		t.Fatalf("GET starter scene: %v", err)
	}
	getBytes, _ := io.ReadAll(getResp.Body)
	getResp.Body.Close()
	if getResp.StatusCode != http.StatusOK {
		t.Fatalf("GET starter scene status=%d body=%s", getResp.StatusCode, string(getBytes))
	}
	var gotScene map[string]any
	if err := json.Unmarshal(getBytes, &gotScene); err != nil {
		t.Fatalf("unmarshal GET scene: %v", err)
	}
	els, ok := gotScene["elements"].([]any)
	if !ok || len(els) != 2 {
		t.Fatalf("expected 2 pre-authored elements, got %v (full=%s)", gotScene["elements"], string(getBytes))
	}

	// 2. PUT /d/<slug>/board/tour-canvas/scene writes to overlay <StateDir>/codraw/tour-canvas.json without touching Mount.Dir.
	putReq, _ := http.NewRequest(
		http.MethodPut,
		ts.URL+"/d/codraw-starter/board/tour-canvas/scene",
		strings.NewReader(`{"type":"excalidraw","version":2,"elements":[{"id":"el-1"},{"id":"el-2"},{"id":"el-3"}]}`),
	)
	putResp, err := http.DefaultClient.Do(putReq)
	if err != nil {
		t.Fatalf("PUT scene: %v", err)
	}
	putResp.Body.Close()
	if putResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT scene status=%d", putResp.StatusCode)
	}

	overlayPath := filepath.Join(m.StateDir, "codraw", "tour-canvas.json")
	ovBytes, err := os.ReadFile(overlayPath)
	if err != nil {
		t.Fatalf("expected overlay scene at %s: %v", overlayPath, err)
	}
	var ovScene map[string]any
	if err := json.Unmarshal(ovBytes, &ovScene); err != nil {
		t.Fatalf("unmarshal overlay scene: %v", err)
	}
	ovEls, _ := ovScene["elements"].([]any)
	if len(ovEls) != 3 {
		t.Fatalf("expected 3 elements in overlay scene after PUT, got %d", len(ovEls))
	}

	// Verify pre-authored file in Mount.Dir remained untouched.
	afterStarter, err := os.ReadFile(starterPath)
	if err != nil {
		t.Fatalf("read starterPath after PUT: %v", err)
	}
	if !bytes.Equal(starterBytes, afterStarter) {
		t.Fatalf("Mount.Dir starter scene was mutated!")
	}

	// 3. Fallback: board without a pre-authored starter still seeds empty elements[].
	emptyResp, err := http.Get(ts.URL + "/d/codraw-starter/board/fresh-board/scene")
	if err != nil {
		t.Fatalf("GET fresh-board scene: %v", err)
	}
	emptyBytes, _ := io.ReadAll(emptyResp.Body)
	emptyResp.Body.Close()
	if emptyResp.StatusCode != http.StatusOK {
		t.Fatalf("GET fresh-board status=%d", emptyResp.StatusCode)
	}
	var freshScene map[string]any
	if err := json.Unmarshal(emptyBytes, &freshScene); err != nil {
		t.Fatalf("unmarshal fresh-board: %v", err)
	}
	if freshEls, _ := freshScene["elements"].([]any); len(freshEls) != 0 {
		t.Fatalf("expected 0 elements for unseeded board, got %d", len(freshEls))
	}
}

func TestEmbeddedLibFallbackZeroConfig(t *testing.T) {
	// Ensure STDDOC_LIB does not interfere with zero-config test.
	t.Setenv("STDDOC_LIB", "")

	// Embedder omits Config.LibDir entirely (exact failure mode seen on cf-serve :9906).
	h, err := NewHost(Config{StateRoot: t.TempDir(), BasePrefix: "/stddoc"})
	if err != nil {
		t.Fatalf("NewHost zero-config: %v", err)
	}
	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	// 1. /health reports lib_source=embedded.
	hResp, err := http.Get(ts.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	hBytes, _ := io.ReadAll(hResp.Body)
	hResp.Body.Close()
	if !strings.Contains(string(hBytes), `"lib_source":"embedded"`) {
		t.Fatalf("expected lib_source=embedded in /health, got %s", string(hBytes))
	}

	// 2. All core client runtime assets serve 200 OK with non-empty bytes.
	for _, asset := range []string{
		"/lib/feedback.js",
		"/lib/feedback.css",
		"/lib/style-lock.css",
		"/lib/style-lock.js",
		"/lib/mermaid.js",
		"/lib/mermaid.css",
		"/lib/frozen-panzoom.js",
		"/lib/vendor/svg-pan-zoom.min.js",
	} {
		resp, err := http.Get(ts.URL + asset)
		if err != nil {
			t.Fatalf("GET %s: %v", asset, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || len(body) < 100 {
			t.Fatalf("GET %s: status=%d len=%d", asset, resp.StatusCode, len(body))
		}
	}

	// 3. Traversal and unknown paths still return 404.
	for _, bad := range []string{"/lib/../host.go", "/lib/does-not-exist.js"} {
		resp, err := http.Get(ts.URL + bad)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("GET %s: expected 404, got %d", bad, resp.StatusCode)
		}
	}
}

func TestDiskLibDirOverridesEmbeddedFallback(t *testing.T) {
	t.Setenv("STDDOC_LIB", "")
	libDir := makeFakeLibDir(t)
	if err := os.WriteFile(filepath.Join(libDir, "feedback.js"), []byte("// disk-override-marker"), 0o644); err != nil {
		t.Fatal(err)
	}

	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: libDir})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	// /health reports lib_source=disk.
	hResp, err := http.Get(ts.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	hBytes, _ := io.ReadAll(hResp.Body)
	hResp.Body.Close()
	if !strings.Contains(string(hBytes), `"lib_source":"disk"`) {
		t.Fatalf("expected lib_source=disk in /health, got %s", string(hBytes))
	}

	// Disk override wins for feedback.js.
	resp, err := http.Get(ts.URL + "/lib/feedback.js")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "// disk-override-marker" {
		t.Fatalf("expected disk override, got status=%d body=%q", resp.StatusCode, string(body))
	}
}

func TestEmbeddedLibMatchesCanonicalStddocLib(t *testing.T) {
	canonicalDir := filepath.Join("..", "..", "stddoc-lib", "lib")
	if _, err := os.Stat(canonicalDir); err != nil {
		t.Skipf("canonical stddoc-lib/lib not adjacent (vendored module context): %v", err)
	}
	files := []string{
		"feedback.css",
		"feedback.js",
		"style-lock.css",
		"style-lock.js",
		"mermaid.css",
		"mermaid.js",
		"frozen-panzoom.js",
		"vendor/svg-pan-zoom.min.js",
	}
	for _, rel := range files {
		want, err := os.ReadFile(filepath.Join(canonicalDir, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read canonical %s: %v", rel, err)
		}
		got, err := embeddedLibFS.ReadFile("embedded_lib/" + rel)
		if err != nil {
			t.Fatalf("read embedded %s: %v", rel, err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("embedded_lib/%s drifted from go/stddoc-lib/lib/%s (got %d bytes, want %d bytes) — re-sync embedded_lib", rel, rel, len(got), len(want))
		}
	}
}

func TestInboxUrlInjectionAndPerCommentCreatedAt(t *testing.T) {
	t.Setenv("STDDOC_LIB", "")
	libDir := makeFakeLibDir(t)

	// 1. Default (BasePrefix == "") injects window.__cfInboxUrl="/api/v1/inbox/<slug>".
	hRoot, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: libDir})
	if err != nil {
		t.Fatalf("NewHost root: %v", err)
	}
	dirRoot := makeDocDir(t, "inbox-root", "<p>root</p>")
	if _, err := hRoot.Mount(MountOptions{Dir: dirRoot, Slug: "inbox-root"}); err != nil {
		t.Fatalf("Mount root: %v", err)
	}
	tsRoot := httptest.NewServer(hRoot.Handler())
	defer tsRoot.Close()

	resp, err := http.Get(tsRoot.URL + "/d/inbox-root/")
	if err != nil {
		t.Fatal(err)
	}
	rootHTML, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(rootHTML), `window.__cfInboxUrl="/api/v1/inbox/inbox-root"`) {
		t.Fatalf("root HTML missing window.__cfInboxUrl, got:\n%s", string(rootHTML))
	}

	// Post comment with created_at and verify /api/v1/inbox/<slug> preserves it.
	wantCreated := "2026-12-09T02:11:44.123Z"
	fbPayload := fmt.Sprintf(`{"submitted_at":"2026-12-09T02:11:50.000Z","page_url":"index.html","comments":[{"id":"c-1780675305538-ts1","comment":"check timestamp","created_at":%q}]}`, wantCreated)
	fbResp, err := http.Post(tsRoot.URL+"/d/inbox-root/feedback", "application/json", strings.NewReader(fbPayload))
	if err != nil {
		t.Fatal(err)
	}
	fbResp.Body.Close()
	if fbResp.StatusCode != http.StatusOK {
		t.Fatalf("POST feedback status=%d", fbResp.StatusCode)
	}

	inboxResp, err := http.Get(tsRoot.URL + "/api/v1/inbox/inbox-root")
	if err != nil {
		t.Fatal(err)
	}
	inboxBody, _ := io.ReadAll(inboxResp.Body)
	inboxResp.Body.Close()
	if inboxResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/inbox/inbox-root status=%d body=%s", inboxResp.StatusCode, string(inboxBody))
	}
	var decoded struct {
		OK      bool `json:"ok"`
		Count   int  `json:"count"`
		Entries []struct {
			Comments []struct {
				ID        string `json:"id"`
				CreatedAt string `json:"created_at"`
			} `json:"comments"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(inboxBody, &decoded); err != nil {
		t.Fatalf("unmarshal inbox response: %v", err)
	}
	if !decoded.OK || decoded.Count != 1 || len(decoded.Entries) != 1 || len(decoded.Entries[0].Comments) != 1 {
		t.Fatalf("unexpected inbox payload: %s", string(inboxBody))
	}
	if got := decoded.Entries[0].Comments[0].CreatedAt; got != wantCreated {
		t.Fatalf("expected created_at=%q preserved, got %q", wantCreated, got)
	}

	// 2. Prefixed (BasePrefix == "/stddoc") injects window.__cfInboxUrl="/stddoc/api/v1/inbox/<slug>".
	hPref, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: libDir, BasePrefix: "/stddoc"})
	if err != nil {
		t.Fatalf("NewHost prefixed: %v", err)
	}
	dirPref := makeDocDir(t, "inbox-pref", "<p>pref</p>")
	if _, err := hPref.Mount(MountOptions{Dir: dirPref, Slug: "inbox-pref"}); err != nil {
		t.Fatalf("Mount prefixed: %v", err)
	}
	tsPref := httptest.NewServer(hPref.Handler())
	defer tsPref.Close()

	prefResp, err := http.Get(tsPref.URL + "/d/inbox-pref/")
	if err != nil {
		t.Fatal(err)
	}
	prefHTML, _ := io.ReadAll(prefResp.Body)
	prefResp.Body.Close()
	if !strings.Contains(string(prefHTML), `window.__cfInboxUrl="/stddoc/api/v1/inbox/inbox-pref"`) {
		t.Fatalf("prefixed HTML missing window.__cfInboxUrl, got:\n%s", string(prefHTML))
	}
}
