# What Bak should improve next

Engineering proposal, 2026-11-21. Based on revision `d779adc` on Linux/amd64.

**First, make a small Bak program dependable from editor to executable.** Start with a command-line tool that reads text, counts records, and reports a typed error. That one program exercises the parts that give Bak its identity: explicit ownership, ordinary functions and collections, and recoverable errors. The repository already contains most of it as a file-processing example. Use that example to decide which improvements a programmer will actually notice. [File pipeline](../test_project/file_pipeline/main.bak) · [v0.1 contract](CORE_LANGUAGE_SPEC.md)

| Priority | Improvement | What the programmer gains |
| --- | --- | --- |
| First fix | Exercise the public native build command in conformance tests | The first example produces an executable with the same output as the VM. |
| Next v0.1 work | Specify text operations and test cleanup along executed paths | A name containing an accent has a predictable length. A conditional cleanup runs exactly when registered. |
| Next library work | Give read-only APIs consistent borrowing conventions | A caller can inspect and reuse a path without allocating copies to satisfy signatures. |
| Next tooling work | Share ownership and switch diagnostics across the CLI and editors | The compiler explains the path that moved a value and the editor offers a valid repair. |
| Next project feature | Introduce reproducible multi-package builds in stages | Two contributors can build and test the same checkout independently of their directory layout. |
| First v0.2 language experiment | Prototype exhaustive, value-producing matching | New enum variants identify all the expressions that need updating. |

## 1. Put the real build command in the parity suite

I built the CLI from this revision and tried the repository's Hello World. The VM printed both expected lines. The native build exited with `native: unsupported type conversion to int8`. Hello World contains two print calls and no integer conversion. On that same checkout, both `TestVMNativeDropParity` and `TestVMNativePanicParity` passed. These commands reproduce the comparison from the repository root using Bash:

```sh
bak_probe_dir=$(mktemp -d)
go build -o "$bak_probe_dir/bak" ./cmd/bak
"$bak_probe_dir/bak" run examples/hello.bak
"$bak_probe_dir/bak" build -o "$bak_probe_dir/hello" examples/hello.bak
go test ./pkg/backend/native -run '^(TestVMNativeDropParity|TestVMNativePanicParity)$' -count=1
```

The two paths have a concrete difference worth investigating. The CLI injects prelude declarations before typechecking. The parity helper parses the source and checks that AST directly. The example gate invokes `bak check`. Together these explain how the tests can pass while a user hits a build failure. Trace which declaration requests the conversion before deciding whether to implement it or skip emission of unreachable declarations. [Pipeline](../internal/pipeline/pipeline.go) · [Parity harness](../pkg/backend/native/native_parity_test.go) · [Example gate](../scripts/check_examples.sh)

**First ticket.** Add a Linux/amd64 integration test that builds the current CLI once, runs Hello World through the VM, builds the same file, and executes the resulting binary in a temporary directory. Check exit status, stdout and stderr separately. Fix the build failure and add a second program with a local package import and an owned string return. Keep the direct backend tests for locating failures. Ship when both programs pass through the public commands and the test runs under `make test-parity`. An unsupported operation *used by the program* should still produce a source-located error.

## 2. Settle two observable language rules

I also compared two small programs using the VM CLI and a direct native build of a parsed, typechecked AST. That second entry point isolated the behavior of emitted code while the public native build was blocked.

| Program | VM output | Direct native output |
| --- | --- | --- |
| Bind `var word: string = "café"`, then print `word.len()` | `4` | `5` |
| In `report(enabled)`, register a defer printing `registered` inside `if enabled`, then print `body`. Call `report(false)` followed by `report(true)`. | `body, body, registered` | `body, registered, body, registered` |

**Text.** Specify the unit of each public operation. The VM counts Unicode code points for string length. Native code loads the length in the string header, which for this literal is its UTF-8 byte length. I recommend following VM behavior for `len()`, indexing, and `get` over valid UTF-8, and using byte collections for byte-oriented work. Verify slicing and search offsets together so that an index returned by one operation is valid input to the other. Decide what construction from invalid bytes does before promising round trips. Code-point indexing can require a scan, so document its cost and provide a single-pass traversal for hot loops. [VM string methods](../pkg/vm/vm_methods.go) · [Native string access](../pkg/backend/native/codegen_builtins.go) · [Standard string library](../src/std/strings/strings.bak)

Ship a table of expected results for empty text, ASCII, composed `é`, decomposed `e` plus combining accent, and a four-byte character. For each, compare length, byte count, retrieval of the last code point, out-of-range retrieval, and a substring after a multibyte prefix. Preserve the stable error payload of `string.get`. Include the cases through the public CLI once ticket 1 passes.

**Cleanup.** Native code collects deferred bodies during code generation and emits them on exit. A runtime branch can skip the registration that the emitter saw. Implement registration per executed function invocation, with one entry per execution of a defer site and reverse registration order on exit. A single boolean per source location loses repeated registrations in a loop. Specify what values a deferred body observes and when those values are dropped. Use the documented panicking-frame contract for the first parity cases. [Native defer handling](../pkg/backend/native/codegen.go) · [VM runtime](../pkg/vm/vm.go) · [Backend contract](BACKEND_CONFORMANCE.md)

Ship when a skipped branch registers zero actions, three loop iterations register three actions, nested calls keep independent registrations, and early return and panic each execute the applicable actions in order. Include a deferred read of an owned local before destruction. Assert output order and multiplicity, since a substring check can pass when cleanup runs twice.

## 3. Make borrowing convenient in ordinary library code

The native filesystem fixture defines `copyPath` and copies the same path for calls to `exists`, `mkdir`, `isDir`, and `remove`. By-value strings move under the existing rules. The extra allocations buy the caller no useful ownership transfer for these queries. Bak already has the right vocabulary: `readFileBytes` accepts a borrowed path, and the strings library has an explicit clone operation. [Filesystem fixture](../tests/native_fs_mkdir_test.bak) · [Filesystem API](../src/std/fs/fs.bak) · [Stable library tiers](STDLIB_STABLE_V0.1.md)

Start with a signature audit of `std/fs`. Borrow inputs the function only inspects, take ownership when it retains or transfers a value, and return owned data when a result must outlive the call. Removing a file changes the filesystem but only *reads* the path string. Document that distinction alongside capability requirements. For compatibility callers that already pass an owned argument, prototype a borrowed entry point and let the existing function delegate to it. Pick names and a migration policy before promotion. Apply the same audit to stable path/string APIs under their compatibility rules.

**Acceptance example.** One owned path supports an existence check, a read, and an error message that includes the original path. The example should use public functions throughout, require zero caller-side path clones, and pass tests for success, missing files, and permission denial on mutation. Measure native allocations too: a helper that clones on every call internally would only move the cost. Promote a small, documented filesystem surface once those cases work.

## 4. Make ownership decisions explainable from checker to executable

The shared IR already describes moves, projections, control flow, and drops. Some consumers still reconstruct decisions. The bytecode compiler's `irMoves` searches instructions using function, name and source coordinates. Native accepts supplied IR and can also lower modules without a type resolver. Its emitter carries its own consume flags and drop descriptions. This makes a good first target much smaller than a backend rewrite. [IR definitions](../pkg/ir/ir.go) · [Bytecode compiler](../pkg/compiler/compiler.go) · [Native IR construction](../pkg/backend/native/ir.go) · [Native expression lowering](../pkg/backend/native/codegen_expr.go)

Select one operation: passing an owned struct field to a function in another package. Give each binding and use a stable identity within its compilation. Record the checker’s move of the selected field once and carry that identity through both emitters. Verify that the sibling stays readable and the old field becomes available again after assignment. Repeat for shadowed names, indexed elements and in/out arguments. Let each backend select the machine representation and destruction mechanism. Expand the migration when this slice covers both local and imported functions.

Use the same evidence for diagnostics. On a branch-dependent move, show where the value was declared, the call that consumed it, the path that reaches the join, and the later use. Offer a borrow edit only when the callee’s actual parameter type accepts it. An explicit clone changes allocation cost and deserves a separate suggestion. Bak already transports related locations to the editor and supports quick fixes. Extend those mechanisms with checker-produced facts. [Ownership conformance cases](../pkg/typechecker/ownership_conformance_test.go) · [LSP diagnostics](../lsp/server_diagnostics.go) · [LSP actions](../lsp/server_code_actions.go)

Ship this slice when CLI and LSP agree on diagnostic code and source ranges for the same invalid multi-file program, and applying a proposed edit makes it typecheck. For valid programs, compare runtime results and measure live allocations at a repeatable scope boundary across increasing iteration counts. Existing tests establish some frees, some reuse, and zero detected double frees. A bounded live count would also catch an allocation lost on every iteration. [Allocator stress assertions](../pkg/backend/native/drop_parity_test.go)

## 5. Let a second person build the project

Local imports work today. The next adoption problem is sharing an application that uses someone else's library. Start with package identity and project-root discovery. CLI commands and the LSP should construct the same dependency graph when invoked at the project root, in a subdirectory, or from a different working directory with an explicit project path. Keep existing single-file programs usable. [Current package resolution contract](PACKAGE_BOUNDARIES.md) · [Package resolver](../pkg/packages/resolve.go)

Draft the manifest and lockfile as a versioned toolchain feature. Start with a local application and two local packages. Once local identity and cycle diagnostics work, add an explicit fetch operation for exact remote revisions. Record the source, revision, digest and transitive graph in the lockfile. Verify downloaded content before an atomic cache install. Choose the conflict policy up front: rejecting incompatible revisions with both dependency paths is sufficient for a first release. Frozen builds should read the lock and cache offline and report which entry is missing or stale. Cargo's distinction between fetching, locking and offline operation provides a concrete precedent. [Cargo fetch documentation](https://doc.rust-lang.org/cargo/commands/cargo-fetch.html)

Ship when two fresh directories with the same project and populated cache can check, test and build it offline, an interrupted fetch can be retried, changed content fails verification, and the LSP resolves the same imported declaration as the CLI. Use a local fixture repository in CI. A public registry can wait until publishing and discovery become the actual bottleneck.

## 6. Choose one v0.2 language feature

**My first choice is an exhaustive expression for enums and `Result`.** The existing file pipeline repeatedly calls `isOk()` and then `unwrap()` or supplies a fallback. A programmer should be able to compute an owned value from either arm and have the compiler identify a missing variant when the enum grows. Bak already tracks switch coverage for return checking, and the LSP already offers “Add missing enum cases.” Share that analysis. [File pipeline](../test_project/file_pipeline/main.bak) · [Switch checker](../pkg/typechecker/switch.go) · [Existing editor action](../lsp/server_code_actions.go)

Prototype an expression on a versioned branch. Require every variant to be covered, evaluate the scrutinee once, and require all reachable arms to produce compatible types. For an owned scrutinee, move the selected payload into its arm. For the first prototype, allow an owned result to leave the arm and retain v0.1's restriction on returning borrows. Decide separately how matching a borrowed scrutinee binds fields. The first demonstration should map `Ok(text)` to an owned summary and `Err(reason)` to an owned fallback. Add a variant to a user enum and show the exact missing arm in both CLI and editor. Compare against today's statement-form switch on readability, number of mutable temporaries and quality of errors.

**Generic bounds are the next candidate.** The roadmap lists them first. I would prototype matching first because Bak already has the checker, editor action and a small example to evaluate it against. Bounds have greater reach and a larger compatibility cost. The map implementation dispatches on runtime key type and has a string-conversion fallback. Sorting already accepts a borrowed comparator callback. Those are two different needs: an equality/hash contract for map keys, and caller-selected ordering for a particular sort. [Roadmap](ROADMAP.md) · [Hash dispatch](../src/std/collections/hashmap.bak) · [Sorting API](../src/std/sort/vector.bak)

For a bounds RFC, demonstrate one user-defined key type and one generic lookup. Specify who can implement a bound, how the checker resolves it across packages, and how shared receivers avoid moving a key. Require equal keys to hash equally, and test distinct keys with colliding hashes. Compare static specialization against passing a small table of operations using binary size and lookup cost. Existing `HashMap<K, V>` callers need an explicit compatibility decision before stronger constraints ship. Revisit FFI or structured concurrency when a concrete application needs them and their ownership contracts can be tested.

## Delivery order and evidence

1. In the **first PR**, reproduce and fix the public Hello World build. The regression belongs at the same command boundary the user hits.
2. In the **next two PRs**, turn conditional defer and Unicode length into independent regression cases, then implement and document the agreed behavior. Add failing inputs as seeds alongside the existing bounded fuzz suite. [Fuzz targets](../scripts/run_fuzz_smoke.sh)
3. For the **next usable release**, publish a file-processing walkthrough with borrowed paths, handled errors, CLI tests and editor diagnostics. Run it from an unpacked toolchain outside the Bak checkout to catch assumptions about where the standard library lives. Record cold build time, VM execution, native allocations and editor latency using the existing benchmark suites as baselines. [Compiler benchmarks](../pkg/benchmarks/language_bench_test.go) · [Editor benchmarks](../lsp/performance_test.go)
4. Qualify the local project workflow, follow with locked offline builds, and evaluate the matching prototype against that same application. Promote features when the spec, tools, examples and release evidence agree. [Language change policy](LANGUAGE_STABILITY_POLICY.md) · [Platform support](SUPPORT_MATRIX_V0.1.md)
