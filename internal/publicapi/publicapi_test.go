package publicapi

import (
	"go/types"
	"os"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

const module = "github.com/holtdroid/holtdroid"

var public = []string{
	"agentproxy",
	"apk",
	"audit",
	"contract",
	"hostinfo",
	"mcpfmt",
	"provider/docker",
	"provider/fake",
	"secrets",
	"session",
	"storage",
	"telemetry",
	"vpn",
}

func TestPublicPackagesExposeNoInternalTypes(t *testing.T) {
	paths := make([]string, len(public))
	for i, p := range public {
		paths[i] = module + "/" + p
	}
	pkgs, err := packages.Load(&packages.Config{Mode: packages.NeedName | packages.NeedFiles | packages.NeedTypes | packages.NeedImports | packages.NeedDeps}, paths...)
	if err != nil {
		t.Fatal(err)
	}
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		if strings.HasPrefix(p.PkgPath, module+"/") {
			for _, f := range p.GoFiles {
				_, _ = os.Stat(f)
			}
		}
	})
	if len(pkgs) != len(paths) {
		t.Fatalf("loaded %d packages, want %d", len(pkgs), len(paths))
	}
	for _, pkg := range pkgs {
		for _, e := range pkg.Errors {
			t.Errorf("%s: %v", pkg.PkgPath, e)
		}
		if pkg.Types == nil {
			continue
		}
		w := walker{public: paths, seen: map[types.Type]bool{}}
		scope := pkg.Types.Scope()
		for _, name := range scope.Names() {
			obj := scope.Lookup(name)
			if !obj.Exported() {
				continue
			}
			w.where = pkg.PkgPath + "." + name
			w.walk(obj.Type())
		}
		slices.Sort(w.found)
		for _, f := range slices.Compact(w.found) {
			t.Error(f)
		}
	}
}

type walker struct {
	public []string
	where  string
	seen   map[types.Type]bool
	found  []string
}

func internalPath(path string) bool {
	return strings.Contains(path, "/internal/") || strings.HasSuffix(path, "/internal")
}

func (w *walker) walk(t types.Type) {
	if t == nil || w.seen[t] {
		return
	}
	w.seen[t] = true
	switch t := t.(type) {
	case *types.Alias:
		if w.named(t.Obj()) {
			w.walk(types.Unalias(t))
		}
	case *types.Named:
		for arg := range t.TypeArgs().Types() {
			w.walk(arg)
		}
		if !w.named(t.Obj()) {
			return
		}
		w.walk(t.Underlying())
		for _, typ := range []types.Type{t, types.NewPointer(t)} {
			ms := types.NewMethodSet(typ)
			for sel := range ms.Methods() {
				if sel.Obj().Exported() {
					w.walk(sel.Type())
				}
			}
		}
	case *types.Pointer:
		w.walk(t.Elem())
	case *types.Slice:
		w.walk(t.Elem())
	case *types.Array:
		w.walk(t.Elem())
	case *types.Chan:
		w.walk(t.Elem())
	case *types.Map:
		w.walk(t.Key())
		w.walk(t.Elem())
	case *types.Signature:
		w.walk(t.Params())
		w.walk(t.Results())
	case *types.Tuple:
		for v := range t.Variables() {
			w.walk(v.Type())
		}
	case *types.Struct:
		for f := range t.Fields() {
			if f.Exported() || f.Embedded() {
				w.walk(f.Type())
			}
		}
	case *types.Interface:
		for m := range t.Methods() {
			if m.Exported() {
				w.walk(m.Type())
			}
		}
		for e := range t.EmbeddedTypes() {
			w.walk(e)
		}
	}
}

func (w *walker) named(obj *types.TypeName) bool {
	if obj.Pkg() == nil {
		return false
	}
	path := obj.Pkg().Path()
	if internalPath(path) {
		w.found = append(w.found, w.where+" exposes "+path+"."+obj.Name())
		return false
	}
	return slices.Contains(w.public, path)
}
