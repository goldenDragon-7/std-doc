package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"stddoc/internal/serve"
	"stddoc/pkg/stddocserve"
)

func renderHostMounts(w io.Writer, baseURL, source string, mounts []stddocserve.Mount) {
	if len(mounts) == 0 {
		fmt.Fprintf(w, "No mounted documents on %s (%s).\n", baseURL, source)
		return
	}
	fmt.Fprintf(w, "%-20s %5s %5s  %-18s %-38s %s\n", "SLUG", "PAGES", "OPEN", "NOTE", "URL", "DIR")
	base := strings.TrimRight(baseURL, "/")
	for _, m := range mounts {
		note := m.Note
		if note == "" {
			note = "—"
		}
		note = truncateRunes(note, 18)
		u := base + "/d/" + m.Slug + "/"
		fmt.Fprintf(w, "%-20s %5d %5d  %-18s %-38s %s\n", m.Slug, m.Pages, m.UnreadCount, note, u, m.Dir)
	}
}

// cmdLs lists every mounted living document on the active single-host server
// (cf-serve or single-user daemon), falling back to the legacy per-port band
// sweep when no host is active (or when --legacy is passed).
//
//	stddoc ls [--legacy]
func cmdLs(args []string) error {
	legacyOnly := false
	for _, a := range args {
		switch a {
		case "--legacy":
			legacyOnly = true
		default:
			if err := rejectUnknownFlag(a); err != nil {
				return err
			}
			return fmt.Errorf("unexpected argument %q for stddoc ls", a)
		}
	}

	if !legacyOnly {
		if baseURL, source, ok := discoverLiveHost(); ok {
			mounts, err := listMountsOnHost(baseURL)
			if err == nil {
				renderHostMounts(os.Stdout, baseURL, source, mounts)
				return nil
			}
		}
	}
	return serve.List(os.Stdout)
}
