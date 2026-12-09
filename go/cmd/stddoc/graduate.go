package main

import (
	"fmt"
	"os"
	"path/filepath"

	"stddoc/internal/lifecycle"
)

// cmdGraduate sheds a comment round: the live feedback inbox/history are
// quarantined under feedback/archive/<version>/ and reset, keeping the doc live
// and listening (Covenant V).
//
//	stddoc graduate <slug|dir> [--version v3]
//
// Accepts either a local doc directory containing feedback/ or a mounted slug/dir
// on the active single-host server (whose feedback lives under <StateDir>/feedback/).
// --version is the archive key. the legacy tool required it; here it is OPTIONAL —
// when omitted the round is keyed by the current UTC stamp, so `graduate <dir>`
// works standalone while `--version v3` still matches the reference exactly.
func cmdGraduate(args []string) error {
	var target, version string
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
			case "--version":
				if i+1 >= len(args) {
					return fmt.Errorf("--version needs a value")
				}
				version = args[i+1]
				i++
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
		return fmt.Errorf("usage: stddoc graduate <slug|dir> [--version v3]")
	}
	if len(rest) > 1 {
		return fmt.Errorf("unexpected argument %q for stddoc graduate", rest[1])
	}
	target = rest[0]
	if version == "" {
		version = lifecycle.UTCStamp()
	}

	dir := ""
	if info, err := os.Stat(filepath.Join(target, "feedback")); err == nil && info.IsDir() {
		dir = target
	} else if baseURL, _, ok := discoverLiveHost(); ok {
		if st, err := statusOnHost(baseURL, target); err == nil && st.Mount.StateDir != "" {
			dir = st.Mount.StateDir
		} else if mounts, lerr := listMountsOnHost(baseURL); lerr == nil {
			absTarget, absErr := filepath.Abs(target)
			for _, m := range mounts {
				if m.StateDir == "" {
					continue
				}
				if m.Slug == target || (absErr == nil && filepath.Clean(m.Dir) == filepath.Clean(absTarget)) {
					dir = m.StateDir
					break
				}
			}
		}
	}
	if dir == "" {
		return fmt.Errorf("no feedback/ dir under %q and no matching mounted doc found on live host", target)
	}

	rec, err := lifecycle.Graduate(dir, version, nil)
	if err != nil {
		return err
	}
	fmt.Printf("graduate: shed %d comment(s) → %s  (doc stays live + listening)\n", rec.Comments, rec.Archive)
	return nil
}
