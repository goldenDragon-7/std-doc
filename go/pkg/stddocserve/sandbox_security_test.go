package stddocserve

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestD064_HostGuard_OriginNullToken_Headers_And_KeyPersistence(t *testing.T) {
	stateRoot := t.TempDir()
	libDir := makeFakeLibDir(t)

	h1, err := NewHost(Config{StateRoot: stateRoot, LibDir: libDir})
	if err != nil {
		t.Fatal(err)
	}
	docDir := makeDocDir(t, "sec-doc", "<p>sandboxed</p>")
	if err := os.WriteFile(filepath.Join(docDir, "diagram.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg"><text>hi</text></svg>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(docDir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(docDir, "assets", "app.css"), []byte("body{color:#fff}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := h1.Mount(MountOptions{Dir: docDir, Slug: "sec-doc", Recursive: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := h1.Mount(MountOptions{Dir: docDir, Slug: "other-doc", Recursive: true}); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(h1.Handler())
	defer ts.Close()
	u, _ := url.Parse(ts.URL)
	port := u.Port()
	client := &http.Client{Timeout: 5 * time.Second}

	// 1. Foreign Host: -> 421 Misdirected Request (stops DNS rebinding).
	for _, badHost := range []string{
		"evil.attacker.invalid:" + port,
		"evil.attacker.invalid",
		"127.0.0.1:9999",
		"127.0.0.2:" + port,
	} {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/d/sec-doc/index.html", nil)
		req.Host = badHost
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusMisdirectedRequest {
			t.Fatalf("Host=%q returned %d, want 421 Misdirected Request", badHost, resp.StatusCode)
		}
	}
	// Positive control: valid loopback Hosts pass.
	for _, goodHost := range []string{"127.0.0.1:" + port, "localhost:" + port, "[::1]:" + port} {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/health", nil)
		req.Host = goodHost
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("valid loopback Host=%q returned %d, want 200", goodHost, resp.StatusCode)
		}
	}

	// 2. Foreign Origin / Sec-Fetch-Site -> 403 Forbidden.
	reqEvilOrig, _ := http.NewRequest(http.MethodPost, ts.URL+"/d/sec-doc/feedback", strings.NewReader(`{"comments":[]}`))
	reqEvilOrig.Header.Set("Origin", "https://evil.example")
	reqEvilOrig.Header.Set("Content-Type", "application/json")
	respEvilOrig, err := client.Do(reqEvilOrig)
	if err != nil {
		t.Fatal(err)
	}
	respEvilOrig.Body.Close()
	if respEvilOrig.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign Origin POST status=%d, want 403", respEvilOrig.StatusCode)
	}

	reqCrossSite, _ := http.NewRequest(http.MethodPost, ts.URL+"/d/sec-doc/feedback", strings.NewReader(`{"comments":[]}`))
	reqCrossSite.Header.Set("Sec-Fetch-Site", "cross-site")
	reqCrossSite.Header.Set("Content-Type", "application/json")
	respCrossSite, err := client.Do(reqCrossSite)
	if err != nil {
		t.Fatal(err)
	}
	respCrossSite.Body.Close()
	if respCrossSite.StatusCode != http.StatusForbidden {
		t.Fatalf("Sec-Fetch-Site=cross-site POST status=%d, want 403", respCrossSite.StatusCode)
	}

	// 3. Origin: null without valid X-StdDoc-Token -> 403 Forbidden.
	reqNullNoTok, _ := http.NewRequest(http.MethodPost, ts.URL+"/d/sec-doc/feedback", strings.NewReader(`{"comments":[]}`))
	reqNullNoTok.Header.Set("Origin", "null")
	reqNullNoTok.Header.Set("Content-Type", "application/json")
	respNullNoTok, err := client.Do(reqNullNoTok)
	if err != nil {
		t.Fatal(err)
	}
	respNullNoTok.Body.Close()
	if respNullNoTok.StatusCode != http.StatusForbidden {
		t.Fatalf("Origin: null without token POST status=%d, want 403", respNullNoTok.StatusCode)
	}

	// Cross-slug token must ALSO be rejected with 403.
	otherTok := h1.SlugToken("other-doc")
	reqWrongTok, _ := http.NewRequest(http.MethodPost, ts.URL+"/d/sec-doc/feedback", strings.NewReader(`{"comments":[]}`))
	reqWrongTok.Header.Set("Origin", "null")
	reqWrongTok.Header.Set("X-StdDoc-Token", otherTok)
	reqWrongTok.Header.Set("Content-Type", "application/json")
	respWrongTok, err := client.Do(reqWrongTok)
	if err != nil {
		t.Fatal(err)
	}
	respWrongTok.Body.Close()
	if respWrongTok.StatusCode != http.StatusForbidden {
		t.Fatalf("Origin: null with wrong-slug token status=%d, want 403", respWrongTok.StatusCode)
	}

	// 4. Origin: null WITH valid X-StdDoc-Token -> 200 OK (and EventSource ?stddoc_token= -> 200 OK).
	secTok := h1.SlugToken("sec-doc")
	if secTok == "" {
		t.Fatal("expected non-empty SlugToken")
	}
	reqNullValid, _ := http.NewRequest(http.MethodPost, ts.URL+"/d/sec-doc/feedback", strings.NewReader(`{"comments":[{"id":"c1","comment":"ok"}]}`))
	reqNullValid.Header.Set("Origin", "null")
	reqNullValid.Header.Set("X-StdDoc-Token", secTok)
	reqNullValid.Header.Set("Content-Type", "application/json")
	respNullValid, err := client.Do(reqNullValid)
	if err != nil {
		t.Fatal(err)
	}
	respNullValid.Body.Close()
	if respNullValid.StatusCode != http.StatusOK {
		t.Fatalf("Origin: null with valid X-StdDoc-Token POST status=%d, want 200", respNullValid.StatusCode)
	}
	if got := respNullValid.Header.Get("Access-Control-Allow-Origin"); got != "null" {
		t.Fatalf("verified Origin: null callback ACAO=%q, want \"null\"", got)
	}

	// EventSource ?stddoc_token= check.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	reqSSE, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/d/sec-doc/events?stddoc_token="+secTok, nil)
	reqSSE.Header.Set("Origin", "null")
	respSSE, err := client.Do(reqSSE)
	if err != nil {
		t.Fatal(err)
	}
	respSSE.Body.Close()
	if respSSE.StatusCode != http.StatusOK || respSSE.Header.Get("Access-Control-Allow-Origin") != "null" {
		t.Fatalf("EventSource Origin: null with ?stddoc_token= status=%d ACAO=%q", respSSE.StatusCode, respSSE.Header.Get("Access-Control-Allow-Origin"))
	}

	// 5. Served HTML/SVG carry exact CSP, COOP, Referrer-Policy, nosniff + opaque-origin shim.
	for _, docPath := range []string{"/d/sec-doc/index.html", "/d/sec-doc/diagram.svg"} {
		respDoc, err := client.Get(ts.URL + docPath)
		if err != nil {
			t.Fatal(err)
		}
		bodyDoc, _ := io.ReadAll(respDoc.Body)
		respDoc.Body.Close()
		if respDoc.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status=%d", docPath, respDoc.StatusCode)
		}
		csp := respDoc.Header.Get("Content-Security-Policy")
		if csp != SandboxCSP || strings.Contains(csp, "allow-same-origin") {
			t.Fatalf("GET %s CSP=%q, want %q without allow-same-origin", docPath, csp, SandboxCSP)
		}
		if !strings.Contains(csp, "allow-popups") || !strings.Contains(csp, "allow-popups-to-escape-sandbox") {
			t.Fatalf("GET %s CSP=%q missing popup allowances", docPath, csp)
		}
		if got := respDoc.Header.Get("Cross-Origin-Opener-Policy"); got != "same-origin" {
			t.Fatalf("GET %s COOP=%q, want same-origin", docPath, got)
		}
		if got := respDoc.Header.Get("Referrer-Policy"); got != "no-referrer" {
			t.Fatalf("GET %s Referrer-Policy=%q, want no-referrer", docPath, got)
		}
		if got := respDoc.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("GET %s X-Content-Type-Options=%q, want nosniff", docPath, got)
		}
		if strings.HasSuffix(docPath, ".html") {
			htmlStr := string(bodyDoc)
			if !strings.Contains(htmlStr, `id="stddoc-sandbox-bridge"`) || !strings.Contains(htmlStr, secTok) {
				t.Fatalf("GET %s missing stddoc-sandbox-bridge shim or slug token", docPath)
			}
			// Bridge must appear before stddoc-host-config and style-lock.js so storage shims apply first.
			bIdx := strings.Index(htmlStr, `id="stddoc-sandbox-bridge"`)
			sIdx := strings.Index(htmlStr, `/lib/style-lock.js`)
			if sIdx >= 0 && bIdx > sIdx {
				t.Fatalf("stddoc-sandbox-bridge (idx=%d) must precede style-lock.js (idx=%d)", bIdx, sIdx)
			}
		}
	}

	// Static assets (/d/<slug>/assets/*, /lib/*, /favicon.ico) allow read-only GET with nosniff + no-referrer.
	for _, assetPath := range []string{"/d/sec-doc/assets/app.css", "/lib/feedback.js", "/favicon.ico"} {
		reqA, _ := http.NewRequest(http.MethodGet, ts.URL+assetPath, nil)
		reqA.Header.Set("Origin", "null")
		reqA.Header.Set("Sec-Fetch-Site", "cross-site")
		respA, err := client.Do(reqA)
		if err != nil {
			t.Fatal(err)
		}
		respA.Body.Close()
		if respA.StatusCode != http.StatusOK && respA.StatusCode != http.StatusNoContent {
			t.Fatalf("static asset GET %s status=%d", assetPath, respA.StatusCode)
		}
		if got := respA.Header.Get("Referrer-Policy"); got != "no-referrer" {
			t.Fatalf("static asset %s Referrer-Policy=%q, want no-referrer", assetPath, got)
		}
		if got := respA.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("static asset %s X-Content-Type-Options=%q, want nosniff", assetPath, got)
		}
	}

	// 6. stddoc-sandbox.key created with 0600 perms and survives restart.
	keyPath := filepath.Join(stateRoot, "stddoc-sandbox.key")
	fi, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("stat %s: %v", keyPath, err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("key permissions = %o, want 0600", fi.Mode().Perm())
	}
	h2, err := NewHost(Config{StateRoot: stateRoot, LibDir: libDir})
	if err != nil {
		t.Fatalf("restart NewHost: %v", err)
	}
	if h2.SlugToken("sec-doc") != secTok {
		t.Fatalf("SlugToken changed across restart: before=%s after=%s", secTok, h2.SlugToken("sec-doc"))
	}

	// 7. Symlink at keyPath is refused; read-only StateRoot falls back to ephemeral secret.
	symDir := t.TempDir()
	realKey := filepath.Join(symDir, "real.key")
	_ = os.WriteFile(realKey, []byte(strings.Repeat("ab", 32)+"\n"), 0o600)
	symPath := filepath.Join(symDir, "stddoc-sandbox.key")
	if os.Symlink(realKey, symPath) == nil {
		if _, err := LoadOrCreateSandboxSecret(symPath); err == nil {
			t.Fatalf("expected symlinked sandbox key to be refused")
		}
	}
	roDir := t.TempDir()
	if err := os.Chmod(roDir, 0o555); err == nil {
		t.Cleanup(func() { _ = os.Chmod(roDir, 0o755) })
		roHost, err := NewHost(Config{StateRoot: roDir, LibDir: libDir})
		if err != nil {
			t.Fatalf("expected read-only StateRoot to fall back to ephemeral secret, got err=%v", err)
		}
		if roHost.SlugToken("x") == "" {
			t.Fatalf("expected non-empty ephemeral SlugToken on read-only StateRoot")
		}
	}

	// 8. Query-param ?stddoc_token= is ONLY accepted on GET /events (never /feedback, /info, or /api/v1/inbox/*).
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/d/sec-doc/feedback?stddoc_token=" + secTok, `{"comments":[]}`},
		{http.MethodGet, "/d/sec-doc/info?stddoc_token=" + secTok, ""},
		{http.MethodGet, "/api/v1/inbox/sec-doc?stddoc_token=" + secTok, ""},
		{http.MethodPost, "/d/sec-doc/events?stddoc_token=" + secTok, ""},
	} {
		var rBody io.Reader
		if tc.body != "" {
			rBody = strings.NewReader(tc.body)
		}
		req, _ := http.NewRequest(tc.method, ts.URL+tc.path, rBody)
		req.Header.Set("Origin", "null")
		if tc.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s %s with ?stddoc_token= status=%d, want 403", tc.method, tc.path, resp.StatusCode)
		}
	}

	// 9. CORS-simple Content-Type: text/plain on POST /feedback -> 415 (same-origin or verified null), 403 when cross-origin.
	reqPlainSame, _ := http.NewRequest(http.MethodPost, ts.URL+"/d/sec-doc/feedback", strings.NewReader(`{"comments":[]}`))
	reqPlainSame.Header.Set("Content-Type", "text/plain")
	respPlainSame, err := client.Do(reqPlainSame)
	if err != nil {
		t.Fatal(err)
	}
	respPlainSame.Body.Close()
	if respPlainSame.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("same-origin text/plain POST /feedback status=%d, want 415", respPlainSame.StatusCode)
	}

	reqPlainNull, _ := http.NewRequest(http.MethodPost, ts.URL+"/d/sec-doc/feedback", strings.NewReader(`{"comments":[]}`))
	reqPlainNull.Header.Set("Origin", "null")
	reqPlainNull.Header.Set("X-StdDoc-Token", secTok)
	reqPlainNull.Header.Set("Content-Type", "text/plain; charset=utf-8")
	respPlainNull, err := client.Do(reqPlainNull)
	if err != nil {
		t.Fatal(err)
	}
	respPlainNull.Body.Close()
	if respPlainNull.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("Origin: null text/plain POST /feedback status=%d, want 415", respPlainNull.StatusCode)
	}

	reqPlainCross, _ := http.NewRequest(http.MethodPost, ts.URL+"/d/sec-doc/feedback", strings.NewReader(`{"comments":[]}`))
	reqPlainCross.Header.Set("Origin", "https://evil.example")
	reqPlainCross.Header.Set("Content-Type", "text/plain")
	respPlainCross, err := client.Do(reqPlainCross)
	if err != nil {
		t.Fatal(err)
	}
	respPlainCross.Body.Close()
	if respPlainCross.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin text/plain POST /feedback status=%d, want 403", respPlainCross.StatusCode)
	}

	// 10. OPTIONS preflight with Origin: null (browser preflight without token, valid token -> 204; invalid token -> 403).
	for _, tc := range []struct {
		name string
		tok  string
		want int
	}{
		{"browser_preflight_no_token", "", http.StatusNoContent},
		{"valid_token", secTok, http.StatusNoContent},
		{"invalid_token", otherTok, http.StatusForbidden},
	} {
		reqOpt, _ := http.NewRequest(http.MethodOptions, ts.URL+"/d/sec-doc/feedback", nil)
		reqOpt.Header.Set("Origin", "null")
		if tc.tok != "" {
			reqOpt.Header.Set("X-StdDoc-Token", tc.tok)
		}
		respOpt, err := client.Do(reqOpt)
		if err != nil {
			t.Fatal(err)
		}
		respOpt.Body.Close()
		if respOpt.StatusCode != tc.want {
			t.Fatalf("OPTIONS Origin: null (%s) status=%d, want %d", tc.name, respOpt.StatusCode, tc.want)
		}
		if tc.want == http.StatusNoContent && respOpt.Header.Get("Access-Control-Allow-Origin") != "null" {
			t.Fatalf("OPTIONS Origin: null (%s) ACAO=%q, want \"null\"", tc.name, respOpt.Header.Get("Access-Control-Allow-Origin"))
		}
	}

	// 11. Existing 0644 key file permissions are tightened to 0600 on load.
	looseDir := t.TempDir()
	looseKey := filepath.Join(looseDir, "stddoc-sandbox.key")
	if err := os.WriteFile(looseKey, []byte(strings.Repeat("cd", 32)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(looseKey, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreateSandboxSecret(looseKey); err != nil {
		t.Fatalf("LoadOrCreateSandboxSecret looseKey: %v", err)
	}
	if fiLoose, err := os.Stat(looseKey); err != nil {
		t.Fatal(err)
	} else if fiLoose.Mode().Perm() != 0o600 {
		t.Fatalf("loose key permissions after load = %o, want 0600", fiLoose.Mode().Perm())
	}

	// 12. IsSandboxDocContentType covers HTML, XHTML, and SVG; CheckLoopbackHost edge cases.
	if !IsSandboxDocContentType("text/html; charset=utf-8") ||
		!IsSandboxDocContentType("application/xhtml+xml; charset=utf-8") ||
		!IsSandboxDocContentType("image/svg+xml") {
		t.Fatalf("expected HTML, XHTML, and SVG to be classified as sandbox doc content types")
	}
	if IsSandboxDocContentType("text/plain") || IsSandboxDocContentType("application/javascript") {
		t.Fatalf("non-document content types must not be classified as sandbox doc content types")
	}
	for _, tc := range []struct {
		host string
		port string
		want bool
	}{
		{"localhost:33333", "33333", true},
		{"[::1]:33333", "33333", true},
		{"[::1]", "33333", true},
		{"localhost", "33333", true},
		{"localhost:9999", "33333", false},
		{"[::1]:9999", "33333", false},
		{"evil.invalid:33333", "33333", false},
		{"127.0.0.1:", "33333", false},
	} {
		r, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1/health", nil)
		r.Host = tc.host
		if got := CheckLoopbackHost(r, tc.port); got != tc.want {
			t.Fatalf("CheckLoopbackHost(%q, %q) = %v, want %v", tc.host, tc.port, got, tc.want)
		}
	}
}

func TestD064_BindAllAllowsNonLoopbackHost(t *testing.T) {
	h, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t), BindAll: true})
	if err != nil {
		t.Fatal(err)
	}
	if addr := h.ListenAddr(33333); addr != "0.0.0.0:33333" {
		t.Fatalf("BindAll ListenAddr=%q, want 0.0.0.0:33333", addr)
	}
	ts := httptest.NewServer(h.Handler())
	defer ts.Close()
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/health", nil)
	req.Host = "lan-box.example:33333"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("BindAll non-loopback Host status=%d, want 200", resp.StatusCode)
	}

	// Default BindAll=false must format 127.0.0.1.
	hDef, err := NewHost(Config{StateRoot: t.TempDir(), LibDir: makeFakeLibDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	if addr := hDef.ListenAddr(33333); addr != fmt.Sprintf("127.0.0.1:%d", 33333) {
		t.Fatalf("default ListenAddr=%q, want 127.0.0.1:33333", addr)
	}
}
