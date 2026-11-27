package ui

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/github"
)

// This file is the experimental "claude sessions" feature: PRs that have a
// Claude Code session get a mark, and s opens that session. See package
// claude for where the sessions come from.

// sessionsMsg carries what fetchSessions found: the sessions linked to each
// PR, and which sessions are running.
type sessionsMsg struct {
	links   map[claude.PRKey][]claude.Session
	running map[string]claude.Live
}

// refreshSessionsMsg asks for the sessions to be read again, a moment after
// one was opened, so its marker catches up without waiting for the next
// refresh.
type refreshSessionsMsg struct{}

// sessionOpenedMsg reports how opening a session went.
type sessionOpenedMsg struct {
	notice string
	err    error
}

// fetchSessions reads the PR links and asks which sessions are running.
// Whatever fails stays empty: the markers are a convenience, not worth an
// error on screen.
func fetchSessions(ix *claude.Index) tea.Cmd {
	return func() tea.Msg {
		if github.DemoMode {
			return demoSessions()
		}
		running, _ := claude.Running()
		return sessionsMsg{links: ix.Links(), running: running}
	}
}

// prSession is the session prs offers for a PR: a running one if there is
// one, so s goes to it instead of opening a second copy, and otherwise the
// most recently updated.
type prSession struct {
	claude.Session
	live    claude.Live
	running bool
}

func (m model) sessionFor(pr github.PR) (prSession, bool) {
	if !m.experimental.ClaudeSessions {
		return prSession{}, false
	}
	sessions := m.links[claude.Key(pr.Repo, pr.Number)]
	if len(sessions) == 0 {
		return prSession{}, false
	}
	for _, s := range sessions {
		if l, ok := m.running[s.ID]; ok {
			return prSession{Session: s, live: l, running: true}, true
		}
	}
	return prSession{Session: sessions[0]}, true
}

// sessionTag is what a PR's row shows about its Claude session, after the
// status label: one mark, whose colour says how the session is doing. The
// zero value shows nothing.
type sessionTag struct {
	text  string
	style lipgloss.Style
}

var (
	sessionSavedStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	sessionWaitingStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	sessionWorkingStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("173")).Bold(true)
)

// sessionMark is the mark a PR with a session gets: the asterisk Claude
// Code itself shows.
const sessionMark = "✻"

// sessionTag is sessionMark in orange while the PR's session runs and
// Claude is busy, in white while it runs and waits for input, and dim for a
// session that is not running but can be resumed.
func (m model) sessionTag(pr github.PR) sessionTag {
	s, ok := m.sessionFor(pr)
	switch {
	case !ok:
		return sessionTag{}
	case s.running && s.live.Busy:
		return sessionTag{sessionMark, sessionWorkingStyle}
	case s.running:
		return sessionTag{sessionMark, sessionWaitingStyle}
	}
	return sessionTag{sessionMark, sessionSavedStyle}
}

// inGhostty reports whether prs runs in Ghostty, where s opens a session in
// a tab of its own. Tests replace it.
var inGhostty = func() bool { return os.Getenv("TERM_PROGRAM") == "ghostty" }

// runAppleScript runs script with osascript and returns what it returned.
// Tests replace it.
var runAppleScript = func(script string) (string, error) {
	out, err := exec.Command("osascript", "-e", script).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

var sessionID = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)

// openSession is what s does on a PR with a session. In Ghostty it goes to
// the tab the session runs in, or opens a new tab that resumes it.
// Elsewhere it resumes the session in this terminal, and the list comes
// back when Claude exits; a session already running in another terminal is
// left alone there.
func (m model) openSession() (tea.Model, tea.Cmd) {
	pr, ok := m.selectedPR()
	if !ok {
		m.notice = "claude sessions open from a pr's row"
		return m, nil
	}
	s, ok := m.sessionFor(pr)
	switch {
	case !ok:
		m.notice = fmt.Sprintf("no claude session for #%d", pr.Number)
		return m, nil
	case github.DemoMode:
		m.notice = fmt.Sprintf("demo mode: s would open #%d's claude session", pr.Number)
		return m, nil
	case !sessionID.MatchString(s.ID):
		m.actionErr = fmt.Errorf("unexpected claude session id %q", s.ID)
		return m, nil
	case inGhostty():
		return m, openInGhostty(s, pr.Number)
	case s.running:
		m.notice = fmt.Sprintf("#%d's claude session is already open in %s", pr.Number, s.live.TTY)
		return m, nil
	}
	if _, err := os.Stat(s.Dir); err != nil {
		m.actionErr = fmt.Errorf("the session's folder is gone: %s", s.Dir)
		return m, nil
	}
	cmd := exec.Command("claude", "--resume", s.ID)
	cmd.Dir = s.Dir
	return m, tea.ExecProcess(cmd, func(err error) tea.Msg {
		if err != nil {
			err = fmt.Errorf("claude: %w", err)
		}
		return sessionOpenedMsg{err: err}
	})
}

// openInGhostty switches to the Ghostty tab a running session is in, found
// by its terminal, or opens a new tab in the session's folder that resumes
// it.
func openInGhostty(s prSession, number int) tea.Cmd {
	return func() tea.Msg {
		if s.running {
			res, err := runAppleScript(focusScript(s.live.TTY))
			switch {
			case err != nil:
				return sessionOpenedMsg{err: fmt.Errorf("could not switch to the session's tab: %w", err)}
			case res != "focused":
				return sessionOpenedMsg{notice: fmt.Sprintf("#%d's claude session is open in %s, outside ghostty", number, s.live.TTY)}
			}
			return sessionOpenedMsg{}
		}
		if _, err := os.Stat(s.Dir); err != nil {
			return sessionOpenedMsg{err: fmt.Errorf("the session's folder is gone: %s", s.Dir)}
		}
		if _, err := runAppleScript(newTabScript(s.Dir, s.ID)); err != nil {
			return sessionOpenedMsg{err: fmt.Errorf("could not open a ghostty tab: %w", err)}
		}
		return sessionOpenedMsg{}
	}
}

// appleString quotes s as an AppleScript string literal.
func appleString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// focusScript brings the Ghostty terminal on tty to the front. It returns
// "focused", or "missing" when no Ghostty terminal is on that tty.
func focusScript(tty string) string {
	return `tell application "Ghostty"
	repeat with w in windows
		repeat with t in tabs of w
			repeat with s in terminals of t
				if tty of s is ` + appleString(tty) + ` then
					focus s
					activate
					return "focused"
				end if
			end repeat
		end repeat
	end repeat
end tell
return "missing"`
}

// newTabScript opens a Ghostty tab in dir, in the front window or a new one
// if there is none, and types the command that resumes session id into its
// shell, so the shell is left behind when Claude exits.
func newTabScript(dir, id string) string {
	cfg := `{initial working directory:` + appleString(dir) +
		`, initial input:` + appleString("claude --resume "+id) + ` & linefeed}`
	return `tell application "Ghostty"
	if (count of windows) > 0 then
		new tab in front window with configuration ` + cfg + `
	else
		new window with configuration ` + cfg + `
	end if
	activate
end tell`
}

// afterOpening refreshes the sessions a moment after one was opened: Claude
// needs a second to register as running.
func afterOpening() tea.Cmd {
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return refreshSessionsMsg{} })
}

// demoSessions gives the demo PRs a session each in every state.
func demoSessions() sessionsMsg {
	working := claude.Session{ID: "00000000-0000-4000-8000-000000000156", Dir: "/tmp", Updated: time.Now()}
	waiting := claude.Session{ID: "00000000-0000-4000-8000-000000000141", Dir: "/tmp", Updated: time.Now()}
	saved := claude.Session{ID: "00000000-0000-4000-8000-000000000142", Dir: "/tmp", Updated: time.Now()}
	return sessionsMsg{
		links: map[claude.PRKey][]claude.Session{
			claude.Key(github.DemoRepos[0], 156): {working},
			claude.Key(github.DemoRepos[1], 141): {waiting},
			claude.Key(github.DemoRepos[0], 142): {saved},
		},
		running: map[string]claude.Live{
			working.ID: {PID: 1, TTY: "/dev/ttys001", Busy: true},
			waiting.ID: {PID: 2, TTY: "/dev/ttys002"},
		},
	}
}
