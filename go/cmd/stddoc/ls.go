package main

import (
	"fmt"
	"os"
	"strings"

	"stddoc/internal/serve"
)

// cmdLs lists every mounted living document on the active single-host server
// (cf-serve or single-user daemon), falling back to the legacy per-port band
// sweep when no host is active (or when --legacy is passed).
//
//	stddoc ls [--legacy]
func cmdLs(args []string) error {
	legacyOnly := false
	for _, a := range args {
		if a == "--legacy" {
			legacyOnly = true
		}
	}

	if !legacyOnly {
		if baseURL, source, ok := discoverLiveHost(); ok {
			mounts, err := listMountsOnHost(baseURL)
			if err == nil {
				if len(mounts) == 0 {
					fmt.Fprintf(os.Stdout, "No mounted documents on %s (%s).\n", baseURL, source)
					return nil
				}
				fmt.Fprintf(os.Stdout, "%-20s %5s %5s  %-18s %-38s %s\n", "SLUG", "PAGES", "OPEN", "NOTE", "URL", "DIR")
				base := strings.TrimRight(baseURL, "/")
				for _, m := range mounts {
					note := m.Note
					if note == "" {
						note = "—"
					}
					if len(note) > 18 {
						note = note[:17] + "…"
					}
					u := base + "/d/" + m.Slug + "/"
					fmt.Fprintf(os.Stdout, "%-20s %5d %5d  %-18s %-38s %s\n", m.Slug, m.Pages, m.UnreadCount, note, u, m.Dir)
				}
				return nil
			}
		}
	}
	return serve.List(os.Stdout)
}
