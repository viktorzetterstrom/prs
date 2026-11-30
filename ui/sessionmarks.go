package ui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/github"
)

// This file is the Claude sessions feature's marks: the ✻ after a PR's
// status label, or on a session's own row, whose colour says how its
// session is doing, and which pulses while Claude is busy.

// sessionTag is what a PR's row shows about its Claude session, after the
// status label: one mark, whose colour says how the session is doing. The
// zero value shows nothing.
type sessionTag struct {
	text  string
	style lipgloss.Style
}

// The mark's colours. A session asking for something gets GitHub's
// attention yellow, as the queued label does: something you are waited on
// for.
var (
	sessionSavedStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	sessionIdleStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	sessionAskingStyle  = lipgloss.NewStyle().Foreground(ghAttention).Bold(true)
	sessionWorkingStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("173")).Bold(true)
)

// sessionMark is the mark a PR with a session gets: the asterisk Claude
// Code itself shows.
const sessionMark = "✻"

// sessionFrames is the mark while Claude is busy: Claude Code's own
// spinner, which swells from · to ✽ and back. It starts on sessionMark, so
// the mark only starts to move. Every frame is one cell wide, so the column
// stays put.
var sessionFrames = []string{"✻", "✽", "✻", "✶", "✳", "✢", "·", "✢", "✳", "✶"}

// frameInterval is how long each frame shows, as in Claude Code.
const frameInterval = 120 * time.Millisecond

// busyTag is the mark of a session Claude is busy in, on the frame the
// animation is at.
func (m model) busyTag() sessionTag {
	return sessionTag{sessionFrames[m.sessions.frame%len(sessionFrames)], sessionWorkingStyle}
}

// sessionTag is the mark of the PR's session, if it has one.
func (m model) sessionTag(pr github.PR) sessionTag {
	s, ok := m.sessionFor(pr)
	if !ok {
		return sessionTag{}
	}
	return m.liveTag(s.live, s.running)
}

// liveTag is a session's mark: orange and animated while Claude is busy in
// it, yellow while it has stopped to ask for something, white while it
// waits for the next message, and dim when it is not running but can be
// resumed.
func (m model) liveTag(l claude.Live, running bool) sessionTag {
	switch {
	case running && l.Busy:
		return m.busyTag()
	case running && l.Waiting:
		return sessionTag{sessionMark, sessionAskingStyle}
	case running:
		return sessionTag{sessionMark, sessionIdleStyle}
	}
	return sessionTag{sessionMark, sessionSavedStyle}
}

// startedTag is the mark of a session started with n, coloured like a PR's.
func (m model) startedTag(s config.Session) sessionTag {
	l, running := m.live.running[s.ID]
	return m.liveTag(l, running)
}

// renderSessionRow draws a session started with n like a PR's row ends: its
// title, cut like a PR's to end before the label column, and its mark in the
// column the PRs have theirs in.
func renderSessionRow(title string, tag sessionTag, selected bool, layout rowLayout) string {
	title = fitTitle(title, layout.labelCol-labelGap, layout)
	return selectable(labelAndTag(title, ansi.StringWidth(title), statusLabel{}, false, tag, layout), selected)
}

// shownLive reports whether the list on screen shows a running session, and
// whether Claude is busy in any it shows.
func (m model) shownLive() (running, busy bool) {
	if !m.experimental.ClaudeSessions || m.mode == modeConfig || m.mode == modeAddRepo {
		return false, false
	}
	v := m.cur()
	for _, pr := range v.ordered {
		if s, ok := m.sessionFor(pr); ok && s.running {
			running, busy = true, busy || s.live.Busy
		}
	}
	for _, row := range v.rows {
		if l, ok := m.live.running[sessionRowID(row)]; ok {
			running, busy = true, busy || l.Busy
		}
	}
	return running, busy
}

// sessionRowID is the ID of the session a row of one started with n is
// for, and "" on any other row.
func sessionRowID(row listRow) string {
	if row.session == nil {
		return ""
	}
	return row.session.ID
}

// frameMsg moves the busy marks on a frame.
type frameMsg struct{}

func nextFrame() tea.Cmd {
	return tea.Tick(frameInterval, func(time.Time) tea.Msg { return frameMsg{} })
}

// animate starts the busy marks moving if the list shows one and they are
// not moving already. The frames stop by themselves once none is shown.
func (m *model) animate() tea.Cmd {
	if _, busy := m.shownLive(); m.sessions.animating || !busy {
		return nil
	}
	m.sessions.animating = true
	return nextFrame()
}

// nextFrameOrStop moves the busy marks on a frame, or stops them, back on
// sessionMark, when the list shows no busy session any more.
func (m *model) nextFrameOrStop() tea.Cmd {
	if _, busy := m.shownLive(); !busy {
		m.sessions.animating, m.sessions.frame = false, 0
		return nil
	}
	m.sessions.frame = (m.sessions.frame + 1) % len(sessionFrames)
	return nextFrame()
}
