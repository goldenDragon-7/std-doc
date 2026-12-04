package core

import (
	"regexp"
	"strconv"
	"strings"

	"stddoc/internal/registry"
	"stddoc/internal/wire"
)

// tabs_lint.go — #21 CSS-derived positional reveal-ladder lint ceiling.
//
// Any primitive whose CSS uses a positional `:nth-of-type(N):checked` reveal
// ladder (currently `tabs`) has a hard ceiling N above which authored items
// render into the DOM but are never revealed by CSS. Rather than hardcoding a
// constant that drifts from primitive_css.json, we parse the max N directly
// from the primitive's CSS at registry build time and warn whenever authored
// items exceed that ceiling.

var revealLadderRe = regexp.MustCompile(`:nth-of-type\((\d+)\):checked`)

// cssRevealLadderCeiling parses a primitive's CSS for positional `:nth-of-type(N):checked`
// reveal rules and returns the maximum N found (0 if the primitive has no positional ladder).
func cssRevealLadderCeiling(css string) int {
	maxN := 0
	for _, m := range revealLadderRe.FindAllStringSubmatch(css, -1) {
		n, err := strconv.Atoi(m[1])
		if err == nil && n > maxN {
			maxN = n
		}
	}
	return maxN
}

// findRevealListField inspects a primitive's raw template AST for the first
// top-level `each` list field it iterates over (e.g. "tabs" for the tabs primitive).
func findRevealListField(raw any) string {
	var found string
	var walk func(any)
	walk = func(n any) {
		if found != "" {
			return
		}
		switch v := n.(type) {
		case map[string]any:
			if ep, ok := v["each"].(string); ok && ep != "" && !strings.HasPrefix(ep, "@") {
				found = ep
				return
			}
			for _, val := range v {
				walk(val)
			}
		case []any:
			for _, item := range v {
				walk(item)
			}
		}
	}
	walk(raw)
	return found
}

// revealLadderValidator warns when an authored list exceeds the primitive's
// CSS-derived positional reveal ladder ceiling.
func revealLadderValidator(typ, listField string, ceiling int) func(*wire.OrderedMap) []registry.Finding {
	if listField == "" {
		listField = typ
	}
	return func(b *wire.OrderedMap) []registry.Finding {
		items := list(b, listField)
		if len(items) <= ceiling {
			return nil
		}
		return []registry.Finding{warnf("",
			"%s: %d %s exceed CSS positional reveal ladder ceiling (%d) — item(s) beyond #%d will render blank",
			typ, len(items), listField, ceiling, ceiling)}
	}
}
