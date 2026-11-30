package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadReturnsDefaultsWhenConfigDoesNotExist(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("USER", "hef")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}

	if cfg.BranchPrefix != "hef/" {
		t.Fatalf("BranchPrefix = %q, want %q", cfg.BranchPrefix, "hef/")
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	configHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configHome)

	want := Config{
		BranchPrefix: "rhefner/",
		ProviderUsernames: map[string]string{
			"github": "rhefner",
		},
		MainLayouts: map[string]MainLayoutChoice{
			"git@github.com:rhefner/example.git": MainLayoutDedicated,
		},
	}

	if err := Save(want); err != nil {
		t.Fatalf("Save returned error: %v", err)
	}

	got, err := Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}

	if got.BranchPrefix != want.BranchPrefix {
		t.Fatalf("BranchPrefix = %q, want %q", got.BranchPrefix, want.BranchPrefix)
	}
	if got.ProviderUsernames["github"] != "rhefner" {
		t.Fatalf("ProviderUsernames[github] = %q, want rhefner", got.ProviderUsernames["github"])
	}
	if got.MainLayouts["git@github.com:rhefner/example.git"] != MainLayoutDedicated {
		t.Fatalf("MainLayouts not preserved: %#v", got.MainLayouts)
	}

	if _, err := os.Stat(filepath.Join(configHome, "workon", "config.json")); err != nil {
		t.Fatalf("config file was not written: %v", err)
	}
}

func TestLoadDefaultsCurrentDefaultBase(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("USER", "hef")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if cfg.DefaultBase != DefaultBaseCurrent {
		t.Fatalf("DefaultBase = %q, want %q", cfg.DefaultBase, DefaultBaseCurrent)
	}
}

func TestNormalizeCoercesUnknownDefaultBaseToCurrent(t *testing.T) {
	configHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configHome)

	if err := Save(Config{BranchPrefix: "hef/", DefaultBase: DefaultBaseChoice("bogus")}); err != nil {
		t.Fatalf("Save returned error: %v", err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if cfg.DefaultBase != DefaultBaseCurrent {
		t.Fatalf("DefaultBase = %q, want %q", cfg.DefaultBase, DefaultBaseCurrent)
	}
}

func TestSuggestBranchPrefixes(t *testing.T) {
	t.Setenv("USER", "hef")
	cfg := Config{
		ProviderUsernames: map[string]string{
			"github": "rhefner",
			"git":    "platform",
		},
	}

	got := SuggestBranchPrefixes(cfg)
	want := []string{"hef/", "platform/", "rhefner/"}
	if len(got) != len(want) {
		t.Fatalf("len(suggestions) = %d, want %d: %#v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("suggestions[%d] = %q, want %q; all=%#v", i, got[i], want[i], got)
		}
	}
}
