package ui

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"time"

	"github.com/atotto/clipboard"
	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/ghostty"
	"github.com/viktorzetterstrom/prs/github"
)

// env is everything the list reaches outside prs for: GitHub, Claude Code,
// Ghostty, git, other processes, prs's own files, the clipboard and the
// browser. Run hands the model the real one, or with --demo the demo's
// (see demo.go). Tests start from one that fails the test on any use they
// did not set up, so a test never reaches the real world by accident.
//
// The commands the model returns run later, on other goroutines, so a
// command takes what it needs from env when it is made, not when it runs.
type env struct {
	// openPRs and closedPRs fetch the PRs of the open and history tabs, and
	// suggest the repos the config screen suggests.
	openPRs   func(repos []string, opts github.Options) ([]github.PR, []github.RepoError)
	closedPRs func(repos []string, since time.Time) ([]github.PR, []github.RepoError)
	suggest   func() ([]string, error)
	// running is the Claude Code sessions running right now, by ID, and
	// transcripts reads their transcripts.
	running     func() (map[string]claude.Live, error)
	transcripts transcripts
	// checkout is the root and OWNER/REPO of the git checkout dir is in, or
	// "" for both when it is in none.
	checkout func(dir string) (root, repo string)
	// exists says whether a folder is there.
	exists func(dir string) bool
	// ghostty drives Ghostty. It is nil when prs does not run in Ghostty.
	ghostty terminal
	// stop sends a process SIGTERM, which ends Claude like closing its
	// terminal would, and exited says whether a process has ended. exitWait
	// is how long a stopped Claude gets to exit before its terminal is
	// closed.
	stop     func(pid int) error
	exited   func(pid int) bool
	exitWait time.Duration
	// copy puts text on the clipboard, and browse opens a URL.
	copy   func(text string) error
	browse func(url string) error
	// prs's own files: the sessions started with n, the todos, the config,
	// and the usage the status line saved.
	loadSessions func() ([]config.Session, error)
	saveSessions func([]config.Session) error
	loadTodos    func() ([]config.Todo, error)
	saveTodos    func([]config.Todo) error
	saveConfig   func(config.Config) error
	usage        func() (config.Usage, bool)
	// demo says this is the demo's env, which saves nothing, so the config
	// screen can say so.
	demo bool
}

// transcripts is what prs reads from Claude Code's session transcripts;
// *claude.Index is the real one.
type transcripts interface {
	Links() map[claude.PRKey][]claude.Session
	Find(ids []string) map[string]claude.Session
	Dirs() []string
}

// terminal is the Ghostty app, which prs drives by tty; ghostty.App is the
// real one.
type terminal interface {
	Focus(tty string) (bool, error)
	Close(tty string) (ghostty.Closed, error)
	NewTab(dir, command string) error
}

// realEnv is the env prs runs with.
func realEnv() env {
	e := env{
		openPRs:      github.GetPRs,
		closedPRs:    github.GetClosedSince,
		suggest:      github.SuggestRepos,
		running:      claude.Running,
		transcripts:  claude.NewIndex(),
		checkout:     github.Checkout,
		exists:       dirExists,
		stop:         func(pid int) error { return syscall.Kill(pid, syscall.SIGTERM) },
		exited:       func(pid int) bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) },
		exitWait:     5 * time.Second,
		copy:         clipboard.WriteAll,
		browse:       browse,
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
	if ghostty.Running() {
		e.ghostty = ghostty.App{}
	}
	return e
}

// dirExists says whether dir is there.
func dirExists(dir string) bool {
	_, err := os.Stat(dir)
	return err == nil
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
