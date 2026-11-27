package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/github"
)

const (
	busyID  = "11111111-1111-4111-8111-111111111111"
	idleID  = "22222222-2222-4222-8222-222222222222"
	savedID = "33333333-3333-4333-8333-333333333333"
)

// sessionModel is a model with Claude sessions on and three PRs in a/one:
// #1 with a busy running session, #2 with one waiting for input, #3 with
// one that is not running, and #4 with none.
func sessionModel(t *testing.T) model {
	t.Helper()
	m := newTestModel(t, []string{"a/one"}, "")
	m.experimental.ClaudeSessions = true
	dir := t.TempDir()
	m, _ = send(m,
		refreshMsg{prs: []github.PR{
			{Number: 1, Title: "Busy one", Repo: "a/one", State: "OPEN", ReviewDecision: "APPROVED"},
			{Number: 2, Title: "Idle one", Repo: "a/one", State: "OPEN"},
			{Number: 3, Title: "Saved one", Repo: "a/one", State: "OPEN", ReviewDecision: "REVIEW_REQUIRED"},
			{Number: 4, Title: "No session", Repo: "a/one", State: "OPEN"},
		}},
		sessionsMsg{
			links: map[claude.PRKey][]claude.Session{
				claude.Key("A/One", 1): {{ID: busyID, Dir: dir, Updated: time.Now()}},
				claude.Key("a/one", 2): {{ID: idleID, Dir: dir, Updated: time.Now()}},
				claude.Key("a/one", 3): {{ID: savedID, Dir: dir, Updated: time.Now()}},
			},
			running: map[string]claude.Live{
				busyID: {PID: 10, TTY: "/dev/ttys010", Busy: true},
				idleID: {PID: 20, TTY: "/dev/ttys020"},
			},
		})
	return m
}

// stubGhostty makes the model think it runs in Ghostty or not, and records
// the AppleScripts it runs, which return result.
func stubGhostty(t *testing.T, in bool, result string) *[]string {
	t.Helper()
	origIn, origRun := inGhostty, runAppleScript
	t.Cleanup(func() { inGhostty, runAppleScript = origIn, origRun })
	var scripts []string
	inGhostty = func() bool { return in }
	runAppleScript = func(s string) (string, error) {
		scripts = append(scripts, s)
		return result, nil
	}
	return &scripts
}

func lineWith(t *testing.T, view, text string) string {
	t.Helper()
	for _, l := range strings.Split(ansi.Strip(view), "\n") {
		if strings.Contains(l, text) {
			return l
		}
	}
	t.Fatalf("no line with %q in:\n%s", text, view)
	return ""
}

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
		styles[2].style.GetForeground() != sessionWaitingStyle.GetForeground() ||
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

func TestSWithoutASessionSaysSo(t *testing.T) {
	m := sessionModel(t)
	scripts := stubGhostty(t, true, "")
	m, _ = send(m, key("end"), key("s"))
	if !strings.Contains(m.View(), "no claude session for #4") || len(*scripts) != 0 {
		t.Fatalf("s on a PR without a session should only say so:\n%s", m.View())
	}
	m, _ = send(m, key("up"))
	if strings.Contains(m.View(), "no claude session") {
		t.Fatal("the next key should clear the notice")
	}
}

func TestSInGhosttySwitchesToARunningSessionsTab(t *testing.T) {
	m := sessionModel(t)
	scripts := stubGhostty(t, true, "focused")
	m, cmd := send(m, key("s"))
	if cmd == nil {
		t.Fatal("s should run a command")
	}
	msg := cmd()
	if len(*scripts) != 1 || !strings.Contains((*scripts)[0], `if tty of s is "/dev/ttys010"`) {
		t.Fatalf("s should focus the terminal on the session's tty: %v", *scripts)
	}
	m, _ = send(m, msg)
	if m.actionErr != nil || m.notice != "" {
		t.Fatalf("a found tab needs no message: notice=%q err=%v", m.notice, m.actionErr)
	}
}

func TestSInGhosttyNoticesASessionOutsideGhostty(t *testing.T) {
	m := sessionModel(t)
	stubGhostty(t, true, "missing")
	m, cmd := send(m, key("down"), key("s"))
	m, _ = send(m, cmd())
	if !strings.Contains(m.notice, "#2's claude session is open in /dev/ttys020, outside ghostty") {
		t.Fatalf("notice = %q", m.notice)
	}
}

func TestSInGhosttyOpensATabForASavedSession(t *testing.T) {
	m := sessionModel(t)
	scripts := stubGhostty(t, true, "")
	m, cmd := send(m, key("down"), key("down"), key("s"))
	cmd()
	if len(*scripts) != 1 {
		t.Fatalf("expected one script, got %v", *scripts)
	}
	s := (*scripts)[0]
	dir := m.links[claude.Key("a/one", 3)][0].Dir
	for _, want := range []string{`initial working directory:"` + dir + `"`, `initial input:"claude --resume ` + savedID + `" & linefeed`, "new tab in front window"} {
		if !strings.Contains(s, want) {
			t.Errorf("new-tab script lacks %q:\n%s", want, s)
		}
	}
}

func TestSOutsideGhosttyLeavesARunningSessionAlone(t *testing.T) {
	m := sessionModel(t)
	scripts := stubGhostty(t, false, "")
	m, cmd := send(m, key("s"))
	if cmd != nil || len(*scripts) != 0 || !strings.Contains(m.notice, "#1's claude session is already open in /dev/ttys010") {
		t.Fatalf("a session running elsewhere must not be opened twice: notice=%q cmd=%v", m.notice, cmd != nil)
	}
}

func TestSOutsideGhosttyResumesASavedSessionHere(t *testing.T) {
	m := sessionModel(t)
	stubGhostty(t, false, "")
	m, cmd := send(m, key("down"), key("down"), key("s"))
	if cmd == nil || m.notice != "" || m.actionErr != nil {
		t.Fatalf("s should hand the terminal to claude: cmd=%v notice=%q err=%v", cmd != nil, m.notice, m.actionErr)
	}
}

func TestAppleStringEscapes(t *testing.T) {
	if got := appleString(`a "b" \c`); got != `"a \"b\" \\c"` {
		t.Fatalf("appleString = %s", got)
	}
}
