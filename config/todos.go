package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Todo is something to do, in a repo or in none, noted in prs with t or
// `prs todo add`. It is listed until it is done, or until it is started as
// a Claude session, which takes its place.
type Todo struct {
	// ID tells todos apart, so prs and `prs todo add` can both change the
	// file without mixing them up.
	ID string `json:"id"`
	// Repo is the OWNER/REPO the todo is in, where a Claude session for it
	// starts, or "" for none.
	Repo string `json:"repo,omitempty"`
	Text string `json:"text"`
	// Added is when it was noted, and Done when it was ticked off, or the
	// zero time while it is still to do.
	Added time.Time `json:"added"`
	Done  time.Time `json:"done,omitzero"`
}

// NewTodo is a todo with text in repo, or in none when it is "", noted at
// now, with an ID of its own.
func NewTodo(repo, text string, now time.Time) (Todo, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Todo{}, err
	}
	return Todo{ID: hex.EncodeToString(b[:]), Repo: repo, Text: text, Added: now}, nil
}

// TodosPath is todos.json, next to the config file.
func TodosPath() (string, error) {
	path, err := Path()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(path), "todos.json"), nil
}

// LoadTodos reads the todos. A missing file means none.
func LoadTodos() ([]Todo, error) {
	path, err := TodosPath()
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
	var todos []Todo
	if err := json.Unmarshal(data, &todos); err != nil {
		return nil, err
	}
	return todos, nil
}

// SaveTodos writes the todos, replacing the file.
func SaveTodos(todos []Todo) error {
	path, err := TodosPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if todos == nil {
		todos = []Todo{}
	}
	data, err := json.MarshalIndent(todos, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}
