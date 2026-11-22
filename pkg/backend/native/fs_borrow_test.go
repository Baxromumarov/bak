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

func TestVMNativeFSBorrow(t *testing.T) {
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

	target := filepath.Join(dir, "payload.txt")
	missing := filepath.Join(dir, "missing.txt")
	source := write("borrow_fs.bak", `package main
import "std/fs"

func main() -> (void) {
    var path: string = "`+target+`"
    var missing: string = "`+missing+`"
    var body: string = "hello-from-borrow"
    switch fs.writeFileAt(&path, body) {
        case Ok(_) {
            println("wrote")
        }
        case Err(err) {
            println("write " + err)
            return void
        }
    }
    if !fs.existsAt(&path) {
        println("missing-after-write " + path)
        return void
    }
    switch fs.readFileAt(&path) {
        case Ok(text) {
            println("read " + text)
        }
        case Err(err) {
            println("read " + err)
        }
    }
    println("kept " + path)
    switch fs.readFileAt(&missing) {
        case Ok(_) {
            println("missing-unexpected")
        }
        case Err(err) {
            println("missing " + err)
        }
    }
    switch fs.removeAt(&path) {
        case Ok(_) {
            println("removed " + path)
        }
        case Err(err) {
            println("remove " + err)
        }
    }
}
`)

	vmOut, vmErr, vmRun := run(cli, "--allow-fs-mutate", "run", source)
	if vmRun != nil {
		t.Fatalf("vm run: %v\n%s\n%s", vmRun, vmOut, vmErr)
	}
	binary := filepath.Join(dir, "borrow_fs")
	_, diagnostics, err := run(cli, "--allow-fs-mutate", "build", "-o", binary, source)
	if err != nil {
		t.Fatalf("native build: %v\n%s", err, diagnostics)
	}
	nativeOut, nativeErr, nativeRun := run(binary)
	if nativeRun != nil {
		t.Fatalf("native run: %v\n%s\n%s", nativeRun, nativeOut, nativeErr)
	}
	if vmOut != nativeOut {
		t.Fatalf("stdout mismatch\nVM %q\nnative %q\nVM stderr %q\nnative stderr %q", vmOut, nativeOut, vmErr, nativeErr)
	}
	for _, want := range []string{"read hello-from-borrow", "kept " + target, "missing cannot read " + missing, "removed " + target} {
		if !strings.Contains(vmOut, want) {
			t.Fatalf("stdout missing %q\n%s", want, vmOut)
		}
	}

	deniedSrc := write("deny_fs.bak", `package main
import "std/fs"

func main() -> (void) {
    var path: string = "`+target+`"
    switch fs.removeAt(&path) {
        case Ok(_) {
            println("removed")
        }
        case Err(err) {
            println(err)
            println("kept " + path)
        }
    }
}
`)
	denyOut, denyErr, denyRun := run(cli, "run", deniedSrc)
	if denyRun != nil {
		t.Fatalf("deny vm: %v\n%s\n%s", denyRun, denyOut, denyErr)
	}
	if !strings.Contains(denyOut, "permission denied") || !strings.Contains(denyOut, target) || !strings.Contains(denyOut, "kept "+target) {
		t.Fatalf("permission denial did not keep the path\n%s", denyOut)
	}
	_, diagnostics, err = run(cli, "build", "-o", filepath.Join(dir, "deny_fs"), deniedSrc)
	if err == nil || !strings.Contains(diagnostics, "allow-fs-mutate") {
		t.Fatalf("native build should reject mutation without permission: %v\n%s", err, diagnostics)
	}
}
