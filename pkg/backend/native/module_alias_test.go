package native

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/baxromumarov/bak/pkg/lexer"
	"github.com/baxromumarov/bak/pkg/packages"
	"github.com/baxromumarov/bak/pkg/parser"
	"github.com/baxromumarov/bak/pkg/typechecker"
)

// A fetched module lives at cache/<module>/<revision>. The revision directory
// name must not become the native symbol prefix: greet.hello stays greet.hello.
func TestNativeModuleAliasUsesModuleName(t *testing.T) {
	packages.GlobalRegistry.Reset()
	t.Cleanup(packages.GlobalRegistry.Reset)
	previous := packages.CurrentMode()
	t.Cleanup(func() { packages.SetMode(previous) })

	fixture := t.TempDir()
	cache := t.TempDir()
	writeNativeFile(t, filepath.Join(fixture, "index"), "bak 1\npackage greet 1.0.0 abc123\npackage util 1.0.0 def456\n")
	writeNativeFile(t, filepath.Join(fixture, "abc123", "bak.mod"), "bak 1\nmodule greet\nrequire util 1.0.0\n")
	writeNativeFile(t, filepath.Join(fixture, "abc123", "greet.bak"), "package greet\nimport util \"util\"\npub func hello() -> (string) { return util.word() }\n")
	writeNativeFile(t, filepath.Join(fixture, "def456", "bak.mod"), "bak 1\nmodule util\n")
	writeNativeFile(t, filepath.Join(fixture, "def456", "util.bak"), "package util\npub func word() -> (string) { return \"hello\" }\n")

	app := t.TempDir()
	writeNativeFile(t, filepath.Join(app, "bak.mod"), "bak 1\nmodule app\nsource "+fixture+"\nrequire greet 1.0.0\n")
	mainPath := filepath.Join(app, "main.bak")
	source := "package main\nimport greet \"greet\"\nfunc main() -> (int) {\n    if greet.hello() == \"hello\" {\n        return 0\n    }\n    return 1\n}\n"
	writeNativeFile(t, mainPath, source)

	if err := packages.Fetch(app, cache); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(fixture); err != nil {
		t.Fatal(err)
	}
	packages.SetMode(packages.Mode{Project: app, CacheDir: cache, Offline: true, Frozen: true})

	l := lexer.New(source)
	p := parser.New(l)
	p.SetFilename(mainPath)
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	// Typecheck leaves the modules in the registry. The native build must
	// still name their nested imports instead of skipping a loaded package.
	tc := typechecker.NewWithPathAndRegistry(mainPath, packages.GlobalRegistry)
	tc.SetSuppressUnused(true)
	if errs := tc.Check(program); len(errs) > 0 {
		t.Fatalf("type errors: %v", errs)
	}

	binary, err := BuildExecutableWithOptions(program, BuildOptions{MainPath: mainPath})
	if err != nil {
		t.Fatal(err)
	}
	code, output := runNativeBinary(t, binary)
	if code != 0 {
		t.Fatalf("exit %d output %q", code, output)
	}
}

func writeNativeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
