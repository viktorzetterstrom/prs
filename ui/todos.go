package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/github"
)

// This file is the experimental todos feature: things to do in a repo,
// noted with t and listed first in their repo, above its sessions and PRs,
// so they stay in sight. x ticks one off, e changes it and d removes it.
// With Claude sessions on, s starts a todo as a Claude session named after
// it, which takes its row, so a todo becomes a session, and the session
// in turn its PR. A todo done today stays on the open tab, dimmed, until
// the day is out, and the history tab lists those done within its window.
// The todos are kept in todos.json, which `prs todo add` writes too, so
// every change here reads the file afresh and changes only its own todo.

// todosState is what the todos feature keeps.
type todosState struct {
	// list is the todos as last read or written, and gen counts the
	// changes made to them here, so a read that started before one is
	// dropped.
	list []config.Todo
	gen  int
	// prompt is t's, or e's.
	prompt todoPrompt
}

// todoPrompt is t's prompt, or e's: the text typed so far, in input, the
// repo the todo is in, which tab changes, and editing, the ID of the todo
// e changes, or "" for a new one.
type todoPrompt struct {
	input   textinput.Model
	repo    string
	editing string
}

// todosMsg carries the todos fetchTodos read, at change gen.
type todosMsg struct {
	gen  int
	list []config.Todo
	err  error
}

// Todo rows: the tag after a todo still to do takes the attention yellow,
// as it is waiting on you, and one done is dimmed, with a green tag.
var (
	todoTagStyle     = lipgloss.NewStyle().Foreground(ghAttention)
	todoDoneTagStyle = lipgloss.NewStyle().Foreground(ghSuccess)
	todoDoneStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
)

// newTodosState is what the feature starts with: the todos in e's
// todos.json. A file that cannot be read starts it empty; the next change
// says why.
func newTodosState(e env) todosState {
	input := textinput.New()
	input.Placeholder = "what to do"
	input.CharLimit = 100
	input.Width = 50
	s := todosState{prompt: todoPrompt{input: input}}
	s.list, _ = e.loadTodos()
	return s
}

// fetchTodos reads the todos again, with each refresh, so one that `prs
// todo add` noted shows up.
func (m model) fetchTodos() tea.Cmd {
	load, gen := m.env.loadTodos, m.todos.gen
	return func() tea.Msg {
		list, err := load()
		return todosMsg{gen: gen, list: list, err: err}
	}
}

// updateTodos handles the feature's messages: todos read afresh replace
// the list, unless it has changed here since the read started, or the
// read failed, which leaves the list as it was.
func (m *model) updateTodos(msg tea.Msg) (tea.Cmd, bool) {
	todos, ok := msg.(todosMsg)
	if !ok {
		return nil, false
	}
	if todos.gen == m.todos.gen && todos.err == nil {
		m.todos.list = todos.list
		m.syncList()
	}
	return nil, true
}

// todoRows is the todos tab t lists, by lower-cased repo: on the open tab
// every todo still to do, and those done today, in the order they were
// noted, so ticking one off leaves it in place; on the history tab those
// done within its window, the most recently done first.
func (m model) todoRows(t tab) map[string][]*config.Todo {
	now := time.Now()
	var shown []*config.Todo
	for i := range m.todos.list {
		td := &m.todos.list[i]
		done := !td.Done.IsZero()
		if t == tabOpen && (!done || sameDay(td.Done, now)) || t == tabHistory && done && now.Sub(td.Done) < historyWindow {
			shown = append(shown, td)
		}
	}
	if t == tabHistory {
		slices.SortStableFunc(shown, func(a, b *config.Todo) int { return b.Done.Compare(a.Done) })
	}
	rows := map[string][]*config.Todo{}
	for _, td := range shown {
		repo := strings.ToLower(td.Repo)
		rows[repo] = append(rows[repo], td)
	}
	return rows
}

// sameDay reports whether a and b fall on the same day here.
func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Local().Date()
	by, bm, bd := b.Local().Date()
	return ay == by && am == bm && ad == bd
}

// daysSince is how many days here have begun since t: 0 on the day itself.
func daysSince(t, now time.Time) int {
	midnight := func(t time.Time) time.Time {
		y, m, d := t.Local().Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
	}
	// Rounded, as a day that changes the clock is not 24 hours long.
	return int(midnight(now).Sub(midnight(t)).Hours()/24 + 0.5)
}

// todoTag is what a todo's row shows where a session's shows its mark:
// todo, with how many days it has waited once it has, or done.
func todoTag(t config.Todo, now time.Time) sessionTag {
	if !t.Done.IsZero() {
		return sessionTag{"done", todoDoneTagStyle}
	}
	if days := daysSince(t.Added, now); days > 0 {
		return sessionTag{fmt.Sprintf("todo %dd", days), todoTagStyle}
	}
	return sessionTag{"todo", todoTagStyle}
}

// renderTodoRow draws a todo like a session started with n: its text, cut
// to end before the label column, and its tag in the column of the
// sessions' marks. A todo that is done is dimmed.
func renderTodoRow(t config.Todo, now time.Time, selected bool, layout rowLayout) string {
	title := fitTitle(t.Text, layout.labelCol-labelGap, layout)
	width := ansi.StringWidth(title)
	if !t.Done.IsZero() {
		title = todoDoneStyle.Render(title)
	}
	return selectable(labelAndTag(title, width, statusLabel{}, false, todoTag(t, now), layout), selected)
}

// selectedTodo is the todo under the cursor.
func (m model) selectedTodo() (config.Todo, bool) {
	if row, ok := m.selectedRow(); ok && row.todo != nil {
		return *row.todo, true
	}
	return config.Todo{}, false
}

// todoKey handles the feature's keys on the list: t notes a todo, on the
// open tab, and on a todo's row x ticks it off or takes it up again, e
// changes it, d removes it and, with Claude sessions on, s starts it as a
// session.
func (m model) todoKey(key string) (tea.Model, tea.Cmd, bool) {
	if key == "t" && m.tab == tabOpen {
		next, cmd := m.promptTodo(config.Todo{})
		return next, cmd, true
	}
	t, ok := m.selectedTodo()
	if !ok {
		return m, nil, false
	}
	m.copied, m.actionErr = false, nil
	switch key {
	case "x":
		m.toggleTodo(t)
	case "e":
		next, cmd := m.promptTodo(t)
		return next, cmd, true
	case "d":
		if m.changeTodos(func(list []config.Todo) []config.Todo {
			return slices.DeleteFunc(list, func(o config.Todo) bool { return o.ID == t.ID })
		}) {
			m.notice = fmt.Sprintf("removed %q", t.Text)
		}
	case "s":
		if !m.experimental.ClaudeSessions {
			return m, nil, false
		}
		if !t.Done.IsZero() {
			m.notice = fmt.Sprintf("%q is done, x takes it up again", t.Text)
			return m, nil, true
		}
		next, cmd := m.startTodo(t)
		return next, cmd, true
	default:
		return m, nil, false
	}
	return m, nil, true
}

// todoKeys is t in the list's legend, on the open tab, where todos are
// noted.
func (m model) todoKeys() []string {
	if m.tab != tabOpen {
		return nil
	}
	return []string{"t", "todo"}
}

// todoRowKeys is the legend's actions on a todo's row, in place of a PR's:
// s, with Claude sessions on, and x for one still to do, x for one done,
// and e and d for both, then t and n as on any row. ok says the cursor is
// on a todo.
func (m model) todoRowKeys() ([]string, bool) {
	t, ok := m.selectedTodo()
	if !ok {
		return nil, false
	}
	var keys []string
	switch {
	case !t.Done.IsZero():
		keys = append(keys, "x", "reopen")
	case m.experimental.ClaudeSessions:
		keys = append(keys, "s", "start", "x", "done")
	default:
		keys = append(keys, "x", "done")
	}
	keys = append(keys, "e", "edit", "d", "remove")
	keys = append(keys, m.todoKeys()...)
	if m.experimental.ClaudeSessions {
		keys = append(keys, "n", "repo")
	}
	return keys, true
}

// todoFooter is the footer's line and legend while t's or e's prompt is
// open. ok says one is.
func (m model) todoFooter() (string, []string, bool) {
	if m.mode != modeTodo {
		return "", nil, false
	}
	p := m.todos.prompt
	verb, what := "add", "new todo in "
	if p.editing != "" {
		verb, what = "save", "todo in "
	}
	keys := []string{"enter", verb, "esc", "cancel"}
	if len(m.repos) > 1 {
		keys = append(keys, "tab", "next repo")
	}
	prompt := what + github.PR{Repo: p.repo}.ShortRepo() + ": "
	return itemStyle.Render(prompt + p.input.View()), keys, true
}

// promptTodo opens t's prompt, for a new todo in the repo the cursor is
// in, or with t set e's, to change t. The repo is spelt as it is tracked,
// which a PR's or a todo's may not be.
func (m model) promptTodo(t config.Todo) (tea.Model, tea.Cmd) {
	repo := t.Repo
	if t.ID == "" {
		r, ok := m.selectedRepo()
		switch {
		case ok:
			repo = r
		case len(m.repos) > 0:
			repo = m.repos[0]
		default:
			m.notice = "track a repo first"
			return m, nil
		}
	}
	if i := slices.IndexFunc(m.repos, func(r string) bool { return strings.EqualFold(r, repo) }); i >= 0 {
		repo = m.repos[i]
	}
	m.todos.prompt.repo, m.todos.prompt.editing = repo, t.ID
	m.todos.prompt.input.SetValue(t.Text)
	m.todos.prompt.input.CursorEnd()
	m.mode = modeTodo
	return m, m.todos.prompt.input.Focus()
}

// updateTodoPrompt handles keys while t's or e's prompt is open: tab moves
// the todo to the next tracked repo, enter notes or saves it, and esc, or
// enter with nothing typed, gives up.
func (m model) updateTodoPrompt(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	p := &m.todos.prompt
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.mode = modeList
		p.input.Blur()
		return m, nil
	case "tab":
		if len(m.repos) > 1 {
			i := slices.IndexFunc(m.repos, func(r string) bool { return strings.EqualFold(r, p.repo) })
			p.repo = m.repos[(i+1)%len(m.repos)]
		}
		return m, nil
	case "enter":
		m.mode = modeList
		p.input.Blur()
		text, repo, id := strings.TrimSpace(p.input.Value()), p.repo, p.editing
		if text == "" {
			return m, nil
		}
		if id == "" {
			t, err := config.NewTodo(repo, text, time.Now())
			if err != nil {
				m.actionErr = fmt.Errorf("could not note the todo: %w", err)
				return m, nil
			}
			id = t.ID
			m.changeTodos(func(list []config.Todo) []config.Todo { return append(list, t) })
		} else {
			m.changeTodos(func(list []config.Todo) []config.Todo {
				for i := range list {
					if list[i].ID == id {
						list[i].Text, list[i].Repo = text, repo
					}
				}
				return list
			})
		}
		// Its row may have come in above the cursor, or moved repo.
		m.selectRowWhere(func(r listRow) bool { return r.todo != nil && r.todo.ID == id })
		return m, nil
	}
	var cmd tea.Cmd
	p.input, cmd = p.input.Update(msg)
	return m, cmd
}

// toggleTodo ticks t off, or takes it up again if it is done. On the
// history tab that moves it back to the open tab, which the footer says.
func (m *model) toggleTodo(t config.Todo) {
	now := time.Now()
	saved := m.changeTodos(func(list []config.Todo) []config.Todo {
		for i := range list {
			if list[i].ID != t.ID {
				continue
			}
			if list[i].Done.IsZero() {
				list[i].Done = now
			} else {
				list[i].Done = time.Time{}
			}
		}
		return list
	})
	if saved && m.tab == tabHistory && !t.Done.IsZero() {
		m.notice = fmt.Sprintf("%q is back on the open tab", t.Text)
	}
}

// startTodo is s on a todo: it starts a Claude session named after the
// todo, in its repo's checkout, as n does with the name typed, once the
// checkout is found. The session then takes the todo's place (see
// todoStarted).
func (m model) startTodo(t config.Todo) (tea.Model, tea.Cmd) {
	cmd := m.lookUpCheckout(t.Repo, "")
	m.sessions.prompt.prs, m.sessions.prompt.work = nil, ""
	m.sessions.prompt.name, m.sessions.prompt.todo, m.sessions.prompt.pending = t.Text, t.ID, true
	m.notice = fmt.Sprintf("starting a claude session for %q", t.Text)
	return m, cmd
}

// todoStarted forgets the todo whose ID is todoID, which the session
// sessionID was started for and now stands in for, and moves the cursor to
// the session's row if it was on the todo's.
func (m *model) todoStarted(todoID, sessionID string) {
	t, ok := m.selectedTodo()
	follow := ok && t.ID == todoID
	m.changeTodos(func(list []config.Todo) []config.Todo {
		return slices.DeleteFunc(list, func(o config.Todo) bool { return o.ID == todoID })
	})
	if follow {
		m.selectRowWhere(func(r listRow) bool { return r.session != nil && r.session.ID == sessionID })
	}
}

// changeTodos changes the todos through change, on the file as it is now
// rather than as prs last read it, so a todo `prs todo add` noted in the
// meantime is kept. Todos done longer ago than the history tab reaches
// back are forgotten on the way. It reports whether the change was saved.
func (m *model) changeTodos(change func([]config.Todo) []config.Todo) bool {
	list, err := m.env.loadTodos()
	if err != nil {
		m.actionErr = fmt.Errorf("could not read the todos: %w", err)
		return false
	}
	now := time.Now()
	list = slices.DeleteFunc(change(list), func(t config.Todo) bool {
		return !t.Done.IsZero() && now.Sub(t.Done) >= historyWindow
	})
	if err := m.env.saveTodos(list); err != nil {
		m.actionErr = fmt.Errorf("could not save the todos: %w", err)
		return false
	}
	m.todos.list = list
	m.todos.gen++
	m.syncList()
	return true
}

// selectRowWhere moves the cursor on the tab on screen to the first row
// match takes, if there is one.
func (m *model) selectRowWhere(match func(listRow) bool) {
	v := m.cur()
	for i, r := range v.selectable {
		if match(v.rows[r]) {
			v.cursor = i
			return
		}
	}
}
