package native

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestVMNativeDeferParity(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("native executables require Linux/amd64")
	}
	root := findRepoRoot(t)
	dir := t.TempDir()
	cli := filepath.Join(dir, "bak")
	build := exec.Command("go", "build", "-o", cli, "./cmd/bak")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v\n%s", err, out)
	}
	write := func(name, source string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	programs := []struct {
		name   string
		source string
		panic  string
	}{
		{
			name: "skipped",
			source: `package main
func report(enabled: bool) -> (void) {
    if enabled {
        defer { println("registered") }
    }
    println("body")
}
func main() -> (void) {
    report(false)
    report(true)
}
`,
		},
		{
			name: "loop",
			source: `package main
func main() -> (void) {
    mut var i: int = 0
    while i < 6 {
        defer { println("tick") }
        i = i + 1
    }
    println("done")
}
`,
		},
		{
			name: "nested",
			source: `package main
func inner() -> (void) {
    defer { println("inner") }
    println("in")
}
func outer() -> (void) {
    defer { println("outer") }
    inner()
    println("out")
}
func main() -> (void) {
    outer()
}
`,
		},
		{
			name: "early",
			source: `package main
func early(flag: bool) -> (void) {
    defer { println("d1") }
    if flag {
        defer { println("d2") }
        println("leave")
        return void
    }
    println("tail")
}
func main() -> (void) {
    early(true)
    early(false)
}
`,
		},
		{
			name: "owned",
			source: `package main
func keep() -> (void) {
    var text: string = "kept"
    defer { println(text) }
}
func main() -> (void) {
    keep()
    println("after")
}
`,
		},
		{
			name: "owned_move",
			source: `package main
func consume(value: string) -> (void) {
    println(value)
}
func main() -> (void) {
    var value: string = "owned"
    defer { consume(value) }
    println("body")
}
`,
		},
		{
			name:  "panic",
			panic: "boom",
			source: `package main
func main() -> (void) {
    defer { println("first") }
    defer { println("second") }
    println("before")
    panic("boom")
}
`,
		},
		{
			name:  "panic_in_defer",
			panic: "defer boom",
			source: `package main
func main() -> (void) {
    defer { println("outer") }
    defer {
        println("inner")
        panic("defer boom")
    }
    println("body")
}
`,
		},
	}
	run := func(command string, args ...string) (string, string, error) {
		t.Helper()
		cmd := exec.Command(command, args...)
		cmd.Dir = root
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		return stdout.String(), stderr.String(), err
	}
	for _, program := range programs {
		t.Run(program.name, func(t *testing.T) {
			source := write(program.name+".bak", program.source)
			vmOut, vmErr, vmErrRun := run(cli, "run", source)
			binary := filepath.Join(t.TempDir(), "program")
			_, diagnostics, err := run(cli, "build", "-o", binary, source)
			if err != nil {
				t.Fatalf("native build: %v\n%s", err, diagnostics)
			}
			nativeOut, nativeErr, nativeErrRun := run(binary)
			if vmOut != nativeOut {
				t.Fatalf("stdout mismatch\nVM %q\nnative %q\nVM stderr %q\nnative stderr %q", vmOut, nativeOut, vmErr, nativeErr)
			}
			if program.panic == "" {
				if vmErrRun != nil || nativeErrRun != nil {
					t.Fatalf("unexpected failure VM %v %q native %v %q", vmErrRun, vmErr, nativeErrRun, nativeErr)
				}
				return
			}
			if vmErrRun == nil || nativeErrRun == nil {
				t.Fatalf("expected panic, VM %v native %v", vmErrRun, nativeErrRun)
			}
			if !strings.Contains(vmErr, program.panic) || !strings.Contains(nativeErr, program.panic) {
				t.Fatalf("panic text missing\nVM %q\nnative %q", vmErr, nativeErr)
			}
		})
	}
}
