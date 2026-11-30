package ui

import (
	"errors"
	"math/rand/v2"
	"os/exec"
	"runtime"
	"syscall"
	"time"

	"github.com/atotto/clipboard"
	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/ghostty"
	"github.com/viktorzetterstrom/prs/github"
)

// env is everything the list reaches outside prs for: GitHub, Claude Code,
// Ghostty, git, other processes, the clipboard and the browser. Run hands
// the model the real one. Tests start from one that fails the test on any
// use they did not set up, so a test never reaches the real world by
// accident.
//
// The commands the model returns run later, on other goroutines, so a
// command takes what it needs from env when it is made, not when it runs.
type env struct {
	// openPRs and closedPRs fetch the PRs of the open and history tabs, and
	// suggest the repos the config screen suggests.
	openPRs   func(repos []string, opts github.Options) ([]github.PR, []github.RepoError)
	closedPRs func(repos []string, since time.Time) ([]github.PR, []github.RepoError)
	suggest   func() ([]string, error)
	// running is the Claude Code sessions running right now, by ID.
	running func() (map[string]claude.Live, error)
	// checkout is the root and OWNER/REPO of the git checkout dir is in, or
	// "" for both when it is in none.
	checkout func(dir string) (root, repo string)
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
	// pick picks one of n choices at random.
	pick func(n int) int
}

// terminal is the Ghostty app, which prs drives by tty; ghostty.App is the
// real one.
type terminal interface {
	Focus(tty string) (bool, error)
	Close(tty string) (ghostty.Closed, error)
	NewTab(dir, command string) error
	SetTitles(titles map[string]string, ours []string) error
}

// realEnv is the env prs runs with.
func realEnv() env {
	e := env{
		openPRs:   github.GetPRs,
		closedPRs: github.GetClosedSince,
		suggest:   github.SuggestRepos,
		running:   claude.Running,
		checkout:  github.Checkout,
		stop:      func(pid int) error { return syscall.Kill(pid, syscall.SIGTERM) },
		exited:    func(pid int) bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) },
		exitWait:  5 * time.Second,
		copy:      clipboard.WriteAll,
		browse:    browse,
		pick:      rand.IntN,
	}
	if ghostty.Running() {
		e.ghostty = ghostty.App{}
	}
	return e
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
