package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/viktorzetterstrom/prs/claude"
)

func TestSWithoutASessionSaysSo(t *testing.T) {
	m := sessionModel(t)
	g := useGhostty(&m)
	m, _ = send(m, key("end"), key("s"))
	if !strings.Contains(m.View(), "no claude session for #4") || g.calls() != 0 {
		t.Fatalf("s on a PR without a session should only say so:\n%s", m.View())
	}
	m, _ = send(m, key("up"))
	if strings.Contains(m.View(), "no claude session") {
		t.Fatal("the next key should clear the notice")
	}
}

func TestSInGhosttySwitchesToARunningSessionsTab(t *testing.T) {
	m := sessionModel(t)
	g := useGhostty(&m)
	g.found = true
	m, cmd := send(m, key("s"))
	if cmd == nil {
		t.Fatal("s should run a command")
	}
	msg := cmd()
	if g.calls() != 1 || !slices.Equal(g.focused, []string{"/dev/ttys010"}) {
		t.Fatalf("s should focus the terminal on the session's tty: %+v", g)
	}
	m, _ = send(m, msg)
	if m.actionErr != nil || m.notice != "" {
		t.Fatalf("a found tab needs no message: notice=%q err=%v", m.notice, m.actionErr)
	}
}

func TestSInGhosttyNoticesASessionOutsideGhostty(t *testing.T) {
	m := sessionModel(t)
	useGhostty(&m)
	m, cmd := send(m, key("down"), key("s"))
	m, _ = send(m, cmd())
	if !strings.Contains(m.notice, "#2's claude session is open in /dev/ttys020, outside ghostty") {
		t.Fatalf("notice = %q", m.notice)
	}
}

func TestSInGhosttyOpensATabForASavedSession(t *testing.T) {
	m := sessionModel(t)
	g := useGhostty(&m)
	m, cmd := send(m, key("down"), key("down"), key("s"))
	cmd()
	dir := m.sessions.links[claude.Key("a/one", 3)][0].Dir
	if want := []string{dir + ": claude --resume " + savedID}; g.calls() != 1 || !slices.Equal(g.tabs, want) {
		t.Fatalf("s should open a tab that resumes the session in its folder: got %v, want %v", g.tabs, want)
	}
}

func TestSOutsideGhosttyLeavesARunningSessionAlone(t *testing.T) {
	m := sessionModel(t)
	m, cmd := send(m, key("s"))
	if cmd != nil || !strings.Contains(m.notice, "#1's claude session is already open in /dev/ttys010") {
		t.Fatalf("a session running elsewhere must not be opened twice: notice=%q cmd=%v", m.notice, cmd != nil)
	}
}

func TestSOutsideGhosttyResumesASavedSessionHere(t *testing.T) {
	m := sessionModel(t)
	m, cmd := send(m, key("down"), key("down"), key("s"))
	if cmd == nil || m.notice != "" || m.actionErr != nil {
		t.Fatalf("s should hand the terminal to claude: cmd=%v notice=%q err=%v", cmd != nil, m.notice, m.actionErr)
	}
}

func TestSOnAStartedSessionRowOpensIt(t *testing.T) {
	m, s := withStarted(t)
	g := useGhostty(&m)
	g.found = true
	// Rows: 0 heading one, 1 #1, 2 heading two, 3 the session, 4 #2.
	m, _ = send(m, key("down"), key("down"), key("down"))
	if row, _ := m.selectedRow(); row.session == nil {
		t.Fatal("the fourth row should be the session")
	}
	if _, ok := m.selectedSlack(); ok {
		t.Error("enter should copy nothing for a session")
	}
	_, cmd := send(m, key("s"))
	cmd()
	if !slices.Equal(g.tabs, []string{s.Dir + ": claude --resume " + s.ID}) {
		t.Fatalf("s should resume the session in its folder: %v", g.tabs)
	}

	m, _ = send(m, sessionsMsg{running: map[string]claude.Live{s.ID: {PID: 1, TTY: "/dev/ttys030"}}})
	_, cmd = send(m, key("s"))
	cmd()
	if g.calls() != 2 || !slices.Equal(g.focused, []string{"/dev/ttys030"}) {
		t.Fatalf("s on a running session should go to its tab: %+v", g)
	}
}
