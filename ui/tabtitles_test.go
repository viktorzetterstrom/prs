package ui

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/config"
)

// tabsSetting is where repo in tab titles is among the experiments.
const tabsSetting = 2

// runFor executes cmd, unwrapping tea.Batch, and returns the first T it
// produces.
func runFor[T tea.Msg](cmd tea.Cmd) (T, bool) {
	var zero T
	if cmd == nil {
		return zero, false
	}
	switch msg := cmd().(type) {
	case T:
		return msg, true
	case tea.BatchMsg:
		for _, c := range msg {
			if got, ok := runFor[T](c); ok {
				return got, true
			}
		}
	}
	return zero, false
}

// tabsModel is a model with repo in tab titles on, in Ghostty, tracking
// a/one and b/two, whose checkouts are /src/one and /src/two. /src/three
// is a checkout of a repo that is not tracked. It returns the fake Ghostty
// the model talks to.
func tabsModel(t *testing.T) (model, *fakeGhostty) {
	t.Helper()
	m := newTestModel(t, []string{"a/one", "b/two"}, "")
	g := useGhostty(&m)
	m.env.checkout = func(d string) (string, string) {
		switch d {
		case "/src/one":
			return d, "a/one"
		case "/src/two":
			return d, "b/two"
		case "/src/three":
			return d, "c/three"
		}
		return "", ""
	}
	m.experimental.RepoInTabTitles = true
	return m, g
}

// syncWith hands the model the sessions running, and lands the tab sync
// that sets off, if any.
func syncWith(t *testing.T, m model, running map[string]claude.Live) (model, tabsMsg, bool) {
	t.Helper()
	m, cmd := send(m, runningMsg{running: running})
	msg, ok := runFor[tabsMsg](cmd)
	if ok {
		m, _ = send(m, msg)
	}
	return m, msg, ok
}

func TestOwnPrefixesAreTheRepoAndClaudesGlyph(t *testing.T) {
	got := ownPrefixes([]string{"prs", "one", "prs"})
	want := []string{"one ◐ ", "one ✳ ", "prs ◐ ", "prs ✳ "}
	if !slices.Equal(got, want) {
		t.Errorf("ownPrefixes = %q, want %q", got, want)
	}
	for _, p := range got {
		if strings.HasPrefix("✳ fix login", p) || strings.HasPrefix("◐ fix login", p) {
			t.Errorf("Claude's own title must not look like prs's: %q", p)
		}
	}
}

func TestRepoInTabTitlesIsSavedWhenToggled(t *testing.T) {
	m := newTestModel(t, []string{"a/one"}, "")
	m, _ = send(m, key("c"))
	if v := m.View(); !strings.Contains(v, "○ repo in tab titles") {
		t.Fatalf("the setting should be listed, off:\n%s", v)
	}
	m, _ = send(m, append(toSetting(tabsSetting), key(" "))...)
	if cfg, _, err := config.Load(); err != nil || !cfg.Experimental.RepoInTabTitles {
		t.Fatalf("turning it on should be saved: %+v %v", cfg.Experimental, err)
	}
	if strings.Contains(m.View(), "new colour") {
		t.Error("there are no colours to pick any more")
	}
}

func TestTabsOfSessionsInARepoStartWithItsName(t *testing.T) {
	m, g := tabsModel(t)
	running := map[string]claude.Live{
		"s1": {PID: 1, TTY: "/dev/ttys001", Dir: "/src/one", Name: "fix login", Busy: true},
		"s2": {PID: 2, TTY: "/dev/ttys002", Dir: "/src/two"},
		"s3": {PID: 3, TTY: "/dev/ttys003", Dir: "/src/three", Name: "elsewhere"},
		"s4": {PID: 4, TTY: "/dev/ttys004", Dir: "/tmp/notes", Name: "no repo"},
	}
	m, msg, ok := syncWith(t, m, running)
	want := map[string]string{
		"/dev/ttys001": "one ◐ fix login",
		"/dev/ttys002": "two ✳ Claude Code",
		"/dev/ttys003": "three ✳ elsewhere",
	}
	if !ok || !maps.Equal(titleTexts(msg.titles), want) {
		t.Fatalf("titles = %v, want %v: a session outside any checkout keeps Claude's own", titleTexts(msg.titles), want)
	}
	if len(g.titles) != 1 || !maps.Equal(g.titles[0], want) {
		t.Fatalf("Ghostty should be given the titles: %v", g.titles)
	}
	if !slices.Contains(g.ours, "one ✳ ") || !slices.Contains(g.ours, "two ◐ ") {
		t.Errorf("Ghostty should be told how the tracked repos' titles start: %q", g.ours)
	}

	m, _, _ = syncWith(t, m, running)
	if len(g.titles) != 1 {
		t.Error("titles that have not changed need nothing from Ghostty")
	}

	done := maps.Clone(running)
	l := done["s1"]
	l.Busy = false
	done["s1"] = l
	delete(done, "s3")
	m, _, _ = syncWith(t, m, done)
	if len(g.titles) != 2 || g.titles[1]["/dev/ttys001"] != "one ✳ fix login" {
		t.Fatalf("once Claude is done, its tab should say so: %v", g.titles)
	}
	if _, ok := g.titles[1]["/dev/ttys003"]; ok || !slices.Contains(g.ours, "three ✳ ") {
		t.Errorf("an ended session's title should be cleared, untracked repo or not: titles=%v ours=%q", g.titles[1], g.ours)
	}

	m, _ = send(m, key("c"))
	m, cmd := send(m, append(toSetting(tabsSetting), key(" "))...)
	msg, ok = runFor[tabsMsg](cmd)
	if !ok || len(msg.titles) != 0 {
		t.Fatalf("turning the setting off should give the tabs back: %v %v", ok, msg.titles)
	}
	if last := g.titles[len(g.titles)-1]; len(last) != 0 || !slices.Contains(g.ours, "one ✳ ") {
		t.Errorf("Ghostty should only clear the titles prs set: %v %q", last, g.ours)
	}
	m, _ = send(m, msg)
	if m.syncTabs() != nil {
		t.Error("with the tabs given back, there is nothing left to do")
	}
}

func TestTheFirstSyncClearsTitlesLeftBehind(t *testing.T) {
	m, g := tabsModel(t)
	syncWith(t, m, map[string]claude.Live{})
	if len(g.titles) != 1 || len(g.titles[0]) != 0 || !slices.Equal(g.ours, ownPrefixes([]string{"one", "two"})) {
		t.Errorf("with no sessions, the first sync should still clear titles an earlier prs left in the tracked repos: %+v", g)
	}
}

func TestASyncAskedForWhileOneRunsFollowsIt(t *testing.T) {
	m, _ := tabsModel(t)
	m, first := send(m, runningMsg{running: map[string]claude.Live{"s1": {TTY: "/dev/ttys001", Dir: "/src/one"}}})
	m, second := send(m, runningMsg{running: map[string]claude.Live{"s2": {TTY: "/dev/ttys002", Dir: "/src/two"}}})
	if _, ok := runFor[tabsMsg](second); ok {
		t.Fatal("a second sync should wait for the first")
	}
	msg, _ := runFor[tabsMsg](first)
	_, again := send(m, msg)
	msg, ok := runFor[tabsMsg](again)
	if !ok || !maps.Equal(titleTexts(msg.titles), map[string]string{"/dev/ttys002": "two ✳ Claude Code"}) {
		t.Errorf("the waiting sync should run once the first lands, with the latest sessions: %v", msg.titles)
	}
}

func TestAFailedSyncIsShownAndTriedAgain(t *testing.T) {
	m, g := tabsModel(t)
	g.err = errors.New("not allowed to send Apple events")
	running := map[string]claude.Live{"s1": {TTY: "/dev/ttys001", Dir: "/src/one"}}
	m, _, _ = syncWith(t, m, running)
	if m.actionErr == nil || !strings.Contains(m.actionErr.Error(), "could not name the ghostty tabs") {
		t.Fatalf("the failure should be shown: %v", m.actionErr)
	}
	if _, _, ok := syncWith(t, m, running); !ok {
		t.Error("the next poll should try again")
	}
}

func TestQuittingGivesTheTabsTheirTitlesBack(t *testing.T) {
	m, g := tabsModel(t)
	m.quitting()
	if g.calls() != 0 {
		t.Fatal("before any tab is named, quitting has nothing to give back")
	}
	m, _, _ = syncWith(t, m, map[string]claude.Live{"s1": {TTY: "/dev/ttys001", Dir: "/src/three"}})
	m.quitting()
	if len(g.titles) != 2 || len(g.titles[1]) != 0 || !slices.Contains(g.ours, "three ✳ ") {
		t.Errorf("quitting should clear every title prs set, untracked repo or not: %v %q", g.titles, g.ours)
	}
}

func TestRunningIsPolledWhileTabsAreNamed(t *testing.T) {
	m, _ := tabsModel(t)
	if !m.pollLive() {
		t.Error("tab titles follow every running session, so prs should poll with none in the list")
	}
	m.experimental.RepoInTabTitles = false
	if m.pollLive() {
		t.Error("with the setting off and nothing in the list, there is nothing to poll for")
	}
}

func TestTabsAreLeftAloneOutsideGhostty(t *testing.T) {
	m := newTestModel(t, []string{"a/one"}, "")
	m.experimental.RepoInTabTitles = true
	// The model is outside Ghostty: there is no Ghostty to call.
	if _, _, ok := syncWith(t, m, map[string]claude.Live{"s1": {TTY: "/dev/ttys001", Dir: "/src/one"}}); ok {
		t.Error("outside Ghostty there are no tabs to name")
	}
	if m.pollLive() {
		t.Error("outside Ghostty, the setting needs no polling")
	}
}
