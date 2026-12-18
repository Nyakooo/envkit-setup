package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	envkit "github.com/Nyakooo/envkit-setup"
)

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

func TestStarshipFunkyConfigLifecycleAndInstallerParity(t *testing.T) {
	if !strings.Contains(envkit.Installer, starshipFunkyConfig) {
		t.Fatal("install-ubuntu.sh starship.toml diverges from tui starshipFunkyConfig")
	}

	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", "")
	cfg := filepath.Join(home, ".config", "starship.toml")

	if got := starshipConfigStatus(home); got != "主题配置可更新" {
		t.Fatalf("expected missing starship.toml to need update, got %q", got)
	}
	if err := ensureStarshipConfig(home); err != nil {
		t.Fatalf("ensureStarshipConfig failed: %v", err)
	}
	got, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatalf("read starship.toml: %v", err)
	}
	if string(got) != starshipFunkyConfig {
		t.Fatalf("unexpected starship.toml content")
	}
	if got := starshipConfigStatus(home); got != "" {
		t.Fatalf("expected synced starship.toml not to need update, got %q", got)
	}

	// Managed config with outdated content should update without creating .bak.
	if err := os.WriteFile(cfg, []byte("# Managed by EnvKit (old)\nadd_newline = true\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := starshipConfigStatus(home); got != "主题配置可更新" {
		t.Fatalf("expected outdated managed starship.toml to need update, got %q", got)
	}
	if err := ensureStarshipConfig(home); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(cfg)
	if string(got) != starshipFunkyConfig {
		t.Fatal("managed starship.toml was not updated")
	}
	if _, err := os.Stat(cfg + ".bak"); !os.IsNotExist(err) {
		t.Fatal("managed update should not create .bak")
	}

	// Custom user config should advertise overwrite and rotate a single .bak.
	custom1 := "# My personal starship config\nadd_newline = true\n"
	if err := os.WriteFile(cfg, []byte(custom1), 0644); err != nil {
		t.Fatal(err)
	}
	if got := starshipConfigStatus(home); got != starshipOverwriteStatus {
		t.Fatalf("expected custom starship.toml overwrite status, got %q", got)
	}
	if err := ensureStarshipConfig(home); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(cfg)
	if string(got) != starshipFunkyConfig {
		t.Fatalf("starship.toml was not updated to funky: %q", string(got))
	}
	bak, err := os.ReadFile(cfg + ".bak")
	if err != nil || string(bak) != custom1 {
		t.Fatalf("expected .bak to equal custom1, got %q (%v)", string(bak), err)
	}

	custom2 := "# Second custom starship config\nadd_newline = false\n"
	if err := os.WriteFile(cfg, []byte(custom2), 0644); err != nil {
		t.Fatal(err)
	}
	if err := ensureStarshipConfig(home); err != nil {
		t.Fatal(err)
	}
	bak, err = os.ReadFile(cfg + ".bak")
	if err != nil || string(bak) != custom2 {
		t.Fatalf("expected .bak to rotate to custom2, got %q (%v)", string(bak), err)
	}
}
