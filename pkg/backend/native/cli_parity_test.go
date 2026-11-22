package native

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Exercise prelude injection, import loading and checker-produced IR through
// the same commands used by an installed toolchain.
func TestVMNativeCLIParity(t *testing.T) {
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
		if err := os.WriteFile(path, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("greeting.bak", `package greeting
func decorate(s: string) -> (string) { return s + "!" }
pub func message() -> (string) { return decorate("from package") }
`)
	imported := write("imported.bak", `package main
import greeting "greeting.bak"
func main() -> (void) {
    var text: string = greeting.message()
    println(text)
}
`)
	matchOwned := write("match_owned.bak", `// bak:language 0.2
package main
func take(value: Result<string, string>) -> (string) {
    return match value {
        Ok(text) -> text
        Err(reason) -> reason
    }
}
func main() -> (void) {
    var out: string = take(Ok("owned" + " payload"))
    var churn: string = "XXXXX" + " XXXXXXX"
    println(churn)
    println(out)
}
`)
	run := func(command string, args ...string) (string, string, error) {
		t.Helper()
		cmd := exec.Command(command, args...)
		cmd.Dir = root
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		return stdout.String(), stderr.String(), err
	}
	sources := []string{filepath.Join(root, "examples", "hello.bak"), imported, matchOwned}
	for i, value := range []string{"", "ascii", "café", "e\u0301", "é🙂tail"} {
		source := fmt.Sprintf(`package main
func main() -> (void) {
    var text: string = %q
    println(text.len())
    var bytes = text.bytes()
    println(bytes.len())
    var chars = text.chars()
    println(chars.len())
    for ch in chars {
        println(int(ch))
        println(ch)
        println(string(ch))
    }
    if text.len() > 0 {
        println(int(text[text.len() - 1]))
        println(int(text.get(text.len() - 1).unwrap()))
    }
    println(text.get(text.len()).unwrapErr())
    println(text.get(-1).unwrapErr())
    println(text.substring(1, text.len()))
    println(text.substring(-3, 100))
    println(text.substring(100, 0))
    println(text.indexOf("tail").isOk())
    if text.indexOf("tail").isOk() {
        var offset: int = text.indexOf("tail").unwrap()
        println(offset)
        println(text.substring(offset, text.len()))
    }
    println(text.indexOf("").unwrap())
    println(text.indexOf("missing").unwrapErr())
}
`, value)
		sources = append(sources, write(fmt.Sprintf("unicode%d.bak", i), source))
	}
	for _, source := range sources {
		t.Run(filepath.Base(source), func(t *testing.T) {
			vmOut, vmErr, err := run(cli, "run", source)
			if err != nil {
				t.Fatalf("VM: %v\n%s", err, vmErr)
			}
			binary := filepath.Join(t.TempDir(), "program")
			_, diagnostics, err := run(cli, "build", "-o", binary, source)
			if err != nil {
				t.Fatalf("native build: %v\n%s", err, diagnostics)
			}
			nativeOut, nativeErr, err := run(binary)
			if err != nil || vmOut != nativeOut || vmErr != nativeErr {
				t.Fatalf("native: %v\nVM stdout=%q stderr=%q\nnative stdout=%q stderr=%q", err, vmOut, vmErr, nativeOut, nativeErr)
			}
		})
	}
	unsupported := write("unsupported.bak", `package main
func main() -> (void) {
    var text: string = "12"
    println(text.parseInt())
}
`)
	_, diagnostics, err := run(cli, "build", "-o", filepath.Join(dir, "unsupported"), unsupported)
	if err == nil || !strings.Contains(diagnostics, "does not support string.parseInt") {
		t.Fatalf("expected rejection of reachable unsupported operation: %v\n%s", err, diagnostics)
	}
}
