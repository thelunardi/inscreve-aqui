// Package archtest verifica as regras de dependência entre camadas do ADR-0008
// que o compilador não garante sozinho. Vale para todos os módulos em internal/.
package archtest

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const (
	modulePath = "github.com/thelunardi/inscreve-aqui"
	platformDB = modulePath + "/internal/platform/db"
)

type pkg struct {
	ImportPath string
	Dir        string
	GoFiles    []string
	Imports    []string
}

// layer devolve a camada do pacote (domain, app, postgres, http) e o caminho
// do módulo a que pertence, ou "" se o pacote não é uma camada de módulo.
func layer(importPath string) (layerName, moduleRoot string) {
	rest, ok := strings.CutPrefix(importPath, modulePath+"/internal/")
	if !ok {
		return "", ""
	}
	// <module>/internal/<layer>[/...]
	parts := strings.Split(rest, "/")
	if len(parts) < 3 || parts[1] != "internal" {
		return "", ""
	}
	return parts[2], modulePath + "/internal/" + parts[0]
}

func isStdlib(importPath string) bool {
	first, _, _ := strings.Cut(importPath, "/")
	return !strings.Contains(first, ".")
}

// isModuleRoot informa se importPath é a API pública de um módulo, ex.: internal/events.
func isModuleRoot(importPath string) bool {
	rest, ok := strings.CutPrefix(importPath, modulePath+"/internal/")
	return ok && !strings.Contains(rest, "/") && rest != "platform" && rest != "archtest"
}

func listPackages(t *testing.T) []pkg {
	t.Helper()
	out, err := exec.Command("go", "list", "-json", modulePath+"/...").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	var pkgs []pkg
	dec := json.NewDecoder(strings.NewReader(string(out)))
	for dec.More() {
		var p pkg
		if err := dec.Decode(&p); err != nil {
			t.Fatalf("decode go list output: %v", err)
		}
		pkgs = append(pkgs, p)
	}
	return pkgs
}

func TestLayerDependencies(t *testing.T) {
	checked := 0
	for _, p := range listPackages(t) {
		name, moduleRoot := layer(p.ImportPath)
		for _, imp := range p.Imports {
			var allowed bool
			switch name {
			case "domain":
				// O domínio só depende da biblioteca padrão.
				allowed = isStdlib(imp) || strings.HasPrefix(imp, moduleRoot+"/internal/domain")
			case "app":
				// Casos de uso: domínio do próprio módulo, a Tx opaca de platform/db
				// e a API pública de outros módulos. Nunca pgx, postgres ou http.
				allowed = isStdlib(imp) ||
					strings.HasPrefix(imp, moduleRoot+"/internal/domain") ||
					imp == platformDB ||
					(isModuleRoot(imp) && imp != moduleRoot)
			case "http":
				allowed = !strings.HasPrefix(imp, "github.com/jackc/pgx") &&
					!strings.HasPrefix(imp, moduleRoot+"/internal/postgres")
			default:
				allowed = true
			}
			if !allowed {
				t.Errorf("%s (%s) must not import %s", p.ImportPath, name, imp)
			}
		}
		if name == "domain" || name == "app" {
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no domain or app packages found; is the layer detection broken?")
	}
}

// TestNoPgxTxOutsideAdapters garante que domain e app não extraem o pgx.Tx da
// transação opaca: só os adaptadores postgres podem chamar db.PgxTx.
func TestNoPgxTxOutsideAdapters(t *testing.T) {
	for _, p := range listPackages(t) {
		name, _ := layer(p.ImportPath)
		if name != "domain" && name != "app" {
			continue
		}
		for _, f := range p.GoFiles {
			path := filepath.Join(p.Dir, f)
			if pos, found := findCall(t, path, platformDB, "PgxTx"); found {
				t.Errorf("%s: %s must not call db.PgxTx; only postgres adapters may", pos, name)
			}
		}
	}
}

// findCall procura no arquivo uma referência a fn do pacote importPath,
// respeitando o nome usado no import.
func findCall(t *testing.T, path, importPath, fn string) (string, bool) {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	local := ""
	for _, imp := range file.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p == importPath {
			local = filepath.Base(importPath)
			if imp.Name != nil {
				local = imp.Name.Name
			}
		}
	}
	if local == "" {
		return "", false
	}
	var pos string
	ast.Inspect(file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return pos == ""
		}
		if id, ok := sel.X.(*ast.Ident); ok && id.Name == local && sel.Sel.Name == fn {
			pos = fset.Position(sel.Pos()).String()
		}
		return pos == ""
	})
	return pos, pos != ""
}
