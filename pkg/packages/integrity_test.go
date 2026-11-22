package packages

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFetchRejectsTraversalAndSymlinks(t *testing.T) {
	SetMode(Mode{})
	t.Cleanup(func() { SetMode(Mode{}) })
	for _, name := range []string{"../victim", "a/../../victim", "/tmp/victim", "a\\..\\victim"} {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			app, src, cache := filepath.Join(base, "app"), filepath.Join(base, "src"), filepath.Join(base, "cache")
			writeFile(t, filepath.Join(base, "victim", "r1", "sentinel"), "keep")
			writeFile(t, filepath.Join(app, manifestName), "bak 1\nmodule app\nsource "+src+"\nrequire "+name+" 1\n")
			writeFile(t, filepath.Join(src, "index"), "bak 1\npackage "+name+" 1 r1\n")
			writeFile(t, filepath.Join(src, "r1", manifestName), "bak 1\nmodule "+name+"\n")
			if err := Fetch(app, cache); err == nil {
				t.Fatal("accepted traversal")
			}
			if readText(t, filepath.Join(base, "victim", "r1", "sentinel")) != "keep" {
				t.Fatal("modified outside cache")
			}
		})
	}
	src := t.TempDir()
	if err := os.Symlink(filepath.Join(t.TempDir(), "missing"), filepath.Join(src, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := HashTree(src); err == nil {
		t.Fatal("accepted symbolic link")
	}
	if _, err := LoadIndexWithTraversalForTest(t.TempDir()); err == nil {
		t.Fatal("accepted revision traversal")
	}
}

func LoadIndexWithTraversalForTest(dir string) (Index, error) {
	if err := os.WriteFile(filepath.Join(dir, "index"), []byte("bak 1\npackage lib 1 ../../victim\n"), 0600); err != nil {
		return Index{}, err
	}
	return LoadIndex(dir)
}

func TestCacheSeparatesSourcesAndFrozenFetchIsReadOnly(t *testing.T) {
	SetMode(Mode{})
	t.Cleanup(func() { SetMode(Mode{}) })
	cache := t.TempDir()
	var apps []string
	for _, content := range []string{"one", "two"} {
		app, source := t.TempDir(), t.TempDir()
		writeFile(t, filepath.Join(source, "index"), "bak 1\npackage lib 1 r1\n")
		writeRevision(t, source, "r1", "lib", "bak 1\nmodule lib\n", "package lib\n// "+content+"\n")
		writeFile(t, filepath.Join(app, manifestName), "bak 1\nmodule app\nsource "+source+"\nrequire lib 1\n")
		if err := Fetch(app, cache); err != nil {
			t.Fatal(err)
		}
		apps = append(apps, app)
	}
	for _, app := range apps {
		before := readText(t, filepath.Join(app, lockName))
		SetMode(Mode{Project: app, CacheDir: cache, Offline: true, Frozen: true})
		if err := Fetch(app, cache); err != nil {
			t.Fatal(err)
		}
		if got := readText(t, filepath.Join(app, lockName)); got != before {
			t.Fatal("frozen fetch changed lock")
		}
		if got := ResolveImportPathDetailedFromRoot("lib", "", app); got.Resolved == "" {
			t.Fatal(got.Hint)
		}
	}
	app := t.TempDir()
	writeFile(t, filepath.Join(app, manifestName), "bak 1\nmodule app\nsource /does/not/exist\nrequire lib 1\n")
	if err := Fetch(app, cache); err == nil || !strings.Contains(err.Error(), "bak.lock") {
		t.Fatalf("missing frozen lock: %v", err)
	}
	if _, err := os.Stat(filepath.Join(app, lockName)); !os.IsNotExist(err) {
		t.Fatal("created frozen lock")
	}
}
