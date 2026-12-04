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
