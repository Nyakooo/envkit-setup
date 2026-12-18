package main

import "testing"

func TestCatalogIncludesMinimalZshAndStarship(t *testing.T) {
	byName := map[string]entry{}
	for _, e := range catalog {
		byName[e.name] = e
	}

	starship, ok := byName["Starship"]
	if !ok {
		t.Fatal("missing Starship entry in catalog")
	}
	wantFile := "starship-" + archName + "-unknown-linux-musl.tar.gz"
	if starship.repo != "starship/starship" || starship.file != wantFile ||
		starship.binary != "starship" || starship.member != "starship" ||
		starship.versionArg != "--version" {
		t.Fatalf("unexpected Starship entry: %+v", starship)
	}

	for name, wantPkg := range map[string]string{
		"Zsh Autosuggestions":     "zsh-autosuggestions",
		"Zsh Syntax Highlighting": "zsh-syntax-highlighting",
	} {
		e, ok := byName[name]
		if !ok {
			t.Fatalf("missing %s entry in catalog", name)
		}
		if e.pkg != wantPkg {
			t.Fatalf("unexpected %s pkg: got %q, want %q", name, e.pkg, wantPkg)
		}
	}
}
