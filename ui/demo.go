package ui

import (
	"slices"
	"sync"
	"time"

	"github.com/atotto/clipboard"
	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/ghostty"
	"github.com/viktorzetterstrom/prs/github"
)

// This file is --demo, which runs the list on canned data to preview it.
// It is an env like any other, so the demo goes through the same code as
// the real thing: GitHub, Claude Code and git answer with demo data, and
// nothing is saved, stopped or opened in a terminal. Copying and opening a
// PR's page still work.

// demoEnv is the env --demo runs with.
func demoEnv() env {
	todos := &demoTodoFile{todos: demoTodos(time.Now())}
	return env{
		openPRs:   github.DemoPRs,
		closedPRs: github.DemoClosedSince,
		suggest:   github.DemoSuggestRepos,
		running: func() (map[string]claude.Live, error) {
			return demoRunning(), nil
		},
		transcripts: demoTranscripts{},
		checkout:    demoCheckout,
		exists:      func(string) bool { return true },
		ghostty:     demoGhostty{},
		stop:        func(int) error { return nil },
		exited:      func(int) bool { return true },
		exitWait:    time.Second,
		copy:        clipboard.WriteAll,
		browse:      browse,
		loadSessions: func() ([]config.Session, error) {
			return nil, nil
		},
		saveSessions: func([]config.Session) error { return nil },
		loadTodos:    todos.load,
		saveTodos:    todos.save,
		saveConfig:   func(config.Config) error { return nil },
		usage: func() (config.Usage, bool) {
			return demoUsage(time.Now()), true
		},
		demo: true,
	}
}

// The demo's sessions, one in every state, and where the demo repos are
// checked out.
var (
	demoWorking = claude.Session{ID: "00000000-0000-4000-8000-000000000156", Dir: "/demo/platform"}
	demoWaiting = claude.Session{ID: "00000000-0000-4000-8000-000000000141", Dir: "/demo/config"}
	demoSaved   = claude.Session{ID: "00000000-0000-4000-8000-000000000142", Dir: "/demo/platform"}
	demoAsking  = claude.Session{ID: "00000000-0000-4000-8000-000000000140", Dir: "/demo/platform"}
	demoDirs    = map[string]string{"/demo/platform": github.DemoRepos[0], "/demo/config": github.DemoRepos[1]}
)

// demoRunning is the demo sessions that run: busy, waiting for the next
// message, and asking for something.
func demoRunning() map[string]claude.Live {
	return map[string]claude.Live{
		demoWorking.ID: {PID: 1, TTY: "/dev/ttys001", Busy: true},
		demoWaiting.ID: {PID: 2, TTY: "/dev/ttys002"},
		demoAsking.ID:  {PID: 3, TTY: "/dev/ttys003", Waiting: true},
	}
}

// demoTranscripts links the demo PRs to the demo sessions, as Claude
// Code's transcripts would.
type demoTranscripts struct{}

func (demoTranscripts) Links() map[claude.PRKey][]claude.Session {
	now := time.Now()
	at := func(s claude.Session) []claude.Session {
		s.Updated = now
		return []claude.Session{s}
	}
	return map[claude.PRKey][]claude.Session{
		claude.Key(github.DemoRepos[0], 156): at(demoWorking),
		claude.Key(github.DemoRepos[1], 141): at(demoWaiting),
		claude.Key(github.DemoRepos[0], 142): at(demoSaved),
		claude.Key(github.DemoRepos[0], 140): at(demoAsking),
	}
}

func (demoTranscripts) Find([]string) map[string]claude.Session { return nil }

func (demoTranscripts) Dirs() []string { return []string{"/demo/platform", "/demo/config"} }

// demoCheckout finds the demo repos in their made-up folders.
func demoCheckout(dir string) (string, string) {
	if repo, ok := demoDirs[dir]; ok {
		return dir, repo
	}
	return "", ""
}

// demoGhostty is a Ghostty that does what it is asked without doing
// anything.
type demoGhostty struct{}

func (demoGhostty) Focus(string) (bool, error)           { return true, nil }
func (demoGhostty) Close(string) (ghostty.Closed, error) { return ghostty.ClosedTab, nil }
func (demoGhostty) NewTab(string, string) error          { return nil }

// demoUsage is a session well under way and a week close to its limit.
func demoUsage(now time.Time) config.Usage {
	return config.Usage{
		Updated: now,
		Session: &config.UsageWindow{Used: 32, Resets: now.Add(2*time.Hour + 20*time.Minute)},
		Week:    &config.UsageWindow{Used: 81, Resets: now.Add(3 * 24 * time.Hour)},
	}
}

// demoTodoFile keeps the demo's todos in memory, in place of todos.json,
// so they can be added, ticked off and started without a file. prs reads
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
