package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// Keep the UAC path out of the web UI, watcher, player and automatic start.
// Check direct call sites in both platform implementations without running
// privileged OS operations in the tests.
func TestMicElevationBoundary(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			origin := fn.Name.Name
			ast.Inspect(fn, func(n ast.Node) bool {
				if s, ok := n.(*ast.BasicLit); ok && strings.EqualFold(s.Value, "\"runas\"") {
					if origin != "adminMicProcess" {
						t.Errorf("unexpected elevation in %s", origin)
					}
					counts["runas"]++
				}
				if c, ok := n.(*ast.CallExpr); ok {
					id, ok := c.Fun.(*ast.Ident)
					if !ok {
						return true
					}
					switch id.Name {
					case "adminMicProcess":
						if origin != "setupMicEffect" {
							t.Errorf("unclear elevation caller %s", origin)
						}
					case "setupMicEffect":
						if origin != "installation" || name != "setup_windows.go" || len(c.Args) != 1 {
							t.Fatalf("unexpected elevation from %s", origin)
						}
						v, ok := c.Args[0].(*ast.BasicLit)
						if !ok || v.Value != "\"install\"" && v.Value != "\"remove\"" {
							t.Fatal("non-literal administrative operation")
						}
						counts[v.Value]++
					}
				}
				return true
			})
		}
	}
	if counts["runas"] != 1 || counts["\"install\""] != 2 || counts["\"remove\""] != 1 {
		t.Fatal(counts)
	}
}

func TestPlayerCannotConfigure(t *testing.T) {
	s, _ := enabledFixture(t)
	previous := startQuad
	defer func() { startQuad = previous }()
	startQuad = func(*Studio, *quadRun, string) error { panic("setup action through audio API") }
	for _, cmd := range []string{"install", "remove", "repair", "configure", "start install"} {
		if s.setQuad(cmd) == nil || s.quad.Load() != nil {
			t.Fatal(cmd)
		}
	}
}
