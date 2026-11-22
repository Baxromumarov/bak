package cliapp

import (
	"fmt"
	"os"
	"strings"

	"github.com/baxromumarov/bak/internal/cli"
	"github.com/baxromumarov/bak/internal/config"
)

func buildContext(rawArgs []string) (*cli.Context, []string, error) {
	commandArgs, scriptArgs := splitScriptArgs(rawArgs)

	permissions, commandArgs, err := config.ParseRuntimePermissions(commandArgs)
	if err != nil {
		return nil, nil, err
	}
	project, cacheDir, offline, frozen, commandArgs, err := parseProjectFlags(commandArgs)
	if err != nil {
		return nil, nil, err
	}

	commandArgs, traceEnabled := config.StripTraceFlag(commandArgs)
	commandArgs, debugEscapes := config.StripDebugEscapesFlag(commandArgs)
	workingDir, err := os.Getwd()
	if err != nil {
		return nil, nil, err
	}

	ctx := &cli.Context{
		Permissions:  permissions,
		Trace:        traceEnabled,
		DebugEscapes: debugEscapes,
		WorkingDir:   workingDir,
		ScriptArgs:   scriptArgs,
		Project:      project,
		CacheDir:     cacheDir,
		Offline:      offline,
		Frozen:       frozen,
	}
	return ctx, commandArgs, nil
}

func parseProjectFlags(args []string) (project, cacheDir string, offline, frozen bool, rest []string, err error) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--offline":
			offline = true
		case arg == "--frozen":
			frozen = true
		case arg == "--project" || arg == "--cache":
			if i+1 >= len(args) {
				return "", "", false, false, nil, fmt.Errorf("%s requires a path", arg)
			}
			i++
			if arg == "--project" {
				project = args[i]
			} else {
				cacheDir = args[i]
			}
		case strings.HasPrefix(arg, "--project="):
			project = strings.TrimPrefix(arg, "--project=")
		case strings.HasPrefix(arg, "--cache="):
			cacheDir = strings.TrimPrefix(arg, "--cache=")
		default:
			rest = append(rest, arg)
		}
	}
	return project, cacheDir, offline, frozen, rest, nil
}

func splitScriptArgs(args []string) ([]string, []string) {
	dashIndex := -1
	for i, arg := range args {
		if arg == "--" {
			dashIndex = i
			break
		}
	}
	if dashIndex < 0 {
		return args, nil
	}
	return args[:dashIndex], args[dashIndex+1:]
}
