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

// newSessionModel has two repos with a PR each, Claude sessions on, and
// checkouts only for a/two, at /work/two, where a past session ran.
func newSessionModel(t *testing.T) model {
	t.Helper()
	m := newTestModel(t, []string{"a/one", "a/two"}, "")
	dir := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-work-two")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "s.jsonl"), []byte(`{"type":"user","cwd":"/work/two"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.env.checkout = func(d string) (string, string) {
		if d == "/work/two" {
			return "/work/two", "A/Two"
		}
		return "", ""
	}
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
	return send(m, findCheckout(m.sessions.prompt.repo, m.sessions.prompt.prefer, m.env.transcripts, m.env.checkout)())
}

// In newSessionModel the selectable rows are: 0 heading one, 1 #1,
// 2 heading two, 3 #2.

func TestAStackHasOneSessionOnItsHeader(t *testing.T) {
	m := newTestModel(t, []string{"a/one"}, "")
	m.experimental.ClaudeSessions, m.experimental.Stacks = true, true
	g := useGhostty(&m)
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
		g.tabs = nil
		mm := m
		for _, k := range keys {
			mm, _ = send(mm, key(k))
		}
		_, cmd := send(mm, key("s"))
		cmd()
		if len(g.tabs) != 1 || !strings.HasSuffix(g.tabs[0], "claude --resume "+savedID) {
			t.Fatalf("s after %v should open the stack's newest session: %v", keys, g.tabs)
		}
	}
	// N on a layer starts a fresh session for the whole stack.
	m, _ = send(m, key("down"), key("down"))
	if v := ansi.Strip(m.View()); !strings.Contains(v, "N stack") {
		t.Errorf("on a layer, N should be offered for the stack:\n%s", v)
	}
	m, _ = send(m, key("N"))
	if !strings.Contains(m.View(), "new claude session for #5's stack in") || !slices.Equal(m.sessions.prompt.prs, []int{5, 6}) {
		t.Fatalf("N on a layer should be for the stack, bottom first: %v\n%s", m.sessions.prompt.prs, m.View())
	}
}

func TestSessionsForDoneWorkAreForgotten(t *testing.T) {
	m := newSessionModel(t)
	old := time.Now().Add(-8 * 24 * time.Hour)
	m.sessions.started = []config.Session{
		{ID: "done", Repo: "a/two", Started: old, PRs: []int{9}},
		{ID: "open", Repo: "a/two", Started: old, PRs: []int{2}},
		{ID: "young", Repo: "a/two", Started: time.Now(), PRs: []int{9}},
		{ID: "untracked", Repo: "b/other", Started: old, PRs: []int{9}},
		{ID: "new work", Repo: "a/two", Started: old},
	}
	m, _ = send(m, refreshMsg{tab: tabOpen, prs: m.cur().prs, errs: []github.RepoError{{Repo: "a/one"}}})
	if len(m.sessions.started) != 5 {
		t.Fatal("a fetch with errors cannot tell what was closed, so nothing should go")
	}
	m, _ = send(m, refreshMsg{tab: tabOpen, prs: m.cur().prs})
	var ids []string
	for _, s := range m.sessions.started {
		ids = append(ids, s.ID)
	}
	if !slices.Equal(ids, []string{"open", "young", "untracked", "new work"}) {
		t.Fatalf("only a week-old session whose PRs are all closed should go, kept %v", ids)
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
	m.sessions.started, _ = config.LoadSessions()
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

func TestStartedSessionRowFollowsARename(t *testing.T) {
	m, s := withStarted(t)
	m.sessions.started[0].Name = "Custom emojis in courses"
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
	if len(m.sessions.started) != 0 || strings.Contains(ansi.Strip(m.View()), "new session") {
		t.Fatalf("a session with a PR should leave the list:\n%s", ansi.Strip(m.View()))
	}
	if saved, _ := config.LoadSessions(); len(saved) != 0 {
		t.Fatalf("and leave sessions.json: %+v", saved)
	}
}

func TestStartedSessionsStayOutOfHistory(t *testing.T) {
	m, _ := withStarted(t)
	m, _ = send(m, key("tab"), refreshMsg{tab: tabHistory})
	if strings.Contains(ansi.Strip(m.View()), "new session") {
		t.Fatalf("the history tab should not list sessions:\n%s", ansi.Strip(m.View()))
	}
}
