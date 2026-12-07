package ui

import (
	"errors"
	"testing"
	"time"

	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/github"
)

var errRefused = errors.New("refused in a test")

// testEnv is an env that fails the test on every use: a test sets up, in
// its model's env, the parts it expects prs to reach for. prs's own files
// are the real ones, in the temporary folder newTestModel sets up.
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
		copy: func(string) error {
			refuse("clipboard write")
			return errRefused
		},
		browse: func(url string) error {
			refuse("browser opening " + url)
			return errRefused
		},
		loadTodos:  config.LoadTodos,
		saveTodos:  config.SaveTodos,
		saveConfig: func(c config.Config) error { return c.Save() },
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

// stubBrowser gives m a browser that opens nothing. The returned func
// reports the last URL it was asked to open.
func stubBrowser(m *model) func() string {
	var last string
	m.env.browse = func(url string) error {
		last = url
		return nil
	}
	return func() string { return last }
}
