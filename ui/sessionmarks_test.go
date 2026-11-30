package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/github"
)

func TestSessionMarksShowEachSessionsState(t *testing.T) {
	m := sessionModel(t)
	v := m.View()
	for _, title := range []string{"Busy one", "Idle one", "Saved one"} {
		if l := lineWith(t, v, title); !strings.HasSuffix(l, "  "+sessionMark) {
			t.Errorf("%s: line %q should end in the session mark", title, l)
		}
	}
	if l := lineWith(t, v, "No session"); strings.Contains(l, sessionMark) {
		t.Errorf("a PR without a session should have no mark: %q", l)
	}
	// The marks sit in one column, after the widest label.
	col := func(title string) int {
		l := lineWith(t, v, title)
		return ansi.StringWidth(l[:strings.LastIndex(l, sessionMark)])
	}
	if col("Busy one") != col("Idle one") || col("Idle one") != col("Saved one") {
		t.Errorf("session marks should line up:\n%s", ansi.Strip(v))
	}
	// The colour tells the states apart.
	styles := map[int]sessionTag{}
	for _, pr := range m.cur().ordered {
		styles[pr.Number] = m.sessionTag(pr)
	}
	if styles[1].style.GetForeground() != sessionWorkingStyle.GetForeground() ||
		styles[2].style.GetForeground() != sessionIdleStyle.GetForeground() ||
		styles[3].style.GetForeground() != sessionSavedStyle.GetForeground() {
		t.Errorf("each state should have its own colour: %+v", styles)
	}
	if !strings.Contains(v, "s claude") {
		t.Error("the footer should list s while the feature is on")
	}

	m.experimental.ClaudeSessions = false
	if v := ansi.Strip(m.View()); strings.Contains(v, sessionMark) || strings.Contains(v, "claude") {
		t.Errorf("with the feature off there should be no marks or keys for it:\n%s", v)
	}
}

func TestBusyMarkAnimatesUntilClaudeIsDone(t *testing.T) {
	m := sessionModel(t)
	if !m.sessions.animating {
		t.Fatal("a busy session in the list should start the animation")
	}
	m, cmd := send(m, frameMsg{})
	if cmd == nil {
		t.Fatal("the frames should keep ticking while Claude is busy")
	}
	if got := markOf(t, m, "Busy one"); got != sessionFrames[1] {
		t.Errorf("the busy mark should be on the next frame, %q, not %q", sessionFrames[1], got)
	}
	if markOf(t, m, "Idle one") != sessionMark || markOf(t, m, "Saved one") != sessionMark {
		t.Error("only the busy mark should move")
	}
	if got, want := strings.Replace(ansi.Strip(m.View()), sessionFrames[1], sessionMark, 1), ansi.Strip(sessionModel(t).View()); got != want {
		t.Errorf("a frame should change the mark and nothing else:\n%s\nwant:\n%s", got, want)
	}

	// Claude finishes: the next frame stops the animation, back on the mark.
	m, _ = send(m, runningMsg{running: map[string]claude.Live{busyID: {PID: 10, TTY: "/dev/ttys010"}}})
	m, cmd = send(m, frameMsg{})
	if cmd != nil || m.sessions.animating {
		t.Error("the frames should stop once no session is busy")
	}
	if got := markOf(t, m, "Busy one"); got != sessionMark {
		t.Errorf("a session waiting for input should show %q, not %q", sessionMark, got)
	}

	// And it starts again when Claude does.
	m, cmd = send(m, runningMsg{running: map[string]claude.Live{busyID: {PID: 10, TTY: "/dev/ttys010", Busy: true}}})
	if cmd == nil || !m.sessions.animating {
		t.Error("a session turning busy should start the animation again")
	}
}

func TestBusyMarkAnimatesWhenItsPRLandsAfterItsSession(t *testing.T) {
	m := newTestModel(t, []string{"a/one"}, "")
	m.experimental.ClaudeSessions = true
	m, _ = send(m, sessionsMsg{
		links:   map[claude.PRKey][]claude.Session{claude.Key("a/one", 1): {{ID: busyID}}},
		running: map[string]claude.Live{busyID: {PID: 10, TTY: "/dev/ttys010", Busy: true}},
	})
	if m.sessions.animating {
		t.Fatal("nothing busy is shown before the PR is")
	}
	m, cmd := send(m, refreshMsg{prs: []github.PR{{Number: 1, Title: "Busy one", Repo: "a/one", State: "OPEN"}}})
	if cmd == nil || !m.sessions.animating {
		t.Error("the PR's arrival should start its busy mark moving")
	}
}

func TestSessionAskingForSomethingHasItsOwnMark(t *testing.T) {
	m := sessionModel(t)
	// Claude stops at a permission prompt in #1's session.
	m, _ = send(m, runningMsg{running: map[string]claude.Live{
		busyID: {PID: 10, TTY: "/dev/ttys010", Waiting: true},
		idleID: {PID: 20, TTY: "/dev/ttys020"},
	}})
	asking, idle := m.sessionTag(m.cur().ordered[0]), m.sessionTag(m.cur().ordered[1])
	if asking.style.GetForeground() != sessionAskingStyle.GetForeground() || idle.style.GetForeground() != sessionIdleStyle.GetForeground() {
		t.Errorf("a session asking for something and one that is done should look different: %+v, %+v", asking, idle)
	}
	m, cmd := send(m, frameMsg{})
	if cmd != nil || markOf(t, m, "Busy one") != sessionMark {
		t.Error("a session asking for something should not pulse: Claude is not working")
	}
	m.live.at = time.Now().Add(-livePoll)
	if !m.pollLive() {
		t.Error("it is still running, so it should still be polled")
	}
}

func TestBusyMarkOfAStartedSessionAnimates(t *testing.T) {
	m, s := withStarted(t)
	m, _ = send(m, sessionsMsg{running: map[string]claude.Live{s.ID: {PID: 1, TTY: "/dev/ttys030", Busy: true}}})
	m, _ = send(m, frameMsg{})
	if v := ansi.Strip(m.View()); !hasSessionRow(v, "new session", sessionFrames[1]) {
		t.Errorf("a busy started session's mark should move too:\n%s", v)
	}
}

func TestRunningIsPolledWhileASessionRuns(t *testing.T) {
	m := sessionModel(t)
	if m.pollLive() {
		t.Error("sessions were just read; no need to ask again yet")
	}
	m.live.at = time.Now().Add(-livePoll)
	if !m.pollLive() {
		t.Fatal("with a running session in the list, prs should ask again after livePoll")
	}
	m, _ = send(m, tickMsg(time.Now()))
	if !m.live.polling || m.pollLive() {
		t.Error("a question in flight should not be asked again")
	}

	stubStopping(&m, map[string]claude.Live{})
	msg, ok := m.fetchRunning()().(runningMsg)
	if !ok {
		t.Fatalf("fetchRunning should answer with a runningMsg, got %T", msg)
	}
	m, _ = send(m, msg)
	if m.live.polling || markOf(t, m, "Busy one") != sessionMark {
		t.Error("the answer should land and stop the busy mark")
	}
	if !m.cur().loaded || m.sessionTag(m.cur().ordered[0]).style.GetForeground() != sessionSavedStyle.GetForeground() {
		t.Error("a session no longer running should be dim")
	}
	m.live.at = time.Now().Add(-livePoll)
	if m.pollLive() {
		t.Error("with nothing running in the list, the full refresh is enough")
	}

	m.live.at = time.Now().Add(-livePoll)
	m, _ = send(m, runningMsg{running: map[string]claude.Live{idleID: {PID: 20, TTY: "/dev/ttys020"}}}, key("c"))
	m.live.at = time.Now().Add(-livePoll)
	if m.pollLive() {
		t.Error("the config screen shows no sessions, so it needs no polling")
	}
}

func TestStartedSessionMarkLinesUpWithThePRs(t *testing.T) {
	m, s := withStarted(t)
	m.sessions.started[0].Name = "A session title longer than any of the PR titles"
	m, _ = send(m, refreshMsg{prs: []github.PR{
		{Number: 1, Title: "In one", Repo: "a/one", State: "OPEN"},
		{Number: 2, Title: "In two", Repo: "a/two", State: "OPEN", ReviewDecision: "APPROVED"},
	}}, sessionsMsg{
		links:   map[claude.PRKey][]claude.Session{claude.Key("a/two", 2): {{ID: savedID, Updated: time.Now()}}},
		running: map[string]claude.Live{s.ID: {PID: 1, TTY: "/dev/ttys030"}},
	})
	v := ansi.Strip(m.View())
	col := func(text string) int {
		l := lineWith(t, v, text)
		return ansi.StringWidth(l[:strings.LastIndex(l, sessionMark)])
	}
	if col("A session title") != col("[#2]") {
		t.Errorf("a session's mark should sit in the PRs' column:\n%s", v)
	}
	titleEnd := strings.Index(lineWith(t, v, "A session title"), "titles") + len("titles")
	if strings.Index(lineWith(t, v, "[#2]"), "approved") < titleEnd+labelGap {
		t.Errorf("the label column should make room for the long session title:\n%s", v)
	}
}
