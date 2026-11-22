package packages

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectRootPrefersBakModAndKeepsGoMod(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "app")
	if err := os.MkdirAll(filepath.Join(app, "cmd"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "bak.mod"), []byte("bak 1\nmodule app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := FindProjectRoot(filepath.Join(app, "cmd")); got != app {
		t.Fatalf("bak.mod root %q", got)
	}
	if got := FindProjectRoot(root); got != root {
		t.Fatalf("go.mod root %q", got)
	}
}

func TestLocalPackagesResolveFromSubdirAndExplicitRoot(t *testing.T) {
	app := t.TempDir()
	writeFile(t, filepath.Join(app, "bak.mod"), "bak 1\nmodule app\nreplace greet => ./greet\nreplace util => ./util\n")
	writeFile(t, filepath.Join(app, "greet", "greet.bak"), "package greet\nimport util \"util\"\npub func hello() -> (string) { return util.word() }\n")
	writeFile(t, filepath.Join(app, "util", "util.bak"), "package util\npub func word() -> (string) { return \"hello\" }\n")
	mainPath := filepath.Join(app, "cmd", "main.bak")
	writeFile(t, mainPath, "package main\nimport greet \"greet\"\nimport file \"../greet/greet.bak\"\n")

	fromSubdir := ResolveImportPathFrom("greet", mainPath)
	wantGreet := filepath.Join(app, "greet")
	if fromSubdir != wantGreet {
		t.Fatalf("subdir greet %q", fromSubdir)
	}
	other := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(other); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	explicit := ResolveImportPathDetailedFromRoot("util", "", app)
	if explicit.Resolved != filepath.Join(app, "util") {
		t.Fatalf("explicit util %q hint %s", explicit.Resolved, explicit.Hint)
	}
	fileImport := ResolveImportPathFrom("../greet/greet.bak", mainPath)
	if fileImport != filepath.Join(app, "greet", "greet.bak") {
		t.Fatalf("file import %q", fileImport)
	}
}

func TestFetchLockConflictCycleAndCache(t *testing.T) {
	fixture := t.TempDir()
	writeRevision(t, fixture, "abc123", "greet", "bak 1\nmodule greet\nrequire util 1.0.0\n", "package greet\nimport util \"util\"\npub func hello() -> (string) { return util.word() }\n")
	writeRevision(t, fixture, "def456", "util", "bak 1\nmodule util\n", "package util\npub func word() -> (string) { return \"hello\" }\n")
	writeRevision(t, fixture, "eee999", "util", "bak 1\nmodule util\n", "package util\npub func word() -> (string) { return \"other\" }\n")
	writeFile(t, filepath.Join(fixture, "index"), "bak 1\npackage greet 1.0.0 abc123\npackage util 1.0.0 def456\npackage util 2.0.0 eee999\n")

	cache := t.TempDir()
	app := t.TempDir()
	writeFile(t, filepath.Join(app, "bak.mod"), "bak 1\nmodule app\nsource "+fixture+"\nrequire greet 1.0.0\n")
	SetMode(Mode{Project: app, CacheDir: cache})
	t.Cleanup(func() { SetMode(Mode{}) })
	if err := Fetch(app, cache); err != nil {
		t.Fatal(err)
	}
	lockText := readText(t, filepath.Join(app, "bak.lock"))
	for _, needle := range []string{fixture, "revision abc123", "revision def456", "digest sha256:", "dep util 1.0.0"} {
		if !strings.Contains(lockText, needle) {
			t.Fatalf("lock missing %q\n%s", needle, lockText)
		}
	}
	greet := ResolveImportPathDetailedFromRoot("greet", filepath.Join(app, "main.bak"), app)
	util := ResolveImportPathDetailedFromRoot("util", greet.Resolved, app)
	entries, err := LoadLock(filepath.Join(app, lockName))
	if err != nil {
		t.Fatal(err)
	}
	greetEntry, _ := findLock(entries, "greet")
	utilEntry, _ := findLock(entries, "util")
	if greet.Resolved != cacheEntryPath(cache, greetEntry) || util.Resolved != cacheEntryPath(cache, utilEntry) {
		t.Fatalf("cache greet %q util %q", greet.Resolved, util.Resolved)
	}

	partial := filepath.Join(greet.Resolved, "greet.bak")
	if err := os.WriteFile(partial, []byte("package greet\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(greet.Resolved, "bak.sum")); err != nil {
		t.Fatal(err)
	}
	if err := Fetch(app, cache); err != nil {
		t.Fatalf("retry after interrupted install: %v", err)
	}
	if !strings.Contains(readText(t, partial), "util.word") {
		t.Fatal("retry did not restore greet")
	}

	copy := t.TempDir()
	for _, name := range []string{"bak.mod", "bak.lock"} {
		data, err := os.ReadFile(filepath.Join(app, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(copy, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	SetMode(Mode{Project: copy, CacheDir: cache, Offline: true, Frozen: true})
	second := ResolveImportPathDetailedFromRoot("greet", "", copy)
	if second.Resolved != greet.Resolved {
		t.Fatalf("second directory resolved %q", second.Resolved)
	}

	if err := os.WriteFile(filepath.Join(fixture, "abc123", "greet.bak"), []byte("package greet\npub func hello() -> (string) { return \"changed\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	SetMode(Mode{Project: app, CacheDir: cache})
	if err := Fetch(app, cache); err == nil || !strings.Contains(err.Error(), "verification failed for greet@abc123") {
		t.Fatalf("tampered fixture: %v", err)
	}
	if !strings.Contains(readText(t, partial), "util.word") {
		t.Fatal("failed verification replaced the cache")
	}

	if err := os.WriteFile(partial, []byte("package greet\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	SetMode(Mode{Project: copy, CacheDir: cache, Frozen: true, Offline: true})
	stale := ResolveImportPathDetailedFromRoot("greet", "", copy)
	if stale.Resolved != "" || !strings.Contains(stale.Hint, "frozen: stale cache entry greet@abc123") {
		t.Fatalf("stale %#v", stale)
	}
	if err := os.RemoveAll(util.Resolved); err != nil {
		t.Fatal(err)
	}
	SetMode(Mode{Project: copy, CacheDir: cache, Offline: true})
	missing := ResolveImportPathDetailedFromRoot("util", "", copy)
	if missing.Resolved != "" || !strings.Contains(missing.Hint, "offline: missing cache entry util@def456") {
		t.Fatalf("missing %#v", missing)
	}

	conflictFixture := t.TempDir()
	SetMode(Mode{})
	writeRevision(t, conflictFixture, "abc123", "greet", "bak 1\nmodule greet\nrequire util 2.0.0\n", "package greet\n")
	writeRevision(t, conflictFixture, "def456", "util", "bak 1\nmodule util\n", "package util\n")
	writeRevision(t, conflictFixture, "eee999", "util", "bak 1\nmodule util\n", "package util\n")
	writeFile(t, filepath.Join(conflictFixture, "index"), "bak 1\npackage greet 1.0.0 abc123\npackage util 1.0.0 def456\npackage util 2.0.0 eee999\n")
	conflict := t.TempDir()
	writeFile(t, filepath.Join(conflict, "bak.mod"), "bak 1\nmodule app\nsource "+conflictFixture+"\nrequire util 1.0.0\nrequire greet 1.0.0\n")
	err = Fetch(conflict, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "incompatible revision for util") || !strings.Contains(err.Error(), "app -> util 1.0.0") || !strings.Contains(err.Error(), "app -> greet 1.0.0 -> util 2.0.0") {
		t.Fatalf("conflict: %v", err)
	}

	cycleFixture := t.TempDir()
	writeRevision(t, cycleFixture, "aaa", "greet", "bak 1\nmodule greet\nrequire util 1.0.0\n", "package greet\n")
	writeRevision(t, cycleFixture, "bbb", "util", "bak 1\nmodule util\nrequire greet 1.0.0\n", "package util\n")
	writeFile(t, filepath.Join(cycleFixture, "index"), "bak 1\npackage greet 1.0.0 aaa\npackage util 1.0.0 bbb\n")
	cycleApp := t.TempDir()
	writeFile(t, filepath.Join(cycleApp, "bak.mod"), "bak 1\nmodule app\nsource "+cycleFixture+"\nrequire greet 1.0.0\n")
	err = Fetch(cycleApp, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "cycle: greet -> util -> greet") {
		t.Fatalf("cycle: %v", err)
	}
}

func writeRevision(t *testing.T, fixture, revision, module, manifest, source string) {
	t.Helper()
	dir := filepath.Join(fixture, revision)
	writeFile(t, filepath.Join(dir, "bak.mod"), manifest)
	writeFile(t, filepath.Join(dir, module+".bak"), source)
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
