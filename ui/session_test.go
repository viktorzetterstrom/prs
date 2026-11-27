package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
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
	return send(m, findCheckout(m.sessionRepo, m.sessionIndex)())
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

func TestNUsesTheRepoOfTheSelectedPR(t *testing.T) {
	m := newSessionModel(t)
	m, _ = send(m, key("end"), key("n"))
	if m.sessionRepo != "a/two" {
		t.Fatalf("n on #2 should start in a/two, got %q", m.sessionRepo)
	}
}

func TestNStartsANamedSessionInTheReposCheckout(t *testing.T) {
	m := newSessionModel(t)
	scripts := stubGhostty(t, true, "")
	m, _ = send(m, key("end"), key("n"))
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
	for _, want := range []string{`initial working directory:"/work/two"`, `claude --name 'it'\\''s NOTO-1'`} {
		if !strings.Contains(s, want) {
			t.Errorf("new-tab script lacks %q:\n%s", want, s)
		}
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
	if len(*scripts) != 1 || !strings.Contains((*scripts)[0], `initial input:"claude" & linefeed`) {
		t.Fatalf("expected an unnamed session to start as plain claude: %v", *scripts)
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
