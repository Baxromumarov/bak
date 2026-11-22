package main

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/baxromumarov/bak/internal/pipeline"
)

func TestCLIAndLSPAgreeOnFieldMoveDiagnostic(t *testing.T) {
	dir := t.TempDir()
	libPath := filepath.Join(dir, "lib.bak")
	mainPath := filepath.Join(dir, "main.bak")
	if err := os.WriteFile(libPath, []byte("package lib\npub func takeName(name: string) -> (void) {\n    println(name)\n    return void\n}\n"), 0o644); err != nil {
		t.Fatalf("write lib: %v", err)
	}
	mainSrc := strings.Join([]string{
		"package main",
		"import lib \"./lib.bak\"",
		"struct Item { name: string extra: string }",
		"func main() -> (void) {",
		"    var item: Item = Item{name: \"a\", extra: \"b\"}",
		"    lib.takeName(item.name)",
		"    println(item.name)",
		"}",
		"",
	}, "\n")
	if err := os.WriteFile(mainPath, []byte(mainSrc), 0o644); err != nil {
		t.Fatalf("write main: %v", err)
	}

	oldStderr := os.Stderr
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stderr = writer
	p, err := pipeline.LoadFile(mainPath)
	if err != nil {
		writer.Close()
		os.Stderr = oldStderr
		t.Fatalf("load: %v", err)
	}
	checkErr := p.Typecheck(context.Background())
	writer.Close()
	os.Stderr = oldStderr
	buf := make([]byte, 1<<16)
	n, _ := reader.Read(buf)
	cli := string(buf[:n])
	if checkErr == nil || !strings.Contains(cli, "E0100") {
		t.Fatalf("CLI check err=%v output:\n%s", checkErr, cli)
	}
	loc := regexp.MustCompile(regexp.QuoteMeta(mainPath) + `:(\d+):(\d+)`).FindStringSubmatch(cli)
	if loc == nil {
		t.Fatalf("CLI diagnostic has no source range:\n%s", cli)
	}

	uri := pathToURI(mainPath)
	s := NewServer()
	s.RootPath = dir
	s.Documents[uri] = mainSrc
	published := analyzeDiagnostics(t, s, uri, mainSrc)
	var match *Diagnostic
	for i := range published.Diagnostics {
		diag := &published.Diagnostics[i]
		if diag.Code == "E0100" && strings.Contains(diag.Message, "item.name") {
			match = diag
			break
		}
	}
	if match == nil {
		t.Fatalf("LSP did not publish E0100, diagnostics=%#v", published.Diagnostics)
	}
	if match.Range.Start.Line+1 != atoi(t, loc[1]) || match.Range.Start.Character+1 != atoi(t, loc[2]) {
		t.Fatalf("CLI %s:%s LSP range %#v", loc[1], loc[2], match.Range)
	}
}

func atoi(t *testing.T, text string) int {
	t.Helper()
	n := 0
	for _, r := range text {
		n = n*10 + int(r-'0')
	}
	return n
}
