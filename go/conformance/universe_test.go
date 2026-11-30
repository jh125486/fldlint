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
	"testing"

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

var (
	universes sync.Map // extra dir ("" for none) -> *universe

	rootsMu sync.Mutex
	roots   []string // temp GOPATH roots to remove when the binary exits
)

func TestMain(m *testing.M) {
	code := m.Run()
	rootsMu.Lock()
	for _, r := range roots {
		_ = os.RemoveAll(r)
	}
	rootsMu.Unlock()
	os.Exit(code)
}

// universeFor returns the shared universe for a case's extra directory ("" when
// it has none), loading it on first use.
func universeFor(extra string) (*universe, error) {
	v, _ := universes.LoadOrStore(extra, &universe{extra: extra})
	u := v.(*universe)
	u.once.Do(u.load)
	return u, u.err
}

func (u *universe) load() {
	root, err := os.MkdirTemp("", "fldlint-universe-")
	if err != nil {
		u.err = err
		return
	}
	rootsMu.Lock()
	roots = append(roots, root)
	rootsMu.Unlock()
	stubs, err := filepath.Abs(sdkStubs)
	if err != nil {
		u.err = err
		return
	}
	if err := copyTree(stubs, filepath.Join(root, "src", "github.com")); err != nil {
		u.err = err
		return
	}
	patterns := []string{"std", "github.com/..."}
	if u.extra != "" {
		if err := copyTree(u.extra, filepath.Join(root, "src")); err != nil {
			u.err = err
			return
		}
		entries, err := os.ReadDir(u.extra)
		if err != nil {
			u.err = err
			return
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
		u.err = err
		return
	}
	u.pkgs = map[string]*packages.Package{}
	packages.Visit(pkgs, nil, func(p *packages.Package) { u.pkgs[p.PkgPath] = p })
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
	return pkg, nil
}
