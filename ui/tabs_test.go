package ui

import (
	"errors"
	"maps"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/github"
)

// tabsSetting is where tab colours are among the experiments.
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

// tabsModel is a model with tab colours on, in Ghostty, tracking a/one and
// b/two, whose checkouts are /src/one and /src/two. /src/three is a
// checkout of a repo that is not tracked. The AppleScripts the model runs
// are recorded.
func tabsModel(t *testing.T) (model, *[]string) {
	t.Helper()
	m := newTestModel(t, []string{"a/one", "b/two"}, "")
	scripts := stubGhostty(t, true, "")
	orig := checkoutOf
	t.Cleanup(func() { checkoutOf = orig })
	checkoutOf = func(d string) (string, string) {
		switch d {
		case "/src/one":
			return d, "a/one"
		case "/src/two":
			// GitHub names are case-insensitive.
			return d, "B/Two"
		case "/src/three":
			return d, "c/three"
		}
		return "", ""
	}
	m.experimental.TabColours = true
	m.ensureColours()
	return m, scripts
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

func TestReposKeepTheirColoursAndShareOutTheRest(t *testing.T) {
	got := assignColours(
		[]string{"a/one", "B/Two", "c/three"},
		map[string]string{"b/two": "blue", "a/one": "no such colour", "gone/repo": "green"},
	)
	want := map[string]string{"b/two": "blue", "a/one": "green", "c/three": "purple"}
	if !maps.Equal(got, want) {
		t.Errorf("colours = %v, want %v: b/two keeps blue, and the untracked repo's green is free again", got, want)
	}

	var repos []string
	for i := range len(tabColours) + 1 {
		repos = append(repos, "o/r"+string(rune('a'+i)))
	}
	got = assignColours(repos, nil)
	seen := map[string]bool{}
	for _, r := range repos[:len(tabColours)] {
		seen[got[r]] = true
	}
	if len(seen) != len(tabColours) {
		t.Errorf("the first %d repos should each get a colour of their own: %v", len(tabColours), got)
	}
	if extra := got[repos[len(tabColours)]]; extra != tabColours[0].name {
		t.Errorf("once every colour is taken they go round again, from the first: got %q", extra)
	}
}

func TestANewColourIsOneNoOtherRepoHas(t *testing.T) {
	orig := pickColour
	t.Cleanup(func() { pickColour = orig })
	offered := 0
	pickColour = func(n int) int { offered = n; return n - 1 }

	got := newColour("A/One", map[string]string{"a/one": "blue", "b/two": "green"})
	if got != "brown" || offered != len(tabColours)-2 {
		t.Errorf("got %q of %d choices; want the last of the %d colours neither repo has", got, offered, len(tabColours)-2)
	}

	all := map[string]string{"a/one": "blue"}
	for i, c := range tabColours {
		all["o/r"+string(rune('a'+i))] = c.name
	}
	if got := newColour("a/one", all); got == "blue" || offered != len(tabColours)-1 {
		t.Errorf("with every colour taken, any but its own will do: got %q of %d", got, offered)
	}
}

func TestTabColoursShowOnTheConfigScreenAndRPicksANewOne(t *testing.T) {
	orig := pickColour
	t.Cleanup(func() { pickColour = orig })
	pickColour = func(n int) int { return n - 1 }

	m := newTestModel(t, []string{"a/one", "b/two"}, "c/three")
	m, _ = send(m, key("c"))
	if v := ansi.Strip(m.View()); !strings.Contains(v, "○ tab colours") || strings.Contains(v, "🔵") {
		t.Fatalf("tab colours should be listed, off, with no colours shown:\n%s", v)
	}

	m, _ = send(m, append(toSetting(tabsSetting), key(" "))...)
	cfg, _, err := config.Load()
	want := map[string]string{"a/one": "blue", "b/two": "green"}
	if err != nil || !cfg.Experimental.TabColours || !maps.Equal(cfg.Experimental.RepoColours, want) {
		t.Fatalf("turning tab colours on should give each tracked repo a colour and save them: %+v %v", cfg.Experimental, err)
	}
	v := ansi.Strip(m.View())
	for _, line := range []string{"✓ 🔵 a/one", "✓ 🟢 b/two", "○    c/three"} {
		if !strings.Contains(v, line) {
			t.Errorf("want %q, with untracked repos lined up with the tracked:\n%s", line, v)
		}
	}
	if strings.Contains(v, "new colour") {
		t.Error("r only works on a tracked repo, so the legend should not offer it on a setting")
	}

	m, _ = send(m, key("g"))
	if !strings.Contains(m.View(), "new colour") {
		t.Fatalf("on a tracked repo the legend should offer r:\n%s", m.View())
	}
	m, _ = send(m, key("r"))
	if m.repoDot("a/one") != "🟤" {
		t.Fatalf("r should give a/one a colour neither repo has; got %q", m.repoDot("a/one"))
	}
	if cfg, _, _ := config.Load(); cfg.Experimental.RepoColours["a/one"] != "brown" {
		t.Errorf("the new colour should be saved: %v", cfg.Experimental.RepoColours)
	}

	m, _ = send(m, key("down"), key("down"), key("r"))
	if m.repoDot("c/three") != "" {
		t.Error("r on an untracked repo should do nothing")
	}

	m, _ = send(m, key(" "))
	if m.repoDot("c/three") != "🔵" {
		t.Errorf("tracking a repo should give it the first free colour, blue, which a/one gave up; got %q", m.repoDot("c/three"))
	}
}

func TestRepoHeadingsShowTheirColour(t *testing.T) {
	m := newTestModel(t, []string{"a/one", "b/two"}, "")
	m.experimental.TabColours = true
	m.ensureColours()
	if v := ansi.Strip(m.View()); !strings.Contains(v, "🔵 one") || !strings.Contains(v, "🟢 two") {
		t.Errorf("the loading skeleton's headings should show their colours:\n%s", v)
	}

	m, _ = send(m, refreshMsg{prs: []github.PR{{Number: 1, Title: "A change", Repo: "a/one", State: "OPEN"}}})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "🔵 one") || !strings.Contains(v, "🟢 two") {
		t.Errorf("the list's headings should show their colours:\n%s", v)
	}

	m.experimental.TabColours = false
	if v := m.View(); strings.Contains(v, "🔵") {
		t.Errorf("with tab colours off, headings have no colour:\n%s", v)
	}
}

func TestTabsOfSessionsInTrackedReposGetTheirRepoColour(t *testing.T) {
	m, scripts := tabsModel(t)
	running := map[string]claude.Live{
		"s1": {PID: 1, TTY: "/dev/ttys001", Dir: "/src/one", Name: "fix login", Busy: true},
		"s2": {PID: 2, TTY: "/dev/ttys002", Dir: "/src/two"},
		"s3": {PID: 3, TTY: "/dev/ttys003", Dir: "/src/three", Name: "untracked"},
		"s4": {PID: 4, TTY: "/dev/ttys004", Dir: "/tmp/notes", Name: "no repo"},
	}
	m, msg, ok := syncWith(t, m, running)
	want := map[string]string{"/dev/ttys001": "🔵 ◐ fix login", "/dev/ttys002": "🟢 ✳ Claude Code"}
	if !ok || !maps.Equal(msg.titles, want) {
		t.Fatalf("titles = %v, want %v", msg.titles, want)
	}
	if len(*scripts) != 1 {
		t.Fatalf("want one AppleScript, got %d", len(*scripts))
	}
	script := (*scripts)[0]
	for _, s := range []string{`if y is "/dev/ttys001" then`, `set name override of s to "🔵 ◐ fix login"`, `o starts with "🟤 "`} {
		if !strings.Contains(script, s) {
			t.Errorf("the script should have %q:\n%s", s, script)
		}
	}
	if strings.Contains(script, "ttys003") || strings.Contains(script, "ttys004") {
		t.Errorf("sessions outside the tracked repos keep Claude's own titles:\n%s", script)
	}

	m, _, _ = syncWith(t, m, running)
	if len(*scripts) != 1 {
		t.Error("titles that have not changed need no AppleScript")
	}

	done := maps.Clone(running)
	l := done["s1"]
	l.Busy = false
	done["s1"] = l
	m, _, _ = syncWith(t, m, done)
	if len(*scripts) != 2 || !strings.Contains((*scripts)[1], `"🔵 ✳ fix login"`) {
		t.Fatalf("once Claude is done, its tab should say so: %v", *scripts)
	}

	m, _ = send(m, key("c"))
	m, cmd := send(m, append(toSetting(tabsSetting), key(" "))...)
	msg, ok = runFor[tabsMsg](cmd)
	if !ok || len(msg.titles) != 0 {
		t.Fatalf("turning tab colours off should give the tabs back: %v %v", ok, msg.titles)
	}
	if last := (*scripts)[len(*scripts)-1]; strings.Contains(last, "if y is") || !strings.Contains(last, `set name override of s to ""`) {
		t.Errorf("the script should only clear the titles prs set:\n%s", last)
	}
	m, _ = send(m, msg)
	if m.syncTabs() != nil {
		t.Error("with the tabs given back, there is nothing left to do")
	}
}

func TestTheFirstSyncClearsTitlesLeftBehind(t *testing.T) {
	m, scripts := tabsModel(t)
	syncWith(t, m, map[string]claude.Live{})
	if len(*scripts) != 1 || !strings.Contains((*scripts)[0], `set name override of s to ""`) {
		t.Errorf("with no sessions, the first sync should still clear titles an earlier prs left: %v", *scripts)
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
	if !ok || !maps.Equal(msg.titles, map[string]string{"/dev/ttys002": "🟢 ✳ Claude Code"}) {
		t.Errorf("the waiting sync should run once the first lands, with the latest sessions: %v", msg.titles)
	}
}

func TestAFailedSyncIsShownAndTriedAgain(t *testing.T) {
	m, _ := tabsModel(t)
	runAppleScript = func(string) (string, error) { return "", errors.New("not allowed to send Apple events") }
	running := map[string]claude.Live{"s1": {TTY: "/dev/ttys001", Dir: "/src/one"}}
	m, _, _ = syncWith(t, m, running)
	if m.actionErr == nil || !strings.Contains(m.actionErr.Error(), "could not colour the ghostty tabs") {
		t.Fatalf("the failure should be shown: %v", m.actionErr)
	}
	if _, _, ok := syncWith(t, m, running); !ok {
		t.Error("the next poll should try again")
	}
}

func TestQuittingGivesTheTabsTheirTitlesBack(t *testing.T) {
	m, scripts := tabsModel(t)
	m.clearTabs()
	if len(*scripts) != 0 {
		t.Fatal("before any tab is coloured, quitting has nothing to give back")
	}
	m, _, _ = syncWith(t, m, map[string]claude.Live{"s1": {TTY: "/dev/ttys001", Dir: "/src/one"}})
	m.clearTabs()
	if last := (*scripts)[len(*scripts)-1]; len(*scripts) != 2 || strings.Contains(last, "if y is") {
		t.Errorf("quitting should clear every title prs set: %v", *scripts)
	}
}

func TestRunningIsPolledWhileTabsAreColoured(t *testing.T) {
	m, _ := tabsModel(t)
	if !m.pollLive() {
		t.Error("tab colours follow every running session, so prs should poll with none in the list")
	}
	m.experimental.TabColours = false
	if m.pollLive() {
		t.Error("with tab colours off and nothing in the list, there is nothing to poll for")
	}
}

func TestTabsAreLeftAloneOutsideGhostty(t *testing.T) {
	m := newTestModel(t, []string{"a/one"}, "")
	m.experimental.TabColours = true
	m.ensureColours()
	// refuseGhostty fails the test on any AppleScript.
	if _, _, ok := syncWith(t, m, map[string]claude.Live{"s1": {TTY: "/dev/ttys001", Dir: "/src/one"}}); ok {
		t.Error("outside Ghostty there are no tabs to colour")
	}
	if m.pollLive() {
		t.Error("outside Ghostty, tab colours need no polling")
	}
}
