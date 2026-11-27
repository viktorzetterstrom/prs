package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Session is a Claude Code session started from prs with n. The list shows
// it in its repo until it has a PR or is removed.
type Session struct {
	ID   string `json:"id"`
	Repo string `json:"repo"`
	// Name is what it was named when started, or "".
	Name string `json:"name,omitempty"`
	// Dir is the checkout it was started in.
	Dir     string    `json:"dir"`
	Started time.Time `json:"started"`
}

// SessionsPath is sessions.json, next to the config file.
func SessionsPath() (string, error) {
	path, err := Path()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(path), "sessions.json"), nil
}

// LoadSessions reads the sessions started from prs. A missing file means
// none.
func LoadSessions() ([]Session, error) {
	path, err := SessionsPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var sessions []Session
	if err := json.Unmarshal(data, &sessions); err != nil {
		return nil, err
	}
	return sessions, nil
}

// SaveSessions writes the sessions started from prs, replacing the file.
func SaveSessions(sessions []Session) error {
	path, err := SessionsPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if sessions == nil {
		sessions = []Session{}
	}
	data, err := json.MarshalIndent(sessions, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}
