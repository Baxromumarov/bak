package native

import (
	"bytes"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/baxromumarov/bak/pkg/ir"
	"github.com/baxromumarov/bak/pkg/lexer"
	"github.com/baxromumarov/bak/pkg/parser"
	"github.com/baxromumarov/bak/pkg/runtimecap"
	"github.com/baxromumarov/bak/pkg/typechecker"
)

func TestVMNativeFieldMoveLiveAllocations(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("native executables require Linux/amd64")
	}
	const source = `package main
struct Item { name: string extra: string }
func takeName(name: string) -> (void) {
    println(name)
    return void
}
func main() -> (int) {
    mut var n: int = 0
    while n < 16 {
        mut var item: Item = Item{name: "alpha", extra: "beta"}
        takeName(item.name)
        if item.extra != "beta" {
            return 1
        }
        item.name = "gamma"
        if item.name != "gamma" {
            return 2
        }
        n = n + 1
    }
    println("live-ok")
    return 0
}
`
	path := writeTempParityProgram(t, "field_move.bak", source)
	vmExit, vmOut := runVMProgramFromFileWithOutput(t, path, runtimecap.Permissions{})
	if vmExit != 0 || !strings.Contains(vmOut, "live-ok") {
		t.Fatalf("VM exit %d output %q", vmExit, vmOut)
	}

	p := parser.New(lexer.New(source))
	p.SetFilename(path)
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parse: %v", p.Errors())
	}
	tc := typechecker.NewWithPath(path)
	tc.SetSuppressUnused(true)
	if errs := tc.Check(program); len(errs) > 0 {
		t.Fatalf("typecheck: %v", errs)
	}
	var wantID int
	for _, id := range tc.MoveIDsForTest() {
		if id > wantID {
			wantID = id
		}
	}
	if wantID == 0 {
		t.Fatal("checker recorded no move")
	}
	module := ir.LowerModule("main", program, tc)
	var logged []int
	binary, err := BuildExecutableWithOptions(program, BuildOptions{
		TypedIR:    &ir.Program{Modules: []ir.Module{module}},
		AllocStats: true,
		MainPath:   path,
		MoveLog:    &logged,
	})
	if err != nil {
		t.Fatalf("native build: %v", err)
	}
	if !containsInt(logged, wantID) {
		t.Fatalf("native emitter did not apply move %d, log=%v", wantID, logged)
	}
	binPath := t.TempDir() + "/field_move.bin"
	if err := os.WriteFile(binPath, binary, 0o755); err != nil {
		t.Fatalf("write binary: %v", err)
	}
	cmd := exec.Command(binPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("native run: %v\nstdout %q\nstderr %s", err, stdout.String(), stderr.String())
	}
	if normalizeOutput(stdout.String()) != vmOut {
		t.Fatalf("stdout VM %q native %q", vmOut, stdout.String())
	}
	allocs, frees, reused, doubleFree := parseAllocStats(t, stderr.String())
	live := allocs - frees
	if doubleFree != 0 || live < 0 || live > 32 {
		t.Fatalf("live allocations not bounded: allocs=%d frees=%d reused=%d double_free=%d live=%d", allocs, frees, reused, doubleFree, live)
	}
}

func containsInt(ids []int, want int) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}
