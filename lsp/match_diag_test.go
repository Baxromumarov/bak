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

func TestCLIAndLSPAgreeOnMissingMatchArm(t *testing.T) {
	dir := t.TempDir()
	mainPath := filepath.Join(dir, "main.bak")
	mainSrc := strings.Join([]string{
		"// bak:language 0.2",
		"package main",
		"enum Color { Red Green Blue }",
		"func paint(c: Color) -> (string) {",
		"    return match c {",
		"        Red -> \"red\"",
		"        Green -> \"green\"",
		"    }",
		"}",
		"func main() -> (void) { return void }",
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
	if checkErr == nil || !strings.Contains(cli, "E0310") || !strings.Contains(cli, "'Blue'") {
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
		if diag.Code == "E0310" && strings.Contains(diag.Message, "'Blue'") {
			match = diag
			break
		}
	}
	if match == nil {
		t.Fatalf("LSP did not publish E0310, diagnostics=%#v", published.Diagnostics)
	}
	if match.Range.Start.Line+1 != atoi(t, loc[1]) || match.Range.Start.Character+1 != atoi(t, loc[2]) {
		t.Fatalf("CLI %s:%s LSP range %#v", loc[1], loc[2], match.Range)
	}
}
