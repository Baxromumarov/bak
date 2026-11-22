package packages

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

const manifestName = "bak.mod"
const lockName = "bak.lock"
const sumName = "bak.sum"
const manifestVersion = "1"

// Mode controls project resolution for one toolchain command.
type Mode struct {
	Project  string
	CacheDir string
	Offline  bool
	Frozen   bool
}

var (
	modeMu sync.Mutex
	mode   Mode
)

// SetMode replaces the process-wide project resolution mode.
func SetMode(next Mode) {
	if next.Project != "" {
		next.Project = explicitProjectRoot(next.Project)
	}
	if next.CacheDir != "" {
		next.CacheDir = explicitProjectRoot(next.CacheDir)
	}
	modeMu.Lock()
	mode = next
	modeMu.Unlock()
}

// CurrentMode returns the process-wide project resolution mode.
func CurrentMode() Mode {
	modeMu.Lock()
	defer modeMu.Unlock()
	return mode
}

// HasManifest reports whether dir contains bak.mod.
func HasManifest(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, manifestName))
	return err == nil && !info.IsDir()
}

// Requirement is one exact module version.
type Requirement struct {
	Module  string
	Version string
}

// Manifest is a bak.mod file.
type Manifest struct {
	Version  string
	Module   string
	Source   string
	Requires []Requirement
	Replace  map[string]string
}

// LockEntry is one installed module.
type LockEntry struct {
	Module   string
	Source   string
	Revision string
	Version  string
	Digest   string
	Deps     []Requirement
}

// Index maps a module version to an exact revision in a fixture source.
type Index struct {
	Revisions map[string]string
}

func indexKey(module, version string) string {
	return module + " " + version
}

// Revision returns the fixture revision for a module version.
func (idx Index) Revision(module, version string) (string, bool) {
	if idx.Revisions == nil {
		return "", false
	}
	rev, ok := idx.Revisions[indexKey(module, version)]
	return rev, ok
}

// LoadManifest reads a bak.mod file.
func LoadManifest(path string) (Manifest, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, err
	}
	return parseManifest(string(text))
}

func parseManifest(text string) (Manifest, error) {
	mod := Manifest{Version: manifestVersion, Replace: map[string]string{}}
	sawVersion := false
	for _, line := range nonEmptyLines(text) {
		fields := strings.Fields(line)
		switch fields[0] {
		case "bak":
			if len(fields) != 2 {
				return Manifest{}, fmt.Errorf("bak.mod: bak requires a version")
			}
			if fields[1] != manifestVersion {
				return Manifest{}, fmt.Errorf("bak.mod: unsupported version %s", fields[1])
			}
			sawVersion = true
		case "module":
			if len(fields) != 2 {
				return Manifest{}, fmt.Errorf("bak.mod: module requires a name")
			}
			mod.Module = fields[1]
		case "source":
			if len(fields) != 2 {
				return Manifest{}, fmt.Errorf("bak.mod: source requires a path")
			}
			mod.Source = fields[1]
		case "require":
			if len(fields) != 3 {
				return Manifest{}, fmt.Errorf("bak.mod: require needs a module and version")
			}
			mod.Requires = append(mod.Requires, Requirement{Module: fields[1], Version: fields[2]})
		case "replace":
			if len(fields) != 4 || fields[2] != "=>" {
				return Manifest{}, fmt.Errorf("bak.mod: replace needs 'name => path'")
			}
			mod.Replace[fields[1]] = fields[3]
		default:
			return Manifest{}, fmt.Errorf("bak.mod: unknown line %q", line)
		}
	}
	if !sawVersion {
		return Manifest{}, fmt.Errorf("bak.mod: missing bak %s", manifestVersion)
	}
	if mod.Module == "" {
		return Manifest{}, fmt.Errorf("bak.mod: missing module")
	}
	if !validIdentity(mod.Module, true) {
		return Manifest{}, fmt.Errorf("invalid module name %q", mod.Module)
	}
	for _, req := range mod.Requires {
		if err := validateRequirement(req); err != nil {
			return Manifest{}, err
		}
	}
	for name := range mod.Replace {
		if !validIdentity(name, true) {
			return Manifest{}, fmt.Errorf("invalid replacement name %q", name)
		}
	}
	return mod, nil
}

// LoadLock reads a bak.lock file.
func LoadLock(path string) ([]LockEntry, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseLock(string(text))
}

func parseLock(text string) ([]LockEntry, error) {
	var entries []LockEntry
	var current *LockEntry
	sawVersion := false
	flush := func() {
		if current != nil {
			entries = append(entries, *current)
			current = nil
		}
	}
	for _, line := range nonEmptyLines(text) {
		fields := strings.Fields(line)
		switch fields[0] {
		case "bak":
			if len(fields) != 2 || fields[1] != manifestVersion {
				return nil, fmt.Errorf("bak.lock: unsupported version")
			}
			sawVersion = true
		case "package":
			if len(fields) != 2 {
				return nil, fmt.Errorf("bak.lock: package requires a name")
			}
			flush()
			current = &LockEntry{Module: fields[1]}
		case "source", "revision", "version", "digest":
			if current == nil || len(fields) != 2 {
				return nil, fmt.Errorf("bak.lock: %s is outside a package", fields[0])
			}
			switch fields[0] {
			case "source":
				current.Source = fields[1]
			case "revision":
				current.Revision = fields[1]
			case "version":
				current.Version = fields[1]
			case "digest":
				current.Digest = fields[1]
			}
		case "dep":
			if current == nil || len(fields) != 3 {
				return nil, fmt.Errorf("bak.lock: dep needs a module and version")
			}
			current.Deps = append(current.Deps, Requirement{Module: fields[1], Version: fields[2]})
		default:
			return nil, fmt.Errorf("bak.lock: unknown line %q", line)
		}
	}
	flush()
	if !sawVersion {
		return nil, fmt.Errorf("bak.lock: missing bak %s", manifestVersion)
	}
	if err := validateLock(entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// LoadIndex reads a fixture index.
func LoadIndex(source string) (Index, error) {
	text, err := os.ReadFile(filepath.Join(source, "index"))
	if err != nil {
		return Index{}, err
	}
	idx := Index{Revisions: map[string]string{}}
	sawVersion := false
	for _, line := range nonEmptyLines(string(text)) {
		fields := strings.Fields(line)
		switch fields[0] {
		case "bak":
			if len(fields) != 2 || fields[1] != manifestVersion {
				return Index{}, fmt.Errorf("index: unsupported version")
			}
			sawVersion = true
		case "package":
			if len(fields) != 4 {
				return Index{}, fmt.Errorf("index: package needs module, version, and revision")
			}
			if err := validateRequirement(Requirement{fields[1], fields[2]}); err != nil {
				return Index{}, err
			}
			if !validIdentity(fields[3], false) {
				return Index{}, fmt.Errorf("invalid revision %q", fields[3])
			}
			idx.Revisions[indexKey(fields[1], fields[2])] = fields[3]
		default:
			return Index{}, fmt.Errorf("index: unknown line %q", line)
		}
	}
	if !sawVersion {
		return Index{}, fmt.Errorf("index: missing bak %s", manifestVersion)
	}
	return idx, nil
}

func nonEmptyLines(text string) []string {
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		lines = append(lines, line)
	}
	return lines
}

// Fetch installs the exact revisions required by root and writes bak.lock.
func Fetch(root, cacheDir string) error {
	root = explicitProjectRoot(root)
	cacheDir = cacheRoot(cacheDir)
	manifest, err := LoadManifest(filepath.Join(root, manifestName))
	if err != nil {
		return err
	}
	if CurrentMode().Offline || CurrentMode().Frozen {
		entries, err := LoadLock(filepath.Join(root, lockName))
		if err != nil {
			return fmt.Errorf("locked fetch requires a valid bak.lock: %w", err)
		}
		if err := verifyLockedGraph(manifest, entries); err != nil {
			return err
		}
		for _, entry := range entries {
			if err := verifyCache(cacheDir, entry); err != nil {
				return err
			}
		}
		return nil
	}
	if len(manifest.Requires) == 0 {
		return writeLock(filepath.Join(root, lockName), nil)
	}
	if manifest.Source == "" {
		return fmt.Errorf("bak.mod has no source")
	}
	source := manifest.Source
	if !filepath.IsAbs(source) {
		source = filepath.Join(root, source)
	}
	source, err = filepath.EvalSymlinks(source)
	if err != nil {
		return err
	}
	index, err := LoadIndex(source)
	if err != nil {
		return err
	}
	entries, err := selectGraph(manifest, index, source)
	if err != nil {
		return err
	}
	var previous []LockEntry
	if loaded, err := LoadLock(filepath.Join(root, lockName)); err == nil {
		previous = loaded
	} else if !os.IsNotExist(err) {
		return err
	}
	for i := range entries {
		srcDir := filepath.Join(source, entries[i].Revision)
		digest, err := HashTree(srcDir)
		if err != nil {
			return err
		}
		if old, ok := findLock(previous, entries[i].Module); ok && old.Source == entries[i].Source && old.Version == entries[i].Version && (old.Revision != entries[i].Revision || old.Digest != digest) {
			return fmt.Errorf("verification failed for %s@%s", entries[i].Module, entries[i].Revision)
		}
		entries[i].Digest = digest
		if err := installCache(cacheDir, entries[i], srcDir); err != nil {
			return err
		}
	}
	return writeLock(filepath.Join(root, lockName), entries)
}

func selectGraph(app Manifest, index Index, source string) ([]LockEntry, error) {
	type item struct {
		module  string
		version string
		stack   []string
	}
	selected := map[string]*LockEntry{}
	versionOf := map[string]string{}
	pathOf := map[string]string{}
	var queue []item
	for _, req := range app.Requires {
		if _, local := app.Replace[req.Module]; local {
			continue
		}
		queue = append(queue, item{req.Module, req.Version, []string{app.Module}})
	}
	var conflicts []string
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		arrived := formatDepPath(cur.stack, cur.module, cur.version)
		if prev, ok := versionOf[cur.module]; ok && prev != cur.version {
			conflicts = append(conflicts, cur.module+"\n  "+pathOf[cur.module]+"\n  "+arrived)
			continue
		}
		for _, part := range cur.stack {
			name, _, _ := strings.Cut(part, " ")
			if name == cur.module {
				return nil, fmt.Errorf("cycle: %s", cycleText(cur.stack, cur.module))
			}
		}
		if _, ok := selected[cur.module]; ok {
			continue
		}
		revision, ok := index.Revision(cur.module, cur.version)
		if !ok {
			return nil, fmt.Errorf("source has no %s@%s", cur.module, cur.version)
		}
		pkg, err := LoadManifest(filepath.Join(source, revision, manifestName))
		if err != nil {
			return nil, err
		}
		if pkg.Module != cur.module {
			return nil, fmt.Errorf("revision %s declares module %s", revision, pkg.Module)
		}
		versionOf[cur.module] = cur.version
		pathOf[cur.module] = arrived
		entry := &LockEntry{
			Module:   cur.module,
			Source:   source,
			Revision: revision,
			Version:  cur.version,
			Deps:     append([]Requirement(nil), pkg.Requires...),
		}
		selected[cur.module] = entry
		nextStack := append(append([]string{}, cur.stack...), cur.module+" "+cur.version)
		for _, dep := range pkg.Requires {
			if _, local := app.Replace[dep.Module]; local {
				continue
			}
			queue = append(queue, item{dep.Module, dep.Version, nextStack})
		}
	}
	if len(conflicts) > 0 {
		return nil, fmt.Errorf("incompatible revision for %s", strings.Join(conflicts, "\n"))
	}
	names := make([]string, 0, len(selected))
	for name := range selected {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]LockEntry, 0, len(names))
	for _, name := range names {
		out = append(out, *selected[name])
	}
	return out, nil
}

func formatDepPath(stack []string, module, version string) string {
	parts := make([]string, 0, len(stack)+1)
	parts = append(parts, stack...)
	parts = append(parts, module+" "+version)
	return strings.Join(parts, " -> ")
}

func cycleText(stack []string, module string) string {
	names := make([]string, len(stack))
	for i, part := range stack {
		names[i], _, _ = strings.Cut(part, " ")
	}
	start := 0
	for i, name := range names {
		if name == module {
			start = i
			break
		}
	}
	parts := append(append([]string{}, names[start:]...), module)
	return strings.Join(parts, " -> ")
}

func findLock(entries []LockEntry, module string) (LockEntry, bool) {
	for _, entry := range entries {
		if entry.Module == module {
			return entry, true
		}
	}
	return LockEntry{}, false
}

func writeLock(path string, entries []LockEntry) error {
	var b strings.Builder
	b.WriteString("bak ")
	b.WriteString(manifestVersion)
	b.WriteString("\n")
	for _, entry := range entries {
		fmt.Fprintf(&b, "\npackage %s\nsource %s\nrevision %s\nversion %s\ndigest %s\n", entry.Module, entry.Source, entry.Revision, entry.Version, entry.Digest)
		for _, dep := range entry.Deps {
			fmt.Fprintf(&b, "dep %s %s\n", dep.Module, dep.Version)
		}
	}
	return writeAtomic(path, []byte(b.String()))
}

func writeAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".bak-lock-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// HashTree hashes regular files under root. bak.sum is not part of the digest.
func HashTree(root string) (string, error) {
	var files []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("package contains non-regular file %s", path)
		}
		if path == filepath.Join(root, sumName) {
			return nil
		}
		files = append(files, path)
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(files)
	sum := sha256.New()
	for _, path := range files {
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return "", err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		sum.Write([]byte(filepath.ToSlash(rel)))
		sum.Write([]byte{0})
		sum.Write(data)
		sum.Write([]byte{0})
	}
	return "sha256:" + hex.EncodeToString(sum.Sum(nil)), nil
}

func installCache(cache string, entry LockEntry, src string) error {
	if err := validateLock([]LockEntry{entry}); err != nil {
		return err
	}
	dest := cacheEntryPath(cache, entry)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	for _, path := range []string{filepath.Dir(dest), dest} {
		if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("cache path is a symlink: %s", path)
		}
	}
	if current, err := HashTree(dest); err == nil && current == entry.Digest {
		recorded, readErr := os.ReadFile(filepath.Join(dest, sumName))
		if readErr == nil && strings.TrimSpace(string(recorded)) == entry.Digest {
			return nil
		}
	}
	tmp, err := os.MkdirTemp(cache, ".tmp-")
	if err != nil {
		if os.IsNotExist(err) {
			if mkErr := os.MkdirAll(cache, 0o755); mkErr != nil {
				return mkErr
			}
			tmp, err = os.MkdirTemp(cache, ".tmp-")
		}
		if err != nil {
			return err
		}
	}
	if err := copyTree(src, tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	defer os.RemoveAll(tmp)
	if digest, err := HashTree(tmp); err != nil || digest != entry.Digest {
		return fmt.Errorf("verification failed after copying %s@%s", entry.Module, entry.Revision)
	}
	if err := os.WriteFile(filepath.Join(tmp, sumName), []byte(entry.Digest+"\n"), 0o644); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	if _, err := os.Lstat(dest); err == nil {
		// Retain a broken object until its verified replacement is ready.
		old := tmp + "-corrupt"
		if err := os.Rename(dest, old); err != nil {
			return err
		}
		defer os.RemoveAll(old)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	return nil
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if path == filepath.Join(src, sumName) && !info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("package contains non-regular file %s", path)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, in)
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
}

func cacheRoot(explicit string) string {
	if explicit != "" {
		return explicitProjectRoot(explicit)
	}
	if current := CurrentMode().CacheDir; current != "" {
		return current
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "bak", "pkg")
	}
	return filepath.Join(dir, "bak", "pkg")
}

func resolveProjectModule(importPath, projectRoot string) (ImportResolution, bool) {
	result := ImportResolution{Requested: importPath}
	if projectRoot == "" || !HasManifest(projectRoot) {
		return result, false
	}
	manifest, err := LoadManifest(filepath.Join(projectRoot, manifestName))
	if err != nil {
		result.Hint = err.Error()
		return result, true
	}
	if rel, ok := manifest.Replace[importPath]; ok {
		target := rel
		if !filepath.IsAbs(target) {
			target = filepath.Join(projectRoot, target)
		}
		result.addTried(target)
		if resolved := existingPackagePath(target); resolved != "" {
			result.Resolved = resolved
			return result, true
		}
		result.Hint = "replace path for " + importPath + " is missing"
		return result, true
	}
	required := false
	var want Requirement
	for _, req := range manifest.Requires {
		if req.Module == importPath {
			required = true
			want = req
			break
		}
	}
	lockPath := filepath.Join(projectRoot, lockName)
	entries, lockErr := LoadLock(lockPath)
	entry, locked := findLock(entries, importPath)
	if !required && !locked {
		return result, false
	}
	if lockErr != nil || !locked {
		result.Hint = "run bak fetch to install " + importPath
		return result, true
	}
	if required && want.Version != entry.Version {
		result.Hint = lockMiss(importPath, want.Version)
		return result, true
	}
	if err := verifyLockedGraph(manifest, entries); err != nil {
		result.Hint = err.Error()
		return result, true
	}
	cache := cacheEntryPath(cacheRoot(""), entry)
	result.addTried(cache)
	if err := verifyCache(cacheRoot(""), entry); err != nil {
		result.Hint = err.Error()
		return result, true
	}
	if resolved := existingPackagePath(cache); resolved != "" {
		result.Resolved = resolved
		return result, true
	}
	result.Hint = missingCache(entry.Module, entry.Revision)
	return result, true
}

func lockMiss(module, version string) string {
	text := "bak.lock is missing " + module + "@" + version
	if CurrentMode().Frozen {
		return "frozen: " + text
	}
	return text
}

func missingCache(module, revision string) string {
	text := "missing cache entry " + module + "@" + revision
	switch {
	case CurrentMode().Offline:
		return "offline: " + text
	case CurrentMode().Frozen:
		return "frozen: " + text
	default:
		return text
	}
}

func staleCache(module, revision string) string {
	text := "stale cache entry " + module + "@" + revision
	if CurrentMode().Frozen {
		return "frozen: " + text
	}
	return "verification failed for " + module + "@" + revision
}
