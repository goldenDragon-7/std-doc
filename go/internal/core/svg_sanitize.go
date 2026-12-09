package core

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var reXMLProlog = regexp.MustCompile(`(?is)^\s*<\?xml\b[^?]*\?>\s*`)

// allowedSVGTags is the strict element whitelist for inline SVGs embedded via
// `diagram` (Flint) and `canvas` (snapshot). Active/HTML-embedding tags such as
// script, foreignObject, iframe, object, embed, img, style, animate, and set
// are deliberately excluded.
var allowedSVGTags = map[string]bool{
	"svg":            true,
	"g":              true,
	"defs":           true,
	"symbol":         true,
	"use":            true,
	"title":          true,
	"desc":           true,
	"path":           true,
	"rect":           true,
	"circle":         true,
	"ellipse":        true,
	"line":           true,
	"polyline":       true,
	"polygon":        true,
	"text":           true,
	"tspan":          true,
	"textpath":       true,
	"lineargradient": true,
	"radialgradient": true,
	"stop":           true,
	"clippath":       true,
	"mask":           true,
	"pattern":        true,
	"marker":         true,
	"filter":         true,
	"fegaussianblur": true,
	"feoffset":       true,
	"feblend":        true,
	"fecolormatrix":  true,
	"fedropshadow":   true,
	"femerge":        true,
	"femergenode":    true,
	"a":              true,
}

// sanitizeSVGFragment parses an untrusted SVG fragment with the HTML5 parser,
// enforces strict element/attribute/URI rules (rejecting <script>, on*=,
// javascript:, <foreignObject>, <iframe>, <object>, <embed>, <img>, etc.), and
// re-serializes from the parsed tree.
func sanitizeSVGFragment(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("empty svg")
	}
	trimmed = reXMLProlog.ReplaceAllString(trimmed, "")
	if strings.TrimSpace(trimmed) == "" {
		return "", fmt.Errorf("empty svg")
	}

	ctx := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(strings.NewReader(trimmed), ctx)
	if err != nil {
		return "", fmt.Errorf("unparseable svg: %w", err)
	}

	svgCount := 0
	for _, n := range nodes {
		switch n.Type {
		case html.TextNode:
			if strings.TrimSpace(n.Data) != "" {
				return "", fmt.Errorf("unexpected text outside <svg> root")
			}
		case html.ElementNode:
			if !strings.EqualFold(n.Data, "svg") {
				return "", fmt.Errorf("disallowed root element %q (expected svg)", strings.ToLower(n.Data))
			}
			svgCount++
			if err := validateSVGNode(n); err != nil {
				return "", err
			}
		case html.CommentNode:
			return "", fmt.Errorf("disallowed comment node in svg")
		case html.DoctypeNode:
			return "", fmt.Errorf("disallowed doctype node in svg")
		}
	}
	if svgCount == 0 {
		return "", fmt.Errorf("fragment contains no <svg> root element")
	}

	var b strings.Builder
	for _, n := range nodes {
		if err := html.Render(&b, n); err != nil {
			return "", fmt.Errorf("re-serialize svg: %w", err)
		}
	}
	return b.String(), nil
}

func validateSVGNode(n *html.Node) error {
	switch n.Type {
	case html.ElementNode:
		tag := strings.ToLower(n.Data)
		if !allowedSVGTags[tag] {
			return fmt.Errorf("disallowed svg element %q", tag)
		}
		for _, a := range n.Attr {
			if err := validateSVGAttr(tag, a); err != nil {
				return err
			}
		}
	case html.CommentNode:
		return fmt.Errorf("disallowed comment node in svg")
	case html.DoctypeNode:
		return fmt.Errorf("disallowed doctype node in svg")
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if err := validateSVGNode(c); err != nil {
			return err
		}
	}
	return nil
}

func validateSVGAttr(tag string, a html.Attribute) error {
	key := strings.ToLower(a.Key)
	fullKey := key
	if a.Namespace != "" {
		fullKey = strings.ToLower(a.Namespace) + ":" + key
	}

	if (strings.HasPrefix(key, "on") && len(key) > 2) || (strings.HasPrefix(fullKey, "on") && len(fullKey) > 2) {
		return fmt.Errorf("disallowed event handler attribute %q on <%s>", fullKey, tag)
	}
	switch fullKey {
	case "src", "srcset", "formaction", "data", "autofocus", "contenteditable":
		return fmt.Errorf("disallowed attribute %q on <%s>", fullKey, tag)
	}

	norm := normaliseSVGVal(a.Val)
	if fullKey == "style" {
		if strings.ContainsRune(a.Val, '\\') || strings.Contains(a.Val, "/*") || strings.Contains(a.Val, "*/") ||
			strings.Contains(norm, "/*") || strings.Contains(norm, "*/") {
			return fmt.Errorf("disallowed CSS escape or comment in style on <%s>", tag)
		}
		cssNorm := normaliseSVGVal(unescapeCSSForSVG(a.Val))
		for _, bad := range []string{"url(", "expression(", "javascript:", "vbscript:", "data:", "@import", "behavior:", "-moz-binding"} {
			if strings.Contains(norm, bad) || strings.Contains(cssNorm, bad) {
				return fmt.Errorf("disallowed CSS construct %q in style on <%s>", bad, tag)
			}
		}
		return nil
	}

	if fullKey == "href" || fullKey == "xlink:href" || strings.HasSuffix(fullKey, ":href") ||
		fullKey == "cite" || fullKey == "action" || fullKey == "poster" || fullKey == "background" {
		if tag == "use" {
			if !strings.HasPrefix(norm, "#") {
				return fmt.Errorf("disallowed non-fragment reference on use %s", fullKey)
			}
			return nil
		}
		if !isSafeSVGHref(norm) {
			return fmt.Errorf("disallowed URI scheme in %s on %s", fullKey, tag)
		}
		return nil
	}

	for _, bad := range []string{"javascript:", "vbscript:", "data:text/html", "url(http", "url(//", "expression("} {
		if strings.Contains(norm, bad) {
			return fmt.Errorf("disallowed active value in %s on %s", fullKey, tag)
		}
	}
	return nil
}

func normaliseSVGVal(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r <= 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return strings.ToLower(b.String())
}

func unescapeCSSForSVG(raw string) string {
	var stripped strings.Builder
	stripped.Grow(len(raw))
	for i := 0; i < len(raw); {
		if i+1 < len(raw) && raw[i] == '/' && raw[i+1] == '*' {
			end := strings.Index(raw[i+2:], "*/")
			if end < 0 {
				break
			}
			i += 2 + end + 2
			continue
		}
		stripped.WriteByte(raw[i])
		i++
	}
	s := stripped.String()
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			i++
			continue
		}
		if i+1 >= len(s) {
			b.WriteRune(utf8.RuneError)
			break
		}
		if isHexByte(s[i+1]) {
			val := 0
			j := i + 1
			for k := 0; k < 6 && j < len(s) && isHexByte(s[j]); k++ {
				val = val*16 + hexByteVal(s[j])
				j++
			}
			if j+1 < len(s) && s[j] == '\r' && s[j+1] == '\n' {
				j += 2
			} else if j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\r' || s[j] == '\n' || s[j] == '\f') {
				j++
			}
			if val == 0 || val > 0x10FFFF || (val >= 0xD800 && val <= 0xDFFF) {
				b.WriteRune(utf8.RuneError)
			} else {
				b.WriteRune(rune(val))
			}
			i = j
			continue
		}
		if s[i+1] == '\r' && i+2 < len(s) && s[i+2] == '\n' {
			i += 3
			continue
		}
		if s[i+1] == '\r' || s[i+1] == '\n' || s[i+1] == '\f' {
			i += 2
			continue
		}
		r, w := utf8.DecodeRuneInString(s[i+1:])
		b.WriteRune(r)
		i += 1 + w
	}
	return b.String()
}

func isHexByte(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func hexByteVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	default:
		return int(c-'A') + 10
	}
}

func isSafeSVGHref(norm string) bool {
	if norm == "" || strings.HasPrefix(norm, "#") {
		return true
	}
	if strings.HasPrefix(norm, "//") {
		return false
	}
	for i := 0; i < len(norm); i++ {
		switch norm[i] {
		case ':':
			scheme := norm[:i]
			return scheme == "http" || scheme == "https"
		case '/', '?', '#':
			return true
		}
	}
	return true
}
