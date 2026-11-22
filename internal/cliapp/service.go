package cliapp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/baxromumarov/bak/internal/cli"
	commandpkg "github.com/baxromumarov/bak/internal/cli/commands"
	"github.com/baxromumarov/bak/internal/config"
	"github.com/baxromumarov/bak/internal/diagnostics"
	"github.com/baxromumarov/bak/internal/driver"
	"github.com/baxromumarov/bak/internal/pipeline"
	"github.com/baxromumarov/bak/internal/runner"
	internaltest "github.com/baxromumarov/bak/internal/test"
	"github.com/baxromumarov/bak/pkg/packages"
	"github.com/baxromumarov/bak/pkg/strfmt"
)

type commandService struct {
	stdout io.Writer
}

func newCommandService(stdout io.Writer) *commandService {
	if stdout == nil {
		stdout = os.Stdout
	}
	return &commandService{stdout: stdout}
}

func (s *commandService) Run(path string, ctx *cli.Context) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("'run' requires a file argument")
	}
	permissions := config.LoadProjectRuntimePermissions(ctx.Permissions)
	p, err := pipeline.LoadFile(path)
	if err != nil {
		return err
	}
	p.DebugEscapes = ctx.DebugEscapes
	return runner.RunVM(context.Background(), p, ctx.ScriptArgs, permissions, ctx.Trace)
}

func (s *commandService) Build(path, output string, ctx *cli.Context) error {
	source := path
	if source == "" || source == "." {
		source = findMainBak(".")
		if source == "" {
			return errors.New("no main.bak found in current directory")
		}
	}

	permissions := config.LoadProjectRuntimePermissions(ctx.Permissions)
	p, err := pipeline.LoadFile(source)
	if err != nil {
		return err
	}
	p.DebugEscapes = ctx.DebugEscapes

	if output == "" {
		output = "a.out"
	}
	if output == "." || output == string(filepath.Separator) {
		return fmt.Errorf("invalid output path: %q", output)
	}

	builtOutput, err := runner.BuildNative(context.Background(), p, output, permissions, ctx.Trace)
	if err != nil {
		return err
	}
	_, _ = strfmt.Fprintln(s.stdout, "Built native: ", builtOutput)
	return nil
}

func (s *commandService) Check(path string, ctx *cli.Context) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("'check' requires a file argument")
	}
	_ = config.LoadProjectRuntimePermissions(ctx.Permissions)
	p, err := pipeline.LoadFile(path)
	if err != nil {
		return err
	}
	if err := p.Typecheck(context.Background()); err != nil {
		return err
	}
	fmt.Fprintln(s.stdout, "Typecheck: OK")
	return nil
}

func (s *commandService) Test(opts commandpkg.TestOptions, ctx *cli.Context) error {
	if len(opts.Targets) == 0 {
		opts.Targets = []string{"."}
	}
	return internaltest.Run(
		opts.Targets,
		ctx.Permissions,
		internaltest.Options{
			Targets:        opts.Targets,
			RunPattern:     opts.RunPattern,
			PackageFilters: opts.PackageFilters,
			Quiet:          opts.Quiet,
		})
}

func (s *commandService) Doctor(root string, _ *cli.Context) error {
	return driver.RunDoctor(s.stdout, root)
}

func (s *commandService) Explain(opts commandpkg.ExplainOptions, _ *cli.Context) error {
	if opts.List {
		diagnostics.PrintCodeList(s.stdout)
		return nil
	}
	if strings.TrimSpace(opts.Code) == "" {
		return fmt.Errorf("'explain' requires a diagnostic code (try 'bak explain --list')")
	}
	if ok := diagnostics.ExplainCode(s.stdout, opts.Code); !ok {
		return fmt.Errorf("unknown diagnostic code: %s", opts.Code)
	}
	return nil
}

func (s *commandService) Fetch(ctx *cli.Context) error {
	root := ctx.Project
	if root == "" {
		root = packages.FindProjectRoot(ctx.WorkingDir)
	}
	if !packages.HasManifest(root) {
		return errors.New("bak.mod not found")
	}
	if err := packages.Fetch(root, ctx.CacheDir); err != nil {
		return err
	}
	_, _ = strfmt.Fprintln(s.stdout, "Fetched ", root)
	return nil
}

func (s *commandService) REPL(ctx *cli.Context) error {
	permissions := config.LoadProjectRuntimePermissions(ctx.Permissions)
	return runREPL(s.stdout, permissions)
}

func findMainBak(dir string) string {
	p := filepath.Join(dir, "main.bak")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return ""
}
