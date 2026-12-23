package serve

import (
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

func TestServeB7_CORSAndCrossOriginProtection(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "index.html"), "<html><head></head><body>doc</body></html>")
	fbDir := filepath.Join(dir, "feedback")
	_ = os.MkdirAll(fbDir, 0o755)
	libRoot := t.TempDir()
	writeFile(t, filepath.Join(libRoot, "lib", "feedback.js"), "// fb")

	srv := &server{
		artifactDir: dir,
		feedbackDir: fbDir,
		clientDir:   filepath.Join(libRoot, "lib"),
		port:        33333,
	}
	srv.touch()
	ts := httptest.NewServer(srv)
	defer ts.Close()
	tsURL, _ := url.Parse(ts.URL)
	tsPort := tsURL.Port()

	// Disallowed origin POST -> 403, no ACAO, nothing written.
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/feedback", strings.NewReader(`{"comments":[{"text":"evil"}]}`))
	req.Header.Set("Origin", "https://evil.example")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("disallowed POST status=%d, want 403", resp.StatusCode)
	}
	if acao := resp.Header.Get("Access-Control-Allow-Origin"); acao != "" {
		t.Fatalf("disallowed POST emitted ACAO=%q", acao)
	}
	if !strings.Contains(string(body), "cross-origin write forbidden") {
		t.Fatalf("unexpected body: %s", string(body))
	}

	// Disallowed OPTIONS -> 403.
	optEvil, _ := http.NewRequest(http.MethodOptions, ts.URL+"/feedback", nil)
	optEvil.Header.Set("Origin", "https://evil.example")
	optEvilResp, err := http.DefaultClient.Do(optEvil)
	if err != nil {
		t.Fatal(err)
	}
	optEvilResp.Body.Close()
	if optEvilResp.StatusCode != http.StatusForbidden {
		t.Fatalf("disallowed OPTIONS status=%d, want 403", optEvilResp.StatusCode)
	}

	// Cross-port loopback origin -> 403.
	optCrossPort, _ := http.NewRequest(http.MethodOptions, ts.URL+"/feedback", nil)
	optCrossPort.Header.Set("Origin", "http://localhost:5173")
	optCrossResp, err := http.DefaultClient.Do(optCrossPort)
	if err != nil {
		t.Fatal(err)
	}
	optCrossResp.Body.Close()
	if optCrossResp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-port loopback OPTIONS status=%d, want 403", optCrossResp.StatusCode)
	}

	// Allowed same-port loopback origin -> echoed + Vary: Origin + 204.
	wantOrigin := "http://localhost:" + tsPort
	optOk, _ := http.NewRequest(http.MethodOptions, ts.URL+"/feedback", nil)
	optOk.Header.Set("Origin", wantOrigin)
	optOkResp, err := http.DefaultClient.Do(optOk)
	if err != nil {
		t.Fatal(err)
	}
	optOkResp.Body.Close()
	if optOkResp.StatusCode != http.StatusNoContent {
		t.Fatalf("allowed OPTIONS status=%d, want 204", optOkResp.StatusCode)
	}
	if got := optOkResp.Header.Get("Access-Control-Allow-Origin"); got != wantOrigin {
		t.Fatalf("ACAO=%q, want %s", got, wantOrigin)
	}
}

func TestServeB8_SymlinkEscapeRefused(t *testing.T) {
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	writeFile(t, secret, "SECRET-DATA")

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "index.html"), "<html><body>ok</body></html>")
	if err := os.Symlink(secret, filepath.Join(dir, "escape.txt")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}

	srv := &server{artifactDir: dir, feedbackDir: filepath.Join(dir, "feedback"), port: 33333}
	srv.touch()
	ts := httptest.NewServer(srv)
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/escape.txt")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("GET /escape.txt status=%d, want 403", resp.StatusCode)
	}
	if strings.Contains(string(b), "SECRET-DATA") {
		t.Fatalf("symlink escape leaked secret data")
	}
}

func TestServeB29_ConcurrentFeedbackWrites(t *testing.T) {
	dir := t.TempDir()
	fbDir := filepath.Join(dir, "feedback")
	_ = os.MkdirAll(fbDir, 0o755)
	srv := &server{artifactDir: dir, feedbackDir: fbDir, port: 33333}
	srv.touch()
	ts := httptest.NewServer(srv)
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
				payload := fmt.Sprintf(`{"comments":[{"id":"s-%d-%d","text":"ok"}]}`, w, j)
				resp, err := http.Post(ts.URL+"/feedback", "application/json", strings.NewReader(payload))
				if err != nil {
					errs <- err
					return
				}
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					errs <- fmt.Errorf("status=%d", resp.StatusCode)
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

	raw, err := os.ReadFile(filepath.Join(fbDir, "inbox.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != workers*perWorker {
		t.Fatalf("want %d lines, got %d", workers*perWorker, len(lines))
	}
	for i, ln := range lines {
		var obj map[string]any
		if err := json.Unmarshal([]byte(ln), &obj); err != nil {
			t.Fatalf("line %d invalid json: %v", i, err)
		}
	}
}

func TestServeB30_StrongETagAndIdenticalMtimeChange(t *testing.T) {
	dir := t.TempDir()
	idx := filepath.Join(dir, "index.html")
	writeFile(t, idx, "<html><body>alpha</body></html>")
	fixed := time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC)
	if err := os.Chtimes(idx, fixed, fixed); err != nil {
		t.Fatal(err)
	}

	srv := &server{artifactDir: dir, feedbackDir: filepath.Join(dir, "feedback"), port: 33333}
	srv.touch()
	ts := httptest.NewServer(srv)
	defer ts.Close()

	g1, err := http.Get(ts.URL + "/index.html")
	if err != nil {
		t.Fatal(err)
	}
	g1.Body.Close()
	h1, err := http.Head(ts.URL + "/index.html")
	if err != nil {
		t.Fatal(err)
	}
	h1.Body.Close()
	etag1 := g1.Header.Get("ETag")
	if len(etag1) != 18 || etag1 != h1.Header.Get("ETag") {
		t.Fatalf("unexpected ETag get=%q head=%q", etag1, h1.Header.Get("ETag"))
	}

	writeFile(t, idx, "<html><body>bravo</body></html>")
	if err := os.Chtimes(idx, fixed, fixed); err != nil {
		t.Fatal(err)
	}
	h2, err := http.Head(ts.URL + "/index.html")
	if err != nil {
		t.Fatal(err)
	}
	h2.Body.Close()
	etag2 := h2.Header.Get("ETag")
	if etag2 == "" || etag2 == etag1 {
		t.Fatalf("expected changed ETag with identical mtime; before=%q after=%q", etag1, etag2)
	}
}
