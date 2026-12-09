package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"stddoc/internal/serve"
	"stddoc/pkg/stddocserve"
)

// cmdStatus prints which reader comments are still open vs answered vs declined.
// Accepts either a mounted slug (queried from the active single-host server)
// or a document directory path (checking the live host's mount table first so
// overlay-stored feedback is included, then falling back to local feedback/).
//
//	stddoc status <slug|dir>
func cmdStatus(args []string) error {
	rest := []string{}
	endOfFlags := false
	for _, a := range args {
		if !endOfFlags {
			if a == "--" {
				endOfFlags = true
				continue
			}
			if err := rejectUnknownFlag(a); err != nil {
				return err
			}
		}
		rest = append(rest, a)
	}
	if len(rest) < 1 {
		return fmt.Errorf("usage: stddoc status <slug|dir>")
	}
	if len(rest) > 1 {
		return fmt.Errorf("unexpected argument %q for stddoc status", rest[1])
	}
	target := rest[0]

	if baseURL, _, ok := discoverLiveHost(); ok {
		// 1. Direct slug match.
		if st, err := statusOnHost(baseURL, target); err == nil {
			printMountStatus(st)
			return nil
		}
		// 2. Match by absolute directory path against mounted docs.
		if absDir, err := filepath.Abs(target); err == nil {
			if mounts, lerr := listMountsOnHost(baseURL); lerr == nil {
				for _, m := range mounts {
					if filepath.Clean(m.Dir) == filepath.Clean(absDir) {
						if st, serr := statusOnHost(baseURL, m.Slug); serr == nil {
							printMountStatus(st)
							return nil
						}
					}
				}
			}
		}
	}

	info, err := os.Stat(target)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("no mounted doc or directory found for %q", target)
	}

	return serve.Status(target, os.Stdout)
}

func printMountStatus(st *stddocserve.MountStatus) {
	if st.Total == 0 {
		fmt.Fprintf(os.Stdout, "No comments for %s (%s).\n", st.Slug, filepath.Join(st.Mount.StateDir, "feedback", "inbox.jsonl"))
		return
	}
	fmt.Fprintf(os.Stdout, "%d comment(s): %d open · %d answered · %d declined\n",
		st.Total, st.Open, st.Answered, st.Declined)
	if st.Open == 0 {
		fmt.Fprintln(os.Stdout, "\n✓ Nothing open — every comment has been answered or declined.")
		return
	}
	var open []stddocserve.CommentStatus
	for _, c := range st.Comments {
		if c.State == "pending" {
			open = append(open, c)
		}
	}
	sort.SliceStable(open, func(i, j int) bool { return open[i].ID < open[j].ID })
	fmt.Fprintln(os.Stdout, "\nOPEN (unaddressed):")
	for _, c := range open {
		fmt.Fprintf(os.Stdout, "  • %s  [%s]\n", c.ID, c.Page)
		if c.Quote != "" {
			fmt.Fprintf(os.Stdout, "      on: %q\n", truncateRunes(c.Quote, 70))
		}
		if c.Text != "" {
			fmt.Fprintf(os.Stdout, "      said: %s\n", truncateRunes(c.Text, 100))
		}
	}
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
