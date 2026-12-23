// Package stddocserve provides a pure-Go, zero-external-dependency multi-document
// HTTP host for std-doc living documents.
//
// It serves an arbitrary number of mounted living documents under a single HTTP
// listener with path-scoped routing (/d/<slug>/...), a live Hub Dashboard (/),
// isolated per-document feedback and co-drawing boards, Server-Sent Events (SSE)
// live reload, and an out-of-tree runtime state overlay so read-only document
// directories are never mutated.
//
// Constitutional invariant A0-4: this package imports ONLY the Go standard
// library — never cf, Postgres, or cgo.
package stddocserve

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultPort is the SIP-safe default serving port for the single-user daemon.
const DefaultPort = 33333

// WatcherStaleSeconds matches feedback.js's WATCHER_FRESH_MS (15s).
const WatcherStaleSeconds = 15

// ErrMountNotFound is returned when an operation references an unmounted slug.
var ErrMountNotFound = errors.New("mount not found")

// BoolPtr returns a pointer to b (convenience helper for MountOptions.ReadOnlyOverlay).
func BoolPtr(b bool) *bool { return &b }

// Config configures a multi-document Host.
type Config struct {
	// StateRoot is the directory where per-mount runtime state overlays
	// (<StateRoot>/<slug>/feedback, <StateRoot>/<slug>/codraw) and the mount
	// manifest (<StateRoot>/mounts.json) are stored.
	StateRoot string

	// LibDir is the directory containing shared client assets (feedback.js,
	// feedback.css, style-lock.{js,css}, mermaid.{js,css}, codraw/).
	LibDir string

	// BasePrefix is an optional URL mount prefix when this Host is mounted under
	// a parent HTTP router (e.g. "/stddoc" inside cf-serve via http.StripPrefix).
	// Empty string means mounted at root ("/").
	BasePrefix string

	// DisableOverlay, when false (the default), keeps ReadOnlyOverlay enabled
	// for mounts so Mount.Dir is never written to. Set true only when callers
	// deliberately want feedback/state written inside Mount.Dir.
	DisableOverlay bool

	// BindAll opts into binding 0.0.0.0 instead of the loopback-first default
	// 127.0.0.1 (#20).
	BindAll bool

	// ManifestPath overrides the default <StateRoot>/mounts.json location.
	ManifestPath string

	// LoopbackPort optionally specifies the bound loopback port when Host is
	// serving on loopback. Set automatically by Host.Listen when BindAll is false.
	LoopbackPort string

	// SandboxKeyPath optionally overrides the persistent 32-byte HMAC secret
	// path (defaults to <StateRoot>/stddoc-sandbox.key when StateRoot is set,
	// with in-memory random fallback if empty or read-only).
	SandboxKeyPath string

	// DisableSandbox disables Host's sandbox headers, Host/Origin middleware,
	// and HTML bridge injection when an outer gateway already owns sandbox
	// enforcement.
	//
	// Embedding hosts with their own gateway security layer (for example,
	// Tailscale-proxied hosts or callers owning a custom SandboxKeyPath) should
	// set DisableSandbox: true to avoid double-enforcing loopback Host: 421
	// rejections or mismatched HMAC keys.
	DisableSandbox bool
}

// MountOptions specifies parameters for mounting a document directory.
type MountOptions struct {
	Dir             string `json:"dir"`
	Slug            string `json:"slug,omitempty"`
	Note            string `json:"note,omitempty"`
	Recursive       bool   `json:"recursive,omitempty"`
	ReadOnlyOverlay *bool  `json:"read_only_overlay,omitempty"`
}

// Mount describes one mounted living document in the Host's MountTable.
type Mount struct {
	Slug            string    `json:"slug"`
	Dir             string    `json:"dir"`
	StateDir        string    `json:"state_dir"`
	ReadOnlyOverlay bool      `json:"read_only_overlay"`
	Note            string    `json:"note,omitempty"`
	Recursive       bool      `json:"recursive,omitempty"`
	MountedAt       time.Time `json:"mounted_at"`
	UpdatedAt       time.Time `json:"updated_at"`

	// Computed fields populated on read/list/mount responses.
	URL         string `json:"url,omitempty"`
	Pages       int    `json:"pages"`
	UnreadCount int    `json:"unread_count"`
}

// CommentStatus represents one reader comment's resolution state.
type CommentStatus struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	Quote string `json:"quote,omitempty"`
	Page  string `json:"page,omitempty"`
	State string `json:"state"` // "pending" | "answered" | "declined"
}

// MountStatus summarizes feedback comment resolution for one mounted doc.
type MountStatus struct {
	Slug     string          `json:"slug"`
	Mount    Mount           `json:"mount"`
	Total    int             `json:"total"`
	Open     int             `json:"open"`
	Answered int             `json:"answered"`
	Declined int             `json:"declined"`
	Comments []CommentStatus `json:"comments"`
}

// InboxEntry is a decoded JSON line from feedback/inbox.jsonl.
type InboxEntry map[string]any

// manifestFile is the on-disk JSON schema for restart persistence.
type manifestFile struct {
	SchemaVersion int     `json:"schema_version"`
	SavedAt       string  `json:"saved_at"`
	Mounts        []Mount `json:"mounts"`
}

// Host manages a thread-safe table of mounted living documents, their isolated
// feedback/codraw state overlays, and per-doc SSE event streams.
type Host struct {
	cfg          Config
	stateRoot    string
	manifestPath string
	basePrefix   string

	mu     sync.RWMutex
	mounts map[string]*Mount

	boardMu sync.Mutex // guards per-board scene read-modify-write
	inboxMu sync.Mutex // guards inbox.jsonl atomic line appends

	sseMu      sync.RWMutex
	sseSubs    map[string]map[chan sseEvent]struct{}
	sseAllSubs map[chan sseEvent]struct{}

	sandboxSecret  []byte
	loopbackPortMu sync.RWMutex
	loopbackPort   string

	// OnFeedback is an optional hook invoked synchronously after a browser
	// POST /d/<slug>/feedback payload is durably written to inbox.jsonl.
	// Used by cf-serve's multiplayer coordinator to sign & forward local
	// comments over P2P without importing cf into std-doc (A0-4).
	OnFeedback func(slug string, payload []byte)
}

// NewHost initializes a multi-document Host, creates StateRoot if needed, and
// restores any previously persisted mounts from ManifestPath whose directories
// still exist.
func NewHost(cfg Config) (*Host, error) {
	stateRoot := strings.TrimSpace(cfg.StateRoot)
	if stateRoot == "" {
		stateRoot = filepath.Join(os.TempDir(), "stddoc-host-state")
	}
	absState, err := filepath.Abs(stateRoot)
	if err != nil {
		return nil, fmt.Errorf("stddocserve: resolve state_root: %w", err)
	}
	if err := os.MkdirAll(absState, 0o755); err != nil {
		return nil, fmt.Errorf("stddocserve: create state_root %s: %w", absState, err)
	}

	manifestPath := strings.TrimSpace(cfg.ManifestPath)
	if manifestPath == "" {
		manifestPath = filepath.Join(absState, "mounts.json")
	}

	prefix := strings.TrimRight(strings.TrimSpace(cfg.BasePrefix), "/")
	if prefix != "" && !strings.HasPrefix(prefix, "/") {
		prefix = "/" + prefix
	}

	cfg.LibDir = resolveLibDir(cfg.LibDir)

	keyPath := strings.TrimSpace(cfg.SandboxKeyPath)
	if keyPath == "" && strings.TrimSpace(cfg.StateRoot) != "" {
		keyPath = filepath.Join(absState, "stddoc-sandbox.key")
	}
	secret, err := LoadOrFallbackSandboxSecret(keyPath)
	if err != nil {
		return nil, fmt.Errorf("stddocserve: sandbox secret init: %w", err)
	}

	h := &Host{
		cfg:           cfg,
		stateRoot:     absState,
		manifestPath:  manifestPath,
		basePrefix:    prefix,
		mounts:        make(map[string]*Mount),
		sseSubs:       make(map[string]map[chan sseEvent]struct{}),
		sseAllSubs:    make(map[chan sseEvent]struct{}),
		sandboxSecret: secret,
		loopbackPort:  strings.TrimSpace(cfg.LoopbackPort),
	}

	if err := h.LoadManifest(); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("stddocserve: load manifest: %w", err)
	}
	return h, nil
}

// SlugToken returns the per-slug HMAC-SHA256 hex token scoping sandboxed
// Origin: null callbacks strictly to the named slug.
func (h *Host) SlugToken(slug string) string {
	if h == nil {
		return ""
	}
	return ComputeSlugToken(h.sandboxSecret, slug)
}

// VerifySlugToken verifies X-StdDoc-Token (or ?stddoc_token= for EventSource)
// against SlugToken(slug) in constant time.
func (h *Host) VerifySlugToken(slug string, r *http.Request) bool {
	if h == nil {
		return false
	}
	return VerifySlugTokenRequest(h.sandboxSecret, slug, r)
}

func (h *Host) setLoopbackPort(port int) {
	if h == nil || h.cfg.BindAll || port <= 0 {
		return
	}
	h.loopbackPortMu.Lock()
	h.loopbackPort = strconv.Itoa(port)
	h.loopbackPortMu.Unlock()
}

func (h *Host) effectiveLoopbackPort() string {
	if h == nil || h.cfg.BindAll {
		return ""
	}
	h.loopbackPortMu.RLock()
	p := h.loopbackPort
	h.loopbackPortMu.RUnlock()
	return p
}

// StateRoot returns the resolved runtime state directory.
func (h *Host) StateRoot() string { return h.stateRoot }

// BasePrefix returns the normalized URL prefix ("" or "/stddoc").
func (h *Host) BasePrefix() string { return h.basePrefix }

// LibDir returns the configured client library directory.
func (h *Host) LibDir() string { return h.cfg.LibDir }

// ListenAddr formats the bind address respecting loopback-first default (#20).
func (h *Host) ListenAddr(port int) string {
	host := "127.0.0.1"
	if h.cfg.BindAll {
		host = "0.0.0.0"
	}
	return fmt.Sprintf("%s:%d", host, port)
}

// Listen binds a TCP IPv4 listener using loopback default (unless BindAll is
// true). When port == 0 and !strict, starts scanning at DefaultPort. When
// port == 0 and strict, binds an ephemeral port (:0).
func (h *Host) Listen(port, scan int, strict bool) (net.Listener, int, error) {
	bind := func(p int) (net.Listener, error) {
		return net.Listen("tcp4", h.ListenAddr(p))
	}
	if port == 0 && strict {
		ln, err := bind(0)
		if err != nil {
			return nil, 0, err
		}
		chosen := ln.Addr().(*net.TCPAddr).Port
		h.setLoopbackPort(chosen)
		return ln, chosen, nil
	}
	if port == 0 {
		port = DefaultPort
	}
	if strict {
		ln, err := bind(port)
		if err != nil {
			return nil, 0, err
		}
		chosen := ln.Addr().(*net.TCPAddr).Port
		h.setLoopbackPort(chosen)
		return ln, chosen, nil
	}
	if scan < 1 {
		scan = 50
	}
	var lastErr error
	for cand := port; cand <= port+scan; cand++ {
		ln, err := bind(cand)
		if err == nil {
			chosen := ln.Addr().(*net.TCPAddr).Port
			h.setLoopbackPort(chosen)
			return ln, chosen, nil
		}
		lastErr = err
	}
	return nil, 0, fmt.Errorf("stddocserve: no free port in %d..%d: %w", port, port+scan, lastErr)
}

var nonSlugRE = regexp.MustCompile(`[^a-z0-9-]+`)
var multiDashRE = regexp.MustCompile(`-+`)

// SanitizeSlug normalizes an arbitrary string into a URL-safe slug ([a-z0-9-]).
func SanitizeSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = nonSlugRE.ReplaceAllString(s, "-")
	s = multiDashRE.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "doc"
	}
	return s
}

// Mount adds or updates a document directory in the MountTable.
//
// When ReadOnlyOverlay is true (the default), runtime state (feedback/inbox.jsonl,
// feedback/history.json, codraw/) is provisioned under <StateRoot>/<slug>/ and
// opts.Dir is NEVER written to. When ReadOnlyOverlay is explicitly false, runtime
// state is provisioned directly under <opts.Dir>/feedback/.
func (h *Host) Mount(opts MountOptions) (*Mount, error) {
	rawDir := strings.TrimSpace(opts.Dir)
	if rawDir == "" {
		return nil, errors.New("stddocserve: dir is required")
	}
	absDir, err := filepath.Abs(rawDir)
	if err != nil {
		return nil, fmt.Errorf("stddocserve: resolve dir: %w", err)
	}
	info, err := os.Stat(absDir)
	if err != nil {
		return nil, fmt.Errorf("stddocserve: stat %s: %w", absDir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("stddocserve: %s is not a directory", absDir)
	}

	overlay := !h.cfg.DisableOverlay
	if opts.ReadOnlyOverlay != nil {
		overlay = *opts.ReadOnlyOverlay
	}

	h.mu.Lock()

	var slug string
	var existing *Mount
	if strings.TrimSpace(opts.Slug) != "" {
		slug = SanitizeSlug(opts.Slug)
		if cur, ok := h.mounts[slug]; ok {
			if cur.Dir != absDir {
				h.mu.Unlock()
				return nil, fmt.Errorf("stddocserve: slug %q already mounted for %s", slug, cur.Dir)
			}
			existing = cur
		}
	} else {
		// Idempotent mount: if this directory is already mounted, reuse its slug.
		for _, cur := range h.mounts {
			if cur.Dir == absDir {
				slug = cur.Slug
				existing = cur
				break
			}
		}
		if slug == "" {
			base := SanitizeSlug(filepath.Base(absDir))
			slug = base
			for i := 2; ; i++ {
				if _, taken := h.mounts[slug]; !taken {
					break
				}
				slug = fmt.Sprintf("%s-%d", base, i)
			}
		}
	}

	stateDir := filepath.Join(h.stateRoot, slug)
	if !overlay {
		stateDir = absDir
	}

	// Provision state directories before committing to the mount table.
	// If overlay==false on a read-only 0555 directory, this fails loudly here
	// rather than silently succeeding and breaking on first feedback POST.
	if err := ensureMountStateDirs(stateDir, overlay); err != nil {
		h.mu.Unlock()
		return nil, fmt.Errorf("stddocserve: prepare state dir %s: %w", stateDir, err)
	}

	now := time.Now().UTC()
	var m *Mount
	if existing != nil {
		existing.StateDir = stateDir
		existing.ReadOnlyOverlay = overlay
		if opts.Note != "" {
			existing.Note = opts.Note
		}
		existing.Recursive = opts.Recursive
		existing.UpdatedAt = now
		m = existing
	} else {
		m = &Mount{
			Slug:            slug,
			Dir:             absDir,
			StateDir:        stateDir,
			ReadOnlyOverlay: overlay,
			Note:            opts.Note,
			Recursive:       opts.Recursive,
			MountedAt:       now,
			UpdatedAt:       now,
		}
		h.mounts[slug] = m
	}

	snapshot := h.hydrateMountLocked(m)
	saveErr := h.saveManifestLocked()
	h.mu.Unlock()

	if saveErr != nil {
		return nil, fmt.Errorf("stddocserve: save manifest: %w", saveErr)
	}
	return &snapshot, nil
}

// Unmount removes a mounted document by slug, closes any active SSE listeners
// for that slug, and persists the updated manifest.
func (h *Host) Unmount(slug string) error {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return ErrMountNotFound
	}
	h.mu.Lock()
	if _, ok := h.mounts[slug]; !ok {
		h.mu.Unlock()
		return fmt.Errorf("%w: %s", ErrMountNotFound, slug)
	}
	delete(h.mounts, slug)
	saveErr := h.saveManifestLocked()
	h.mu.Unlock()

	h.closeSlugSubscribers(slug)
	if saveErr != nil {
		return fmt.Errorf("stddocserve: save manifest: %w", saveErr)
	}
	return nil
}

// Get returns a hydrated snapshot of the mount for slug.
func (h *Host) Get(slug string) (*Mount, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	m, ok := h.mounts[slug]
	if !ok {
		return nil, false
	}
	cp := h.hydrateMountLocked(m)
	return &cp, true
}

// List returns all mounted documents sorted by slug, with fresh stats.
func (h *Host) List() []Mount {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]Mount, 0, len(h.mounts))
	for _, m := range h.mounts {
		out = append(out, h.hydrateMountLocked(m))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out
}

// Status computes comment resolution (pending / answered / declined) for slug.
func (h *Host) Status(slug string) (*MountStatus, error) {
	m, ok := h.Get(slug)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrMountNotFound, slug)
	}
	comments, err := computeMountComments(m)
	if err != nil {
		return nil, err
	}
	st := &MountStatus{
		Slug:     m.Slug,
		Mount:    *m,
		Total:    len(comments),
		Comments: comments,
	}
	for _, c := range comments {
		switch c.State {
		case "pending":
			st.Open++
		case "declined":
			st.Declined++
		default:
			st.Answered++
		}
	}
	st.Mount.UnreadCount = st.Open
	return st, nil
}

// ReadInbox returns all JSONL entries recorded in the mount's feedback inbox.
func (h *Host) ReadInbox(slug string) ([]InboxEntry, error) {
	m, ok := h.Get(slug)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrMountNotFound, slug)
	}
	path := filepath.Join(m.StateDir, "feedback", "inbox.jsonl")
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []InboxEntry{}, nil
		}
		return nil, err
	}
	defer f.Close()

	entries := []InboxEntry{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var item InboxEntry
		if json.Unmarshal([]byte(line), &item) == nil && item != nil {
			entries = append(entries, item)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return entries, nil
}

// SaveManifest atomically writes the current mount table to ManifestPath.
func (h *Host) SaveManifest() error {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.saveManifestLocked()
}

func (h *Host) saveManifestLocked() error {
	if h.manifestPath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(h.manifestPath), 0o755); err != nil {
		return err
	}
	list := make([]Mount, 0, len(h.mounts))
	for _, m := range h.mounts {
		list = append(list, Mount{
			Slug:            m.Slug,
			Dir:             m.Dir,
			StateDir:        m.StateDir,
			ReadOnlyOverlay: m.ReadOnlyOverlay,
			Note:            m.Note,
			Recursive:       m.Recursive,
			MountedAt:       m.MountedAt,
			UpdatedAt:       m.UpdatedAt,
		})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Slug < list[j].Slug })

	mf := manifestFile{
		SchemaVersion: 1,
		SavedAt:       time.Now().UTC().Format(time.RFC3339Nano),
		Mounts:        list,
	}
	raw, err := json.MarshalIndent(mf, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp := fmt.Sprintf("%s.tmp.%d", h.manifestPath, time.Now().UnixNano())
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, h.manifestPath)
}

// LoadManifest reads ManifestPath and restores mounts whose directories still exist.
func (h *Host) LoadManifest() error {
	if h.manifestPath == "" {
		return nil
	}
	raw, err := os.ReadFile(h.manifestPath)
	if err != nil {
		return err
	}
	var mf manifestFile
	if err := json.Unmarshal(raw, &mf); err != nil {
		quarantine := fmt.Sprintf("%s.corrupt-%d", h.manifestPath, time.Now().UTC().UnixNano())
		if rerr := os.Rename(h.manifestPath, quarantine); rerr != nil {
			return fmt.Errorf("quarantine corrupt manifest: %w (unmarshal: %v)", rerr, err)
		}
		h.mu.Lock()
		h.mounts = make(map[string]*Mount)
		h.mu.Unlock()
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, m := range mf.Mounts {
		if m.Slug == "" || SanitizeSlug(m.Slug) != m.Slug || m.Dir == "" {
			continue
		}
		info, serr := os.Stat(m.Dir)
		if serr != nil || !info.IsDir() {
			continue // skip directories that no longer exist
		}
		stateDir := m.StateDir
		if stateDir == "" {
			if m.ReadOnlyOverlay {
				stateDir = filepath.Join(h.stateRoot, m.Slug)
			} else {
				stateDir = m.Dir
			}
		}
		if err := ensureMountStateDirs(stateDir, m.ReadOnlyOverlay); err != nil {
			continue
		}
		cp := m
		cp.StateDir = stateDir
		h.mounts[cp.Slug] = &cp
	}
	return nil
}

func (h *Host) touchMount(slug string) {
	h.mu.Lock()
	if m, ok := h.mounts[slug]; ok {
		m.UpdatedAt = time.Now().UTC()
	}
	h.mu.Unlock()
}

func (h *Host) mountURL(slug string) string {
	return h.basePrefix + "/d/" + slug + "/"
}

func (h *Host) hydrateMountLocked(m *Mount) Mount {
	cp := *m
	cp.URL = h.mountURL(m.Slug)
	cp.Pages = countHTMLFiles(m.Dir, m.Recursive)
	if comments, err := computeMountComments(&cp); err == nil {
		open := 0
		for _, c := range comments {
			if c.State == "pending" {
				open++
			}
		}
		cp.UnreadCount = open
	}
	return cp
}

func ensureMountStateDirs(stateDir string, overlay bool) error {
	fb := filepath.Join(stateDir, "feedback")
	if err := os.MkdirAll(fb, 0o755); err != nil {
		return err
	}
	inbox := filepath.Join(fb, "inbox.jsonl")
	if _, err := os.Stat(inbox); os.IsNotExist(err) {
		if err := os.WriteFile(inbox, nil, 0o644); err != nil {
			return err
		}
	}
	history := filepath.Join(fb, "history.json")
	if _, err := os.Stat(history); os.IsNotExist(err) {
		if err := os.WriteFile(history, []byte("[]"), 0o644); err != nil {
			return err
		}
	}
	if overlay {
		if err := os.MkdirAll(filepath.Join(stateDir, "codraw"), 0o755); err != nil {
			return err
		}
	}
	return nil
}

func countHTMLFiles(root string, recursive bool) int {
	count := 0
	if recursive {
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if p != root && (d.Name() == "feedback" || strings.HasPrefix(d.Name(), ".")) {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(strings.ToLower(d.Name()), ".html") {
				count++
			}
			return nil
		})
		return count
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".html") {
			count++
		}
	}
	return count
}

// --- Comment resolution join (inbox.jsonl x history.json) ---

type inboxComment struct {
	ID      string `json:"id"`
	Comment string `json:"comment"`
	Quote   string `json:"quote"`
}

type inboxLine struct {
	Comments []inboxComment `json:"comments"`
	PageURL  string         `json:"page_url"`
}

type historyChange struct {
	InResponseTo []string `json:"in_response_to"`
	Disposition  string   `json:"disposition"`
}

type historyBatch struct {
	Changes []historyChange `json:"changes"`
}

func computeMountComments(m *Mount) ([]CommentStatus, error) {
	inboxPath := filepath.Join(m.StateDir, "feedback", "inbox.jsonl")
	lines, err := readInboxLines(inboxPath)
	if err != nil {
		return nil, err
	}
	answered, declined := map[string]bool{}, map[string]bool{}
	readDispositionsInto(filepath.Join(m.StateDir, "feedback", "history.json"), answered, declined)
	// When overlay is enabled, an author may also have written history.json into
	// Mount.Dir/feedback/history.json — merge it read-only without ever writing to Mount.Dir.
	if m.ReadOnlyOverlay && m.Dir != m.StateDir {
		readDispositionsInto(filepath.Join(m.Dir, "feedback", "history.json"), answered, declined)
	}

	out := []CommentStatus{}
	seen := map[string]bool{}
	for _, line := range lines {
		for _, c := range line.Comments {
			if c.ID == "" || seen[c.ID] {
				continue
			}
			seen[c.ID] = true
			st := "pending"
			if declined[c.ID] {
				st = "declined"
			} else if answered[c.ID] {
				st = "answered"
			}
			out = append(out, CommentStatus{
				ID:    c.ID,
				Text:  c.Comment,
				Quote: c.Quote,
				Page:  line.PageURL,
				State: st,
			})
		}
	}
	return out, nil
}

func readInboxLines(path string) ([]inboxLine, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var lines []inboxLine
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		b := bytes.TrimSpace(sc.Bytes())
		if len(b) == 0 {
			continue
		}
		var l inboxLine
		if json.Unmarshal(b, &l) == nil {
			lines = append(lines, l)
		}
	}
	return lines, sc.Err()
}

func readDispositionsInto(path string, answered, declined map[string]bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var batches []historyBatch
	if json.Unmarshal(b, &batches) != nil {
		var one historyBatch
		if json.Unmarshal(b, &one) == nil {
			batches = []historyBatch{one}
		}
	}
	for _, bt := range batches {
		for _, ch := range bt.Changes {
			for _, id := range ch.InResponseTo {
				answered[id] = true
				if ch.Disposition == "declined" {
					declined[id] = true
				}
			}
		}
	}
}
