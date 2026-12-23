package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"stddoc/internal/serve"
	"stddoc/pkg/stddocserve"
)

// cmdServe mounts a directory of living HTML pages onto the active single-host
// stddoc server (cf-serve or the single-user daemon), or runs the legacy
// standalone per-doc server when --standalone is explicitly requested.
//
// Discovery order (when --standalone is not set):
//
//  1. STDDOC_HOST_URL (if live /health == 200) -> mount, 0 new processes
//
//  2. <config>/cf-serve.json (if live /health == 200) -> mount, 0 new processes
//
//  3. <config>/daemon.json (if live /health == 200) -> mount, 0 new processes
//
//  4. Auto-start single-user daemon (default 127.0.0.1:33333), then mount
//
//     stddoc serve <dir> [--slug SLUG] [--note TEXT] [--recursive] [--plugins DIR]
//     [--standalone] [--port N] [--strict-port] [--port-scan N]
//     [--idle-timeout S] [--exit-with-parent] [--bind-all] [--state-dir <dir>]
func cmdServe(args []string) error {
	opt := serve.Options{
		Port:        0,
		PortScan:    50,
		IdleTimeout: serve.DefaultIdleTimeout,
	}
	var dir, plugins, slug, stateDir string
	var standalone, bindAll bool
	var hostFlags []string
	seenHostFlag := map[string]bool{}
	markHostFlag := func(flag string) {
		if !seenHostFlag[flag] {
			seenHostFlag[flag] = true
			hostFlags = append(hostFlags, flag)
		}
	}
	rest := []string{}
	endOfFlags := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if endOfFlags {
			rest = append(rest, a)
			continue
		}
		if a == "--" {
			endOfFlags = true
			continue
		}
		next := func() (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s needs a value", a)
			}
			i++
			return args[i], nil
		}
		switch a {
		case "--standalone":
			standalone = true
		case "--slug":
			v, err := next()
			if err != nil {
				return err
			}
			slug = v
		case "--state-dir":
			markHostFlag("--state-dir")
			v, err := next()
			if err != nil {
				return err
			}
			stateDir = v
		case "--bind-all":
			markHostFlag("--bind-all")
			bindAll = true
		case "--port":
			markHostFlag("--port")
			v, err := next()
			if err != nil {
				return err
			}
			if opt.Port, err = strconv.Atoi(v); err != nil {
				return fmt.Errorf("--port: %w", err)
			}
		case "--port-scan":
			markHostFlag("--port-scan")
			v, err := next()
			if err != nil {
				return err
			}
			if opt.PortScan, err = strconv.Atoi(v); err != nil {
				return fmt.Errorf("--port-scan: %w", err)
			}
		case "--idle-timeout":
			markHostFlag("--idle-timeout")
			v, err := next()
			if err != nil {
				return err
			}
			if opt.IdleTimeout, err = strconv.Atoi(v); err != nil {
				return fmt.Errorf("--idle-timeout: %w", err)
			}
		case "--note":
			v, err := next()
			if err != nil {
				return err
			}
			opt.Note = v
		case "--plugins":
			v, err := next()
			if err != nil {
				return err
			}
			plugins = v
		case "--strict-port":
			markHostFlag("--strict-port")
			opt.StrictPort = true
		case "--exit-with-parent":
			markHostFlag("--exit-with-parent")
			opt.ExitWithParent = true
		case "--recursive", "-r":
			opt.Recursive = true
		default:
			if err := rejectUnknownFlag(a); err != nil {
				return err
			}
			rest = append(rest, a)
		}
	}
	if len(rest) < 1 {
		return fmt.Errorf("usage: stddoc serve <dir> [--slug SLUG] [--standalone] [--port N] [--strict-port] [--port-scan N] [--idle-timeout S] [--exit-with-parent] [--recursive] [--note TEXT] [--plugins DIR] [--bind-all] [--state-dir <dir>]")
	}
	dir = rest[0]

	// Legacy single-doc per-port compatibility path (PLAN.2.1).
	if standalone {
		root, err := resolveLibRoot(plugins)
		if err != nil {
			return err
		}
		opt.LibRoot = root
		opt.BindAll = bindAll
		opt.StateDir = stateDir
		return serve.Run(dir, opt)
	}

	absDir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}

	baseURL, source, ok := discoverLiveHost()
	if ok && len(hostFlags) > 0 {
		return fmt.Errorf("cannot apply host-level flag(s) %s: live stddoc host (%s) is already running at %s (pass --standalone for a dedicated server, or restart the daemon)", strings.Join(hostFlags, ", "), source, baseURL)
	}
	if !ok {
		d, err := startDaemonBackground(daemonStartOpts{
			Port:     opt.Port,
			StateDir: stateDir,
			BindAll:  bindAll,
			Plugins:  plugins,
		})
		if err != nil {
			return fmt.Errorf("auto-start stddoc daemon: %w", err)
		}
		baseURL = d.URL
		source = "daemon (auto-started)"
	}

	m, err := mountOnHost(baseURL, stddocserve.MountOptions{
		Dir:       absDir,
		Slug:      slug,
		Note:      opt.Note,
		Recursive: opt.Recursive,
	})
	if err != nil {
		return err
	}

	liveURL := strings.TrimRight(baseURL, "/") + "/d/" + m.Slug + "/"
	hubURL := strings.TrimRight(baseURL, "/") + "/"
	fmt.Printf("[stddoc] mounted %s on %s\n", m.Dir, source)
	fmt.Printf("[stddoc] slug:    %s\n", m.Slug)
	fmt.Printf("[stddoc] open:    %s\n", liveURL)
	fmt.Printf("[stddoc] hub:     %s\n", hubURL)
	fmt.Printf("[stddoc] inbox:   %s\n", filepath.Join(m.StateDir, "feedback", "inbox.jsonl"))
	return nil
}
