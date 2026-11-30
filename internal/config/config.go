package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type MainLayoutChoice string

const (
	MainLayoutCurrent   MainLayoutChoice = "current"
	MainLayoutDedicated MainLayoutChoice = "dedicated"
)

type DefaultBaseChoice string

const (
	DefaultBaseCurrent DefaultBaseChoice = "current"
	DefaultBaseMain    DefaultBaseChoice = "main"
)

type Config struct {
	BranchPrefix      string                      `json:"branchPrefix"`
	DefaultBase       DefaultBaseChoice           `json:"defaultBase,omitempty"`
	ProviderUsernames map[string]string           `json:"providerUsernames,omitempty"`
	MainLayouts       map[string]MainLayoutChoice `json:"mainLayouts,omitempty"`
}

func Load() (Config, error) {
	path, err := path()
	if err != nil {
		return Config{}, err
	}

	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return defaults(), nil
	}
	if err != nil {
		return Config{}, err
	}

	cfg := defaults()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, err
	}
	cfg.normalize()
	return cfg, nil
}

func Save(cfg Config) error {
	cfg.normalize()
	path, err := path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}

func SuggestBranchPrefixes(cfg Config) []string {
	seen := map[string]bool{}
	var suggestions []string
	add := func(value string) {
		value = normalizePrefix(value)
		if value == "" || seen[value] {
			return
		}
		seen[value] = true
		suggestions = append(suggestions, value)
	}

	add(os.Getenv("USER"))

	keys := make([]string, 0, len(cfg.ProviderUsernames))
	for key := range cfg.ProviderUsernames {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		add(cfg.ProviderUsernames[key])
	}

	return suggestions
}

func defaults() Config {
	cfg := Config{
		BranchPrefix:      normalizePrefix(os.Getenv("USER")),
		DefaultBase:       DefaultBaseCurrent,
		ProviderUsernames: map[string]string{},
		MainLayouts:       map[string]MainLayoutChoice{},
	}
	return cfg
}

func (cfg *Config) normalize() {
	cfg.BranchPrefix = normalizePrefix(cfg.BranchPrefix)
	if cfg.DefaultBase != DefaultBaseMain {
		cfg.DefaultBase = DefaultBaseCurrent
	}
	if cfg.ProviderUsernames == nil {
		cfg.ProviderUsernames = map[string]string{}
	}
	if cfg.MainLayouts == nil {
		cfg.MainLayouts = map[string]MainLayoutChoice{}
	}
}

func normalizePrefix(value string) string {
	value = strings.Trim(value, "/")
	if value == "" {
		return ""
	}
	return value + "/"
}

func path() (string, error) {
	configHome := os.Getenv("XDG_CONFIG_HOME")
	if configHome == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		configHome = filepath.Join(home, ".config")
	}
	return filepath.Join(configHome, "workon", "config.json"), nil
}
