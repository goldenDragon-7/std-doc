package main

import (
	"fmt"

	"stddoc/internal/lifecycle"
)

// cmdRoll snapshots a doc's canonical source.json as the next monotonic version
// and commits THAT JSON to the doc's git home (Covenant V).
//
//	stddoc roll <source.json> [--slug S] [--versions-dir D] [--git-home G]
//	            [--no-commit] [--graduate-dir D]
func cmdRoll(args []string) error {
	var opts lifecycle.RollOptions
	rest := []string{}
	endOfFlags := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !endOfFlags {
			if a == "--" {
				endOfFlags = true
				continue
			}
			needsVal := func() (string, error) {
				if i+1 >= len(args) {
					return "", fmt.Errorf("%s needs a value", a)
				}
				i++
				return args[i], nil
			}
			var err error
			handled := true
			switch a {
			case "--slug":
				opts.Slug, err = needsVal()
			case "--versions-dir":
				opts.VersionsDir, err = needsVal()
			case "--git-home":
				opts.GitHome, err = needsVal()
			case "--graduate-dir":
				opts.GraduateDir, err = needsVal()
			case "--no-commit":
				opts.NoCommit = true
			default:
				handled = false
				if err := rejectUnknownFlag(a); err != nil {
					return err
				}
			}
			if err != nil {
				return err
			}
			if handled {
				continue
			}
		}
		rest = append(rest, a)
	}
	if len(rest) < 1 {
		return fmt.Errorf("usage: stddoc roll <source.json> [--slug S] [--versions-dir D] [--git-home G] [--no-commit] [--graduate-dir D]")
	}
	if len(rest) > 1 {
		return fmt.Errorf("unexpected argument %q for stddoc roll", rest[1])
	}

	rec, err := lifecycle.Roll(rest[0], opts)
	if err != nil {
		return err
	}

	where := "written"
	switch {
	case rec.Committed:
		where = "committed"
	case rec.CommitError != "":
		where = "written (commit skipped: " + rec.CommitError + ")"
	}
	fmt.Printf("roll: %s  → v%d @ %s  [%s]\n", rec.Filename, rec.Version, rec.Stamp, where)
	if rec.Graduated != nil {
		g := rec.Graduated
		fmt.Printf("  graduated: shed %d comment(s) → %s (doc stays live)\n", g.Comments, g.Archive)
	}
	return nil
}
