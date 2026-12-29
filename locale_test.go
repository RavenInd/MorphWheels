package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestCatalogCoverage(t *testing.T) {
	for _, file := range []string{"/index.html", "/app.js", "/integration.js", "/bindings.js"} {
		src, err := ui.ReadFile("web" + file)
		if err != nil {
			t.Fatal(err)
		}
		for _, token := range uiLiteral.FindAllString(string(src), -1) {
			en := catalog()[token]
			if en == "" || strings.ContainsAny(en, "<>'\"\n\r\\`$") {
				t.Fatalf("unsafe or missing English label %q in %s", token, file)
			}
		}
		if !strings.Contains(string(englishAssets()[file]), "Cancel") && file == "/app.js" {
			t.Fatal("missing English UI")
		}

	}
}
func TestLanguageOutsidePacks(t *testing.T) {
	l, e := defaults()
	if e != nil {
		t.Fatal(e)
	}
	l.Packs[0].Name = "Пауза"
	l.Options.Language = "en"
	a, e := compile(l)
	if e != nil {
		t.Fatal(e)
	}
	if a.lib.Packs[0].Name != "Пауза" || !reflect.DeepEqual(l.Packs, a.lib.Packs) {
		t.Fatal("pack translated")
	}
	l.Options.Language = "invalid"
	if _, e = compile(l); e == nil {
		t.Fatal("unknown language accepted")
	}
}
