package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"stddoc/internal/core"
	"stddoc/internal/library"
)

// cmdTemplates lists installed data-driven JSON layout templates from
// stddoc-lib/layouts/*.json (or --plugins <dir>/layouts/*.json).
//
//	stddoc templates [--plugins <dir>] [--count] [--json]
func cmdTemplates(args []string) error {
	var plugins string
	countOnly := false
	jsonOut := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--plugins":
			if i+1 >= len(args) {
				return fmt.Errorf("--plugins needs a value")
			}
			plugins = args[i+1]
			i++
		case "--count":
			countOnly = true
		case "--json":
			jsonOut = true
		default:
			if err := rejectUnknownFlag(args[i]); err != nil {
				return err
			}
			return fmt.Errorf("unexpected argument %q for stddoc templates (usage: stddoc templates [--plugins <dir>] [--count] [--json])", args[i])
		}
	}

	root, err := resolveLibRoot(plugins)
	if err != nil {
		return err
	}
	lib, err := library.Load(root)
	if err != nil {
		return err
	}
	defs, err := core.ListLayouts(lib)
	if err != nil {
		return err
	}

	if countOnly {
		names := make([]string, 0, len(defs))
		for _, d := range defs {
			names = append(names, d.Name)
		}
		payload := map[string]any{
			"layout_templates": len(defs),
			"names":            names,
		}
		b, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}

	if jsonOut {
		type layoutSummary struct {
			Name        string   `json:"name"`
			Label       string   `json:"label"`
			Category    string   `json:"category"`
			Description string   `json:"description"`
			ShellClass  string   `json:"shell_class"`
			NavMode     string   `json:"nav_mode"`
			Supports    []string `json:"supports"`
		}
		items := make([]layoutSummary, 0, len(defs))
		for _, d := range defs {
			items = append(items, layoutSummary{
				Name:        d.Name,
				Label:       d.Label,
				Category:    d.Category,
				Description: d.Description,
				ShellClass:  d.ShellClass,
				NavMode:     d.NavMode,
				Supports:    d.Supports,
			})
		}
		b, err := json.MarshalIndent(items, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}

	fmt.Printf("Installed layout templates (%d):\n", len(defs))
	for _, d := range defs {
		fmt.Printf("  %-12s [%-13s | nav:%-7s] %s\n", d.Name, d.Category, d.NavMode, d.Description)
		if len(d.Supports) > 0 {
			fmt.Printf("  %-12s supports: %s\n", "", strings.Join(d.Supports, ", "))
		}
	}
	return nil
}
