package ui

import (
	"os/exec"
	"runtime"
	"time"

	"github.com/atotto/clipboard"
	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/github"
)

// env is everything the list reaches outside prs for: GitHub, prs's own
// files, the clipboard and the browser. Run hands the model the real one,
// or with --demo the demo's (see demo.go). Tests start from one that fails
// the test on any use they did not set up, so a test never reaches the
// real world by accident.
//
// The commands the model returns run later, on other goroutines, so a
// command takes what it needs from env when it is made, not when it runs.
type env struct {
	// openPRs and closedPRs fetch the PRs of the open and history tabs, and
	// suggest the repos the config screen suggests.
	openPRs   func(repos []string, opts github.Options) ([]github.PR, []github.RepoError)
	closedPRs func(repos []string, since time.Time) ([]github.PR, []github.RepoError)
	suggest   func() ([]string, error)
	// copy puts text on the clipboard, and browse opens a URL.
	copy   func(text string) error
	browse func(url string) error
	// prs's own files: the todos and the config.
	loadTodos  func() ([]config.Todo, error)
	saveTodos  func([]config.Todo) error
	saveConfig func(config.Config) error
	// demo says this is the demo's env, which saves nothing, so the config
	// screen can say so.
	demo bool
}

// realEnv is the env prs runs with.
func realEnv() env {
	return env{
		openPRs:    github.GetPRs,
		closedPRs:  github.GetClosedSince,
		suggest:    github.SuggestRepos,
		copy:       clipboard.WriteAll,
		browse:     browse,
		loadTodos:  config.LoadTodos,
		saveTodos:  config.SaveTodos,
		saveConfig: func(c config.Config) error { return c.Save() },
	}
}

// browse opens url in the default browser.
func browse(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Start()
}
