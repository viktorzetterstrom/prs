package ui

import (
	"slices"
	"sync"
	"time"

	"github.com/atotto/clipboard"
	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/github"
)

// This file is --demo, which runs the list on canned data to preview it.
// It is an env like any other, so the demo goes through the same code as
// the real thing: GitHub answers with demo data, the todos are kept in
// memory, and nothing is saved. Copying and opening a PR's page still
// work.

// demoEnv is the env --demo runs with.
func demoEnv() env {
	todos := &demoTodoFile{todos: demoTodos(time.Now())}
	return env{
		openPRs:    github.DemoPRs,
		closedPRs:  github.DemoClosedSince,
		suggest:    github.DemoSuggestRepos,
		copy:       clipboard.WriteAll,
		browse:     browse,
		loadTodos:  todos.load,
		saveTodos:  todos.save,
		saveConfig: func(config.Config) error { return nil },
		demo:       true,
	}
}

// demoTodoFile keeps the demo's todos in memory, in place of todos.json,
// so they can be added, ticked off and removed without a file. prs reads
// the todos from a command and writes them from Update, so it is locked.
type demoTodoFile struct {
	mu    sync.Mutex
	todos []config.Todo
}

func (f *demoTodoFile) load() ([]config.Todo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.todos), nil
}

func (f *demoTodoFile) save(todos []config.Todo) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.todos = slices.Clone(todos)
	return nil
}

// demoTodos is one todo in each state: noted days ago, noted today, in no
// repo, done today, and done earlier in the week, which only the history
// tab lists.
func demoTodos(now time.Time) []config.Todo {
	day := 24 * time.Hour
	return []config.Todo{
		{ID: "demo0001", Repo: github.DemoRepos[0], Text: "raise the webhook retry limit once #156 merges", Added: now.Add(-3 * day)},
		{ID: "demo0002", Repo: github.DemoRepos[1], Text: "answer the question on the config schema", Added: now.Add(-2 * time.Hour)},
		{ID: "demo0005", Text: "reply to the team about the on-call rota", Added: now.Add(-day)},
		{ID: "demo0003", Repo: github.DemoRepos[0], Text: "rotate the staging api key", Added: now.Add(-day), Done: now.Add(-time.Hour)},
		{ID: "demo0004", Repo: github.DemoRepos[1], Text: "write up the retry design", Added: now.Add(-5 * day), Done: now.Add(-2 * day)},
	}
}
