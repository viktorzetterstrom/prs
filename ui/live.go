package ui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/github"
)

// This file is which Claude Code sessions run right now. More than one
// feature follows them: the session marks and tab colours. They share one
// poll of `claude agents`, which runs while any of them wants it (see
// wantsLive), and each hears when the answer comes in (see setRunning).

// liveSessions is which sessions run, by ID, as last asked at, and whether
// a question is in flight.
type liveSessions struct {
	running map[string]claude.Live
	at      time.Time
	polling bool
}

// livePoll is how often prs asks which sessions run while a feature
// follows them, so a busy mark stops soon after Claude does. The full
// refresh asks too, with the Claude sessions feature on, but only every
// refreshInterval.
const livePoll = 5 * time.Second

// runningMsg carries which sessions are running, polled between refreshes.
type runningMsg struct {
	running map[string]claude.Live
}

// fetchRunning asks which sessions are running. Like fetchSessions, it
// takes a failure for none.
func (m model) fetchRunning() tea.Cmd {
	runningNow := m.env.running
	return func() tea.Msg {
		if github.DemoMode {
			return runningMsg{running: demoSessions().running}
		}
		running, _ := runningNow()
		return runningMsg{running: running}
	}
}

// pollLive reports whether it is time to ask which sessions run: a feature
// follows them, the last answer is livePoll old, and no question is in
// flight.
func (m model) pollLive() bool {
	return m.wantsLive() && !m.live.polling && time.Since(m.live.at) >= livePoll
}

// pollIfDue asks which sessions run when pollLive says it is time, and
// returns the question, or nil.
func (m *model) pollIfDue() tea.Cmd {
	if !m.pollLive() {
		return nil
	}
	m.live.polling = true
	return m.fetchRunning()
}

// setRunning takes in which sessions run, and tells the features that
// follow them.
func (m *model) setRunning(running map[string]claude.Live) tea.Cmd {
	m.live.running, m.live.at = running, time.Now()
	return m.liveChanged()
}

// updateLive handles the poll's answer.
func (m *model) updateLive(msg tea.Msg) (tea.Cmd, bool) {
	r, ok := msg.(runningMsg)
	if !ok {
		return nil, false
	}
	m.live.polling = false
	return m.setRunning(r.running), true
}
