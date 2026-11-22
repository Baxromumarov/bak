package cliapp

import (
	"fmt"
	"io"
	"strings"

	"github.com/baxromumarov/bak/internal/buildinfo"
	"github.com/baxromumarov/bak/internal/cli"
	commandpkg "github.com/baxromumarov/bak/internal/cli/commands"
	"github.com/baxromumarov/bak/pkg/packages"
)

// Execute parses CLI args and dispatches to the registered command set.
func Execute(rawArgs []string, stdout io.Writer) error {
	ctx, commandArgs, err := buildContext(rawArgs)
	if err != nil {
		return err
	}

	registry := cli.NewRegistry()
	service := newCommandService(stdout)
	registry.Register(commandpkg.NewRunCommand(service))
	registry.Register(commandpkg.NewBuildCommand(service))
	registry.Register(commandpkg.NewCheckCommand(service))
	registry.Register(commandpkg.NewTestCommand(service))
	registry.Register(commandpkg.NewDoctorCommand(service))
	registry.Register(commandpkg.NewExplainCommand(service))
	registry.Register(commandpkg.NewReplCommand(service))
	registry.Register(commandpkg.NewFetchCommand(service))

	project := ctx.Project
	if project == "" {
		if root := packages.FindProjectRoot(ctx.WorkingDir); packages.HasManifest(root) {
			project = root
		}
	}
	packages.SetMode(packages.Mode{
		Project:  project,
		CacheDir: ctx.CacheDir,
		Offline:  ctx.Offline,
		Frozen:   ctx.Frozen,
	})
	defer packages.SetMode(packages.Mode{})

	if shouldShowHelp(commandArgs) {
		printHelp(stdout, commandArgs)
		return nil
	}
	if shouldShowVersion(commandArgs) {
		return printVersion(stdout, commandArgs[1:])
	}
	if shouldShowCommandHelp(registry, commandArgs) {
		printHelp(stdout, []string{"help", commandArgs[0]})
		return nil
	}

	if len(commandArgs) > 0 && !registry.Has(commandArgs[0]) {
		// Backward compatibility: `bak <file>` behaves like `bak run <file>`.
		commandArgs = append([]string{"run"}, commandArgs...)
	}

	return registry.Execute(ctx, commandArgs)
}

func shouldShowHelp(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "help", "-h", "--help":
		return true
	default:
		return false
	}
}

func shouldShowVersion(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "version", "-v", "--version":
		return true
	default:
		return false
	}
}

func shouldShowCommandHelp(registry *cli.Registry, args []string) bool {
	if len(args) < 2 || !registry.Has(args[0]) {
		return false
	}
	return args[1] == "--help" || args[1] == "-h" || args[1] == "help"
}

func printVersion(w io.Writer, args []string) error {
	if len(args) > 1 || len(args) == 1 && args[0] != "--json" {
		return fmt.Errorf("version accepts only --json")
	}

	return buildinfo.WriteVersion(w, "bak", len(args) == 1)
}

func printHelp(w io.Writer, args []string) {
	if len(args) > 1 {
		if printCommandHelp(w, args[1]) {
			return
		}
		_, _ = fmt.Fprintf(w, "Unknown command: %s\n\n", args[1])
	}
	lines := []string{
		"Bak language toolchain",
		"",
		"Usage:",
		"  bak [global flags] <command> [args]",
		"  bak [global flags] <file.bak> [-- script args]",
		"",
		"Commands:",
		"  run <file>             Run a Bak source file",
		"  build [-o out] <file>  Build a native executable",
		"  check <file>           Parse and typecheck a source file",
		"  test [path]            Run Bak tests",
		"  fetch                  Install modules from bak.mod into the cache",
		"  repl                   Start the interactive REPL",
		"  doctor                 Check local toolchain health",
		"  explain <code>         Explain a diagnostic code",
		"  help                   Show this help",
		"  version                Show the toolchain version",
		"",
		"Global flags:",
		"  --trace",
		"  --debug-escapes",
		"  --allow-exec",
		"  --allow-net",
		"  --allow-fs-mutate",
		"  --allow-all",
		"  --project <dir>",
		"  --cache <dir>",
		"  --offline",
		"  --frozen",
		"  --exec-timeout <duration>",
		"  --exec-max-output-bytes <bytes>",
	}
	_, _ = fmt.Fprintln(w, strings.Join(lines, "\n"))
}

func printCommandHelp(w io.Writer, name string) bool {
	help, ok := commandHelp[name]
	if !ok {
		return false
	}
	_, _ = fmt.Fprintln(w, strings.Join(help, "\n"))
	return true
}

var commandHelp = map[string][]string{
	"run": {
		"bak run",
		"",
		"Usage:",
		"  bak [global flags] run <file.bak> [-- script args]",
		"  bak [global flags] <file.bak> [-- script args]",
		"",
		"Runs a Bak source file on the VM.",
	},
	"build": {
		"bak build",
		"",
		"Usage:",
		"  bak [global flags] build [-o output] <file.bak>",
		"",
		"Builds a preview Linux/amd64 native executable for the parity-locked native subset.",
		"Use `bak run` for the stable production VM backend. Permission flags are checked at build time.",
	},
	"check": {
		"bak check",
		"",
		"Usage:",
		"  bak check <file.bak>",
		"",
		"Parses and typechecks a Bak source file without running it.",
	},
	"test": {
		"bak test",
		"",
		"Usage:",
		"  bak [global flags] test [path] [--run pattern] [--package name] [--quiet]",
		"",
		"Discovers functions named test_* or testName in .bak files and runs them on the VM.",
	},
	"repl": {
		"bak repl",
		"",
		"Usage:",
		"  bak [global flags] repl",
		"",
		"Starts the interactive Bak REPL.",
	},
	"doctor": {
		"bak doctor",
		"",
		"Usage:",
		"  bak doctor [workspace]",
		"",
		"Checks local toolchain binaries, stdlib files, and a small example smoke test.",
	},
	"explain": {
		"bak explain",
		"",
		"Usage:",
		"  bak explain <diagnostic-code>",
		"  bak explain --list",
		"",
		"Prints diagnostic explanations and suggested fixes.",
	},
	"help": {
		"bak help",
		"",
		"Usage:",
		"  bak help",
		"  bak help <command>",
	},
	"fetch": {
		"bak fetch",
		"",
		"Usage:",
		"  bak [--project dir] [--cache dir] fetch",
		"",
		"Reads bak.mod, verifies each exact revision, and installs it into the package cache.",
		"bak.lock records the source, revision, digest, and dependency graph.",
		"Use --offline and --frozen to build from that lock and cache.",
	},
	"version": {
		"bak version",
		"",
		"Usage:",
		"  bak version [--json]",
		"  bak version --json",
		"",
		"Prints the Bak toolchain version and build metadata when available.",
	},
}
