package conformance_test

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"

	"golang.org/x/tools/go/packages"
)

// sdkStubs holds stub packages for the LaunchDarkly and OpenFeature SDKs. They
// are shared with the analyzer's own tests and match the real signatures.
const sdkStubs = "../analyzer/testdata/src/github.com"

// universe is the type-checked world an input is checked against: the SDK
// stubs, the standard library and, for a case with go/extra, its helper
// packages. It is loaded once per test binary and kind, then only read, so
// parallel tests can share it. Checking one input against it costs a parse and
// a go/types pass instead of a packages.Load (several go list runs).
type universe struct {
	once  sync.Once
	extra string
	pkgs  map[string]*packages.Package
	err   error
}

var universes sync.Map // extra dir ("" for none) -> *universe

// universeFor returns the shared universe for a case's extra directory ("" when
// it has none), loading it on first use. The standard library is loaded once
// per distinct extra directory (two cases today), not once per input.
func universeFor(extra string) (*universe, error) {
	v, _ := universes.LoadOrStore(extra, &universe{extra: extra})
	u := v.(*universe)
	u.once.Do(func() { u.pkgs, u.err = loadUniverse(sdkStubs, extra) })
	return u, u.err
}

// loadUniverse type-checks the stubs under stubs, the standard library and the
// helper packages under extra (when not empty). Any package that fails to
// type-check is an error: a broken stub must fail the harness, not pass quietly.
func loadUniverse(stubs, extra string) (map[string]*packages.Package, error) {
	root, err := os.MkdirTemp("", "fldlint-universe-")
	if err != nil {
		return nil, err
	}
	// Nothing reads the GOPATH tree once packages.Load has returned.
	defer func() { _ = os.RemoveAll(root) }()
	stubs, err = filepath.Abs(stubs)
	if err != nil {
		return nil, err
	}
	if err := copyTree(stubs, filepath.Join(root, "src", "github.com")); err != nil {
		return nil, err
	}
	patterns := []string{"std", "github.com/..."}
	if extra != "" {
		if err := copyTree(extra, filepath.Join(root, "src")); err != nil {
			return nil, err
		}
		entries, err := os.ReadDir(extra)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if e.IsDir() {
				patterns = append(patterns, e.Name()+"/...")
			}
		}
	}
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports |
			packages.NeedTypes | packages.NeedTypesSizes | packages.NeedSyntax | packages.NeedTypesInfo | packages.NeedDeps,
		Dir: root,
		Env: append(os.Environ(), "GOPATH="+root, "GO111MODULE=off", "GOWORK=off"),
	}
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		return nil, err
	}
	all := map[string]*packages.Package{}
	var errs []error
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		all[p.PkgPath] = p
		for _, e := range p.Errors {
			errs = append(errs, fmt.Errorf("%s: %w", p.PkgPath, e))
		}
	})
	if len(errs) > 0 {
		return nil, fmt.Errorf("the stub universe does not type-check: %w", errors.Join(errs...))
	}
	return all, nil
}

// copyTree copies the files under src into dst, creating directories.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
}

// importer resolves imports from the shared universe.
type importer struct{ u *universe }

func (i importer) Import(path string) (*types.Package, error) {
	if path == "unsafe" {
		return types.Unsafe, nil
	}
	if p, ok := i.u.pkgs[path]; ok && p.Types != nil {
		return p.Types, nil
	}
	return nil, fmt.Errorf("could not import %s (package not in the stub universe)", path)
}

// check parses and type-checks the single file as package path, returning what
// packages.Load would: syntax, types, type info and the collected errors.
func (u *universe) check(path, file string) (*packages.Package, error) {
	if u.err != nil {
		return nil, u.err
	}
	fset := token.NewFileSet()
	pkg := &packages.Package{
		ID:              path,
		PkgPath:         path,
		Fset:            fset,
		GoFiles:         []string{file},
		CompiledGoFiles: []string{file},
		Imports:         map[string]*packages.Package{},
		TypesSizes:      types.SizesFor("gc", runtime.GOARCH),
	}
	f, err := parser.ParseFile(fset, file, nil, parser.AllErrors|parser.ParseComments)
	if f == nil {
		return nil, fmt.Errorf("parse %s: %w", file, err)
	}
	var perrs scanner.ErrorList
	if errors.As(err, &perrs) {
		for _, e := range perrs {
			pkg.Errors = append(pkg.Errors, packages.Error{Pos: e.Pos.String(), Msg: e.Msg, Kind: packages.ParseError})
		}
	}
	pkg.Name = f.Name.Name
	pkg.Syntax = []*ast.File{f}
	for _, imp := range f.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if dep, ok := u.pkgs[p]; ok {
			pkg.Imports[p] = dep
		}
	}
	pkg.TypesInfo = &types.Info{
		Types:        map[ast.Expr]types.TypeAndValue{},
		Defs:         map[*ast.Ident]types.Object{},
		Uses:         map[*ast.Ident]types.Object{},
		Implicits:    map[ast.Node]types.Object{},
		Instances:    map[*ast.Ident]types.Instance{},
		Scopes:       map[ast.Node]*types.Scope{},
		Selections:   map[*ast.SelectorExpr]*types.Selection{},
		FileVersions: map[*ast.File]string{},
	}
	conf := types.Config{
		Importer: importer{u},
		Sizes:    pkg.TypesSizes,
		Error: func(err error) {
			var te types.Error
			if !errors.As(err, &te) {
				pkg.Errors = append(pkg.Errors, packages.Error{Msg: err.Error(), Kind: packages.TypeError})
				return
			}
			pkg.Errors = append(pkg.Errors, packages.Error{Pos: te.Fset.Position(te.Pos).String(), Msg: te.Msg, Kind: packages.TypeError})
		},
	}
	pkg.Types, _ = conf.Check(path, fset, pkg.Syntax, pkg.TypesInfo)
	pkg.IllTyped = len(pkg.Errors) > 0
	return pkg, nil
}
