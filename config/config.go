// Package config persists the list of repositories prs tracks.
//
// The file lives at $XDG_CONFIG_HOME/prs/config.json, defaulting to
// ~/.config/prs/config.json (the same convention gh itself uses, on every
// platform). A missing file is not an error: it means "no repos configured",
// and the UI falls back to the repo of the current directory.
package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type Config struct {
	Repos []string `json:"repos"`
	// Experimental holds opt-in features that may change or go away. It is
	// left out of the file until one is turned on.
	Experimental Experimental `json:"experimental,omitzero"`
}

// Experimental is the set of features behind the config screen's
// experimental section, all off by default.
type Experimental struct {
	// Stacks asks GitHub which stack each open PR belongs to, and shows
	// the layers of a stack together with each one's position.
	Stacks bool `json:"stacks,omitempty"`
	// ClaudeSessions marks PRs that have a Claude Code session, and lets s
	// open that session.
	ClaudeSessions bool `json:"claudeSessions,omitempty"`
	// TabColours starts the title of each Claude Code session's Ghostty tab
	// with its repo's colour.
	TabColours bool `json:"tabColours,omitempty"`
	// RepoColours is the colour each tracked repo was given for TabColours,
	// by lower-cased OWNER/REPO, such as "green". Its maps are never changed
	// in place, only replaced, so a copy of the struct is a copy of them.
	RepoColours map[string]string `json:"repoColours,omitempty"`
}

func Path() (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "prs", "config.json"), nil
}

// Load reads the config file. The bool reports whether the file existed; a
// missing file yields an empty Config, false and a nil error so callers can
// detect a first run without special-casing the error.
func Load() (Config, bool, error) {
	path, err := Path()
	if err != nil {
		return Config{}, false, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, false, nil
	}
	if err != nil {
		return Config{}, false, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, true, err
	}
	return cfg, true, nil
}

func (c Config) Save() error {
	path, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// Remove deletes the config file. A missing file is not an error.
func Remove() error {
	path, err := Path()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
