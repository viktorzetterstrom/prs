package ui

import (
	"fmt"
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/ghostty"
)

// This file is d, which removes a session started with n from the list,
// after asking, and stops it if it runs, closing its terminal in Ghostty
// once Claude has exited.

// confirmRemove is what d does on a session started with n: it asks before
// removing it, saying whether that also stops it.
func (m model) confirmRemove() (tea.Model, tea.Cmd) {
	row, ok := m.selectedRow()
	if !ok || row.session == nil {
		m.notice = "d removes sessions started with n"
		return m, nil
	}
	m.sessions.removing = *row.session
	m.mode = modeConfirmRemove
	return m, nil
}

// removeQuestion is what the footer asks while confirmRemove waits.
func (m model) removeQuestion() string {
	q := fmt.Sprintf("remove %q", m.sessionTitle(m.sessions.removing))
	if _, running := m.live.running[m.sessions.removing.ID]; running {
		if m.env.ghostty != nil {
			return q + ", stop its claude session and close its tab?"
		}
		q += " and stop its claude session"
	}
	return q + "?"
}

// updateConfirmRemove handles the answer: y removes the session, anything
// else keeps it.
func (m model) updateConfirmRemove(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.mode = modeList
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "y":
		s, title := m.sessions.removing, m.sessionTitle(m.sessions.removing)
		m.sessions.started = slices.DeleteFunc(m.sessions.started, func(o config.Session) bool { return o.ID == s.ID })
		m.saveSessions()
		m.syncList()
		return m, stopSession(m.env, s.ID, title)
	}
	return m, nil
}

// sessionRemovedMsg reports a removal: whether the session was running and
// was stopped, and what of its Ghostty terminal was closed. lingering says
// Claude had not exited in time, so its terminal was left open.
type sessionRemovedMsg struct {
	title     string
	stopped   bool
	closed    ghostty.Closed
	lingering bool
	err       error
}

// stopSession stops session id if it runs, and in Ghostty closes the
// terminal it ran in. It asks Claude Code afresh which process that is,
// rather than trusting what the last refresh saw, so it never signals a
// process that has since become something else.
func stopSession(e env, id, title string) tea.Cmd {
	return func() tea.Msg {
		running, err := e.running()
		if err != nil {
			return sessionRemovedMsg{title: title}
		}
		l, ok := running[id]
		if !ok {
			return sessionRemovedMsg{title: title}
		}
		if err := e.stop(l.PID); err != nil {
			return sessionRemovedMsg{title: title, err: fmt.Errorf("removed %q but could not stop it: %w", title, err)}
		}
		msg := sessionRemovedMsg{title: title, stopped: true}
		if e.ghostty != nil {
			msg.closed, msg.lingering, msg.err = closeTerminal(e, l, title)
		}
		return msg
	}
}

// closeTerminal closes the Ghostty terminal of session l once Claude has
// exited, when only the shell that ran it is left, so Ghostty has no
// running program to ask about. It waits up to e.exitWait, and says what it
// closed, as sessionRemovedMsg does, and whether Claude was still running
// when it gave up waiting.
func closeTerminal(e env, l claude.Live, title string) (closed ghostty.Closed, lingering bool, err error) {
	deadline := time.Now().Add(e.exitWait)
	for !e.exited(l.PID) {
		if time.Now().After(deadline) {
			return ghostty.ClosedNothing, true, nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	closed, err = e.ghostty.Close(l.TTY)
	if err != nil {
		return ghostty.ClosedNothing, false, fmt.Errorf("removed %q and stopped it, but could not close its tab: %w", title, err)
	}
	return closed, false, nil
}
