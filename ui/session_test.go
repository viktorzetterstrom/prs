package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/config"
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

// hasSessionRow reports whether view lists a row with title that ends in
// mark, as a session's row does.
func hasSessionRow(view, title, mark string) bool {
	for _, l := range strings.Split(ansi.Strip(view), "\n") {
		if strings.Contains(l, title) && strings.HasSuffix(strings.TrimRight(l, " "), mark) {
			return true
		}
	}
	return false
}

// markOf is the session mark at the end of the line with title.
func markOf(t *testing.T, m model, title string) string {
	t.Helper()
	l := []rune(lineWith(t, m.View(), title))
	return string(l[len(l)-1])
}

func TestBusyMarkAnimatesUntilClaudeIsDone(t *testing.T) {
	m := sessionModel(t)
	if !m.animating {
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
	if cmd != nil || m.animating {
		t.Error("the frames should stop once no session is busy")
	}
	if got := markOf(t, m, "Busy one"); got != sessionMark {
		t.Errorf("a session waiting for input should show %q, not %q", sessionMark, got)
	}

	// And it starts again when Claude does.
	m, cmd = send(m, runningMsg{running: map[string]claude.Live{busyID: {PID: 10, TTY: "/dev/ttys010", Busy: true}}})
	if cmd == nil || !m.animating {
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
	if m.animating {
		t.Fatal("nothing busy is shown before the PR is")
	}
	m, cmd := send(m, refreshMsg{prs: []github.PR{{Number: 1, Title: "Busy one", Repo: "a/one", State: "OPEN"}}})
	if cmd == nil || !m.animating {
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
	m.runningAt = time.Now().Add(-livePoll)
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
	m.runningAt = time.Now().Add(-livePoll)
	if !m.pollLive() {
		t.Fatal("with a running session in the list, prs should ask again after livePoll")
	}
	m, _ = send(m, tickMsg(time.Now()))
	if !m.polling || m.pollLive() {
		t.Error("a question in flight should not be asked again")
	}

	stubStopping(t, map[string]claude.Live{})
	msg, ok := fetchRunning()().(runningMsg)
	if !ok {
		t.Fatalf("fetchRunning should answer with a runningMsg, got %T", msg)
	}
	m, _ = send(m, msg)
	if m.polling || markOf(t, m, "Busy one") != sessionMark {
		t.Error("the answer should land and stop the busy mark")
	}
	if !m.cur().loaded || m.sessionTag(m.cur().ordered[0]).style.GetForeground() != sessionSavedStyle.GetForeground() {
		t.Error("a session no longer running should be dim")
	}
	m.runningAt = time.Now().Add(-livePoll)
	if m.pollLive() {
		t.Error("with nothing running in the list, the full refresh is enough")
	}

	m.runningAt = time.Now().Add(-livePoll)
	m, _ = send(m, runningMsg{running: map[string]claude.Live{idleID: {PID: 20, TTY: "/dev/ttys020"}}}, key("c"))
	m.runningAt = time.Now().Add(-livePoll)
	if m.pollLive() {
		t.Error("the config screen shows no sessions, so it needs no polling")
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

// newSessionModel has two repos with a PR each, Claude sessions on, and
// checkouts only for a/two, at /work/two, where a past session ran.
func newSessionModel(t *testing.T) model {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	dir := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-work-two")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "s.jsonl"), []byte(`{"type":"user","cwd":"/work/two"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	orig := checkoutOf
	t.Cleanup(func() { checkoutOf = orig })
	checkoutOf = func(d string) (string, string) {
		if d == "/work/two" {
			return "/work/two", "A/Two"
		}
		return "", ""
	}
	m := newTestModel(t, []string{"a/one", "a/two"}, "")
	m.experimental.ClaudeSessions = true
	m, _ = send(m, refreshMsg{prs: []github.PR{
		{Number: 1, Title: "In one", Repo: "a/one", State: "OPEN"},
		{Number: 2, Title: "In two", Repo: "a/two", State: "OPEN"},
	}})
	return m
}

// typeIn types s into the focused input the way a terminal sends it: a
// space arrives as a space key that carries its rune.
func typeIn(m model, s string) model {
	for _, r := range s {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
		if r == ' ' {
			msg.Type = tea.KeySpace
		}
		m, _ = send(m, msg)
	}
	return m
}

// lookUp runs the checkout lookup n's prompt started and delivers its
// result.
func lookUp(m model) (model, tea.Cmd) {
	return send(m, findCheckout(m.sessionRepo, m.sessionPrefer, m.sessionIndex)())
}

// In newSessionModel the selectable rows are: 0 heading one, 1 #1,
// 2 heading two, 3 #2.

func TestHeadingsAreSelectableWithSessionsOn(t *testing.T) {
	m := newSessionModel(t)
	written := stubClipboard(t, nil)
	if !strings.Contains(ansi.Strip(m.View()), "➤ one") {
		t.Fatalf("the cursor should start on the first heading:\n%s", ansi.Strip(m.View()))
	}
	if url, ok := m.selectedURL(); !ok || url != "https://github.com/a/one" {
		t.Errorf("o on a heading should open the repo, got %q", url)
	}
	if _, ok := m.selectedPR(); ok {
		t.Error("a heading is not a PR")
	}
	m, _ = send(m, key("enter"))
	if written() != "" || m.copied {
		t.Error("enter on a heading should copy nothing")
	}

	m.experimental.ClaudeSessions = false
	m.syncList()
	if pr, ok := m.selectedPR(); !ok || pr.Number != 1 {
		t.Fatalf("with sessions off headings should be skipped again, got #%d", pr.Number)
	}
}

func TestNAsksForANameInTheReposFolder(t *testing.T) {
	m := newSessionModel(t)
	m, _ = send(m, key("down"), key("down"), key("n"))
	if m.mode != modeNewSession || !strings.Contains(m.View(), "new claude session in two (finding its folder…):") {
		t.Fatalf("n on a heading should ask for a name in that repo:\n%s", m.View())
	}
	m, _ = lookUp(m)
	if !strings.Contains(m.View(), "new claude session in /work/two:") {
		t.Fatalf("the prompt should show the checkout once found:\n%s", m.View())
	}
	if !strings.Contains(m.View(), "tab next repo") {
		t.Errorf("with two repos tab should be offered:\n%s", m.View())
	}
	m, _ = send(m, key("tab"))
	m, _ = lookUp(m)
	if !strings.Contains(m.View(), "new claude session in one (no checkout found):") {
		t.Fatalf("tab should move to the next repo and look it up:\n%s", m.View())
	}
	m, _ = send(m, key("esc"))
	if m.mode != modeList || strings.Contains(m.View(), "new claude session") {
		t.Fatalf("esc should close the prompt:\n%s", m.View())
	}
}

func TestNOnAPRStartsNewWorkInItsRepo(t *testing.T) {
	m := newSessionModel(t)
	m, _ = send(m, key("end"))
	if v := ansi.Strip(m.View()); !strings.Contains(v, "n repo") || !strings.Contains(v, "N pr") {
		t.Errorf("a PR's row should offer both n and N:\n%s", v)
	}
	m, _ = send(m, key("n"))
	m, _ = lookUp(m)
	if m.sessionRepo != "a/two" || m.sessionWork != "" || !strings.Contains(m.View(), "new claude session in /work/two:") {
		t.Fatalf("n on #2 should start new work in a/two:\n%s", m.View())
	}
}

func TestShiftNOnAHeadingOnlyExplainsItself(t *testing.T) {
	m := newSessionModel(t)
	if v := ansi.Strip(m.View()); strings.Contains(v, "N pr") || !strings.Contains(v, "n repo") {
		t.Errorf("a heading has no PR, so only n should be offered:\n%s", v)
	}
	m, _ = send(m, key("N"))
	if m.mode != modeList || !strings.Contains(m.View(), "N starts a fresh claude session for a pr or a stack") {
		t.Fatalf("N on a heading should only explain itself:\n%s", m.View())
	}
}

func TestShiftNOnAPRStartsAFreshSessionForIt(t *testing.T) {
	m := newSessionModel(t)
	scripts := stubGhostty(t, true, "")
	m, _ = send(m, key("end"), key("N"))
	m, _ = lookUp(m)
	if m.sessionRepo != "a/two" || !strings.Contains(m.View(), "new claude session for #2 in /work/two:") {
		t.Fatalf("N on #2 should ask for a session for #2, in a/two:\n%s", m.View())
	}
	if strings.Contains(m.View(), "tab next repo") {
		t.Errorf("a session for a PR starts in its repo, so tab should not be offered:\n%s", m.View())
	}
	if m, _ = send(m, key("tab")); m.sessionRepo != "a/two" {
		t.Errorf("tab should leave a session for a PR in its repo, got %q", m.sessionRepo)
	}
	m, cmd := send(m, key("enter"))
	cmd()
	if len(*scripts) != 1 || len(m.started) != 1 || !slices.Equal(m.started[0].PRs, []int{2}) {
		t.Fatalf("the session should start, remembered as #2's: %+v", m.started)
	}
	if saved, _ := config.LoadSessions(); len(saved) != 1 || !slices.Equal(saved[0].PRs, []int{2}) {
		t.Fatalf("and be saved as #2's: %+v", saved)
	}
	v := ansi.Strip(m.View())
	if strings.Contains(v, "new session") || !strings.HasSuffix(lineWith(t, v, "[#2]"), sessionMark) {
		t.Fatalf("it should have no row of its own, and give #2 its mark:\n%s", v)
	}
	if s, ok := m.sessionFor(m.cur().ordered[1]); !ok || s.ID != m.started[0].ID {
		t.Fatalf("s on #2 should open the new session, got %+v", s)
	}
	// Claude Code never links it to #2, which it did not open, so the next
	// read of the sessions keeps it.
	m, _ = send(m, sessionsMsg{})
	if len(m.started) != 1 {
		t.Fatal("a session for a PR should outlive a read of the sessions")
	}
}

func TestFreshSessionReplacesAStaleOne(t *testing.T) {
	m := newSessionModel(t)
	stubGhostty(t, true, "")
	// #2's old session ran in a checkout of its own.
	checkoutOf = func(d string) (string, string) {
		switch d {
		case "/work/two-feature":
			return "/work/two-feature", "a/two"
		case "/work/two":
			return "/work/two", "a/two"
		}
		return "", ""
	}
	stale := claude.Session{ID: savedID, Dir: "/work/two-feature", Updated: time.Now().Add(-72 * time.Hour)}
	m, _ = send(m, sessionsMsg{links: map[claude.PRKey][]claude.Session{claude.Key("a/two", 2): {stale}}})
	m, _ = send(m, key("end"), key("N"))
	m, _ = lookUp(m)
	if m.sessionDir != "/work/two-feature" {
		t.Fatalf("the fresh session should start where the stale one ran, got %q", m.sessionDir)
	}
	m, cmd := send(m, key("enter"))
	cmd()
	if s, _ := m.sessionFor(m.cur().ordered[1]); s.ID == savedID || s.ID != m.started[0].ID {
		t.Fatalf("#2's session should now be the fresh one, got %s", s.ID)
	}
}

func TestAStackHasOneSessionOnItsHeader(t *testing.T) {
	m := newTestModel(t, []string{"a/one"}, "")
	m.experimental.ClaudeSessions, m.experimental.Stacks = true, true
	scripts := stubGhostty(t, true, "")
	dir := t.TempDir()
	// Claude opened the top layer in this session, and the bottom one in an
	// older one.
	m, _ = send(m,
		refreshMsg{prs: []github.PR{stackLayer(6, 2, "Top layer"), stackLayer(5, 1, "Bottom layer")}},
		sessionsMsg{links: map[claude.PRKey][]claude.Session{
			claude.Key("a/one", 6): {{ID: savedID, Dir: dir, Updated: time.Now()}},
			claude.Key("a/one", 5): {{ID: idleID, Dir: dir, Updated: time.Now().Add(-time.Hour)}},
		}})
	v := ansi.Strip(m.View())
	if !strings.HasSuffix(lineWith(t, v, "(+30/-3)"), sessionMark) {
		t.Fatalf("the stack's header should carry its mark:\n%s", v)
	}
	for _, layer := range []string{"Top layer", "Bottom layer"} {
		if strings.Contains(lineWith(t, v, layer), sessionMark) {
			t.Errorf("a layer should leave the mark to its header: %q", lineWith(t, v, layer))
		}
	}
	// s on the header, or on either layer, opens the newest session.
	for _, keys := range [][]string{{}, {"down"}, {"down", "down"}} {
		*scripts = nil
		mm := m
		for _, k := range keys {
			mm, _ = send(mm, key(k))
		}
		_, cmd := send(mm, key("s"))
		cmd()
		if len(*scripts) != 1 || !strings.Contains((*scripts)[0], "claude --resume "+savedID) {
			t.Fatalf("s after %v should open the stack's newest session: %v", keys, *scripts)
		}
	}
	// N on a layer starts a fresh session for the whole stack.
	m, _ = send(m, key("down"), key("down"))
	if v := ansi.Strip(m.View()); !strings.Contains(v, "N stack") {
		t.Errorf("on a layer, N should be offered for the stack:\n%s", v)
	}
	m, _ = send(m, key("N"))
	if !strings.Contains(m.View(), "new claude session for #5's stack in") || !slices.Equal(m.sessionPRs, []int{5, 6}) {
		t.Fatalf("N on a layer should be for the stack, bottom first: %v\n%s", m.sessionPRs, m.View())
	}
}

func TestSessionsForDoneWorkAreForgotten(t *testing.T) {
	m := newSessionModel(t)
	old := time.Now().Add(-8 * 24 * time.Hour)
	m.started = []config.Session{
		{ID: "done", Repo: "a/two", Started: old, PRs: []int{9}},
		{ID: "open", Repo: "a/two", Started: old, PRs: []int{2}},
		{ID: "young", Repo: "a/two", Started: time.Now(), PRs: []int{9}},
		{ID: "untracked", Repo: "b/other", Started: old, PRs: []int{9}},
		{ID: "new work", Repo: "a/two", Started: old},
	}
	m, _ = send(m, refreshMsg{tab: tabOpen, prs: m.cur().prs, errs: []github.RepoError{{Repo: "a/one"}}})
	if len(m.started) != 5 {
		t.Fatal("a fetch with errors cannot tell what was closed, so nothing should go")
	}
	m, _ = send(m, refreshMsg{tab: tabOpen, prs: m.cur().prs})
	var ids []string
	for _, s := range m.started {
		ids = append(ids, s.ID)
	}
	if !slices.Equal(ids, []string{"open", "young", "untracked", "new work"}) {
		t.Fatalf("only a week-old session whose PRs are all closed should go, kept %v", ids)
	}
}

func TestNStartsANamedSessionInTheReposCheckout(t *testing.T) {
	m := newSessionModel(t)
	scripts := stubGhostty(t, true, "")
	m, _ = send(m, key("down"), key("down"), key("n"))
	m, _ = lookUp(m)
	m = typeIn(m, "it's NOTO-1")
	m, cmd := send(m, key("enter"))
	if m.mode != modeList || cmd == nil {
		t.Fatal("enter should close the prompt and start the session")
	}
	cmd()
	if len(*scripts) != 1 {
		t.Fatalf("expected one script, got %v", *scripts)
	}
	s := (*scripts)[0]
	if len(m.started) != 1 {
		t.Fatalf("the new session should be remembered: %+v", m.started)
	}
	id := m.started[0].ID
	for _, want := range []string{`initial working directory:"/work/two"`, `claude --session-id ` + id + ` --name 'it'\\''s NOTO-1'`} {
		if !strings.Contains(s, want) {
			t.Errorf("new-tab script lacks %q:\n%s", want, s)
		}
	}
	if !sessionID.MatchString(id) {
		t.Errorf("session id %q is not a UUID", id)
	}
	saved, err := config.LoadSessions()
	if err != nil || len(saved) != 1 || saved[0].ID != id || saved[0].Repo != "a/two" || saved[0].Name != "it's NOTO-1" || saved[0].Dir != "/work/two" {
		t.Fatalf("the session should be saved: %+v %v", saved, err)
	}
	// It is listed first in its repo, above the PRs.
	v := ansi.Strip(m.View())
	two, row, pr := strings.Index(v, "two\n"), strings.Index(v, "it's NOTO-1"), strings.Index(v, "[#2]")
	if two < 0 || !(two < row && row < pr) || !hasSessionRow(v, "it's NOTO-1", sessionMark) {
		t.Fatalf("the session should be listed under two, above #2:\n%s", v)
	}
}

func TestNStartsOnceTheFolderIsFoundWhenEnterComesFirst(t *testing.T) {
	m := newSessionModel(t)
	scripts := stubGhostty(t, true, "")
	m, _ = send(m, key("end"), key("n"))
	m, cmd := send(m, key("enter"))
	if cmd != nil || len(*scripts) != 0 || !m.sessionPending {
		t.Fatal("enter before the lookup is done should wait for it")
	}
	m, cmd = lookUp(m)
	if cmd == nil {
		t.Fatal("the session should start as soon as its folder is found")
	}
	cmd()
	if len(*scripts) != 1 || len(m.started) != 1 || !strings.Contains((*scripts)[0], `initial input:"claude --session-id `+m.started[0].ID+`" & linefeed`) {
		t.Fatalf("expected an unnamed session to start with only its id: %v", *scripts)
	}
}

func TestNSaysSoWhenThereIsNoCheckout(t *testing.T) {
	m := newSessionModel(t)
	scripts := stubGhostty(t, true, "")
	m, _ = send(m, key("n"))
	m, _ = lookUp(m)
	m, cmd := send(m, key("enter"))
	if cmd != nil || len(*scripts) != 0 || !strings.Contains(m.View(), "found no checkout of a/one on this machine") {
		t.Fatalf("no checkout should only say so:\n%s", m.View())
	}
}

func TestNFindsARepoClonedBesideAKnownCheckout(t *testing.T) {
	m := newSessionModel(t)
	scripts := stubGhostty(t, true, "")
	checkoutOf = func(d string) (string, string) {
		switch d {
		case "/work/two":
			return "/work/two", "a/two"
		case "/work/one":
			return "/work/one", "a/one"
		}
		return "", ""
	}
	m, _ = send(m, key("n"))
	m, _ = lookUp(m)
	_, cmd := send(m, key("enter"))
	if cmd == nil {
		t.Fatal("a/one beside /work/two should be found")
	}
	cmd()
	if len(*scripts) != 1 || !strings.Contains((*scripts)[0], `initial working directory:"/work/one"`) {
		t.Fatalf("the session should start in /work/one: %v", *scripts)
	}
}

func TestNOutsideGhosttyRunsClaudeHere(t *testing.T) {
	m := newSessionModel(t)
	stubGhostty(t, false, "")
	m, _ = send(m, key("end"), key("n"))
	m, _ = lookUp(m)
	if _, cmd := send(m, key("enter")); cmd == nil {
		t.Fatal("outside ghostty n should hand the terminal to claude")
	}
}

func TestNDoesNothingWithTheFeatureOff(t *testing.T) {
	m := newSessionModel(t)
	m.experimental.ClaudeSessions = false
	m, _ = send(m, key("n"))
	if m.mode != modeList {
		t.Fatal("n should do nothing with claude sessions off")
	}
}

// withStarted is newSessionModel with one session started with n in a/two,
// unnamed, as sessions.json would have it, in a folder that exists.
func withStarted(t *testing.T) (model, config.Session) {
	t.Helper()
	m := newSessionModel(t)
	s := config.Session{ID: "44444444-4444-4444-8444-444444444444", Repo: "a/two", Dir: t.TempDir(), Started: time.Now()}
	if err := config.SaveSessions([]config.Session{s}); err != nil {
		t.Fatal(err)
	}
	m.started, _ = config.LoadSessions()
	m.syncList()
	return m, s
}

func TestStartedSessionRowTakesClaudesTitle(t *testing.T) {
	m, s := withStarted(t)
	if !hasSessionRow(m.View(), "new session", sessionMark) {
		t.Fatalf("an unnamed session without a transcript is a new session:\n%s", ansi.Strip(m.View()))
	}
	m, _ = send(m, sessionsMsg{info: map[string]claude.Session{s.ID: {ID: s.ID, Title: "Fix the flaky export test"}}})
	if !hasSessionRow(m.View(), "Fix the flaky export test", sessionMark) {
		t.Fatalf("the row should take the title Claude wrote:\n%s", ansi.Strip(m.View()))
	}
	// Its mark follows the session's state like a PR's.
	m, _ = send(m, sessionsMsg{running: map[string]claude.Live{s.ID: {PID: 1, TTY: "/dev/ttys030", Busy: true}}})
	if m.startedTag(s).style.GetForeground() != sessionWorkingStyle.GetForeground() {
		t.Error("a busy session's mark should be the working colour")
	}
}

func TestStartedSessionMarkLinesUpWithThePRs(t *testing.T) {
	m, s := withStarted(t)
	m.started[0].Name = "A session title longer than any of the PR titles"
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

func TestStartedSessionRowFollowsARename(t *testing.T) {
	m, s := withStarted(t)
	m.started[0].Name = "Custom emojis in courses"
	m, _ = send(m, sessionsMsg{info: map[string]claude.Session{s.ID: {ID: s.ID, Title: "Emoji support for course text"}}})
	if !hasSessionRow(m.View(), "Custom emojis in courses", sessionMark) {
		t.Fatalf("the name given at n should beat a title Claude wrote:\n%s", ansi.Strip(m.View()))
	}
	m, _ = send(m, sessionsMsg{info: map[string]claude.Session{s.ID: {ID: s.ID, Title: "custom emoji support", Named: true}}})
	if v := ansi.Strip(m.View()); !hasSessionRow(v, "custom emoji support", sessionMark) || strings.Contains(v, "Custom emojis in courses") {
		t.Fatalf("a /rename in Claude should rename the row:\n%s", v)
	}
}

func TestStartedSessionRowGoesOnceItHasAPR(t *testing.T) {
	m, s := withStarted(t)
	m, _ = send(m, sessionsMsg{links: map[claude.PRKey][]claude.Session{claude.Key("a/two", 2): {{ID: s.ID}}}})
	if len(m.started) != 0 || strings.Contains(ansi.Strip(m.View()), "new session") {
		t.Fatalf("a session with a PR should leave the list:\n%s", ansi.Strip(m.View()))
	}
	if saved, _ := config.LoadSessions(); len(saved) != 0 {
		t.Fatalf("and leave sessions.json: %+v", saved)
	}
}

func TestSOnAStartedSessionRowOpensIt(t *testing.T) {
	m, s := withStarted(t)
	scripts := stubGhostty(t, true, "focused")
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
	if len(*scripts) != 1 || !strings.Contains((*scripts)[0], `initial input:"claude --resume `+s.ID+`"`) || !strings.Contains((*scripts)[0], `initial working directory:"`+s.Dir+`"`) {
		t.Fatalf("s should resume the session in its folder: %v", *scripts)
	}

	m, _ = send(m, sessionsMsg{running: map[string]claude.Live{s.ID: {PID: 1, TTY: "/dev/ttys030"}}})
	_, cmd = send(m, key("s"))
	cmd()
	if len(*scripts) != 2 || !strings.Contains((*scripts)[1], `"/dev/ttys030"`) {
		t.Fatalf("s on a running session should go to its tab: %v", *scripts)
	}
}

func TestStartedSessionsStayOutOfHistory(t *testing.T) {
	m, _ := withStarted(t)
	m, _ = send(m, key("tab"), refreshMsg{tab: tabHistory})
	if strings.Contains(ansi.Strip(m.View()), "new session") {
		t.Fatalf("the history tab should not list sessions:\n%s", ansi.Strip(m.View()))
	}
}

// stubStopping replaces what d uses to stop a session: running is what
// Claude Code reports, and the returned slice records the PIDs signalled.
func stubStopping(t *testing.T, running map[string]claude.Live) *[]int {
	t.Helper()
	origRunning, origStop, origExited := runningSessions, stopProcess, processExited
	t.Cleanup(func() { runningSessions, stopProcess, processExited = origRunning, origStop, origExited })
	var stopped []int
	runningSessions = func() (map[string]claude.Live, error) { return running, nil }
	stopProcess = func(pid int) error { stopped = append(stopped, pid); return nil }
	processExited = func(pid int) bool { return slices.Contains(stopped, pid) }
	return &stopped
}

func TestDInGhosttyClosesTheTabOnceClaudeHasExited(t *testing.T) {
	m, s := withStarted(t)
	scripts := stubGhostty(t, true, "tab")
	m, _ = send(m, sessionsMsg{running: map[string]claude.Live{s.ID: {PID: 4242, TTY: "/dev/ttys040"}}})
	stopped := stubStopping(t, map[string]claude.Live{s.ID: {PID: 4242, TTY: "/dev/ttys040"}})
	m, _ = send(m, key("down"), key("down"), key("down"), key("d"))
	if !strings.Contains(m.View(), `remove "new session", stop its claude session and close its tab?`) {
		t.Fatalf("the question should say the tab closes too:\n%s", m.View())
	}
	m, cmd := send(m, key("y"))
	m, _ = send(m, cmd())
	if len(*stopped) != 1 || len(*scripts) != 1 || !strings.Contains((*scripts)[0], `if tty of s is "/dev/ttys040" then`) || !strings.Contains((*scripts)[0], "close s") {
		t.Fatalf("Claude should be stopped, then its terminal closed: stopped=%v scripts=%v", *stopped, *scripts)
	}
	if !strings.Contains(m.View(), `removed "new session", stopped its claude session and closed its tab`) {
		t.Fatalf("the footer should say so:\n%s", m.View())
	}
}

func TestDLeavesTheTabWhileClaudeHasNotExited(t *testing.T) {
	m, s := withStarted(t)
	scripts := stubGhostty(t, true, "tab")
	m, _ = send(m, sessionsMsg{running: map[string]claude.Live{s.ID: {PID: 4242, TTY: "/dev/ttys040"}}})
	stubStopping(t, map[string]claude.Live{s.ID: {PID: 4242, TTY: "/dev/ttys040"}})
	processExited = func(int) bool { return false }
	orig := exitWait
	t.Cleanup(func() { exitWait = orig })
	exitWait = 100 * time.Millisecond
	m, _ = send(m, key("down"), key("down"), key("down"), key("d"))
	m, cmd := send(m, key("y"))
	m, _ = send(m, cmd())
	if len(*scripts) != 0 {
		t.Fatalf("a terminal Claude still runs in should be left alone, so Ghostty never asks about it: %v", *scripts)
	}
	if !strings.Contains(m.View(), "has not exited yet, so its tab stays open") {
		t.Fatalf("the footer should say why the tab stayed:\n%s", m.View())
	}
}

func TestDRemovesAStartedSessionAfterAsking(t *testing.T) {
	m, _ := withStarted(t)
	stopped := stubStopping(t, map[string]claude.Live{})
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
	if len(m.started) != 0 || hasSessionRow(m.View(), "new session", sessionMark) {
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
	stopped := stubStopping(t, map[string]claude.Live{s.ID: {PID: 4343, TTY: "/dev/ttys040"}})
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
	stopped := stubStopping(t, map[string]claude.Live{})
	m, _ = send(m, key("down"), key("down"), key("down"), key("d"))
	m, cmd := send(m, key("n"))
	if cmd != nil || m.mode != modeList || len(m.started) != 1 || len(*stopped) != 0 {
		t.Fatalf("any key but y should keep the session: mode=%v started=%d", m.mode, len(m.started))
	}
}

func TestDOnAPRDoesNothing(t *testing.T) {
	m, _ := withStarted(t)
	m, _ = send(m, key("end"), key("d"))
	if m.mode != modeList || len(m.started) != 1 || !strings.Contains(m.View(), "d removes sessions started with n") {
		t.Fatalf("d on a PR should only explain itself:\n%s", m.View())
	}
}

func TestTildePath(t *testing.T) {
	home, _ := os.UserHomeDir()
	if got := tildePath(home + "/sana/x"); got != "~/sana/x" {
		t.Errorf("tildePath = %q", got)
	}
	if got := tildePath(home + "x/y"); got != home+"x/y" {
		t.Errorf("a sibling of home must stay as it is, got %q", got)
	}
}

func TestShellQuote(t *testing.T) {
	if got := shellQuote(`it's "x"`); got != `'it'\''s "x"'` {
		t.Fatalf("shellQuote = %s", got)
	}
}

func TestAppleStringEscapes(t *testing.T) {
	if got := appleString(`a "b" \c`); got != `"a \"b\" \\c"` {
		t.Fatalf("appleString = %s", got)
	}
}
