package stddocserve

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	// SandboxCSP isolates served living HTML/SVG documents inside an opaque
	// null origin (strictly NO allow-same-origin) while preserving scripts,
	// forms, and outbound links.
	SandboxCSP = "sandbox allow-scripts allow-forms allow-popups allow-popups-to-escape-sandbox;"

	// SandboxCOOP isolates browsing context groups for served document pages.
	SandboxCOOP = "same-origin"

	// SandboxReferrerPolicy suppresses Referer leakage across origins.
	SandboxReferrerPolicy = "no-referrer"
)

// SetBaseSecurityHeaders applies Referrer-Policy and X-Content-Type-Options: nosniff.
func SetBaseSecurityHeaders(hdr http.Header) {
	hdr.Set("Referrer-Policy", SandboxReferrerPolicy)
	hdr.Set("X-Content-Type-Options", "nosniff")
}

// SetSandboxHeaders applies the universal D-064 document sandbox headers
// (CSP without allow-same-origin, COOP, Referrer-Policy, nosniff).
func SetSandboxHeaders(hdr http.Header) {
	hdr.Set("Content-Security-Policy", SandboxCSP)
	hdr.Set("Cross-Origin-Opener-Policy", SandboxCOOP)
	SetBaseSecurityHeaders(hdr)
}

// IsSandboxDocContentType reports whether ct is an active document type
// (HTML, XHTML, or SVG) that must receive full SandboxHeaders.
func IsSandboxDocContentType(ct string) bool {
	lower := strings.ToLower(ct)
	return strings.Contains(lower, "text/html") ||
		strings.Contains(lower, "application/xhtml+xml") ||
		strings.Contains(lower, "image/svg+xml")
}

func isHTMLContentType(ct string) bool {
	return strings.Contains(strings.ToLower(ct), "text/html")
}

// ComputeSlugToken returns the per-slug HMAC-SHA256 hex token scoping
// opaque-origin (Origin: null) callbacks strictly to the named slug.
func ComputeSlugToken(secret []byte, slug string) string {
	slug = strings.TrimSpace(slug)
	if len(secret) == 0 || slug == "" {
		return ""
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte("stddoc-sandbox-v1:" + slug))
	return hex.EncodeToString(mac.Sum(nil))
}

func isEventsTokenRequest(r *http.Request) bool {
	if r == nil || r.Method != http.MethodGet || r.URL == nil {
		return false
	}
	p := path.Clean(r.URL.Path)
	return p == "/events" || strings.HasSuffix(p, "/events")
}

// VerifySlugTokenRequest verifies X-StdDoc-Token (or ?stddoc_token= strictly on
// GET /events for EventSource, which cannot send custom headers) against
// ComputeSlugToken(secret, slug) in constant time.
func VerifySlugTokenRequest(secret []byte, slug string, r *http.Request) bool {
	if r == nil {
		return false
	}
	expected := ComputeSlugToken(secret, slug)
	if expected == "" {
		return false
	}
	cand := strings.TrimSpace(r.Header.Get("X-StdDoc-Token"))
	if cand == "" && isEventsTokenRequest(r) {
		cand = strings.TrimSpace(r.URL.Query().Get("stddoc_token"))
	}
	if len(cand) != len(expected) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(cand), []byte(expected)) == 1
}

// GenerateEphemeralSandboxSecret creates a cryptographically random 32-byte key.
func GenerateEphemeralSandboxSecret() ([]byte, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, fmt.Errorf("sandbox secret rand.Read: %w", err)
	}
	return secret, nil
}

func readAndValidateSandboxKey(keyPath string) ([]byte, error) {
	f, err := openReadOnlyNoFollow(keyPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("sandbox key %s: stat: %w", keyPath, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("sandbox key %s: refusing non-regular file (mode %s)", keyPath, info.Mode())
	}
	if info.Mode().Perm()&0o077 != 0 {
		if err := f.Chmod(0o600); err != nil {
			return nil, fmt.Errorf("sandbox key %s: tighten permissions: %w", keyPath, err)
		}
	}
	raw, err := io.ReadAll(io.LimitReader(f, 4096))
	if err != nil {
		return nil, fmt.Errorf("sandbox key %s: read: %w", keyPath, err)
	}
	secret, err := hex.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(secret) != 32 {
		return nil, fmt.Errorf("sandbox key %s: corrupt or invalid key length", keyPath)
	}
	allZero := true
	for _, b := range secret {
		if b != 0 {
			allZero = false
			break
		}
	}
	if allZero {
		return nil, fmt.Errorf("sandbox key %s: refusing all-zero key", keyPath)
	}
	return secret, nil
}

// LoadOrCreateSandboxSecret loads a persistent 32-byte hex HMAC key from
// keyPath (0600, O_NOFOLLOW/O_EXCL) or creates one atomically if absent.
func LoadOrCreateSandboxSecret(keyPath string) ([]byte, error) {
	keyPath = strings.TrimSpace(keyPath)
	if keyPath == "" {
		return nil, errors.New("sandbox key path is empty")
	}
	dir := filepath.Dir(keyPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("sandbox key mkdir %s: %w", dir, err)
	}

	if secret, err := readAndValidateSandboxKey(keyPath); err == nil {
		return secret, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	secret, err := GenerateEphemeralSandboxSecret()
	if err != nil {
		return nil, err
	}
	encoded := hex.EncodeToString(secret) + "\n"

	tmpFile, err := os.CreateTemp(dir, ".stddoc-sandbox.key.*")
	if err != nil {
		return nil, fmt.Errorf("sandbox key create temp: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer func() {
		_ = os.Remove(tmpPath)
	}()
	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		return nil, fmt.Errorf("sandbox key temp chmod: %w", err)
	}
	if _, err := tmpFile.WriteString(encoded); err != nil {
		_ = tmpFile.Close()
		return nil, fmt.Errorf("sandbox key temp write: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return nil, fmt.Errorf("sandbox key temp sync: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return nil, fmt.Errorf("sandbox key temp close: %w", err)
	}

	// Prefer os.Link so concurrent creators never overwrite each other's key.
	if linkErr := os.Link(tmpPath, keyPath); linkErr == nil {
		return secret, nil
	} else if errors.Is(linkErr, os.ErrExist) {
		return readAndValidateSandboxKey(keyPath)
	}

	// Fallback for filesystems without hardlinks: exclusive O_CREAT|O_EXCL create.
	f, exclErr := os.OpenFile(keyPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if exclErr != nil {
		if errors.Is(exclErr, os.ErrExist) {
			return readAndValidateSandboxKey(keyPath)
		}
		return nil, fmt.Errorf("sandbox key create %s: %w", keyPath, exclErr)
	}
	if _, wErr := f.WriteString(encoded); wErr != nil {
		_ = f.Close()
		_ = os.Remove(keyPath)
		return nil, fmt.Errorf("sandbox key write %s: %w", keyPath, wErr)
	}
	if sErr := f.Sync(); sErr != nil {
		_ = f.Close()
		_ = os.Remove(keyPath)
		return nil, fmt.Errorf("sandbox key sync %s: %w", keyPath, sErr)
	}
	if cErr := f.Close(); cErr != nil {
		return nil, fmt.Errorf("sandbox key close %s: %w", keyPath, cErr)
	}
	return secret, nil
}

// LoadOrFallbackSandboxSecret loads or creates the persistent key at keyPath,
// falling back to an in-memory random 32-byte key when keyPath is empty or its
// directory is read-only / non-writable. Symlink/corrupt key errors still fail.
func LoadOrFallbackSandboxSecret(keyPath string) ([]byte, error) {
	keyPath = strings.TrimSpace(keyPath)
	if keyPath == "" {
		return GenerateEphemeralSandboxSecret()
	}
	secret, err := LoadOrCreateSandboxSecret(keyPath)
	if err == nil {
		return secret, nil
	}
	if isReadOnlyOrPermError(err) {
		return GenerateEphemeralSandboxSecret()
	}
	return nil, err
}

func marshalSafeInlineJSON(v string) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	s := string(b)
	s = strings.ReplaceAll(s, "\u2028", `\u2028`)
	s = strings.ReplaceAll(s, "\u2029", `\u2029`)
	return s, nil
}

// InjectSandboxBridgeHTML inserts the opaque-origin compatibility shim
// (in-memory localStorage/sessionStorage/BroadcastChannel/navigator.locks guard
// + window.fetch X-StdDoc-Token attachment + EventSource ?stddoc_token=
// attachment) into HTML before the first <script> in <head> (or before </head>).
func InjectSandboxBridgeHTML(raw []byte, basePrefix, slug, token string, allSameOrigin bool) []byte {
	if slug == "" || token == "" || bytes.Contains(raw, []byte(`id="stddoc-sandbox-bridge"`)) {
		return raw
	}
	slugJSON, err := marshalSafeInlineJSON(slug)
	if err != nil {
		return raw
	}
	tokenJSON, err := marshalSafeInlineJSON(token)
	if err != nil {
		return raw
	}
	prefixJSON, err := marshalSafeInlineJSON(basePrefix)
	if err != nil {
		return raw
	}
	allSameOriginLit := "false"
	if allSameOrigin {
		allSameOriginLit = "true"
	}

	js := fmt.Sprintf(
		`(function(){`+
			`var makeStorage=function(){var d=Object.create(null);return{getItem:function(k){k=String(k);return Object.prototype.hasOwnProperty.call(d,k)?d[k]:null;},setItem:function(k,v){d[String(k)]=String(v);},removeItem:function(k){delete d[String(k)];},clear:function(){d=Object.create(null);},key:function(i){var ks=Object.keys(d);return(i>=0&&i<ks.length)?ks[i]:null;},get length(){return Object.keys(d).length;}};};`+
			`var guardStorage=function(name){try{var s=window[name];var p="__stddoc_probe__";s.setItem(p,"1");s.removeItem(p);}catch(_){try{Object.defineProperty(window,name,{value:makeStorage(),configurable:true});}catch(__){}}};`+
			`guardStorage("localStorage");guardStorage("sessionStorage");`+
			`try{if(typeof window.BroadcastChannel!=="undefined"){var b=new window.BroadcastChannel("__stddoc_probe__");b.close();}}catch(_){`+
			`var MemBC=function(n){this.name=String(n||"");this.onmessage=null;this._ls=[];};`+
			`MemBC.prototype.postMessage=function(){};MemBC.prototype.close=function(){this._ls=[];};`+
			`MemBC.prototype.addEventListener=function(t,fn){if(t==="message"&&typeof fn==="function")this._ls.push(fn);};`+
			`MemBC.prototype.removeEventListener=function(t,fn){if(t==="message")this._ls=this._ls.filter(function(f){return f!==fn;});};`+
			`try{Object.defineProperty(window,"BroadcastChannel",{value:MemBC,configurable:true});}catch(__){}`+
			`try{Object.defineProperty(navigator,"locks",{value:undefined,configurable:true});}catch(__){}`+
			`}`+
			`try{if(navigator.locks&&typeof navigator.locks.request==="function"){navigator.locks.request("__stddoc_probe__",function(){}).catch(function(){});}}catch(_){try{Object.defineProperty(navigator,"locks",{value:undefined,configurable:true});}catch(__){}}`+
			`var slug=%s,tok=%s,pfx=%s,allSame=%s;`+
			`var docPrefix=pfx+"/d/"+slug+"/",inboxPath=pfx+"/api/v1/inbox/"+slug,eventsPath=pfx+"/d/"+slug+"/events";`+
			`var isSlugURL=function(raw){try{var u=new URL(raw,window.location.href);if(window.location.host&&u.host&&u.host!==window.location.host)return false;if(allSame)return true;return u.pathname.indexOf(docPrefix)===0||u.pathname===inboxPath;}catch(_){if(allSame)return typeof raw==="string"&&raw.indexOf("://")===-1;return typeof raw==="string"&&(raw.indexOf(docPrefix)===0||raw===inboxPath);}};`+
			`if(typeof window.fetch==="function"){var origFetch=window.fetch;window.fetch=function(input,init){var raw=(typeof input==="string")?input:(input&&input.url?input.url:"");if(isSlugURL(raw)){if(typeof Request!=="undefined"&&input instanceof Request){var rh=new Headers(input.headers);if(!rh.has("X-StdDoc-Token"))rh.set("X-StdDoc-Token",tok);input=new Request(input,{headers:rh});}else{init=Object.assign({},init||{});var ih=new Headers(init.headers||{});if(!ih.has("X-StdDoc-Token"))ih.set("X-StdDoc-Token",tok);init.headers=ih;}}return origFetch.call(this,input,init);};}`+
			`if(typeof window.EventSource==="function"){var OrigES=window.EventSource;var WrappedES=function(url,cfg){var uStr=String(url||"");try{var u=new URL(uStr,window.location.href);if((!window.location.host||!u.host||u.host===window.location.host)&&(allSame?(u.pathname==="/events"||/\/events$/.test(u.pathname)):u.pathname===eventsPath)){if(!u.searchParams.has("stddoc_token"))u.searchParams.set("stddoc_token",tok);uStr=u.toString();}}catch(_){if(allSame?/(?:^|\/)events(?:\?|$)/.test(uStr):(uStr===eventsPath||uStr.indexOf(eventsPath+"?")===0)){uStr+=(uStr.indexOf("?")>=0?"&":"?")+"stddoc_token="+encodeURIComponent(tok);}}return cfg!==undefined?new OrigES(uStr,cfg):new OrigES(uStr);};WrappedES.prototype=OrigES.prototype;window.EventSource=WrappedES;}`+
			`})();`,
		slugJSON, tokenJSON, prefixJSON, allSameOriginLit,
	)
	tag := []byte(`<script id="stddoc-sandbox-bridge">` + js + `</script>`)

	lower := bytes.ToLower(raw)
	if headOpen := bytes.Index(lower, []byte("<head")); headOpen >= 0 {
		if gtRel := bytes.IndexByte(lower[headOpen:], '>'); gtRel >= 0 {
			headContentStart := headOpen + gtRel + 1
			headEnd := bytes.Index(lower[headContentStart:], []byte("</head>"))
			searchEnd := len(raw)
			if headEnd >= 0 {
				searchEnd = headContentStart + headEnd
			}
			if scriptRel := bytes.Index(lower[headContentStart:searchEnd], []byte("<script")); scriptRel >= 0 {
				ins := headContentStart + scriptRel
				out := make([]byte, 0, len(raw)+len(tag))
				out = append(out, raw[:ins]...)
				out = append(out, tag...)
				out = append(out, raw[ins:]...)
				return out
			}
		}
	}
	for _, needle := range [][]byte{[]byte("</head>"), []byte("</body>")} {
		if idx := bytes.Index(lower, needle); idx >= 0 {
			out := make([]byte, 0, len(raw)+len(tag))
			out = append(out, raw[:idx]...)
			out = append(out, tag...)
			out = append(out, raw[idx:]...)
			return out
		}
	}
	out := make([]byte, 0, len(tag)+len(raw))
	out = append(out, tag...)
	out = append(out, raw...)
	return out
}

// SecurityRouteInfo classifies an incoming request for D-064 security checks.
type SecurityRouteInfo struct {
	CallbackSlug  string // non-empty for JSON/SSE/feedback callback paths scoped to a slug
	IsDocNav      bool   // true for top-level document or iframe GET/HEAD navigations
	IsStaticAsset bool   // true for read-only static asset routes (/lib/*, /vendor/*, /d/<slug>/assets/*, etc.)
	AssetSlug     string // non-empty if static asset/page belongs to a slug (for token-authenticated HEAD/GET)
}

// LoopbackPortFn, when non-nil, supplies the live bound loopback port dynamically.
type SecurityConfig struct {
	BindAll        bool
	LoopbackPort   string
	LoopbackPortFn func() string
	Secret         []byte
	Classify       func(r *http.Request) SecurityRouteInfo
}

func isAllowedLoopbackHost(host string) bool {
	return host == "127.0.0.1" || strings.EqualFold(host, "localhost") || host == "::1"
}

// CheckLoopbackHost verifies r.Host is a loopback host (127.0.0.1, localhost,
// [::1]). When r.Host includes a port and loopbackPort is non-empty, the port
// must also match loopbackPort; bare loopback hosts without a port remain
// accepted for standard httptest and default-port requests.
func CheckLoopbackHost(r *http.Request, loopbackPort string) bool {
	if r == nil {
		return false
	}
	rawHost := strings.TrimSpace(r.Host)
	if rawHost == "" {
		return false
	}
	if strings.Contains(rawHost, ":") {
		// Handle bare IPv6 literal "[::1]" without port vs "[::1]:port" / "host:port".
		if strings.HasPrefix(rawHost, "[") && strings.HasSuffix(rawHost, "]") {
			bare := strings.TrimSuffix(strings.TrimPrefix(rawHost, "["), "]")
			return isAllowedLoopbackHost(bare)
		}
		host, port, err := net.SplitHostPort(rawHost)
		if err != nil || port == "" {
			return false
		}
		if !isAllowedLoopbackHost(host) {
			return false
		}
		if loopbackPort != "" && port != loopbackPort {
			return false
		}
		return true
	}
	return isAllowedLoopbackHost(rawHost)
}

func isAllowedLoopbackOriginStrict(origin, loopbackPort string) bool {
	if strings.EqualFold(origin, "null") {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	if u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	if !strings.EqualFold(u.Scheme, "http") {
		return false
	}
	if !isAllowedLoopbackHost(u.Hostname()) {
		return false
	}
	if loopbackPort != "" && u.Port() != loopbackPort {
		return false
	}
	return true
}

func isAllowedOriginForRequest(origin, reqHost string, bindAll bool, loopbackPort string) bool {
	if strings.EqualFold(origin, "null") {
		return false
	}
	if !bindAll {
		effPort := loopbackPort
		if effPort == "" && reqHost != "" {
			if _, p, err := net.SplitHostPort(strings.TrimSpace(reqHost)); err == nil && p != "" {
				effPort = p
			}
		}
		return isAllowedLoopbackOriginStrict(origin, effPort)
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	if u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	if isAllowedLoopbackHost(u.Hostname()) {
		return loopbackPort == "" || u.Port() == loopbackPort
	}
	return reqHost != "" && strings.EqualFold(u.Host, reqHost)
}

func isCORSSimpleMediaType(mediaType string) bool {
	switch mediaType {
	case "text/plain", "application/x-www-form-urlencoded", "multipart/form-data":
		return true
	default:
		return false
	}
}

func writeSecurityJSONError(w http.ResponseWriter, status int, msg string) {
	body, _ := json.Marshal(map[string]any{"ok": false, "error": msg})
	body = append(body, '\n')
	SetBaseSecurityHeaders(w.Header())
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// WithSecurity wraps next with unified D-064 loopback Host (421), Origin &
// Sec-Fetch-Site (403), Origin: null per-slug HMAC token verification, and
// CORS-simple Content-Type refusal (415).
func WithSecurity(next http.Handler, cfg SecurityConfig) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		effectivePort := cfg.LoopbackPort
		if effectivePort == "" && cfg.LoopbackPortFn != nil {
			effectivePort = cfg.LoopbackPortFn()
		}
		if effectivePort == "" {
			if addr, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok && addr != nil && addr.Port > 0 {
				if addr.IP == nil || addr.IP.IsLoopback() {
					effectivePort = strconv.Itoa(addr.Port)
				}
			}
		}

		// 1. Loopback Host Guard (421 Misdirected Request) — stops DNS rebinding.
		if !cfg.BindAll && !CheckLoopbackHost(r, effectivePort) {
			http.Error(w, "misdirected request: invalid loopback host", http.StatusMisdirectedRequest)
			return
		}

		var info SecurityRouteInfo
		if cfg.Classify != nil {
			info = cfg.Classify(r)
		}

		// 2. Origin & Sec-Fetch-Site Guard (403 Forbidden).
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))

		isVerifiedNullCallback := false
		if info.CallbackSlug != "" && strings.EqualFold(origin, "null") {
			if r.Method != http.MethodOptions || strings.TrimSpace(r.Header.Get("X-StdDoc-Token")) != "" {
				if !VerifySlugTokenRequest(cfg.Secret, info.CallbackSlug, r) {
					writeSecurityJSONError(w, http.StatusForbidden, "cross-origin write forbidden: invalid stddoc sandbox token")
					return
				}
			}
			isVerifiedNullCallback = true
		} else if info.AssetSlug != "" && strings.EqualFold(origin, "null") && (r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions) {
			if r.Method == http.MethodOptions {
				if strings.TrimSpace(r.Header.Get("X-StdDoc-Token")) != "" && !VerifySlugTokenRequest(cfg.Secret, info.AssetSlug, r) {
					writeSecurityJSONError(w, http.StatusForbidden, "cross-origin write forbidden: invalid stddoc sandbox token")
					return
				}
				isVerifiedNullCallback = true
			} else if VerifySlugTokenRequest(cfg.Secret, info.AssetSlug, r) {
				isVerifiedNullCallback = true
			}
		} else {
			sfsAllowed := sfs == "" || sfs == "same-origin" || sfs == "none"
			if !sfsAllowed {
				isNav := (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
					strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Mode")), "navigate") &&
					(strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Dest")), "document") ||
						strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Dest")), "iframe")) &&
					origin == "" &&
					info.IsDocNav
				isStaticGet := (r.Method == http.MethodGet || r.Method == http.MethodHead) && info.IsStaticAsset
				if !isNav && !isStaticGet {
					writeSecurityJSONError(w, http.StatusForbidden, "cross-origin write forbidden: cross-site request blocked")
					return
				}
			}
			if origin != "" && !isAllowedOriginForRequest(origin, r.Host, cfg.BindAll, effectivePort) {
				isStaticNullGet := (r.Method == http.MethodGet || r.Method == http.MethodHead) && info.IsStaticAsset && strings.EqualFold(origin, "null")
				if !isStaticNullGet {
					writeSecurityJSONError(w, http.StatusForbidden, "cross-origin write forbidden")
					return
				}
			}
		}

		// 3. Reject CORS-simple Content-Types on mutating requests (415).
		if isMutatingMethod(r.Method) {
			if ct := strings.TrimSpace(r.Header.Get("Content-Type")); ct != "" {
				mt, _, err := mime.ParseMediaType(ct)
				if err != nil || isCORSSimpleMediaType(strings.ToLower(mt)) {
					writeSecurityJSONError(w, http.StatusUnsupportedMediaType, "unsupported media type: CORS-simple content-type forbidden")
					return
				}
			}
		}

		// 4. Verified Origin: null callback headers & OPTIONS preflight.
		if isVerifiedNullCallback {
			w.Header().Set("Access-Control-Allow-Origin", "null")
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Expose-Headers", "ETag, Last-Modified, X-StdDoc-Content-Sha")
			if r.Method == http.MethodOptions {
				w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, PUT, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-StdDoc-Token")
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

func hasUnsafeURLPath(p string) bool {
	if strings.Contains(p, "..") || strings.Contains(p, "\\") || strings.Contains(p, "//") || strings.Contains(p, "\x00") {
		return true
	}
	if strings.Contains(p, "/./") || strings.HasSuffix(p, "/.") {
		return true
	}
	return false
}

func isJSONOrSSEEndpoint(rest string) bool {
	lower := strings.ToLower(path.Clean(rest))
	switch lower {
	case "/info", "/events", "/feedback", "/feedback/history.json", "/feedback/watcher.json", "/mark-seen", "/ping":
		return true
	}
	if strings.HasPrefix(lower, "/board/") {
		trimmed := strings.TrimPrefix(lower, "/board/")
		if slash := strings.IndexByte(trimmed, '/'); slash >= 0 {
			boardRest := trimmed[slash:]
			if boardRest == "/scene" || strings.HasPrefix(boardRest, "/scene?") ||
				boardRest == "/feedback" || strings.HasPrefix(boardRest, "/feedback?") {
				return true
			}
		}
	}
	return false
}

func classifyHostRequest(r *http.Request) SecurityRouteInfo {
	if r == nil {
		return SecurityRouteInfo{}
	}
	p := r.URL.Path
	if hasUnsafeURLPath(p) {
		return SecurityRouteInfo{}
	}
	switch {
	case p == "" || p == "/" || p == "/favicon.ico" || strings.HasPrefix(p, "/lib/") || strings.HasPrefix(p, "/vendor/"):
		return SecurityRouteInfo{
			IsDocNav:      p == "" || p == "/",
			IsStaticAsset: p == "/favicon.ico" || strings.HasPrefix(p, "/lib/") || strings.HasPrefix(p, "/vendor/"),
		}
	case strings.HasPrefix(p, "/api/v1/inbox/"):
		slug := strings.Trim(strings.TrimPrefix(p, "/api/v1/inbox/"), "/")
		if slug != "" && !strings.Contains(slug, "/") {
			return SecurityRouteInfo{CallbackSlug: slug}
		}
	case strings.HasPrefix(p, "/d/"):
		trimmed := strings.TrimPrefix(p, "/d/")
		slash := strings.IndexByte(trimmed, '/')
		if slash < 0 {
			return SecurityRouteInfo{IsDocNav: trimmed != ""}
		}
		slug := trimmed[:slash]
		rest := trimmed[slash:]
		if slug == "" {
			return SecurityRouteInfo{}
		}
		if isJSONOrSSEEndpoint(rest) {
			return SecurityRouteInfo{CallbackSlug: slug}
		}
		if rest == "/board" || strings.HasPrefix(rest, "/board/") {
			return SecurityRouteInfo{
				IsDocNav:      true,
				IsStaticAsset: true,
				AssetSlug:     slug,
			}
		}
		return SecurityRouteInfo{
			IsDocNav:      true,
			IsStaticAsset: true,
			AssetSlug:     slug,
		}
	}
	return SecurityRouteInfo{}
}
