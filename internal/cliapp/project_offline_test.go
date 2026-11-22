package cliapp

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestOfflineCheckTestAndBuildFromTwoDirectories(t *testing.T) {
	repo := findRepoRoot(t)
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(repo); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })

	fixture := t.TempDir()
	cache := t.TempDir()
	writeProjectFile(t, filepath.Join(fixture, "index"), "bak 1\npackage greet 1.0.0 abc123\npackage util 1.0.0 def456\n")
	writeProjectFile(t, filepath.Join(fixture, "abc123", "bak.mod"), "bak 1\nmodule greet\nrequire util 1.0.0\n")
	writeProjectFile(t, filepath.Join(fixture, "abc123", "greet.bak"), "package greet\nimport util \"util\"\npub func hello() -> (string) { return util.word() }\n")
	writeProjectFile(t, filepath.Join(fixture, "def456", "bak.mod"), "bak 1\nmodule util\n")
	writeProjectFile(t, filepath.Join(fixture, "def456", "util.bak"), "package util\npub func word() -> (string) { return \"hello\" }\n")

	app := writeApp(t, fixture)
	var out bytes.Buffer
	if err := Execute([]string{"--project", app, "--cache", cache, "fetch"}, &out); err != nil {
		t.Fatalf("fetch: %v\n%s", err, out.String())
	}
	if err := os.RemoveAll(fixture); err != nil {
		t.Fatal(err)
	}

	second := t.TempDir()
	for _, name := range []string{"bak.mod", "bak.lock", "main.bak", "app_test.bak"} {
		data, err := os.ReadFile(filepath.Join(app, name))
		if err != nil {
			t.Fatal(err)
		}
		writeProjectFile(t, filepath.Join(second, name), string(data))
	}

	for _, dir := range []string{app, second} {
		out.Reset()
		main := filepath.Join(dir, "main.bak")
		if err := Execute([]string{"--project", dir, "--cache", cache, "--offline", "--frozen", "check", main}, &out); err != nil {
			t.Fatalf("check %s: %v\n%s", dir, err, out.String())
		}
		out.Reset()
		testFile := filepath.Join(dir, "app_test.bak")
		if err := Execute([]string{"--project", dir, "--cache", cache, "--offline", "--frozen", "test", testFile}, &out); err != nil {
			t.Fatalf("test %s: %v\n%s", dir, err, out.String())
		}
		out.Reset()
		bin := filepath.Join(dir, "app.bin")
		if err := Execute([]string{"--project", dir, "--cache", cache, "--offline", "--frozen", "build", "-o", bin, main}, &out); err != nil {
			t.Fatalf("build %s: %v\n%s", dir, err, out.String())
		}
		cmd := exec.Command(bin)
		printed, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run %s: %v\n%s", dir, err, printed)
		}
		if !strings.Contains(string(printed), "hello") {
			t.Fatalf("output %q", printed)
		}
	}
}

func writeApp(t *testing.T, fixture string) string {
	t.Helper()
	app := t.TempDir()
	writeProjectFile(t, filepath.Join(app, "bak.mod"), "bak 1\nmodule app\nsource "+fixture+"\nrequire greet 1.0.0\n")
	writeProjectFile(t, filepath.Join(app, "main.bak"), "package main\nimport greet \"greet\"\nfunc main() -> (void) {\n    println(greet.hello())\n}\n")
	writeProjectFile(t, filepath.Join(app, "app_test.bak"), "package main\nimport test \"src/std/test/test.bak\"\nimport greet \"greet\"\nfunc test_greet() -> (void) {\n    mut var t: test.T = test.new(\"greet\")\n    t.eqString(greet.hello(), \"hello\")\n    t.finish()\n}\n")
	return app
}

func writeProjectFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func findRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			if _, err := os.Stat(filepath.Join(dir, "src", "std")); err == nil {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("repo root not found")
		}
		dir = parent
	}
}
