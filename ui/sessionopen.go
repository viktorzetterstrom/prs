package ui

import (
	"fmt"
	"os/exec"
	"regexp"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/github"
)

// This file is s, which opens the Claude session of the PR, stack or
// session row under the cursor: in Ghostty its tab, or a new one that
// resumes it, and elsewhere in this terminal.

// sessionOpenedMsg reports how opening a session went.
type sessionOpenedMsg struct {
	notice string
	err    error
}

var sessionID = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)

// openSession is what s does: it opens the session of the PR, or the
// session row, under the cursor.
func (m model) openSession() (tea.Model, tea.Cmd) {
	row, ok := m.selectedRow()
	if ok && row.session != nil {
		s := prSession{Session: claude.Session{ID: row.session.ID, Dir: row.session.Dir}}
		if l, ok := m.live.running[row.session.ID]; ok {
			s.live, s.running = l, true
		}
		return m.open(s, fmt.Sprintf("%q", m.sessionTitle(*row.session)))
	}
	pr, ok := m.selectedWork()
	if !ok {
		m.notice = "claude sessions open from a pr's, a stack's or a session's row"
		return m, nil
	}
	s, ok := m.sessionFor(pr)
	if !ok {
		m.notice = fmt.Sprintf("no claude session for %s", m.workName(pr))
		return m, nil
	}
	return m.open(s, m.workName(pr)+"'s claude session")
}

// selectedWork is the PR under the cursor, or on a stack's header its
// bottom layer, which stands for the stack.
func (m model) selectedWork() (github.PR, bool) {
	if row, ok := m.selectedRow(); ok && row.stack != nil {
		return row.stack[0], true
	}
	return m.selectedPR()
}

// workName is what notices call pr's work: the PR, or its stack.
func (m model) workName(pr github.PR) string {
	if pr.Stack != nil {
		return fmt.Sprintf("#%d's stack", m.stackOf(pr)[0].Number)
	}
	return fmt.Sprintf("#%d", pr.Number)
}

// open opens session s, which notices call what. In Ghostty it goes to the
// tab the session runs in, or opens a new tab that resumes it. Elsewhere it
// resumes the session in this terminal, and the list comes back when Claude
// exits; a session already running in another terminal is left alone there.
func (m model) open(s prSession, what string) (tea.Model, tea.Cmd) {
	switch {
	case !sessionID.MatchString(s.ID):
		m.actionErr = fmt.Errorf("unexpected claude session id %q", s.ID)
		return m, nil
	case m.env.ghostty != nil:
		return m, openInGhostty(m.env.ghostty, m.env.exists, s, what)
	case s.running:
		m.notice = fmt.Sprintf("%s is already open in %s", what, s.live.TTY)
		return m, nil
	}
	if !m.env.exists(s.Dir) {
		m.actionErr = fmt.Errorf("the session's folder is gone: %s", s.Dir)
		return m, nil
	}
	return m, runHere(s.Dir, "--resume", s.ID)
}

// openInGhostty switches to the Ghostty tab a running session is in, found
// by its terminal, or opens a new tab in the session's folder that resumes
// it. Notices call the session what.
func openInGhostty(g terminal, exists func(string) bool, s prSession, what string) tea.Cmd {
	return func() tea.Msg {
		if s.running {
			found, err := g.Focus(s.live.TTY)
			switch {
			case err != nil:
				return sessionOpenedMsg{err: fmt.Errorf("could not switch to the session's tab: %w", err)}
			case !found:
				return sessionOpenedMsg{notice: fmt.Sprintf("%s is open in %s, outside ghostty", what, s.live.TTY)}
			}
			return sessionOpenedMsg{}
		}
		if !exists(s.Dir) {
			return sessionOpenedMsg{err: fmt.Errorf("the session's folder is gone: %s", s.Dir)}
		}
		return openTab(g, s.Dir, "claude --resume "+s.ID)
	}
}

// openTab opens a Ghostty tab in dir that runs command, and reports how it
// went.
func openTab(g terminal, dir, command string) tea.Msg {
	if err := g.NewTab(dir, command); err != nil {
		return sessionOpenedMsg{err: fmt.Errorf("could not open a ghostty tab: %w", err)}
	}
	return sessionOpenedMsg{}
}

// runHere hands this terminal to claude, run with args in dir, and gives it
// back to the list when Claude exits.
func runHere(dir string, args ...string) tea.Cmd {
	cmd := exec.Command("claude", args...)
	cmd.Dir = dir
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		if err != nil {
			err = fmt.Errorf("claude: %w", err)
		}
		return sessionOpenedMsg{err: err}
	})
}
