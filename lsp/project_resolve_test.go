package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/baxromumarov/bak/pkg/packages"
)

func TestLSPAndResolverFindTheSameImportedDeclaration(t *testing.T) {
	fixture := t.TempDir()
	cache := t.TempDir()
	app := t.TempDir()
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(fixture, "index"), "bak 1\npackage greet 1.0.0 abc123\n")
	write(filepath.Join(fixture, "abc123", "bak.mod"), "bak 1\nmodule greet\n")
	write(filepath.Join(fixture, "abc123", "greet.bak"), "package greet\npub func hello() -> (string) { return \"hello\" }\n")
	write(filepath.Join(app, "bak.mod"), "bak 1\nmodule app\nsource "+fixture+"\nrequire greet 1.0.0\n")
	mainSrc := "package main\nimport greet \"greet\"\nfunc main() -> (void) {\n    println(greet.hello())\n}\n"
	mainPath := filepath.Join(app, "main.bak")
	write(mainPath, mainSrc)

	packages.SetMode(packages.Mode{Project: app, CacheDir: cache})
	t.Cleanup(func() { packages.SetMode(packages.Mode{}) })
	if err := packages.Fetch(app, cache); err != nil {
		t.Fatal(err)
	}
	resolved := packages.ResolveImportPathDetailedFromRoot("greet", mainPath, app)
	if resolved.Resolved == "" {
		t.Fatalf("resolver hint %s", resolved.Hint)
	}

	uri := pathToURI(mainPath)
	s := NewServer()
	s.RootPath = app
	s.Documents[uri] = mainSrc
	published := analyzeDiagnostics(t, s, uri, mainSrc)
	for _, diag := range published.Diagnostics {
		if diag.Severity == 1 {
			t.Fatalf("LSP error %v %s", diag.Code, diag.Message)
		}
	}
	line, col := findLineCol(mainSrc, "greet.hello")
	if line < 0 {
		t.Fatal("call site missing")
	}
	col += len("greet.")
	locs := s.handleDefinition(mustRequest(t, DefinitionParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
		Position:     Position{Line: line, Character: col},
	}))
	if len(locs) == 0 {
		t.Fatal("LSP did not resolve greet.hello")
	}
	got := uriToPath(locs[0].URI)
	want := filepath.Join(resolved.Resolved, "greet.bak")
	if got != want && !strings.HasSuffix(got, filepath.Join("greet", "abc123", "greet.bak")) {
		t.Fatalf("LSP definition %s, resolver package %s", got, resolved.Resolved)
	}
}
