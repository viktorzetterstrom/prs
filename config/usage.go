package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Usage is the Claude subscription usage that Claude Code last reported to
// its status line, which `prs statusline` keeps so the list can show it.
// The limits are the account's, so whichever session reported last speaks
// for all of them.
type Usage struct {
	// Updated is when a status line last reported it.
	Updated time.Time `json:"updated"`
	// Session is the 5-hour window and Week the 7-day one. Either is nil
	// when Claude Code did not report it, as it stops doing once a window
	// has reset until the next reply.
	Session *UsageWindow `json:"session,omitempty"`
	Week    *UsageWindow `json:"week,omitempty"`
}

// UsageWindow is how much of one limit is used.
type UsageWindow struct {
	// Used is the percentage of the limit used, from 0 to 100.
	Used float64 `json:"used"`
	// Resets is when the window starts over.
	Resets time.Time `json:"resets"`
}

// UsagePath is usage.json, next to the config file.
func UsagePath() (string, error) {
	path, err := Path()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(path), "usage.json"), nil
}

// LoadUsage reads the usage last saved. ok is false when there is none,
// which is the case until Claude Code runs `prs statusline`.
func LoadUsage() (u Usage, ok bool, err error) {
	path, err := UsagePath()
	if err != nil {
		return Usage{}, false, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Usage{}, false, nil
	}
	if err != nil {
		return Usage{}, false, err
	}
	if err := json.Unmarshal(data, &u); err != nil {
		return Usage{}, false, err
	}
	return u, true, nil
}

// SaveUsage writes u. Every running Claude session reports to its status
// line, so the file is written whole under another name and moved into
// place, and a reader never sees half of one.
func SaveUsage(u Usage) error {
	path, err := UsagePath()
	if err != nil {
		return err
	}
	data, err := json.Marshal(u)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".usage-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
