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

// todoModel has todos on, Claude sessions off, and two repos with a PR
// each, and in a/one a todo noted three days ago. Its selectable rows are:
// 0 heading one, 1 the todo, 2 #1, 3 heading two, 4 #2.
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

func TestTodosAreListedFirstInTheirRepo(t *testing.T) {
	m := todoModel(t)
	v := ansi.Strip(m.View())
	one, todo, pr := strings.Index(v, "one\n"), strings.Index(v, "bump the sdk"), strings.Index(v, "[#1]")
	if one < 0 || !(one < todo && todo < pr) {
		t.Fatalf("the todo should be listed under one, above #1:\n%s", v)
	}
	if tag := tagOf(t, m, "bump the sdk"); !strings.HasSuffix(tag, "todo 3d") {
		t.Errorf("the todo should say how long it has waited: %q", tag)
	}
	if !strings.Contains(v, "t todo") {
		t.Errorf("the legend should offer t:\n%s", v)
	}

	m.experimental.Todos = false
	m.syncList()
	if v := ansi.Strip(m.View()); strings.Contains(v, "bump the sdk") || strings.Contains(v, "t todo") {
		t.Fatalf("with todos off they should not show:\n%s", v)
	}
	if m, _ = send(m, key("t")); m.mode != modeList {
		t.Error("with todos off t should do nothing")
	}
}

func TestTodosShowWithNoPRs(t *testing.T) {
	m := newTestModel(t, []string{"a/one"}, "")
	m.experimental.Todos = true
	m, _ = send(m, refreshMsg{})
	if !strings.Contains(m.View(), "no open pull requests.") {
		t.Fatalf("with nothing to list the list should say so:\n%s", m.View())
	}
	m = seedTodos(t, m, config.Todo{ID: "a", Repo: "a/one", Text: "bump the sdk", Added: time.Now()})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "➤ bump the sdk") || strings.Contains(v, "no open pull requests") {
		t.Fatalf("a todo should show, and be selected, with no PRs open:\n%s", v)
	}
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
		t.Errorf("the cursor should move to the new todo, which came in above it, got %+v", td)
	}
	v := ansi.Strip(m.View())
	two, todo, pr := strings.Index(v, "two\n"), strings.Index(v, "reply to erik"), strings.Index(v, "[#2]")
	if two < 0 || !(two < todo && todo < pr) || !strings.HasSuffix(tagOf(t, m, "reply to erik"), " todo") {
		t.Fatalf("the todo should be listed under two, above #2, as todo:\n%s", v)
	}
}

func TestTodoPromptMovesReposAndGivesUp(t *testing.T) {
	m := todoModel(t)
	m, _ = send(m, key("t"))
	if !strings.Contains(m.View(), "new todo in one:") || !strings.Contains(m.View(), "tab next repo") {
		t.Fatalf("t on heading one should ask for a todo in one, and offer tab:\n%s", m.View())
	}
	if m, _ = send(m, key("tab")); !strings.Contains(m.View(), "new todo in two:") {
		t.Fatalf("tab should move the todo to two:\n%s", m.View())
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

func TestXTicksATodoOffAndBack(t *testing.T) {
	m := todoModel(t)
	m, _ = send(m, key("down"))
	v := ansi.Strip(m.View())
	for _, want := range []string{"x done", "e edit", "d remove", "t todo"} {
		if !strings.Contains(v, want) {
			t.Errorf("a todo's legend should offer %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "s start") || strings.Contains(v, "enter copy") {
		t.Errorf("without claude sessions, a todo has no s, and nothing to copy:\n%s", v)
	}

	m, _ = send(m, key("x"))
	if saved := savedTodos(t); len(saved) != 1 || saved[0].Done.IsZero() {
		t.Fatalf("x should tick the todo off: %+v", saved)
	}
	if td, ok := m.selectedTodo(); !ok || td.ID != "old" || !strings.HasSuffix(tagOf(t, m, "bump the sdk"), "done") {
		t.Fatalf("a todo done today should stay where it was, as done:\n%s", m.View())
	}
	if !strings.Contains(ansi.Strip(m.View()), "x reopen") {
		t.Errorf("a done todo's legend should offer to reopen it:\n%s", ansi.Strip(m.View()))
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
	v := ansi.Strip(m.View())
	today, yesterday := strings.Index(v, "done today"), strings.Index(v, "done yesterday")
	if today < 0 || yesterday < today || strings.Contains(v, "done long ago") || strings.Contains(v, "t todo") {
		t.Fatalf("the history tab should list the week's done todos, the latest first, and not offer t:\n%s", v)
	}

	// Heading one, then today's and yesterday's.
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
		t.Errorf("the cursor should follow the todo to two, got %+v", td)
	}
	v := ansi.Strip(m.View())
	if two, todo := strings.Index(v, "two\n"), strings.Index(v, "bump the sdk to 2.0"); two < 0 || todo < two {
		t.Fatalf("the todo should be listed under two:\n%s", v)
	}
}

func TestDRemovesATodo(t *testing.T) {
	m := todoModel(t)
	m, _ = send(m, key("down"), key("d"))
	if saved := savedTodos(t); len(saved) != 0 {
		t.Fatalf("d should remove the todo: %+v", saved)
	}
	if v := ansi.Strip(m.View()); strings.Contains(v, "todo 3d") || !strings.Contains(v, `removed "bump the sdk"`) {
		t.Fatalf("the todo should be gone, and the footer say so:\n%s", v)
	}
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

func TestSStartsATodoAsAClaudeSession(t *testing.T) {
	m := newSessionModel(t)
	m.experimental.Todos = true
	g := useGhostty(&m)
	m = seedTodos(t, m, config.Todo{ID: "t1", Repo: "a/two", Text: "bump the sdk", Added: time.Now()})
	// Heading one, #1, heading two, then the todo.
	m, _ = send(m, key("down"), key("down"), key("down"))
	v := ansi.Strip(m.View())
	for _, want := range []string{"s start", "x done", "n repo"} {
		if !strings.Contains(v, want) {
			t.Errorf("with claude sessions on, a todo's legend should offer %q:\n%s", want, v)
		}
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
		t.Fatalf("the cursor should be on the session's row, got %+v", row)
	}
	if v := m.View(); !hasSessionRow(v, "bump the sdk", sessionMark) {
		t.Fatalf("the todo's row should now be the session's:\n%s", ansi.Strip(v))
	}
}

func TestSOnATodoWithoutACheckoutKeepsIt(t *testing.T) {
	m := newSessionModel(t)
	m.experimental.Todos = true
	g := useGhostty(&m)
	m = seedTodos(t, m, config.Todo{ID: "t1", Repo: "a/one", Text: "bump the sdk", Added: time.Now()})
	m, _ = send(m, key("down"), key("s"))
	m, cmd := lookUp(m)
	if cmd != nil || g.calls() != 0 || len(m.sessions.started) != 0 || !strings.Contains(m.View(), "found no checkout of a/one on this machine") {
		t.Fatalf("with no checkout, s should only say so:\n%s", m.View())
	}
	if saved := savedTodos(t); len(saved) != 1 {
		t.Fatalf("the todo should stay: %+v", saved)
	}
}

func TestSOnADoneTodoOnlyExplainsItself(t *testing.T) {
	m := newSessionModel(t)
	m.experimental.Todos = true
	m = seedTodos(t, m, config.Todo{ID: "t1", Repo: "a/two", Text: "bump the sdk", Added: time.Now(), Done: time.Now()})
	m, _ = send(m, key("down"), key("down"), key("down"))
	if strings.Contains(ansi.Strip(m.View()), "s start") {
		t.Errorf("a done todo should not offer s:\n%s", ansi.Strip(m.View()))
	}
	m, cmd := send(m, key("s"))
	if cmd != nil || !strings.Contains(m.View(), `"bump the sdk" is done, x takes it up again`) {
		t.Fatalf("s on a done todo should only explain itself:\n%s", m.View())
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
	m := newSessionModel(t)
	m.experimental.Todos = true
	m = seedTodos(t, m, config.Todo{ID: "t1", Repo: "a/two", Text: "bump the sdk", Added: time.Now()})
	m, _ = send(m, key("down"), key("down"), key("down"), key("n"))
	if m.mode != modeNewSession || m.sessions.prompt.repo != "a/two" || m.sessions.prompt.todo != "" {
		t.Fatalf("n on a todo should start new work in its repo, not the todo: %+v", m.sessions.prompt)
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
