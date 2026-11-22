package typechecker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/baxromumarov/bak/pkg/ast"
	"github.com/baxromumarov/bak/pkg/diagnostics"
	"github.com/baxromumarov/bak/pkg/ir"
	"github.com/baxromumarov/bak/pkg/lexer"
	"github.com/baxromumarov/bak/pkg/parser"
)

func checkOwnedProgram(t *testing.T, source string) (*TypeChecker, *ast.Program, []TypeError) {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	tc := New()
	tc.SetSuppressUnused(true)
	tc.Check(program)
	return tc, program, tc.GetErrors()
}

func checkOwnedFiles(t *testing.T, dir string, files map[string]string, mainName string) (*TypeChecker, *ast.Program, []TypeError) {
	t.Helper()
	for name, source := range files {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	mainPath := filepath.Join(dir, mainName)
	p := parser.New(lexer.New(files[mainName]))
	p.SetFilename(mainPath)
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	tc := NewWithPath(mainPath)
	tc.SetSuppressUnused(true)
	tc.Check(program)
	return tc, program, tc.GetErrors()
}

func fatalCodes(errs []TypeError) []TypeError {
	out := make([]TypeError, 0, len(errs))
	for _, err := range errs {
		if err.Tier != TierWarning {
			out = append(out, err)
		}
	}
	return out
}

func requireUseAfterMove(t *testing.T, errs []TypeError, place string) TypeError {
	t.Helper()
	for _, err := range errs {
		if err.Code == diagnostics.ErrUseAfterMove && strings.Contains(err.Message, place) {
			return err
		}
	}
	t.Fatalf("expected use-after-move of %s, got %#v", place, errs)
	return TypeError{}
}

func TestOwnershipFieldMoveKeepsSiblingAndRestoresAfterAssign(t *testing.T) {
	const moved = `package main
struct Item { name: string extra: string }
func take(name: string) -> (void) { return void }
func main() -> (void) {
    var item: Item = Item{name: "a", extra: "b"}
    take(item.name)
    println(item.name)
}
`
	_, _, errs := checkOwnedProgram(t, moved)
	use := requireUseAfterMove(t, errs, "item.name")
	joined := use.Message + "\n" + use.Help + "\n" + use.Note
	for _, note := range use.Notes {
		joined += "\n" + note.Message
	}
	if !strings.Contains(joined, "declared here: `item`") {
		t.Fatalf("missing declaration of the owning binding:\n%s", joined)
	}
	if !strings.Contains(joined, "by 'take'") {
		t.Fatalf("missing consuming call:\n%s", joined)
	}

	const sibling = `package main
struct Item { name: string extra: string }
func take(name: string) -> (void) { return void }
func main() -> (void) {
    var item: Item = Item{name: "a", extra: "b"}
    take(item.name)
    println(item.extra)
}
`
	if fatal := fatalCodes(selectThird(checkOwnedProgram(t, sibling))); len(fatal) != 0 {
		t.Fatalf("sibling field should stay readable: %#v", fatal)
	}

	const restored = `package main
struct Item { name: string extra: string }
func take(name: string) -> (void) { return void }
func main() -> (void) {
    mut var item: Item = Item{name: "a", extra: "b"}
    take(item.name)
    item.name = "c"
    println(item.name)
}
`
	if fatal := fatalCodes(selectThird(checkOwnedProgram(t, restored))); len(fatal) != 0 {
		t.Fatalf("assignment should restore the field: %#v", fatal)
	}
}

func selectThird(tc *TypeChecker, program *ast.Program, errs []TypeError) []TypeError {
	return errs
}

func TestOwnershipShadowIndexAndMutableArgument(t *testing.T) {
	const shadow = `package main
func consume(name: string) -> (void) { return void }
func main() -> (void) {
    var value: string = "outer"
    {
        var value: string = "inner"
        consume(value)
    }
    println(value)
}
`
	if fatal := fatalCodes(selectThird(checkOwnedProgram(t, shadow))); len(fatal) != 0 {
		t.Fatalf("inner move should not kill the outer binding: %#v", fatal)
	}

	const index = `package main
func consume(name: string) -> (void) { return void }
func main() -> (void) {
    var names: Vec<string, _> = Vec.from(["a", "b"])
    consume(names[0])
    println(names[1])
    println(names[0])
}
`
	_, _, errs := checkOwnedProgram(t, index)
	requireUseAfterMove(t, errs, "names[0]")
	for _, err := range errs {
		if err.Code == diagnostics.ErrUseAfterMove && strings.Contains(err.Message, "names[1]") {
			t.Fatalf("moving names[0] also moved names[1]: %#v", errs)
		}
	}

	const mutable = `package main
func fill(mut name: string) -> (void) {
    name = name + "!"
    return void
}
func main() -> (void) {
    mut var name: string = "a"
    fill(mut name)
    println(name)
}
`
	if fatal := fatalCodes(selectThird(checkOwnedProgram(t, mutable))); len(fatal) != 0 {
		t.Fatalf("mut parameter should not move the caller binding: %#v", fatal)
	}
}

func TestOwnershipBranchJoinNamesThePartialPath(t *testing.T) {
	const source = `package main
func consume(value: string) -> (void) { return void }
func main() -> (void) {
    var value: string = "owned"
    if true {
        consume(value)
    } else {
        println("kept")
    }
    println(value)
}
`
	_, _, errs := checkOwnedProgram(t, source)
	use := requireUseAfterMove(t, errs, "value")
	joined := use.Message + "\n" + use.Help + "\n" + use.Note
	for _, note := range use.Notes {
		joined += "\n" + note.Message
	}
	for _, snippet := range []string{
		"declared here: `value`",
		"by 'consume'",
		"path to the join: moved on the then path",
	} {
		if !strings.Contains(joined, snippet) {
			t.Fatalf("missing %q in\n%s", snippet, joined)
		}
	}
	if use.Line == 0 {
		t.Fatalf("later use has no source line: %#v", use)
	}

	const definite = `package main
func consume(value: string) -> (void) { return void }
func main() -> (void) {
    var value: string = "owned"
    if true {
        consume(value)
    } else {
        consume(value)
    }
    println(value)
}
`
	_, _, definiteErrs := checkOwnedProgram(t, definite)
	both := requireUseAfterMove(t, definiteErrs, "value")
	for _, note := range both.Notes {
		if strings.Contains(note.Message, "path to the join") {
			t.Fatalf("a move on every path is not a partial join: %#v", both)
		}
	}
}

func TestOwnershipMoveIdentityIsStableAndLowered(t *testing.T) {
	const source = `package main
struct Item { name: string extra: string }
func take(name: string) -> (void) { return void }
func main() -> (void) {
    var item: Item = Item{name: "a", extra: "b"}
    take(item.name)
    return void
}
`
	first, program, errs := checkOwnedProgram(t, source)
	if fatal := fatalCodes(errs); len(fatal) != 0 {
		t.Fatalf("valid field move: %#v", fatal)
	}
	second, _, errs := checkOwnedProgram(t, source)
	if fatal := fatalCodes(errs); len(fatal) != 0 {
		t.Fatalf("second check: %#v", fatal)
	}
	id, expr := onlyMove(t, first)
	other, _ := onlyMove(t, second)
	if id == 0 || id != other {
		t.Fatalf("move identity changed between compilations: %d vs %d", id, other)
	}
	if first.MoveID(expr) != id {
		t.Fatalf("MoveID(expr)=%d, recorded %d", first.MoveID(expr), id)
	}

	module := ir.LowerModule("main", program, first)
	found := false
	for _, fn := range module.Functions {
		for _, block := range fn.Blocks {
			for _, inst := range block.Instructions {
				if inst.Op != ir.OpMove || inst.MoveID != id {
					continue
				}
				found = true
				if inst.Place == nil || inst.Place.Name != "item" {
					t.Fatalf("move place = %#v", inst.Place)
				}
				if len(inst.Place.Projections) != 1 || inst.Place.Projections[0].Name != "name" {
					t.Fatalf("move projections = %#v", inst.Place.Projections)
				}
			}
		}
	}
	if !found {
		t.Fatalf("IR did not carry move %d", id)
	}
}

func onlyMove(t *testing.T, tc *TypeChecker) (int, ast.Expression) {
	t.Helper()
	if len(tc.moveIDs) != 1 {
		t.Fatalf("expected one recorded move, got %d", len(tc.moveIDs))
	}
	for expr, id := range tc.moveIDs {
		return id, expr
	}
	return 0, nil
}

func TestOwnershipCrossPackageFieldAndCloneEdit(t *testing.T) {
	dir := t.TempDir()
	lib := `package lib
pub func takeName(name: string) -> (void) {
    println(name)
    return void
}
`
	mainSrc := `package main
import lib "./lib.bak"
struct Item { name: string extra: string }
func main() -> (void) {
    var item: Item = Item{name: "a", extra: "b"}
    lib.takeName(item.name)
    println(item.extra)
    println(item.name)
}
`
	_, _, errs := checkOwnedFiles(t, dir, map[string]string{
		"lib.bak":  lib,
		"main.bak": mainSrc,
	}, "main.bak")
	use := requireUseAfterMove(t, errs, "item.name")
	joined := use.Note
	for _, note := range use.Notes {
		joined += "\n" + note.Message
	}
	if !strings.Contains(joined, "by 'lib.takeName'") || !strings.Contains(joined, "declared here: `item`") {
		t.Fatalf("cross-package move diagnostic:\n%s\n%#v", joined, use)
	}
	if strings.Contains(use.Help, "pass `&") || strings.Contains(use.Help, "pass `&mut") {
		t.Fatalf("by-value parameter offered a borrow: %s", use.Help)
	}

	cloneDir := t.TempDir()
	stringsSrc := `package strings
pub func clone(s: &string) -> (string) {
    var copy: string = *s
    return copy
}
`
	cloneMain := `package main
import strings "./strings.bak"
func consume(value: string) -> (void) { return void }
func main() -> (void) {
    var value: string = "hello"
    consume(value)
    println(value)
}
`
	_, _, cloneErrs := checkOwnedFiles(t, cloneDir, map[string]string{
		"strings.bak": stringsSrc,
		"main.bak":    cloneMain,
	}, "main.bak")
	use = requireUseAfterMove(t, cloneErrs, "'value'")
	if len(use.Fixes) != 1 {
		t.Fatalf("expected one clone edit, got %#v", use.Fixes)
	}
	fix := use.Fixes[0]
	if fix.Title != "clone 'value' before the call" || fix.Replacement != "strings.clone(&value)" {
		t.Fatalf("clone edit = %#v", fix)
	}
	if strings.Contains(fix.Replacement, "&mut") {
		t.Fatalf("clone edit must not also be a mutable borrow: %s", fix.Replacement)
	}
	repaired := applyOwnershipFix(cloneMain, fix)
	_, _, repairedErrs := checkOwnedFiles(t, cloneDir, map[string]string{
		"strings.bak": stringsSrc,
		"main.bak":    repaired,
	}, "main.bak")
	if fatal := fatalCodes(repairedErrs); len(fatal) != 0 {
		t.Fatalf("repaired program:\n%s\nerrors: %#v", repaired, fatal)
	}
}

func applyOwnershipFix(source string, fix diagnostics.Fix) string {
	lines := strings.Split(source, "\n")
	line := lines[fix.StartLine-1]
	start := fix.StartColumn - 1
	end := fix.EndColumn - 1
	lines[fix.StartLine-1] = line[:start] + fix.Replacement + line[end:]
	return strings.Join(lines, "\n")
}
