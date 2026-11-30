package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/ghostty"
)

func TestDInGhosttyClosesTheTabOnceClaudeHasExited(t *testing.T) {
	m, s := withStarted(t)
	g := useGhostty(&m)
	g.closes = ghostty.ClosedTab
	m, _ = send(m, sessionsMsg{running: map[string]claude.Live{s.ID: {PID: 4242, TTY: "/dev/ttys040"}}})
	stopped := stubStopping(&m, map[string]claude.Live{s.ID: {PID: 4242, TTY: "/dev/ttys040"}})
	m, _ = send(m, key("down"), key("down"), key("down"), key("d"))
	if !strings.Contains(m.View(), `remove "new session", stop its claude session and close its tab?`) {
		t.Fatalf("the question should say the tab closes too:\n%s", m.View())
	}
	m, cmd := send(m, key("y"))
	m, _ = send(m, cmd())
	if len(*stopped) != 1 || g.calls() != 1 || !slices.Equal(g.closed, []string{"/dev/ttys040"}) {
		t.Fatalf("Claude should be stopped, then its terminal closed: stopped=%v ghostty=%+v", *stopped, g)
	}
	if !strings.Contains(m.View(), `removed "new session", stopped its claude session and closed its tab`) {
		t.Fatalf("the footer should say so:\n%s", m.View())
	}
}

func TestDLeavesTheTabWhileClaudeHasNotExited(t *testing.T) {
	m, s := withStarted(t)
	g := useGhostty(&m)
	g.closes = ghostty.ClosedTab
	m, _ = send(m, sessionsMsg{running: map[string]claude.Live{s.ID: {PID: 4242, TTY: "/dev/ttys040"}}})
	stubStopping(&m, map[string]claude.Live{s.ID: {PID: 4242, TTY: "/dev/ttys040"}})
	m.env.exited = func(int) bool { return false }
	m.env.exitWait = 100 * time.Millisecond
	m, _ = send(m, key("down"), key("down"), key("down"), key("d"))
	m, cmd := send(m, key("y"))
	m, _ = send(m, cmd())
	if g.calls() != 0 {
		t.Fatalf("a terminal Claude still runs in should be left alone, so Ghostty never asks about it: %+v", g)
	}
	if !strings.Contains(m.View(), "has not exited yet, so its tab stays open") {
		t.Fatalf("the footer should say why the tab stayed:\n%s", m.View())
	}
}

func TestDRemovesAStartedSessionAfterAsking(t *testing.T) {
	m, _ := withStarted(t)
	stopped := stubStopping(&m, map[string]claude.Live{})
	m, _ = send(m, key("down"), key("down"), key("down"))
	if v := ansi.Strip(m.View()); !strings.Contains(v, "s open") || !strings.Contains(v, "d remove") || strings.Contains(v, "enter copy") {
		t.Errorf("a session's row should show its own keys:\n%s", v)
	}
	m, _ = send(m, key("d"))
	if m.mode != modeConfirmRemove || !strings.Contains(m.View(), `remove "new session"?`) {
		t.Fatalf("d should ask first:\n%s", m.View())
	}
	m, cmd := send(m, key("y"))
	m, _ = send(m, cmd())
	if len(m.sessions.started) != 0 || hasSessionRow(m.View(), "new session", sessionMark) {
		t.Fatalf("y should take the session off the list:\n%s", ansi.Strip(m.View()))
	}
	if saved, _ := config.LoadSessions(); len(saved) != 0 {
		t.Fatalf("and out of sessions.json: %+v", saved)
	}
	if len(*stopped) != 0 || !strings.Contains(m.View(), `removed "new session"`) {
		t.Fatalf("a session that is not running has nothing to stop: stopped=%v\n%s", *stopped, m.View())
	}
}

func TestDStopsARunningSessionItRemoves(t *testing.T) {
	m, s := withStarted(t)
	m, _ = send(m, sessionsMsg{running: map[string]claude.Live{s.ID: {PID: 4242, TTY: "/dev/ttys040"}}})
	// By the time y is pressed the session runs as another process.
	stopped := stubStopping(&m, map[string]claude.Live{s.ID: {PID: 4343, TTY: "/dev/ttys040"}})
	m, _ = send(m, key("down"), key("down"), key("down"), key("d"))
	if !strings.Contains(m.View(), `remove "new session" and stop its claude session?`) {
		t.Fatalf("the question should say it stops the session:\n%s", m.View())
	}
	m, cmd := send(m, key("y"))
	m, _ = send(m, cmd())
	if len(*stopped) != 1 || (*stopped)[0] != 4343 {
		t.Fatalf("the session's current process should be stopped, got %v", *stopped)
	}
	if !strings.Contains(m.View(), `removed "new session" and stopped its claude session`) {
		t.Fatalf("the footer should say so:\n%s", m.View())
	}
}

func TestAnyOtherKeyKeepsTheSession(t *testing.T) {
	m, _ := withStarted(t)
	stopped := stubStopping(&m, map[string]claude.Live{})
	m, _ = send(m, key("down"), key("down"), key("down"), key("d"))
	m, cmd := send(m, key("n"))
	if cmd != nil || m.mode != modeList || len(m.sessions.started) != 1 || len(*stopped) != 0 {
		t.Fatalf("any key but y should keep the session: mode=%v started=%d", m.mode, len(m.sessions.started))
	}
}

func TestDOnAPRDoesNothing(t *testing.T) {
	m, _ := withStarted(t)
	m, _ = send(m, key("end"), key("d"))
	if m.mode != modeList || len(m.sessions.started) != 1 || !strings.Contains(m.View(), "d removes sessions started with n") {
		t.Fatalf("d on a PR should only explain itself:\n%s", m.View())
	}
}
