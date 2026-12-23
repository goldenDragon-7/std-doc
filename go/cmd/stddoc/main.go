// Command stddoc is the Go port of the std-doc engine: one signed static binary
// that renders a source.json byte-identical to the Python reference, freezes
// self-contained, and shells out to nothing at runtime.
//
//	stddoc publish    <source.json> <out-dir> [--style <name>]
//	stddoc lint       <source.json>
//	stddoc freeze     <dir>
//	stddoc serve      <dir>
//	stddoc daemon     <start|status|stop>
//	stddoc unmount    <slug>
//	stddoc inject     <dir>
//	stddoc ls
//	stddoc status     <dir|slug>
//	stddoc roll       <source.json> --slug <slug>
//	stddoc graduate   <dir|slug>
//	stddoc primitives
//	stddoc templates
//	stddoc bundle-codraw
//	stddoc version
//	stddoc help
//
// Acceptance gate: conformance/run_go.sh — empty diff vs the language-neutral
// goldens across all conformance cases.
package main

import (
	"fmt"
	"os"
	"strings"
)

// version is stamped at build time via -ldflags "-X main.version=…".
// Unstamped dev builds report "dev".
var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "stddoc:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: stddoc <publish|lint|freeze|serve|daemon|unmount|inject|ls|status|roll|graduate|primitives|templates|bundle-codraw|version|help> ...")
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "help", "--help", "-h":
		return cmdHelp(rest)
	case "version", "--version", "-v":
		return cmdVersion(rest)
	case "publish":
		return cmdPublish(rest)
	case "lint":
		return cmdLint(rest)
	case "freeze":
		return cmdFreeze(rest)
	case "serve":
		return cmdServe(rest)
	case "daemon":
		return cmdDaemon(rest)
	case "unmount":
		return cmdUnmount(rest)
	case "inject":
		return cmdInject(rest)
	case "ls":
		return cmdLs(rest)
	case "status":
		return cmdStatus(rest)
	case "roll":
		return cmdRoll(rest)
	case "graduate":
		return cmdGraduate(rest)
	case "primitives":
		return cmdPrimitives(rest)
	case "templates":
		return cmdTemplates(rest)
	case "bundle-codraw":
		return cmdBundleCodraw(rest)
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func cmdHelp(args []string) error {
	for _, a := range args {
		if err := rejectUnknownFlag(a); err != nil {
			return err
		}
		return fmt.Errorf("unexpected argument %q for stddoc help", a)
	}
	fmt.Print(`stddoc — living HTML document compiler and review server

Usage:
  stddoc <command> [flags] [args]

Commands:
  publish <source.json> <out-dir> [--style <name>] [--layout <name>] [--no-lint] [--plugins <dir>]
      Compile source JSON into a multi-page or standalone living HTML document.
  lint <source.json> [--lint-only] [--quiet] [--plugins <dir>]
      Validate source JSON schema, primitives, and rendered output.
  freeze <dir> [<title>] [--out <dir>] [--plugins <dir>]
      Bake a published document into a self-contained single-file HTML bundle.
  serve <dir> [--slug <slug>] [--note <text>] [--recursive] [--standalone]
        [--port <n>] [--strict-port] [--port-scan <n>] [--idle-timeout <s>]
        [--exit-with-parent] [--bind-all] [--state-dir <dir>] [--plugins <dir>]
      Mount on the live single-user daemon (auto-started on 127.0.0.1:33333)
      or run a dedicated single-doc server with --standalone.
  daemon <start|status|stop> [--port <n>] [--state-dir <dir>] [--bind-all] [--plugins <dir>] [--foreground]
      Manage the single-user multi-document stddoc daemon.
  unmount <slug>
      Remove a mounted document from the live stddoc host.
  inject <dir> [--recursive]
      Inject interactive feedback and style-lock tags into HTML files.
  ls [--legacy]
      List mounted documents on the live host (or legacy port-band servers).
  status <dir|slug>
      Show pending, answered, and declined feedback counts for a document.
  roll <source.json> --slug <slug> [--no-commit] [--plugins <dir>]
      Publish and update a tracked document repository.
  graduate <dir|slug> --version <tag>
      Archive resolved feedback inbox entries into feedback/archive/<version>/.
  primitives [--json] [--plugins <dir>]
      List available Layer-1 content primitives.
  templates [--json] [--plugins <dir>]
      List available Layer-2 document templates.
  bundle-codraw [--out <dir>]
      Bundle or verify the vendored local codraw studio assets.
  version, --version, -v
      Print the stddoc version.
  help, --help, -h
      Print this usage guide and exit.
`)
	return nil
}

func cmdVersion(args []string) error {
	for _, a := range args {
		if err := rejectUnknownFlag(a); err != nil {
			return err
		}
		return fmt.Errorf("unexpected argument %q for stddoc version", a)
	}
	fmt.Println("stddoc", version)
	return nil
}

// rejectUnknownFlag returns a clean error if arg looks like an unrecognized CLI flag.
func rejectUnknownFlag(arg string) error {
	if strings.HasPrefix(arg, "-") {
		return fmt.Errorf("unknown flag: %s", arg)
	}
	return nil
}
