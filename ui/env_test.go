package ui

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/github"
)

var errRefused = errors.New("refused in a test")

// testEnv is an env that fails the test on every use, outside Ghostty: a
// test sets up, in its model's env, the parts it expects prs to reach for.
// prs's own files, Claude Code's transcripts and folder checks are the
// real ones, in the temporary folders newTestModel sets up.
func testEnv(t *testing.T) env {
	t.Helper()
	refuse := func(what string) {
		t.Helper()
		t.Errorf("unexpected %s in a test; set it up in the model's env", what)
	}
	return env{
		openPRs: func([]string, github.Options) ([]github.PR, []github.RepoError) {
			refuse("fetch of open PRs")
			return nil, nil
		},
		closedPRs: func([]string, time.Time) ([]github.PR, []github.RepoError) {
			refuse("fetch of closed PRs")
			return nil, nil
		},
		suggest: func() ([]string, error) {
			refuse("fetch of suggested repos")
			return nil, errRefused
		},
		running: func() (map[string]claude.Live, error) {
			refuse("question about running sessions")
			return nil, errRefused
		},
		checkout: func(dir string) (string, string) {
			refuse("git lookup of " + dir)
			return "", ""
		},
		stop: func(pid int) error {
			refuse(fmt.Sprintf("signal to process %d", pid))
			return errRefused
		},
		exited: func(pid int) bool {
			refuse(fmt.Sprintf("check on process %d", pid))
			return true
		},
		exitWait: time.Second,
		copy: func(string) error {
			refuse("clipboard write")
			return errRefused
		},
		browse: func(url string) error {
			refuse("browser opening " + url)
			return errRefused
		},
		transcripts:  claude.NewIndex(),
		exists:       dirExists,
		loadSessions: config.LoadSessions,
		saveSessions: config.SaveSessions,
		loadTodos:    config.LoadTodos,
		saveTodos:    config.SaveTodos,
		saveConfig:   func(c config.Config) error { return c.Save() },
		usage: func() (config.Usage, bool) {
			u, ok, _ := config.LoadUsage()
			return u, ok
		},
	}
}

// stubClipboard gives m a clipboard whose writes fail with err when it is
// non-nil. The returned func reports the last text written.
func stubClipboard(m *model, err error) func() string {
	var last string
	m.env.copy = func(s string) error {
		if err != nil {
			return err
		}
		last = s
		return nil
	}
	return func() string { return last }
}

// stubStopping gives m what d uses to stop a session: running is what
// Claude Code reports, and the returned slice records the PIDs signalled,
// which count as exited from then on.
func stubStopping(m *model, running map[string]claude.Live) *[]int {
	var stopped []int
	m.env.running = func() (map[string]claude.Live, error) { return running, nil }
	m.env.stop = func(pid int) error { stopped = append(stopped, pid); return nil }
	m.env.exited = func(pid int) bool { return slices.Contains(stopped, pid) }
	return &stopped
}
