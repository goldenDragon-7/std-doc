package serve

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"stddoc/pkg/stddocserve"
)

func TestStandaloneD064_HostGuard_Token_Headers_And_KeyPersistence(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "index.html"), "<!doctype html><html><head><script src=\"/lib/style-lock.js\"></script></head><body><h1>Doc</h1></body></html>")
	writeFile(t, filepath.Join(dir, "diagram.svg"), `<svg xmlns="http://www.w3.org/2000/svg"><text>x</text></svg>`)
	writeFile(t, filepath.Join(dir, "style.css"), "body{color:#111}")

	libRoot := t.TempDir()
	writeFile(t, filepath.Join(libRoot, "lib", "feedback.js"), "// fb")
	fbDir := filepath.Join(dir, "feedback")
	_ = os.MkdirAll(fbDir, 0o755)

	stateDir := t.TempDir()
	keyPath := standaloneSandboxKeyPath(stateDir)
	secret1, err := stddocserve.LoadOrFallbackSandboxSecret(keyPath)
	if err != nil {
		t.Fatal(err)
	}

	srv := &server{
		artifactDir:    dir,
		feedbackDir:    fbDir,
		clientDir:      filepath.Join(libRoot, "lib"),
		port:           0,
		sandboxKeyPath: keyPath,
		sandboxSecret:  secret1,
	}
	srv.touch()
	ts := httptest.NewServer(srv)
	defer ts.Close()
	u, _ := url.Parse(ts.URL)
	port := u.Port()
	client := &http.Client{Timeout: 5 * time.Second}

	// 1. Foreign Host: -> 421 Misdirected Request.
	reqBadHost, _ := http.NewRequest(http.MethodGet, ts.URL+"/index.html", nil)
	reqBadHost.Host = "evil.rebind.invalid:" + port
	respBadHost, err := client.Do(reqBadHost)
	if err != nil {
		t.Fatal(err)
	}
	respBadHost.Body.Close()
	if respBadHost.StatusCode != http.StatusMisdirectedRequest {
		t.Fatalf("foreign Host status=%d, want 421", respBadHost.StatusCode)
	}

	// 2. Foreign Origin -> 403 Forbidden.
	reqBadOrig, _ := http.NewRequest(http.MethodPost, ts.URL+"/feedback", strings.NewReader(`{"comments":[]}`))
	reqBadOrig.Header.Set("Origin", "https://evil.example")
	reqBadOrig.Header.Set("Content-Type", "application/json")
	respBadOrig, err := client.Do(reqBadOrig)
	if err != nil {
		t.Fatal(err)
	}
	respBadOrig.Body.Close()
	if respBadOrig.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign Origin status=%d, want 403", respBadOrig.StatusCode)
	}

	// 3. Origin: null without token -> 403 Forbidden.
	reqNullNoTok, _ := http.NewRequest(http.MethodPost, ts.URL+"/feedback", strings.NewReader(`{"comments":[]}`))
	reqNullNoTok.Header.Set("Origin", "null")
	reqNullNoTok.Header.Set("Content-Type", "application/json")
	respNullNoTok, err := client.Do(reqNullNoTok)
	if err != nil {
		t.Fatal(err)
	}
	respNullNoTok.Body.Close()
	if respNullNoTok.StatusCode != http.StatusForbidden {
		t.Fatalf("Origin: null without token status=%d, want 403", respNullNoTok.StatusCode)
	}

	// 4. Origin: null WITH valid X-StdDoc-Token -> 200 OK.
	tok := stddocserve.ComputeSlugToken(secret1, standaloneSandboxSlug)
	reqNullValid, _ := http.NewRequest(http.MethodPost, ts.URL+"/feedback", strings.NewReader(`{"comments":[{"id":"c1","comment":"hi"}]}`))
	reqNullValid.Header.Set("Origin", "null")
	reqNullValid.Header.Set("X-StdDoc-Token", tok)
	reqNullValid.Header.Set("Content-Type", "application/json")
	respNullValid, err := client.Do(reqNullValid)
	if err != nil {
		t.Fatal(err)
	}
	respNullValid.Body.Close()
	if respNullValid.StatusCode != http.StatusOK || respNullValid.Header.Get("Access-Control-Allow-Origin") != "null" {
		t.Fatalf("Origin: null with valid token status=%d ACAO=%q", respNullValid.StatusCode, respNullValid.Header.Get("Access-Control-Allow-Origin"))
	}

	// 5. HTML & SVG carry exact CSP, COOP, Referrer-Policy, nosniff; HTML includes shim before style-lock.js.
	for _, p := range []string{"/index.html", "/diagram.svg"} {
		respDoc, err := client.Get(ts.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		bodyDoc, _ := io.ReadAll(respDoc.Body)
		respDoc.Body.Close()
		if respDoc.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status=%d", p, respDoc.StatusCode)
		}
		csp := respDoc.Header.Get("Content-Security-Policy")
		if csp != stddocserve.SandboxCSP || strings.Contains(csp, "allow-same-origin") {
			t.Fatalf("GET %s CSP=%q", p, csp)
		}
		if respDoc.Header.Get("Cross-Origin-Opener-Policy") != "same-origin" ||
			respDoc.Header.Get("Referrer-Policy") != "no-referrer" ||
			respDoc.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("GET %s missing security headers: %+v", p, respDoc.Header)
		}
		if strings.HasSuffix(p, ".html") {
			s := string(bodyDoc)
			if !strings.Contains(s, `id="stddoc-sandbox-bridge"`) || !strings.Contains(s, tok) {
				t.Fatalf("GET %s missing sandbox bridge or token", p)
			}
			if strings.Index(s, `id="stddoc-sandbox-bridge"`) > strings.Index(s, `/lib/style-lock.js`) {
				t.Fatalf("stddoc-sandbox-bridge must precede /lib/style-lock.js")
			}
		}
	}

	// Static CSS & /lib/* get Referrer-Policy and nosniff without breaking sandboxed pages.
	for _, ap := range []string{"/style.css", "/lib/feedback.js"} {
		reqA, _ := http.NewRequest(http.MethodGet, ts.URL+ap, nil)
		reqA.Header.Set("Origin", "null")
		reqA.Header.Set("Sec-Fetch-Site", "cross-site")
		respA, err := client.Do(reqA)
		if err != nil {
			t.Fatal(err)
		}
		respA.Body.Close()
		if respA.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status=%d", ap, respA.StatusCode)
		}
		if respA.Header.Get("Referrer-Policy") != "no-referrer" || respA.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("asset %s missing base security headers: %+v", ap, respA.Header)
		}
	}

	// 6. Key file is 0600 and persists across restarts.
	fi, err := os.Stat(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("key perms=%o, want 0600", fi.Mode().Perm())
	}
	secret2, err := stddocserve.LoadOrFallbackSandboxSecret(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if stddocserve.ComputeSlugToken(secret2, standaloneSandboxSlug) != tok {
		t.Fatalf("token changed across restart")
	}

	// 7. BindAll=true allows non-loopback Host.
	srvAll := &server{
		artifactDir:   dir,
		feedbackDir:   fbDir,
		clientDir:     filepath.Join(libRoot, "lib"),
		bindAll:       true,
		sandboxSecret: secret1,
	}
	srvAll.touch()
	tsAll := httptest.NewServer(srvAll)
	defer tsAll.Close()
	reqAll, _ := http.NewRequest(http.MethodGet, tsAll.URL+"/info", nil)
	reqAll.Host = "my-lan.example:33333"
	respAll, err := client.Do(reqAll)
	if err != nil {
		t.Fatal(err)
	}
	respAll.Body.Close()
	if respAll.StatusCode != http.StatusOK {
		t.Fatalf("BindAll non-loopback Host status=%d, want 200", respAll.StatusCode)
	}

	// 8. Sec-Fetch-Site: cross-site and wrong-slug token are rejected 403.
	reqCrossSite, _ := http.NewRequest(http.MethodPost, ts.URL+"/feedback", strings.NewReader(`{"comments":[]}`))
	reqCrossSite.Header.Set("Sec-Fetch-Site", "cross-site")
	reqCrossSite.Header.Set("Content-Type", "application/json")
	respCrossSite, err := client.Do(reqCrossSite)
	if err != nil {
		t.Fatal(err)
	}
	respCrossSite.Body.Close()
	if respCrossSite.StatusCode != http.StatusForbidden {
		t.Fatalf("Sec-Fetch-Site: cross-site POST /feedback status=%d, want 403", respCrossSite.StatusCode)
	}

	wrongSlugTok := stddocserve.ComputeSlugToken(secret1, "other-doc")
	reqWrongTok, _ := http.NewRequest(http.MethodPost, ts.URL+"/feedback", strings.NewReader(`{"comments":[]}`))
	reqWrongTok.Header.Set("Origin", "null")
	reqWrongTok.Header.Set("X-StdDoc-Token", wrongSlugTok)
	reqWrongTok.Header.Set("Content-Type", "application/json")
	respWrongTok, err := client.Do(reqWrongTok)
	if err != nil {
		t.Fatal(err)
	}
	respWrongTok.Body.Close()
	if respWrongTok.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong-slug token POST /feedback status=%d, want 403", respWrongTok.StatusCode)
	}

	// 9. Query-param ?stddoc_token= is rejected on standalone /feedback and /info.
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/feedback?stddoc_token=" + tok, `{"comments":[]}`},
		{http.MethodGet, "/info?stddoc_token=" + tok, ""},
	} {
		var rBody io.Reader
		if tc.body != "" {
			rBody = strings.NewReader(tc.body)
		}
		reqQ, _ := http.NewRequest(tc.method, ts.URL+tc.path, rBody)
		reqQ.Header.Set("Origin", "null")
		if tc.body != "" {
			reqQ.Header.Set("Content-Type", "application/json")
		}
		respQ, err := client.Do(reqQ)
		if err != nil {
			t.Fatal(err)
		}
		respQ.Body.Close()
		if respQ.StatusCode != http.StatusForbidden {
			t.Fatalf("%s %s with ?stddoc_token= status=%d, want 403", tc.method, tc.path, respQ.StatusCode)
		}
	}

	// 10. CORS-simple Content-Type: text/plain on POST /feedback -> 415 (same-origin or verified null), 403 when cross-origin.
	reqPlainSame, _ := http.NewRequest(http.MethodPost, ts.URL+"/feedback", strings.NewReader(`{"comments":[]}`))
	reqPlainSame.Header.Set("Content-Type", "text/plain")
	respPlainSame, err := client.Do(reqPlainSame)
	if err != nil {
		t.Fatal(err)
	}
	respPlainSame.Body.Close()
	if respPlainSame.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("same-origin text/plain POST /feedback status=%d, want 415", respPlainSame.StatusCode)
	}

	reqPlainNull, _ := http.NewRequest(http.MethodPost, ts.URL+"/feedback", strings.NewReader(`{"comments":[]}`))
	reqPlainNull.Header.Set("Origin", "null")
	reqPlainNull.Header.Set("X-StdDoc-Token", tok)
	reqPlainNull.Header.Set("Content-Type", "text/plain; charset=utf-8")
	respPlainNull, err := client.Do(reqPlainNull)
	if err != nil {
		t.Fatal(err)
	}
	respPlainNull.Body.Close()
	if respPlainNull.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("Origin: null text/plain POST /feedback status=%d, want 415", respPlainNull.StatusCode)
	}

	reqPlainCross, _ := http.NewRequest(http.MethodPost, ts.URL+"/feedback", strings.NewReader(`{"comments":[]}`))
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

	// 11. OPTIONS preflight with Origin: null + valid token (204) / invalid token (403).
	for _, tc := range []struct {
		name string
		tok  string
		want int
	}{
		{"valid_token", tok, http.StatusNoContent},
		{"invalid_token", wrongSlugTok, http.StatusForbidden},
	} {
		reqOpt, _ := http.NewRequest(http.MethodOptions, ts.URL+"/feedback", nil)
		reqOpt.Header.Set("Origin", "null")
		reqOpt.Header.Set("X-StdDoc-Token", tc.tok)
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

	// 12. Existing 0644 key file permissions are tightened to 0600 on load.
	looseKey := standaloneSandboxKeyPath(t.TempDir())
	if err := os.WriteFile(looseKey, []byte(strings.Repeat("ef", 32)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(looseKey, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := stddocserve.LoadOrFallbackSandboxSecret(looseKey); err != nil {
		t.Fatalf("LoadOrFallbackSandboxSecret looseKey: %v", err)
	}
	if fiLoose, err := os.Stat(looseKey); err != nil {
		t.Fatal(err)
	} else if fiLoose.Mode().Perm() != 0o600 {
		t.Fatalf("loose key permissions after load = %o, want 0600", fiLoose.Mode().Perm())
	}

	// 13. Standalone symlink or corrupt key path fails loudly (never silently falls back).
	symDir := t.TempDir()
	realKey := filepath.Join(symDir, "real.key")
	if err := os.WriteFile(realKey, []byte(strings.Repeat("ab", 32)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	symKey := filepath.Join(symDir, "stddoc-sandbox.key")
	if err := os.Symlink(realKey, symKey); err == nil {
		srvSym := &server{
			artifactDir:    dir,
			feedbackDir:    fbDir,
			clientDir:      filepath.Join(libRoot, "lib"),
			sandboxKeyPath: symKey,
		}
		if _, err := srvSym.ensureSandboxSecret(); err == nil {
			t.Fatalf("expected symlinked sandboxKeyPath in standalone server to fail loudly")
		}
		tsSym := httptest.NewServer(srvSym)
		respSym, err := client.Get(tsSym.URL + "/index.html")
		tsSym.Close()
		if err != nil {
			t.Fatal(err)
		}
		respSym.Body.Close()
		if respSym.StatusCode != http.StatusInternalServerError {
			t.Fatalf("symlinked sandboxKeyPath HTTP status=%d, want 500 fail-closed", respSym.StatusCode)
		}
	}
	corruptKey := filepath.Join(t.TempDir(), "stddoc-sandbox.key")
	if err := os.WriteFile(corruptKey, []byte("not-hex\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	srvCorrupt := &server{
		artifactDir:    dir,
		feedbackDir:    fbDir,
		clientDir:      filepath.Join(libRoot, "lib"),
		sandboxKeyPath: corruptKey,
	}
	if _, err := srvCorrupt.ensureSandboxSecret(); err == nil {
		t.Fatalf("expected corrupt sandboxKeyPath in standalone server to fail loudly")
	}
}
