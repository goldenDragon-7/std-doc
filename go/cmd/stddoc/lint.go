package main

import (
	"fmt"
	"os"
	"sort"

	"stddoc/internal/core"
	"stddoc/internal/library"
	"stddoc/internal/registry"
	"stddoc/internal/wire"
)

// cmdLint validates a source.json doc-tree and prints findings grouped by level,
// exiting nonzero on any ERROR. The Go port of engine/scripts/lint.py.
//
//	stddoc lint <source.json> [--lint-only] [--quiet] [--plugins <dir>]
//
// --lint-only exits nonzero on ANY finding (errors OR warnings); the default
// exits nonzero only on errors.
func cmdLint(args []string) error {
	var src, plugins string
	lintOnly, quiet := false, false
	rest := []string{}
	endOfFlags := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !endOfFlags {
			if a == "--" {
				endOfFlags = true
				continue
			}
			switch a {
			case "--plugins":
				if i+1 >= len(args) {
					return fmt.Errorf("--plugins needs a value")
				}
				plugins = args[i+1]
				i++
				continue
			case "--lint-only":
				lintOnly = true
				continue
			case "--quiet":
				quiet = true
				continue
			default:
				if err := rejectUnknownFlag(a); err != nil {
					return err
				}
			}
		}
		rest = append(rest, a)
	}
	if len(rest) < 1 {
		return fmt.Errorf("usage: stddoc lint <source.json> [--lint-only] [--quiet] [--plugins <dir>]")
	}
	if len(rest) > 1 {
		return fmt.Errorf("unexpected argument %q for stddoc lint", rest[1])
	}
	src = rest[0]

	root, err := resolveLibRoot(plugins)
	if err != nil {
		return err
	}
	lib, err := library.Load(root)
	if err != nil {
		return err
	}

	findings, err := lintSource(src, lib)
	if err != nil {
		return err
	}

	// C1 — the authored-vs-rendered gate (authored vs rendered + redirects).
	// core.Lint() never renders, by a documented invariant; this second pass
	// does render, and its findings merge into the SAME exit-code decision
	// below. Without this, `stddoc lint` printed "clean ✓" exit 0 on a doc
	// whose reader got an error box where content should have been — a dark
	// instrument, which is strictly worse than no instrument.
	rendered, rerr := lintRendered(src, lib)
	if rerr != nil {
		return rerr
	}
	findings = append(findings, rendered...)

	nErr := core.CountErrors(findings)
	nWarn := core.CountWarns(findings)
	if len(findings) > 0 {
		reportFindings(findings)
		fmt.Fprintf(os.Stderr, "std-doc lint %s: %d error(s), %d warning(s)\n", src, nErr, nWarn)
	} else if !quiet {
		fmt.Printf("std-doc lint %s: clean ✓\n", src)
	}

	// v0.11 S3 — lint-suggestions: a SEPARATE pass (core.LintSuggest), printed
	// as its own clearly-labeled section, NEVER folded into `findings` above.
	// This is deliberate, not an oversight: `findings`/nErr/nWarn feed every
	// exit-code decision below (including --lint-only's "ANY finding" gate),
	// and a suggestion must NEVER trip that gate — "never blocks publish" is a
	// hard rule, not a preference. Read the doc comment on core.LintSuggest.
	if !quiet {
		if doc, derr := wire.ParseOrderedJSON(mustReadFile(src)); derr == nil {
			if suggestions, serr := core.LintSuggest(doc, lib); serr == nil && len(suggestions) > 0 {
				fmt.Println()
				fmt.Println("Suggestions (notes only — never block publish):")
				for _, s := range suggestions {
					fmt.Printf("  [suggest] %s: %s\n", s.Slug, s.Message)
				}
			}
		}
	}

	// exit policy: --lint-only fails on ANY finding; otherwise only on errors.
	// Suggestions are NEVER part of `findings` and NEVER consulted here.
	if lintOnly && len(findings) > 0 {
		os.Exit(1)
	}
	if nErr > 0 {
		os.Exit(1)
	}
	return nil
}

// mustReadFile reads src, returning nil on any error (the suggestion pass is
// best-effort informational output — a read failure here must never abort
// `stddoc lint`, which already reported the real error via lintSource above).
func mustReadFile(src string) []byte {
	b, err := os.ReadFile(src)
	if err != nil {
		return nil
	}
	return b
}

// lintSource reads + parses a source.json and lints it.
func lintSource(src string, lib *library.Library) ([]registry.Finding, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return nil, err
	}
	doc, err := wire.ParseOrderedJSON(data)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", src, err)
	}
	return core.Lint(doc, lib)
}

// lintRendered reads + parses a source.json and runs the C1 authored-vs-rendered
// gate over its RENDERED pages (core.LintRendered). Separate from lintSource
// because core.Lint must never render; see core.LintRendered's doc comment.
func lintRendered(src string, lib *library.Library) ([]registry.Finding, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return nil, err
	}
	doc, err := wire.ParseOrderedJSON(data)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", src, err)
	}
	return core.LintRendered(doc, lib)
}

// reportFindings prints findings to stderr, errors first then warnings, each
// scoped to its slug — mirrors lint.py report().
func reportFindings(findings []registry.Finding) {
	ordered := make([]registry.Finding, len(findings))
	copy(ordered, findings)
	sort.SliceStable(ordered, func(i, j int) bool {
		// errors before warnings; otherwise preserve discovery order.
		return ordered[i].Level == "error" && ordered[j].Level != "error"
	})
	for _, f := range ordered {
		tag := "warn "
		if f.Level == "error" {
			tag = "ERROR"
		}
		fmt.Fprintf(os.Stderr, "  [%s] %s: %s\n", tag, f.Slug, f.Message)
	}
}
