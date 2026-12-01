package ui

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/config"
)

func TestHeadingsAreSelectableWithSessionsOn(t *testing.T) {
	m := newSessionModel(t)
	written := stubClipboard(&m, nil)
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
	if m.sessions.prompt.repo != "a/two" || m.sessions.prompt.work != "" || !strings.Contains(m.View(), "new claude session in /work/two:") {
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
	g := useGhostty(&m)
	m, _ = send(m, key("end"), key("N"))
	m, _ = lookUp(m)
	if m.sessions.prompt.repo != "a/two" || !strings.Contains(m.View(), "new claude session for #2 in /work/two:") {
		t.Fatalf("N on #2 should ask for a session for #2, in a/two:\n%s", m.View())
	}
	if strings.Contains(m.View(), "tab next repo") {
		t.Errorf("a session for a PR starts in its repo, so tab should not be offered:\n%s", m.View())
	}
	if m, _ = send(m, key("tab")); m.sessions.prompt.repo != "a/two" {
		t.Errorf("tab should leave a session for a PR in its repo, got %q", m.sessions.prompt.repo)
	}
	m, cmd := send(m, key("enter"))
	cmd()
	if len(g.tabs) != 1 || len(m.sessions.started) != 1 || !slices.Equal(m.sessions.started[0].PRs, []int{2}) {
		t.Fatalf("the session should start, remembered as #2's: %+v", m.sessions.started)
	}
	if saved, _ := config.LoadSessions(); len(saved) != 1 || !slices.Equal(saved[0].PRs, []int{2}) {
		t.Fatalf("and be saved as #2's: %+v", saved)
	}
	v := ansi.Strip(m.View())
	if strings.Contains(v, "new session") || !strings.HasSuffix(lineWith(t, v, "[#2]"), sessionMark) {
		t.Fatalf("it should have no row of its own, and give #2 its mark:\n%s", v)
	}
	if s, ok := m.sessionFor(m.cur().ordered[1]); !ok || s.ID != m.sessions.started[0].ID {
		t.Fatalf("s on #2 should open the new session, got %+v", s)
	}
	// Claude Code never links it to #2, which it did not open, so the next
	// read of the sessions keeps it.
	m, _ = send(m, sessionsMsg{})
	if len(m.sessions.started) != 1 {
		t.Fatal("a session for a PR should outlive a read of the sessions")
	}
}

func TestFreshSessionReplacesAStaleOne(t *testing.T) {
	m := newSessionModel(t)
	useGhostty(&m)
	// #2's old session ran in a checkout of its own.
	m.env.checkout = func(d string) (string, string) {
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
	if m.sessions.prompt.dir != "/work/two-feature" {
		t.Fatalf("the fresh session should start where the stale one ran, got %q", m.sessions.prompt.dir)
	}
	m, cmd := send(m, key("enter"))
	cmd()
	if s, _ := m.sessionFor(m.cur().ordered[1]); s.ID == savedID || s.ID != m.sessions.started[0].ID {
		t.Fatalf("#2's session should now be the fresh one, got %s", s.ID)
	}
}

func TestNStartsANamedSessionInTheReposCheckout(t *testing.T) {
	m := newSessionModel(t)
	g := useGhostty(&m)
	m, _ = send(m, key("down"), key("down"), key("n"))
	m, _ = lookUp(m)
	m = typeIn(m, "it's NOTO-1")
	m, cmd := send(m, key("enter"))
	if m.mode != modeList || cmd == nil {
		t.Fatal("enter should close the prompt and start the session")
	}
	cmd()
	if len(m.sessions.started) != 1 {
		t.Fatalf("the new session should be remembered: %+v", m.sessions.started)
	}
	id := m.sessions.started[0].ID
	if want := []string{"/work/two: claude --session-id " + id + ` --name 'it'\''s NOTO-1'`}; !slices.Equal(g.tabs, want) {
		t.Errorf("n should open a tab in the checkout that starts the session: got %v, want %v", g.tabs, want)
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

func TestSessionsForNewWorkShowWithNoPRs(t *testing.T) {
	m := newTestModel(t, []string{"a/one"}, "")
	m.experimental.ClaudeSessions = true
	m, _ = send(m, refreshMsg{})
	if !strings.Contains(m.View(), "no open pull requests.") {
		t.Fatalf("with nothing to list the list should say so:\n%s", m.View())
	}
	m.sessions.started = []config.Session{{ID: savedID, Repo: "a/one", Name: "fix login", Dir: "/work/one", Started: time.Now()}}
	m.syncList()
	if v := ansi.Strip(m.View()); !strings.Contains(v, "➤ fix login") || strings.Contains(v, "no open pull requests") {
		t.Fatalf("a session for new work should show, and be selected, with no PRs open:\n%s", v)
	}
}

func TestNStartsOnceTheFolderIsFoundWhenEnterComesFirst(t *testing.T) {
	m := newSessionModel(t)
	g := useGhostty(&m)
	m, _ = send(m, key("end"), key("n"))
	m, cmd := send(m, key("enter"))
	if cmd != nil || g.calls() != 0 || !m.sessions.prompt.pending {
		t.Fatal("enter before the lookup is done should wait for it")
	}
	m, cmd = lookUp(m)
	if cmd == nil {
		t.Fatal("the session should start as soon as its folder is found")
	}
	cmd()
	if len(m.sessions.started) != 1 || !slices.Equal(g.tabs, []string{"/work/two: claude --session-id " + m.sessions.started[0].ID}) {
		t.Fatalf("expected an unnamed session to start with only its id: %v", g.tabs)
	}
}

func TestNSaysSoWhenThereIsNoCheckout(t *testing.T) {
	m := newSessionModel(t)
	g := useGhostty(&m)
	m, _ = send(m, key("n"))
	m, _ = lookUp(m)
	m, cmd := send(m, key("enter"))
	if cmd != nil || g.calls() != 0 || !strings.Contains(m.View(), "found no checkout of a/one on this machine") {
		t.Fatalf("no checkout should only say so:\n%s", m.View())
	}
}

func TestNFindsARepoClonedBesideAKnownCheckout(t *testing.T) {
	m := newSessionModel(t)
	g := useGhostty(&m)
	m.env.checkout = func(d string) (string, string) {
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
	if len(g.tabs) != 1 || !strings.HasPrefix(g.tabs[0], "/work/one: ") {
		t.Fatalf("the session should start in /work/one: %v", g.tabs)
	}
}

func TestNOutsideGhosttyRunsClaudeHere(t *testing.T) {
	m := newSessionModel(t)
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
