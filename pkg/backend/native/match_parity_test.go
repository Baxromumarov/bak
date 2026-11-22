package native

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/baxromumarov/bak/pkg/ir"
	"github.com/baxromumarov/bak/pkg/lexer"
	"github.com/baxromumarov/bak/pkg/parser"
	"github.com/baxromumarov/bak/pkg/runtimecap"
	"github.com/baxromumarov/bak/pkg/typechecker"
)

func TestVMNativeMatchExpression(t *testing.T) {
	source := `// bak:language 0.2
package main

func next() -> (Result<string, string>) {
    println("once")
    return Ok("text")
}

func summary(value: Result<string, string>) -> (string) {
    return match value {
        Ok(text) -> "ok " + text
        Err(reason) -> "err " + reason
    }
}

func summarySwitch(value: Result<string, string>) -> (string) {
    switch value {
        case Ok(text) {
            return "ok " + text
        }
        case Err(reason) {
            return "err " + reason
        }
    }
}

func main() -> (int) {
    println(summary(next()))
    println(summary(Err("nope")))
    println(summarySwitch(Ok("text")))
    println(summarySwitch(Err("nope")))
    return 0
}
`
	path := writeTempParityProgram(t, "match_parity.bak", source)
	vmExit, vmOut := runVMProgramFromFileWithOutput(t, path, runtimecap.Permissions{})
	nativeExit, nativeOut := runNativeProgramFromFileWithOutput(t, path, runtimecap.Permissions{})
	if vmExit != 0 || nativeExit != 0 {
		t.Fatalf("exit vm=%d native=%d\nvm:\n%s\nnative:\n%s", vmExit, nativeExit, vmOut, nativeOut)
	}
	want := "once\nok text\nerr nope\nok text\nerr nope"
	if vmOut != want || nativeOut != want {
		t.Fatalf("stdout mismatch\nwant:\n%s\nvm:\n%s\nnative:\n%s", want, vmOut, nativeOut)
	}
	if strings.Count(vmOut, "once") != 1 {
		t.Fatalf("scrutinee ran more than once:\n%s", vmOut)
	}
}

func TestNativeMatchOwnedPayloadAllocatorParity(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("native executables require Linux/amd64")
	}
	const source = `// bak:language 0.2
package main
func take(value: Result<string, string>) -> (string) {
    return match value {
        Ok(text) -> text
        Err(reason) -> reason
    }
}
func main() -> (int) {
    mut var i: int = 0
    while i < 128 {
        var out: string = take(Ok("owned" + " payload"))
        var churn: string = "XXXXX" + " XXXXXXX"
        if out != "owned payload" || churn != "XXXXX XXXXXXX" {
            return 1
        }
        i = i + 1
    }
    println("match-ok")
    return 0
}
`
	path := writeTempParityProgram(t, "match_owned_alloc.bak", source)
	vmExit, vmOut := runVMProgramFromFileWithOutput(t, path, runtimecap.Permissions{})
	if vmExit != 0 || vmOut != "match-ok" {
		t.Fatalf("VM exit=%d output=%q", vmExit, vmOut)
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
	module := ir.LowerModule("main", program, tc)
	binary, err := BuildExecutableWithOptions(program, BuildOptions{
		TypedIR:    &ir.Program{Modules: []ir.Module{module}},
		AllocStats: true,
		MainPath:   path,
	})
	if err != nil {
		t.Fatalf("native build: %v", err)
	}
	binPath := filepath.Join(t.TempDir(), "match_owned_alloc.bin")
	if err := os.WriteFile(binPath, binary, 0o755); err != nil {
		t.Fatalf("write binary: %v", err)
	}
	cmd := exec.Command(binPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("native run: %v\nstdout=%q\nstderr=%s", err, stdout.String(), stderr.String())
	}
	if nativeOut := normalizeOutput(stdout.String()); nativeOut != vmOut {
		t.Fatalf("output VM=%q native=%q", vmOut, nativeOut)
	}
	allocs, frees, reused, doubleFree := parseAllocStats(t, stderr.String())
	live := allocs - frees
	if doubleFree != 0 || live < 0 || live > 32 || reused == 0 {
		t.Fatalf("match allocator ownership leak: allocs=%d frees=%d reused=%d double_free=%d live=%d", allocs, frees, reused, doubleFree, live)
	}
}
