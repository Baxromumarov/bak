# Project packages

`bak.mod` marks a project. The nearest `bak.mod` is the project root. A directory with only `go.mod` is still a project root, so this repository resolves the way it did before. Single-file programs and file imports stay valid.

```
bak 1
module app

source /path/to/fixture
require greet 1.0.0

replace util => ./util
```

`replace` points at a local package directory. `source` plus `require` names an exact version in a local fixture index:

```
bak 1
package greet 1.0.0 abc123
package util 1.0.0 def456
```

The revision directory is `<source>/abc123` and contains that package's `bak.mod` and sources. `bak fetch` checks the content hash, then installs the tree into a content-addressed cache object with an atomic rename. `bak.lock` records the canonical source, revision, digest, and `dep` lines for the transitive graph. Package names and revisions are validated before any cache path is constructed, so dependency metadata cannot make `fetch` write outside its cache.

Two different versions of one module are rejected. The error names both dependency paths. A require cycle names the modules on the loop.

`--offline` and `--frozen` read the lock and cache only; neither creates a lockfile or modifies cache state. A missing install is `offline: missing cache entry <module>@<revision>`. `--frozen` also rejects a cache whose files no longer match the lock digest: `frozen: stale cache entry <module>@<revision>`. Fetching again after the fixture bytes change fails verification and leaves the cache in place. A cache directory left incomplete by an interrupted fetch is replaced by the next fetch.

This is deliberately not a registry client: `source` is a local directory and normal builds never contact a network service. A remote revision transport needs its own RFC, trust policy, and test matrix before it becomes a supported package source.
