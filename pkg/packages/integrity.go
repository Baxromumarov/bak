package packages

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func validIdentity(value string, module bool) bool {
	if value == "" || strings.ContainsAny(value, "\\\x00") {
		return false
	}
	parts := strings.Split(value, "/")
	if !module && len(parts) != 1 {
		return false
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || part[0] == '.' || part[0] == '-' {
			return false
		}
		for _, c := range part {
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || strings.ContainsRune("._-+", c)) {
				return false
			}
		}
	}
	return true
}

func validateRequirement(req Requirement) error {
	if !validIdentity(req.Module, true) || !validIdentity(req.Version, false) {
		return fmt.Errorf("invalid package identity %q@%q", req.Module, req.Version)
	}
	return nil
}

func validateLock(entries []LockEntry) error {
	seen := map[string]bool{}
	for _, entry := range entries {
		if err := validateRequirement(Requirement{entry.Module, entry.Version}); err != nil {
			return err
		}
		if !validIdentity(entry.Revision, false) || entry.Source == "" {
			return fmt.Errorf("invalid locked source or revision for %s", entry.Module)
		}
		digest, err := hex.DecodeString(strings.TrimPrefix(entry.Digest, "sha256:"))
		if err != nil || len(digest) != sha256.Size || !strings.HasPrefix(entry.Digest, "sha256:") {
			return fmt.Errorf("invalid digest for %s", entry.Module)
		}
		if seen[entry.Module] {
			return fmt.Errorf("duplicate locked package %s", entry.Module)
		}
		seen[entry.Module] = true
		for _, dep := range entry.Deps {
			if err := validateRequirement(dep); err != nil {
				return err
			}
		}
	}
	return nil
}

// Cache identity includes source and content. No package-controlled text is
// ever used as a filesystem path component.
func cacheEntryPath(cache string, entry LockEntry) string {
	key := sha256.Sum256([]byte(entry.Source + "\x00" + entry.Module + "\x00" + entry.Revision + "\x00" + entry.Digest))
	return filepath.Join(cache, "objects", hex.EncodeToString(key[:]))
}

func verifyCache(cache string, entry LockEntry) error {
	path := cacheEntryPath(cache, entry)
	digest, err := HashTree(path)
	if err != nil {
		return fmt.Errorf("%s", missingCache(entry.Module, entry.Revision))
	}
	recorded, err := os.ReadFile(filepath.Join(path, sumName))
	if digest != entry.Digest || err != nil || strings.TrimSpace(string(recorded)) != entry.Digest {
		return fmt.Errorf("%s", staleCache(entry.Module, entry.Revision))
	}
	return nil
}

func verifyLockedGraph(manifest Manifest, entries []LockEntry) error {
	visited := map[string]bool{}
	active := map[string]bool{}
	var visit func(Requirement) error
	visit = func(req Requirement) error {
		if _, local := manifest.Replace[req.Module]; local {
			return nil
		}
		entry, ok := findLock(entries, req.Module)
		if !ok || entry.Version != req.Version {
			return fmt.Errorf("%s", lockMiss(req.Module, req.Version))
		}
		if active[req.Module] {
			return fmt.Errorf("cycle in bak.lock at %s", req.Module)
		}
		if visited[req.Module] {
			return nil
		}
		visited[req.Module], active[req.Module] = true, true
		for _, dep := range entry.Deps {
			if err := visit(dep); err != nil {
				return err
			}
		}
		delete(active, req.Module)
		return nil
	}
	for _, req := range manifest.Requires {
		if err := visit(req); err != nil {
			return err
		}
	}
	if len(visited) != len(entries) {
		return fmt.Errorf("bak.lock has dependencies absent from bak.mod; run bak fetch")
	}
	return nil
}
