package stddocserve

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var cssRuleBlockRe = regexp.MustCompile(`(?s)([^{}/]+)\{([^{}]*)\}`)
var cssCommentRe = regexp.MustCompile(`(?s)/\*.*?\*/`)
var bareDataStyleAttrRe = regexp.MustCompile(`\[data-style\](?:[^=]|$)`)

func extractRuleDeclarations(css string, selectorExactOrPrefix string, prefixMatch bool) string {
	var b strings.Builder
	for _, m := range cssRuleBlockRe.FindAllStringSubmatch(css, -1) {
		sel := strings.TrimSpace(m[1])
		for _, part := range strings.Split(sel, ",") {
			p := strings.TrimSpace(part)
			if prefixMatch {
				if strings.HasPrefix(p, selectorExactOrPrefix) {
					b.WriteString(m[2])
					b.WriteByte('\n')
					break
				}
			} else if p == selectorExactOrPrefix {
				b.WriteString(m[2])
				b.WriteByte('\n')
				break
			}
		}
	}
	return b.String()
}

func checkFeedbackCSSLightModeSafety(css string) error {
	// 1. #claude-feedback-root must explicitly declare color and dark color-scheme
	//    so dark panel children (e.g. .cf-panel-header strong) never inherit dark text
	//    from a light host document.
	rootDecls := extractRuleDeclarations(css, "#claude-feedback-root", false)
	if !strings.Contains(rootDecls, "color:") {
		return fmt.Errorf("#claude-feedback-root missing explicit color declaration")
	}
	if !strings.Contains(rootDecls, "color-scheme: dark") && !strings.Contains(rootDecls, "color-scheme:dark") {
		return fmt.Errorf("#claude-feedback-root missing color-scheme: dark")
	}

	// 2. Page-embedded .cf-q* controls must never hardcode dark-only colors or
	//    light-gray text fallbacks that break on custom light-mode pages.
	cfQDecls := extractRuleDeclarations(css, ".cf-q", true)
	if !strings.Contains(cfQDecls, "color: var(--text, inherit)") {
		return fmt.Errorf(".cf-q missing color: var(--text, inherit)")
	}
	forbiddenDarkFallbacks := []string{
		"#0a0e17",
		"#111827",
		"#1a2236",
		"#1e293b",
		"#f1f5f9",
		"#cbd5e1",
		"#64748b",
		"#22d3ee",
	}
	for _, hex := range forbiddenDarkFallbacks {
		if strings.Contains(strings.ToLower(cfQDecls), hex) {
			return fmt.Errorf(".cf-q* rules contain dark-only fallback %s", hex)
		}
	}

	// 3. Inline .cf-whisper* compose card must inherit host text and avoid hardcoded light-only border traps.
	whisperDecls := extractRuleDeclarations(css, ".cf-whisper", true)
	if !strings.Contains(whisperDecls, "color: var(--cf-whisper-text, var(--text, inherit))") {
		return fmt.Errorf(".cf-whisper* missing var(--cf-whisper-text, var(--text, inherit))")
	}
	if !strings.Contains(whisperDecls, "var(--cf-whisper-accent-ink, var(--accent-ink, var(--bg, #fff)))") {
		return fmt.Errorf(".cf-whisper .cf-btn-primary missing var(--cf-whisper-accent-ink, var(--accent-ink, var(--bg, #fff)))")
	}
	return nil
}

func TestFeedbackCSSLightModeContrastInvariants(t *testing.T) {
	embRaw, err := embeddedLibFS.ReadFile("embedded_lib/feedback.css")
	if err != nil {
		t.Fatalf("read embedded feedback.css: %v", err)
	}
	if err := checkFeedbackCSSLightModeSafety(string(embRaw)); err != nil {
		t.Fatalf("embedded_lib/feedback.css failed light-mode contrast invariants: %v", err)
	}

	canonPath := filepath.Join("..", "..", "stddoc-lib", "lib", "feedback.css")
	if canonRaw, err := os.ReadFile(canonPath); err == nil {
		if err := checkFeedbackCSSLightModeSafety(string(canonRaw)); err != nil {
			t.Fatalf("stddoc-lib/lib/feedback.css failed light-mode contrast invariants: %v", err)
		}
	}

	// Negative controls: prove the invariant detector catches real regressions.
	badCases := []struct {
		name string
		css  string
	}{
		{
			name: "root-missing-color",
			css: `#claude-feedback-root { --fg: #eef2f8; color-scheme: dark; }
.cf-q { color: var(--text, inherit); }
.cf-whisper { color: var(--cf-whisper-text, var(--text, inherit)); }
.cf-whisper .cf-btn-primary { color: var(--cf-whisper-accent-ink, var(--accent-ink, var(--bg, #fff))); }`,
		},
		{
			name: "cf-q-dark-fallback",
			css: `#claude-feedback-root { --fg: #eef2f8; color: var(--fg); color-scheme: dark; }
.cf-q { color: var(--text, inherit); }
.cf-q label { color: var(--text-2, #cbd5e1); }
.cf-whisper { color: var(--cf-whisper-text, var(--text, inherit)); }
.cf-whisper .cf-btn-primary { color: var(--cf-whisper-accent-ink, var(--accent-ink, var(--bg, #fff))); }`,
		},
		{
			name: "whisper-missing-text-token",
			css: `#claude-feedback-root { --fg: #eef2f8; color: var(--fg); color-scheme: dark; }
.cf-q { color: var(--text, inherit); }
.cf-whisper { border: 1px solid #e2e2e2; }
.cf-whisper .cf-btn-primary { color: #fff; }`,
		},
	}
	for _, tc := range badCases {
		if err := checkFeedbackCSSLightModeSafety(tc.css); err == nil {
			t.Errorf("negative control %q unexpectedly passed invariant check", tc.name)
		}
	}
}

func checkStyleLockCSSCustomHostSafety(css string) error {
	cleaned := cssCommentRe.ReplaceAllString(css, "")
	sawBody := false
	sawH1 := false
	for _, m := range cssRuleBlockRe.FindAllStringSubmatch(cleaned, -1) {
		selList := strings.TrimSpace(m[1])
		for _, rawPart := range strings.Split(selList, ",") {
			part := strings.TrimSpace(rawPart)
			if part == "" {
				continue
			}
			isHostOverride := strings.Contains(part, "html[data-style]") || bareDataStyleAttrRe.MatchString(part)
			if !isHostOverride {
				continue
			}
			if !strings.Contains(part, `:not([data-style="custom"])`) {
				return fmt.Errorf("style-lock selector %q must exclude custom (:not([data-style=\"custom\"]))", part)
			}
			if !strings.Contains(part, `:not([data-style="_page"])`) {
				return fmt.Errorf("style-lock selector %q must exclude _page (:not([data-style=\"_page\"]))", part)
			}
			if strings.HasSuffix(part, " body") {
				sawBody = true
			}
			if strings.HasSuffix(part, " h1") && !strings.Contains(part, ".pager-shell") {
				sawH1 = true
			}
		}
	}
	if !sawBody {
		return fmt.Errorf("style-lock.css missing html[data-style]... body rule")
	}
	if !sawH1 {
		return fmt.Errorf("style-lock.css missing html[data-style]... h1 rule")
	}
	return nil
}

func TestStyleLockCSSExcludesCustomAndPageHostOverrides(t *testing.T) {
	embRaw, err := embeddedLibFS.ReadFile("embedded_lib/style-lock.css")
	if err != nil {
		t.Fatalf("read embedded style-lock.css: %v", err)
	}
	if err := checkStyleLockCSSCustomHostSafety(string(embRaw)); err != nil {
		t.Fatalf("embedded_lib/style-lock.css failed custom/_page host safety: %v", err)
	}

	canonPath := filepath.Join("..", "..", "stddoc-lib", "lib", "style-lock.css")
	if canonRaw, err := os.ReadFile(canonPath); err == nil {
		if err := checkStyleLockCSSCustomHostSafety(string(canonRaw)); err != nil {
			t.Fatalf("stddoc-lib/lib/style-lock.css failed custom/_page host safety: %v", err)
		}
	}

	// Negative controls: prove the invariant detector catches unguarded host rules.
	badCases := []struct {
		name string
		css  string
	}{
		{
			name: "unguarded-body",
			css: `html[data-style] body { background: var(--bg); color: var(--text); }
html[data-style]:not([data-style="custom"]):not([data-style="_page"]) h1 { color: transparent; }`,
		},
		{
			name: "unguarded-h1",
			css: `html[data-style]:not([data-style="custom"]):not([data-style="_page"]) body { background: var(--bg); }
html[data-style] h1 { color: transparent; }`,
		},
		{
			name: "missing-page-exclusion-on-body",
			css: `html[data-style]:not([data-style="custom"]) body { background: var(--bg); }
html[data-style]:not([data-style="custom"]):not([data-style="_page"]) h1 { color: transparent; }`,
		},
		{
			name: "missing-custom-exclusion-on-h1",
			css: `html[data-style]:not([data-style="custom"]):not([data-style="_page"]) body { background: var(--bg); }
html[data-style]:not([data-style="_page"]) h1 { color: transparent; }`,
		},
		{
			name: "unguarded-bare-data-style-font",
			css: `[data-style] { font-family: var(--sans); }
html[data-style]:not([data-style="custom"]):not([data-style="_page"]) body { background: var(--bg); }
html[data-style]:not([data-style="custom"]):not([data-style="_page"]) h1 { color: transparent; }`,
		},
		{
			name: "missing-body-and-h1-rules",
			css: `[data-style="techno-dark"] { --bg: #0a0e17; }`,
		},
	}
	for _, tc := range badCases {
		if err := checkStyleLockCSSCustomHostSafety(tc.css); err == nil {
			t.Errorf("negative control %q unexpectedly passed custom/_page host safety check", tc.name)
		}
	}
}
