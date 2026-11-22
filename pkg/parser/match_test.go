package parser

import (
	"strings"
	"testing"

	"github.com/baxromumarov/bak/pkg/ast"
	"github.com/baxromumarov/bak/pkg/lexer"
)

func parseMatchSource(t *testing.T, source string) *ast.Program {
	t.Helper()
	p := New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	return program
}

func TestLanguageDirectiveAndMatchExpression(t *testing.T) {
	program := parseMatchSource(t, `
// leading note
// bak:language 0.2
package main
func summary(value: Result<string, string>) -> (string) {
    return match value {
        Ok(text) -> "ok " + text
        Err(reason) -> "err " + reason
    }
}
`)
	if program.LanguageVersion != "0.2" {
		t.Fatalf("language version %q", program.LanguageVersion)
	}
	found := false
	ast.Walk(program, func(node ast.Node) {
		match, ok := node.(*ast.MatchExpression)
		if !ok || match == nil || match.Value == nil || len(match.Arms) != 2 {
			return
		}
		found = true
	})
	if !found {
		t.Fatal("expected a match expression with two arms")
	}
}

func TestMatchNameStaysAnIdentifier(t *testing.T) {
	program := parseMatchSource(t, `package main
func main() -> (void) {
    var match: int = 1
    println(match)
}
`)
	if program.LanguageVersion != "0.1" {
		t.Fatalf("language version %q", program.LanguageVersion)
	}
	ast.Walk(program, func(node ast.Node) {
		if _, ok := node.(*ast.MatchExpression); ok {
			t.Fatal("variable match was parsed as a match expression")
		}
	})
	text := program.String()
	if !strings.Contains(text, "match") {
		t.Fatalf("program lost the match name: %s", text)
	}
}
