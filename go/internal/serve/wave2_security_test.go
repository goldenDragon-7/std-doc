package serve

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func TestWave2_BUG5_NullAndInvalidJSON_ServerAndCodraw(t *testing.T) {
	dir := t.TempDir()
	fbDir := filepath.Join(dir, "feedback")
	_ = os.MkdirAll(fbDir, 0o755)
	srv := &server{artifactDir: dir, feedbackDir: fbDir, port: 33333}
	srv.touch()
	ts := httptest.NewServer(srv)
	defer ts.Close()

	for _, body := range []string{"null", "{bad-json", "[]"} {
		resp, err := http.Post(ts.URL+"/feedback", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("POST /feedback body=%q status=%d, want 400 (resp=%s)", body, resp.StatusCode, string(raw))
		}
		if !strings.Contains(string(raw), `"invalid JSON object"`) {
			t.Fatalf("POST /feedback body=%q unexpected error=%s", body, string(raw))
		}
	}

	// Codraw: invalid/null JSON must return 400 WITHOUT wiping sceneFile.
	cs := newCodrawServer(t.TempDir(), fbDir)
	for _, p := range []string{"/scene", "/board/b1/scene"} {
		seedReq := httptest.NewRequest(http.MethodPost, p, strings.NewReader(`{"elements":[{"id":"keep-me"}]}`))
		seedRR := httptest.NewRecorder()
		cs.ServeHTTP(seedRR, seedReq)
		if seedRR.Code != http.StatusOK {
			t.Fatalf("seed %s status=%d", p, seedRR.Code)
		}

		for _, bad := range []string{"null", "{invalid", "[]"} {
			rr := httptest.NewRecorder()
			cs.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, p, strings.NewReader(bad)))
			if rr.Code != http.StatusBadRequest {
				t.Fatalf("POST %s body=%q status=%d, want 400 (body=%s)", p, bad, rr.Code, rr.Body.String())
			}
		}

		// Verify scene was NOT wiped.
		getRR := httptest.NewRecorder()
		cs.ServeHTTP(getRR, httptest.NewRequest(http.MethodGet, p, nil))
		if getRR.Code != http.StatusOK || !strings.Contains(getRR.Body.String(), "keep-me") {
			t.Fatalf("scene wiped after bad JSON on %s: %s", p, getRR.Body.String())
		}
	}
}

func TestWave2_BUG6_BodyLimits413AndSlowlorisTimeout(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	fbDir := filepath.Join(dir, "feedback")
	_ = os.MkdirAll(fbDir, 0o755)
	srv := &server{artifactDir: dir, feedbackDir: fbDir, port: 33333}
	srv.touch()
	ts := httptest.NewServer(srv)
	defer ts.Close()

	over4MiB := `{"comments":[{"text":"` + strings.Repeat("x", 4<<20+1024) + `"}]}`
	for _, p := range []string{"/feedback", "/mark-seen"} {
		resp, err := http.Post(ts.URL+p, "application/json", strings.NewReader(over4MiB))
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("POST %s oversize status=%d, want 413 (body=%s)", p, resp.StatusCode, string(raw))
		}
	}

	cs := newCodrawServer(t.TempDir(), fbDir)
	cts := httptest.NewServer(cs)
	defer cts.Close()

	for _, p := range []string{"/feedback", "/board/b1/feedback"} {
		resp, err := http.Post(cts.URL+p, "application/json", strings.NewReader(over4MiB))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("codraw POST %s oversize status=%d, want 413", p, resp.StatusCode)
		}
	}

	over16MiB := `{"elements":[{"id":"` + strings.Repeat("y", 16<<20+1024) + `"}]}`
	for _, p := range []string{"/scene", "/board/b1/scene"} {
		resp, err := http.Post(cts.URL+p, "application/json", strings.NewReader(over16MiB))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("codraw POST %s oversize status=%d, want 413", p, resp.StatusCode)
		}
	}

	// Verify ReadHeaderTimeout == 5s and WriteTimeout == 0 on both http.Servers.
	httpSrv := newHTTPServer(srv)
	if httpSrv.ReadHeaderTimeout != 5*time.Second || httpSrv.WriteTimeout != 0 {
		t.Fatalf("serve http.Server timeouts mismatch: ReadHeaderTimeout=%v WriteTimeout=%v", httpSrv.ReadHeaderTimeout, httpSrv.WriteTimeout)
	}
	csSrv := cs.newHTTPServer()
	if csSrv.ReadHeaderTimeout != 5*time.Second || csSrv.WriteTimeout != 0 {
		t.Fatalf("codraw http.Server timeouts mismatch: ReadHeaderTimeout=%v WriteTimeout=%v", csSrv.ReadHeaderTimeout, csSrv.WriteTimeout)
	}

	// Live Slowloris check: send incomplete HTTP headers and assert server closes within ~6s.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = httpSrv.Serve(ln) }()
	defer httpSrv.Close()

	conn, err := net.DialTimeout("tcp", ln.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("GET /info HTTP/1.1\r\nHost: localhost\r\n")); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(7 * time.Second))
	buf := make([]byte, 64)
	_, readErr := conn.Read(buf)
	if readErr == nil {
		t.Fatalf("expected Slowloris connection to be closed by ReadHeaderTimeout")
	}
	if ne, ok := readErr.(net.Error); ok && ne.Timeout() {
		t.Fatalf("Slowloris connection hit client 7s deadline instead of server 5s ReadHeaderTimeout: %v", readErr)
	}
}

func TestWave2_BUG9_InjectUsesLocalSvgPanZoom(t *testing.T) {
	dir := t.TempDir()
	mer := filepath.Join(dir, "mer.html")
	writeFile(t, mer, `<html><head></head><body><div class="mermaid">graph TD; A-->B;</div></body></html>`)

	if err := Inject(dir, false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(mer)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	if strings.Contains(s, "cdn.jsdelivr.net/npm/svg-pan-zoom") {
		t.Fatalf("Inject still wrote svg-pan-zoom CDN URL:\n%s", s)
	}
	if !strings.Contains(s, `<script src="/lib/vendor/svg-pan-zoom.min.js"></script>`) {
		t.Fatalf("Inject missing local /lib/vendor/svg-pan-zoom.min.js:\n%s", s)
	}
}

func TestWave2_BUG11_ConcurrentSeedSceneRace(t *testing.T) {
	fbDir := t.TempDir()
	cs := newCodrawServer(t.TempDir(), fbDir)
	ts := httptest.NewServer(cs)
	defer ts.Close()

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers*4)

	for w := 0; w < workers; w++ {
		w := w
		wg.Add(1)
		go func() {
			defer wg.Done()
			board := fmt.Sprintf("fresh-%d", w%3)
			// Concurrent GET on fresh board triggers seedScene concurrently.
			resp, err := http.Get(ts.URL + "/board/" + board + "/scene")
			if err != nil {
				errs <- err
				return
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				errs <- fmt.Errorf("GET /board/%s/scene status=%d body=%s", board, resp.StatusCode, string(body))
				return
			}
			var scene map[string]any
			if err := json.Unmarshal(body, &scene); err != nil {
				errs <- fmt.Errorf("GET /board/%s/scene invalid json: %v (%s)", board, err, string(body))
				return
			}

			// Concurrent POST on the same fresh board.
			pResp, err := http.Post(ts.URL+"/board/"+board+"/scene", "application/json", strings.NewReader(fmt.Sprintf(`{"elements":[{"id":"w-%d"}]}`, w)))
			if err != nil {
				errs <- err
				return
			}
			pBody, _ := io.ReadAll(pResp.Body)
			pResp.Body.Close()
			if pResp.StatusCode != http.StatusOK {
				errs <- fmt.Errorf("POST /board/%s/scene status=%d body=%s", board, pResp.StatusCode, string(pBody))
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

func TestWave2_BUG14_CodrawFeedbackAndUTF8Truncation(t *testing.T) {
	fbDir := t.TempDir()
	cs := newCodrawServer(t.TempDir(), fbDir)

	for _, p := range []string{"/feedback", "/board/b1/feedback"} {
		for _, bad := range []string{"{bad", "null", `{}`, `{"text":null}`, `{"text":42}`, `{"text":"  "}`} {
			rr := httptest.NewRecorder()
			cs.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, p, strings.NewReader(bad)))
			if rr.Code != http.StatusBadRequest {
				t.Fatalf("POST %s body=%q status=%d, want 400", p, bad, rr.Code)
			}
		}
		// Positive control
		okRR := httptest.NewRecorder()
		cs.ServeHTTP(okRR, httptest.NewRequest(http.MethodPost, p, strings.NewReader(`{"text":"valid note"}`)))
		if okRR.Code != http.StatusOK {
			t.Fatalf("valid POST %s status=%d", p, okRR.Code)
		}
	}

	// Ensure "<nil>" was never written.
	for _, f := range []string{cs.inboxPath(""), cs.inboxPath("b1")} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "<nil>") {
			t.Fatalf("inbox %s contains <nil>: %s", f, string(b))
		}
	}

	// UTF-8 rune-safe truncation in serve/ls.go (max 22 runes, slices at 21 + "…").
	emojiNote := "12345678901234567890🚀🔥✨" // 20 ASCII + 3 4-byte emojis = 23 runes
	var buf bytes.Buffer
	formatLiveDocs(&buf, []*liveDoc{{Port: 33333, Pages: 1, Note: emojiNote, Dir: "/tmp/doc"}}, 1000)
	out := buf.String()
	if !utf8.ValidString(out) {
		t.Fatalf("formatLiveDocs produced invalid UTF-8: %q", out)
	}
	if !strings.Contains(out, "12345678901234567890🚀…") {
		t.Fatalf("expected rune-safe truncation preserving 🚀, got:\n%s", out)
	}
}

func TestWave2_Blocker3_MarkSeenAndCodrawPersistenceErrors(t *testing.T) {
	dir := t.TempDir()
	fbDir := filepath.Join(dir, "feedback")
	if err := os.MkdirAll(fbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	srv := &server{artifactDir: dir, feedbackDir: fbDir, port: 33333}
	srv.touch()
	ts := httptest.NewServer(srv)
	defer ts.Close()

	// 1. Malformed JSON and null on /mark-seen return 400 and preserve lastseen.json.
	lastseenPath := filepath.Join(fbDir, "lastseen.json")
	if err := os.WriteFile(lastseenPath, []byte(`{"seen_ts":42}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"{bad", "null", "[]"} {
		resp, err := http.Post(ts.URL+"/mark-seen", "application/json", strings.NewReader(bad))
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
	emptyResp, err := http.Post(ts.URL+"/mark-seen", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	emptyResp.Body.Close()
	if emptyResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /mark-seen empty body status=%d, want 200", emptyResp.StatusCode)
	}
	okResp, err := http.Post(ts.URL+"/mark-seen", "application/json", strings.NewReader(`{"seen_ts":99}`))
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

	// 2. Read-only (0555) feedbackDir causes /mark-seen, codraw /scene, /board/<id>/scene, and /feedback to return 500.
	cs := newCodrawServer(t.TempDir(), fbDir)
	cts := httptest.NewServer(cs)
	defer cts.Close()

	t.Cleanup(func() {
		_ = os.Chmod(fbDir, 0o755)
	})
	if err := os.Chmod(fbDir, 0o555); err != nil {
		t.Fatal(err)
	}

	roMark, err := http.Post(ts.URL+"/mark-seen", "application/json", strings.NewReader(`{"seen_ts":100}`))
	if err != nil {
		t.Fatal(err)
	}
	roMarkBody, _ := io.ReadAll(roMark.Body)
	roMark.Body.Close()
	if roMark.StatusCode != http.StatusInternalServerError || !strings.Contains(string(roMarkBody), `"ok":false`) {
		t.Fatalf("POST /mark-seen on 0555 dir status=%d body=%s, want 500 ok:false", roMark.StatusCode, string(roMarkBody))
	}

	for _, tc := range []struct {
		path string
		body string
	}{
		{"/scene", `{"elements":[{"id":"e1"}]}`},
		{"/board/b1/scene", `{"elements":[{"id":"e2"}]}`},
		{"/feedback", `{"text":"cannot persist"}`},
		{"/board/b1/feedback", `{"text":"cannot persist"}`},
	} {
		resp, err := http.Post(cts.URL+tc.path, "application/json", strings.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusInternalServerError || !strings.Contains(string(raw), `"ok":false`) {
			t.Fatalf("codraw POST %s on 0555 dir status=%d body=%s, want 500 ok:false", tc.path, resp.StatusCode, string(raw))
		}
	}
}
