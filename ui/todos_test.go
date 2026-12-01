package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/github"
)

// seedTodos writes todos to todos.json, as `prs todo add` would, and has m
// read them, as a refresh does.
func seedTodos(t *testing.T, m model, todos ...config.Todo) model {
	t.Helper()
	if err := config.SaveTodos(todos); err != nil {
		t.Fatal(err)
	}
	m, _ = send(m, m.fetchTodos()())
	return m
}

// savedTodos is what todos.json holds.
func savedTodos(t *testing.T) []config.Todo {
	t.Helper()
	todos, err := config.LoadTodos()
	if err != nil {
		t.Fatal(err)
	}
	return todos
}

// tagOf is the end of the line with text, where a todo's tag is.
func tagOf(t *testing.T, m model, text string) string {
	t.Helper()
	return strings.TrimRight(lineWith(t, m.View(), text), " ")
}

// inOrder fails the test unless view has each of parts, in that order.
func inOrder(t *testing.T, view string, parts ...string) {
	t.Helper()
	v, at := ansi.Strip(view), 0
	for _, p := range parts {
		i := strings.Index(v[at:], p)
		if i < 0 {
			t.Fatalf("expected %q, in the order %q, in:\n%s", p, parts, v)
		}
		at += i + len(p)
	}
}

// legendLines is the two lines of the key legend in m's view: the row's
// keys, then the ones that work anywhere.
func legendLines(m model) (row, global string) {
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	return strings.TrimSpace(lines[len(lines)-2]), strings.TrimSpace(lines[len(lines)-1])
}

// todoModel has todos on, Claude sessions off, and two repos with a PR
// each, and a todo in a/one noted three days ago. Its selectable rows are:
// 0 the todo heading, 1 the todo, 2 heading one, 3 #1, 4 heading two, 5
// #2.
func todoModel(t *testing.T) model {
	t.Helper()
	m := newTestModel(t, []string{"a/one", "a/two"}, "")
	m.experimental.Todos = true
	m, _ = send(m, refreshMsg{prs: []github.PR{
		{Number: 1, Title: "In one", Repo: "a/one", State: "OPEN"},
		{Number: 2, Title: "In two", Repo: "a/two", State: "OPEN"},
	}})
	return seedTodos(t, m, config.Todo{ID: "old", Repo: "A/One", Text: "bump the sdk", Added: time.Now().AddDate(0, 0, -3)})
}

func TestTodosAreListedAtTheTop(t *testing.T) {
	m := todoModel(t)
	inOrder(t, m.View(), "➤ todo\n", "One  bump the sdk", "todo 3d", "\n  one\n", "[#1]", "\n  two\n", "[#2]")
	if _, global := legendLines(m); !strings.Contains(global, "t todo") {
		t.Errorf("the legend should offer t:\n%s", global)
	}

	m.experimental.Todos = false
	m.syncList()
	if v := ansi.Strip(m.View()); strings.Contains(v, "todo") {
		t.Fatalf("with todos off they should not show:\n%s", v)
	}
	if m, _ = send(m, key("t")); m.mode != modeList {
		t.Error("with todos off t should do nothing")
	}
}

func TestAnEmptyTodoSectionStillShows(t *testing.T) {
	m := newTestModel(t, []string{"a/one", "a/two"}, "")
	m.experimental.Todos = true
	m, _ = send(m, refreshMsg{prs: []github.PR{{Number: 1, Title: "In one", Repo: "a/one", State: "OPEN"}}})
	inOrder(t, m.View(), "➤ todo\n", "nothing to do. t notes one", "\n  one\n", "[#1]")

	// With nothing done this week the history tab leaves it out.
	m.env.closedPRs = func([]string, time.Time) ([]github.PR, []github.RepoError) { return nil, nil }
	m, cmd := send(m, key("right"))
	refresh, _ := runForRefresh(cmd)
	m, _ = send(m, refresh)
	if v := ansi.Strip(m.View()); strings.Contains(v, "todo\n") || !strings.Contains(v, "nothing merged or closed") {
		t.Fatalf("the history tab should have no todo section with no todo done:\n%s", v)
	}
	if row, _ := legendLines(m); row != "" {
		t.Errorf("with no rows on screen there are no row keys: %q", row)
	}
}

func TestAnEmptyTodoSectionAboveNoPRs(t *testing.T) {
	m := newTestModel(t, []string{"a/one"}, "")
	m.experimental.Todos = true
	m, _ = send(m, refreshMsg{})
	inOrder(t, m.View(), "➤ todo\n", "nothing to do. t notes one", "no open pull requests")
	m = seedTodos(t, m, config.Todo{ID: "a", Repo: "a/one", Text: "bump the sdk", Added: time.Now()})
	inOrder(t, m.View(), "➤ todo\n", "one  bump the sdk", "no open pull requests")
}

func TestTNotesATodoInTheCursorsRepo(t *testing.T) {
	m := todoModel(t)
	m, _ = send(m, key("end"), key("t"))
	if m.mode != modeTodo || !strings.Contains(m.View(), "new todo in two:") {
		t.Fatalf("t on #2 should ask for a todo in two:\n%s", m.View())
	}
	m = typeIn(m, "reply to erik")
	m, _ = send(m, key("enter"))
	saved := savedTodos(t)
	if m.mode != modeList || len(saved) != 2 || saved[1].Repo != "a/two" || saved[1].Text != "reply to erik" || saved[1].ID == "" {
		t.Fatalf("enter should note the todo in a/two: %+v", saved)
	}
	if td, ok := m.selectedTodo(); !ok || td.ID != saved[1].ID {
		t.Errorf("the cursor should move to the new todo, got %+v", td)
	}
	inOrder(t, m.View(), "todo\n", "bump the sdk", "two  reply to erik", " todo\n", "\n  one\n")
}

func TestTOnTheTodoHeadingNotesOneInNoRepo(t *testing.T) {
	m := todoModel(t)
	m, _ = send(m, key("t"))
	if !strings.Contains(m.View(), "new todo: ") {
		t.Fatalf("t on the todo heading should ask for a todo in no repo:\n%s", m.View())
	}
	m = typeIn(m, "reply to erik")
	m, _ = send(m, key("enter"))
	if saved := savedTodos(t); len(saved) != 2 || saved[1].Repo != "" {
		t.Fatalf("the todo should be in no repo: %+v", saved)
	}
	// Its repo column is left blank.
	inOrder(t, m.View(), "One  bump the sdk", "\n  ➤      reply to erik")
}

func TestTodoPromptMovesReposAndGivesUp(t *testing.T) {
	m := todoModel(t)
	m, _ = send(m, key("down"), key("down"), key("t"))
	if !strings.Contains(m.View(), "new todo in one:") || !strings.Contains(m.View(), "tab next repo") {
		t.Fatalf("t on heading one should ask for a todo in one, and offer tab:\n%s", m.View())
	}
	for _, want := range []string{"new todo in two:", "new todo: ", "new todo in one:"} {
		if m, _ = send(m, key("tab")); !strings.Contains(m.View(), want) {
			t.Fatalf("tab should go through the repos, then none, to %q:\n%s", want, m.View())
		}
	}
	m, _ = send(m, key("esc"))
	if m.mode != modeList || strings.Contains(m.View(), "new todo") {
		t.Fatalf("esc should close the prompt:\n%s", m.View())
	}
	m, _ = send(m, key("t"), key("enter"))
	if m.mode != modeList || len(savedTodos(t)) != 1 {
		t.Fatalf("enter with nothing typed should note nothing: %+v", savedTodos(t))
	}
}

func TestTOnTheHistoryTabNotesATodoForTheOpenTab(t *testing.T) {
	m := todoModel(t)
	m.env.closedPRs = func([]string, time.Time) ([]github.PR, []github.RepoError) { return nil, nil }
	m, cmd := send(m, key("right"))
	refresh, _ := runForRefresh(cmd)
	m, _ = send(m, refresh, key("t"))
	m = typeIn(m, "reply to erik")
	m, _ = send(m, key("enter"))
	if saved := savedTodos(t); len(saved) != 2 || !strings.Contains(m.View(), `noted "reply to erik" on the open tab`) {
		t.Fatalf("t on the history tab should note a todo, and say where it is: %+v\n%s", saved, m.View())
	}
}

func TestXTicksATodoOffAndBack(t *testing.T) {
	m := todoModel(t)
	m, _ = send(m, key("down"))
	if row, _ := legendLines(m); row != "x done   e edit   d remove" {
		t.Errorf("without claude sessions, a todo's row should offer x, e and d: %q", row)
	}

	m, _ = send(m, key("x"))
	if saved := savedTodos(t); len(saved) != 1 || saved[0].Done.IsZero() {
		t.Fatalf("x should tick the todo off: %+v", saved)
	}
	if td, ok := m.selectedTodo(); !ok || td.ID != "old" || !strings.HasSuffix(tagOf(t, m, "bump the sdk"), "done") {
		t.Fatalf("a todo done today should stay where it was, as done:\n%s", m.View())
	}
	if row, _ := legendLines(m); row != "x reopen   e edit   d remove" {
		t.Errorf("a done todo's row should offer to reopen it: %q", row)
	}

	m, _ = send(m, key("x"))
	if saved := savedTodos(t); !saved[0].Done.IsZero() || !strings.HasSuffix(tagOf(t, m, "bump the sdk"), "todo 3d") {
		t.Fatalf("x again should take it up again: %+v", saved)
	}
}

func TestDoneTodosMoveToTheHistoryTab(t *testing.T) {
	m := todoModel(t)
	now := time.Now()
	m = seedTodos(t, m,
		config.Todo{ID: "today", Repo: "a/one", Text: "done today", Added: now.AddDate(0, 0, -2), Done: now},
		config.Todo{ID: "yesterday", Repo: "a/one", Text: "done yesterday", Added: now.AddDate(0, 0, -2), Done: now.AddDate(0, 0, -1)},
		config.Todo{ID: "stale", Repo: "a/two", Text: "done long ago", Added: now.AddDate(0, 0, -20), Done: now.AddDate(0, 0, -10)},
	)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "done today") || strings.Contains(v, "done yesterday") || strings.Contains(v, "done long ago") {
		t.Fatalf("the open tab should keep only today's done todos:\n%s", v)
	}

	m.env.closedPRs = func([]string, time.Time) ([]github.PR, []github.RepoError) { return nil, nil }
	m, cmd := send(m, key("right"))
	refresh, ok := runForRefresh(cmd)
	if !ok {
		t.Fatal("the history tab should load")
	}
	m, _ = send(m, refresh)
	inOrder(t, m.View(), "todo\n", "done today", "done yesterday", "\n  one\n")
	if strings.Contains(m.View(), "done long ago") {
		t.Fatalf("the history tab should leave out todos done before its window:\n%s", m.View())
	}

	// The todo heading, then today's and yesterday's.
	m, _ = send(m, key("down"), key("down"), key("x"))
	if v := ansi.Strip(m.View()); strings.Count(v, "done yesterday") != 1 || !strings.Contains(v, `"done yesterday" is back on the open tab`) {
		t.Fatalf("x should send yesterday's back to the open tab, and say so:\n%s", v)
	}
	saved := savedTodos(t)
	if i := slices.IndexFunc(saved, func(t config.Todo) bool { return t.ID == "yesterday" }); i < 0 || !saved[i].Done.IsZero() {
		t.Fatalf("yesterday's should be to do again: %+v", saved)
	}
	if slices.ContainsFunc(saved, func(t config.Todo) bool { return t.ID == "stale" }) {
		t.Errorf("a change should forget todos done before the history tab reaches back: %+v", saved)
	}
}

func TestEChangesATodo(t *testing.T) {
	m := todoModel(t)
	m, _ = send(m, key("down"), key("e"))
	if m.mode != modeTodo || !strings.Contains(ansi.Strip(m.View()), "todo in one: > bump the sdk") {
		t.Fatalf("e should open the prompt on the todo's text:\n%s", m.View())
	}
	m = typeIn(m, " to 2.0")
	m, _ = send(m, key("tab"), key("enter"))
	saved := savedTodos(t)
	if len(saved) != 1 || saved[0].Text != "bump the sdk to 2.0" || saved[0].Repo != "a/two" || saved[0].ID != "old" {
		t.Fatalf("enter should save the new text, in two: %+v", saved)
	}
	if td, ok := m.selectedTodo(); !ok || td.ID != "old" {
		t.Errorf("the cursor should stay on the todo, got %+v", td)
	}
	inOrder(t, m.View(), "two  bump the sdk to 2.0")
}

func TestDRemovesATodo(t *testing.T) {
	m := todoModel(t)
	m, _ = send(m, key("down"), key("d"))
	if saved := savedTodos(t); len(saved) != 0 {
		t.Fatalf("d should remove the todo: %+v", saved)
	}
	inOrder(t, m.View(), "todo\n", "nothing to do. t notes one", `removed "bump the sdk"`)
}

func TestChangesKeepTodosNotedElsewhere(t *testing.T) {
	m := todoModel(t)
	// `prs todo add` notes another while the list is open.
	other, _ := config.NewTodo("a/two", "noted by claude", time.Now())
	if err := config.SaveTodos(append(savedTodos(t), other)); err != nil {
		t.Fatal(err)
	}
	m, _ = send(m, key("down"), key("x"))
	saved := savedTodos(t)
	if len(saved) != 2 || saved[0].Done.IsZero() || saved[1].ID != other.ID {
		t.Fatalf("x should tick off its todo and keep the other: %+v", saved)
	}
	if !strings.Contains(m.View(), "noted by claude") {
		t.Errorf("the other todo should show too:\n%s", m.View())
	}
}

func TestARefreshShowsTodosNotedElsewhere(t *testing.T) {
	m := todoModel(t)
	stale := m.fetchTodos()
	m, _ = send(m, key("down"), key("x"))
	other, _ := config.NewTodo("a/two", "noted by claude", time.Now())
	if err := config.SaveTodos(append(savedTodos(t), other)); err != nil {
		t.Fatal(err)
	}
	if m, _ = send(m, stale()); strings.Contains(m.View(), "noted by claude") {
		t.Fatal("a read that started before a change should be dropped")
	}
	if m, _ = send(m, m.fetchTodos()()); !strings.Contains(m.View(), "noted by claude") {
		t.Fatalf("a fresh read should show the other todo:\n%s", m.View())
	}
	if !strings.HasSuffix(tagOf(t, m, "bump the sdk"), "done") {
		t.Error("and keep the change made here")
	}
}

// todoSessionModel is newSessionModel with todos on too, and a todo, which
// is selected: the rows are 0 the todo heading, 1 the todo, 2 heading one,
// 3 #1, 4 heading two, 5 #2.
func todoSessionModel(t *testing.T, todo config.Todo) model {
	t.Helper()
	m := newSessionModel(t)
	m.experimental.Todos = true
	m = seedTodos(t, m, todo)
	m, _ = send(m, key("down"))
	return m
}

func TestSStartsATodoAsAClaudeSession(t *testing.T) {
	m := todoSessionModel(t, config.Todo{ID: "t1", Repo: "a/two", Text: "bump the sdk", Added: time.Now()})
	g := useGhostty(&m)
	if row, _ := legendLines(m); row != "s start   x done   e edit   d remove" {
		t.Errorf("with claude sessions on, a todo's row should offer s first: %q", row)
	}

	m, _ = send(m, key("s"))
	if !strings.Contains(m.View(), `starting a claude session for "bump the sdk"`) {
		t.Fatalf("s should say it is starting a session:\n%s", m.View())
	}
	m, cmd := lookUp(m)
	if cmd == nil || len(m.sessions.started) != 1 {
		t.Fatal("the session should start once its folder is found")
	}
	cmd()
	s := m.sessions.started[0]
	if want := []string{"/work/two: claude --session-id " + s.ID + " --name 'bump the sdk'"}; !slices.Equal(g.tabs, want) {
		t.Errorf("s should start a session named after the todo: got %v, want %v", g.tabs, want)
	}
	if s.Repo != "a/two" || s.Name != "bump the sdk" || len(s.PRs) != 0 {
		t.Errorf("the session should be new work in a/two: %+v", s)
	}
	if saved := savedTodos(t); len(saved) != 0 {
		t.Fatalf("the session should take the todo's place: %+v", saved)
	}
	if row, ok := m.selectedRow(); !ok || row.session == nil || row.session.ID != s.ID {
		t.Fatalf("the cursor should follow it to the session's row, got %+v", row)
	}
	inOrder(t, m.View(), "nothing to do", "\n  two\n", "bump the sdk", "[#2]")
	if !hasSessionRow(m.View(), "bump the sdk", sessionMark) {
		t.Fatalf("the todo should now be a session in two:\n%s", ansi.Strip(m.View()))
	}
}

func TestSOnATodoWithoutACheckoutKeepsIt(t *testing.T) {
	m := todoSessionModel(t, config.Todo{ID: "t1", Repo: "a/one", Text: "bump the sdk", Added: time.Now()})
	g := useGhostty(&m)
	m, _ = send(m, key("s"))
	m, cmd := lookUp(m)
	if cmd != nil || g.calls() != 0 || len(m.sessions.started) != 0 || !strings.Contains(m.View(), "found no checkout of a/one on this machine") {
		t.Fatalf("with no checkout, s should only say so:\n%s", m.View())
	}
	if saved := savedTodos(t); len(saved) != 1 {
		t.Fatalf("the todo should stay: %+v", saved)
	}
}

func TestSOnADoneTodoOnlyExplainsItself(t *testing.T) {
	m := todoSessionModel(t, config.Todo{ID: "t1", Repo: "a/two", Text: "bump the sdk", Added: time.Now(), Done: time.Now()})
	if row, _ := legendLines(m); strings.Contains(row, "s start") {
		t.Errorf("a done todo should not offer s: %q", row)
	}
	m, cmd := send(m, key("s"))
	if cmd != nil || !strings.Contains(m.View(), `"bump the sdk" is done, x takes it up again`) {
		t.Fatalf("s on a done todo should only explain itself:\n%s", m.View())
	}
}

func TestSOnATodoInNoRepoOnlyExplainsItself(t *testing.T) {
	m := todoSessionModel(t, config.Todo{ID: "t1", Text: "reply to erik", Added: time.Now()})
	if row, _ := legendLines(m); strings.Contains(row, "s start") {
		t.Errorf("a todo in no repo should not offer s: %q", row)
	}
	m, cmd := send(m, key("s"))
	if cmd != nil || !strings.Contains(m.View(), `"reply to erik" is in no repo to start a session in; e and tab give it one`) {
		t.Fatalf("s on a todo in no repo should only explain itself:\n%s", m.View())
	}
}

func TestSOnATodoNeedsClaudeSessions(t *testing.T) {
	m := todoModel(t)
	m, _ = send(m, key("down"))
	m, cmd := send(m, key("s"))
	if cmd != nil || m.notice != "" || len(savedTodos(t)) != 1 {
		t.Fatal("without claude sessions, s on a todo should do nothing")
	}
}

func TestNOnATodoStartsNewWorkInItsRepo(t *testing.T) {
	m := todoSessionModel(t, config.Todo{ID: "t1", Repo: "a/two", Text: "bump the sdk", Added: time.Now()})
	m, _ = send(m, key("n"))
	if m.mode != modeNewSession || m.sessions.prompt.repo != "a/two" || m.sessions.prompt.todo != "" {
		t.Fatalf("n on a todo should start new work in its repo, not the todo: %+v", m.sessions.prompt)
	}
}

func TestTheGlobalKeysStayPutOnEveryRow(t *testing.T) {
	m := todoSessionModel(t, config.Todo{ID: "t1", Repo: "a/two", Text: "bump the sdk", Added: time.Now()})
	m.sessions.started = []config.Session{{ID: savedID, Repo: "a/one", Name: "fix login", Dir: "/work/one", Started: time.Now()}}
	m.syncList()
	m, _ = send(m, key("home"))
	want := "←/→ switch   ↑/↓ move   t todo   n repo   r refresh   c config"
	rows := map[string]bool{}
	for range m.cur().selectable {
		row, global := legendLines(m)
		if global != want {
			t.Errorf("the global line should never change, got %q on a row with %q", global, row)
		}
		rows[row] = true
		m, _ = send(m, key("down"))
	}
	for _, row := range []string{"", "s start   x done   e edit   d remove", "o open", "s open   d remove", "enter copy   o open   s claude   N pr"} {
		if !rows[row] {
			t.Errorf("expected a row with the keys %q, got %v", row, rows)
		}
	}
}

func TestTodoTags(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)
	for _, c := range []struct {
		added, done time.Time
		want        string
	}{
		{added: now.Add(-8 * time.Hour), want: "todo"},
		{added: time.Date(2026, 11, 30, 23, 0, 0, 0, time.Local), want: "todo 1d"},
		{added: now.AddDate(0, 0, -12), want: "todo 12d"},
		{added: now.AddDate(0, 0, -12), done: now, want: "done"},
	} {
		if got := todoTag(config.Todo{Added: c.added, Done: c.done}, now).text; got != c.want {
			t.Errorf("todo added %v, done %v: tag %q, want %q", c.added, c.done, got, c.want)
		}
	}
}

func TestDemoTodosStayInMemory(t *testing.T) {
	e := demoEnv()
	todos, _ := e.loadTodos()
	if len(todos) == 0 {
		t.Fatal("the demo should have todos")
	}
	todos = todos[:1]
	if err := e.saveTodos(todos); err != nil {
		t.Fatal(err)
	}
	if again, _ := e.loadTodos(); len(again) != 1 {
		t.Fatalf("the demo should keep what was saved, in memory: %+v", again)
	}
	if fresh, _ := demoEnv().loadTodos(); len(fresh) == 1 {
		t.Fatal("each demo should start afresh")
	}
}
