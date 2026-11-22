package native

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/baxromumarov/bak/pkg/ast"
	sharedir "github.com/baxromumarov/bak/pkg/ir"
	"github.com/baxromumarov/bak/pkg/packages"
	"github.com/baxromumarov/bak/pkg/runtimecap"
	"github.com/baxromumarov/bak/pkg/semantics"
)

type BuildOptions struct {
	Permissions  runtimecap.Permissions
	TraceEnabled bool
	// AllocStats prints native allocator counters to stderr at process exit.
	// It is a test hook. VM runs do not produce these counters.
	AllocStats bool
	MainPath   string
	OnIR       func(*IRProgramSet)
	TypedIR    *sharedir.Program
	Registry   *packages.Registry // optional; defaults to packages.GlobalRegistry
	// MoveLog, when set, receives the checker move identities this build
	// applied while emitting consuming places. Tests use it to confirm the
	// native emitter reads the same identity the checker recorded.
	MoveLog *[]int
}

// ProgramWithPath holds a program along with its path-derived name
type ProgramWithPath struct {
	Program  *ast.Program
	PathName string // path-derived module name
}

// BuildExecutable compiles the AST into a native ELF64 binary.
// It also compiles all imported modules from the package registry.
func BuildExecutable(
	program *ast.Program,
	permissions runtimecap.Permissions,
) (
	[]byte,
	error,
) {
	return BuildExecutableWithOptions(
		program,
		BuildOptions{Permissions: permissions},
	)
}

func BuildExecutableWithOptions(
	program *ast.Program,
	options BuildOptions,
) (
	[]byte,
	error,
) {
	if violations := semantics.ValidateStable(program); len(violations) > 0 {
		return nil, fmt.Errorf("stable language violation: %s", violations[0].Error())
	}

	mainPath := options.MainPath
	if mainPath == "" {
		mainPath = program.SourcePath
	}

	registry := options.Registry
	if registry == nil {
		registry = packages.GlobalRegistry
	}

	moduleNames, err := ensureImportGraphLoaded(program, mainPath, registry)
	if err != nil {
		return nil, err
	}

	// Collect all programs from imported packages
	allPrograms := make([]ProgramWithPath, 0)
	allPrograms = append(
		allPrograms,
		ProgramWithPath{
			Program:  program,
			PathName: "main",
		},
	)

	// Get all packages from registry and add their programs in stable order.
	// Registry iteration is map-backed and otherwise nondeterministic.
	allPkgs := registry.GetAllPackages()
	sort.Slice(allPkgs, func(i, j int) bool {
		return allPkgs[i].Path < allPkgs[j].Path
	})
	for _, pkg := range allPkgs {
		if pkg.Program != nil {
			if violations := semantics.ValidateStable(pkg.Program); len(violations) > 0 {
				return nil, fmt.Errorf("stable language violation in %s: %s", pkg.Path, violations[0].Error())
			}
			// File imports use the resolved basename (lib.bak → lib). A project
			// module import is only a name; its cache directory leaf is a
			// revision, so the symbol prefix is that module name.
			pathName := moduleNames[pkg.Path]
			if pathName == "" {
				pathName = extractPathName(pkg.Path)
			}
			allPrograms = append(allPrograms, ProgramWithPath{
				Program:  pkg.Program,
				PathName: pathName,
			},
			)
		}
	}

	ir := BuildIRProgramSet(allPrograms)
	if options.TypedIR != nil {
		for _, supplied := range options.TypedIR.Modules {
			for i := range ir.Modules {
				if ir.Modules[i].Name == supplied.Name {
					ir.Modules[i] = supplied
				}
			}
		}
	}
	options.TypedIR = ir
	if options.OnIR != nil {
		options.OnIR(ir)
	}

	return CompilePrograms(allPrograms, program, options)
}

func ensureImportGraphLoaded(program *ast.Program, mainPath string, registry *packages.Registry) (map[string]string, error) {
	names := make(map[string]string)
	err := loadProgramImports(program, mainPath, make(map[string]bool), registry, names)
	return names, err
}

func loadProgramImports(
	program *ast.Program,
	currentPath string,
	visited map[string]bool,
	registry *packages.Registry,
	names map[string]string,
) error {

	for _, stmt := range program.Statements {
		switch s := stmt.(type) {
		case *ast.ImportStatement:
			if err := loadImportedProgram(
				s.Path,
				currentPath,
				visited,
				registry,
				names,
			); err != nil {
				return err
			}

		case *ast.ImportBlock:
			for _, imp := range s.Imports {
				if err := loadImportedProgram(
					imp.Path,
					currentPath,
					visited,
					registry,
					names,
				); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func loadImportedProgram(
	importPath string,
	currentPath string,
	visited map[string]bool,
	registry *packages.Registry,
	names map[string]string,
) error {

	resolvedPath := packages.ResolveImportPathFrom(importPath, currentPath)
	if resolvedPath == "" {
		return fmt.Errorf("cannot resolve import path %q", importPath)
	}

	if _, set := names[resolvedPath]; !set {
		names[resolvedPath] = nativeModuleName(importPath, resolvedPath)
	}
	if visited[resolvedPath] {
		return nil
	}
	visited[resolvedPath] = true

	// A package already in the registry still has to name its own imports.
	// Otherwise a cached dependency keeps the revision directory as its
	// symbol prefix (cache/util/def456 → def456.word) and util.word misses.
	var program *ast.Program
	if pkg, exists := registry.GetPackage(resolvedPath); exists {
		program = pkg.Program
	} else {
		parsed, err := packages.ParseProgram(resolvedPath)
		if err != nil {
			return err
		}
		program = parsed
		pkgName := packageNameForProgram(program, resolvedPath)
		registry.RegisterPackage(packages.NewPackage(
			pkgName,
			resolvedPath,
			program,
		))
	}
	if program == nil {
		return nil
	}

	return loadProgramImports(program, resolvedPath, visited, registry, names)
}

// nativeModuleName is the prefix used for this import's functions.
// A single-segment module import ("greet") keeps that name. Its installed
// tree may be cache/greet/<revision>, and the revision is not the name
// callers use. Path imports keep the resolved basename so lib.bak stays lib.
func nativeModuleName(importPath, resolvedPath string) string {
	if !strings.Contains(importPath, "/") && !strings.HasSuffix(importPath, ".bak") {
		return extractPackageNameFromPath(importPath)
	}
	return extractPathName(resolvedPath)
}

func packageNameForProgram(
	program *ast.Program,
	fallbackPath string,
) string {

	for _, stmt := range program.Statements {
		if pkgStmt, ok := stmt.(*ast.PackageStatement); ok &&
			pkgStmt.Name != nil &&
			pkgStmt.Name.Value != "" {

			return pkgStmt.Name.Value
		}
	}
	return extractPathName(fallbackPath)
}

// extractPathName gets the module name from a file path
func extractPathName(path string) string {
	last := filepath.Base(filepath.Clean(path))
	// Remove .bak extension
	last = strings.TrimSuffix(last, ".bak")
	return last
}
