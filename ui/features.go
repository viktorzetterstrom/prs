package ui

import tea "github.com/charmbracelet/bubbletea"

// This file is where the rest of the list calls into the experimental
// features. Each feature keeps its state, messages, keys and drawing in a
// file of its own, such as todos.go for todos, and hooks into the list
// only through the functions here, so a new feature is a new file and a
// line in each hook it needs, and the list, config screen and footer stay
// as they are. A hook checks the feature's setting, so a feature that is
// off is left out.

// updateFeatures hands msg to the feature whose message it is, and reports
// whether one took it.
func (m *model) updateFeatures(msg tea.Msg) (tea.Cmd, bool) {
	for _, update := range []func(tea.Msg) (tea.Cmd, bool){
		m.updateTodos,
	} {
		if cmd, ok := update(msg); ok {
			return cmd, true
		}
	}
	return nil, false
}

// featureKey handles a key on the list that a feature owns, and reports
// whether one did: t, and x, e and d on a todo, with todos on.
func (m model) featureKey(key string) (tea.Model, tea.Cmd, bool) {
	if m.experimental.Todos {
		if next, cmd, ok := m.todoKey(key); ok {
			return next, cmd, true
		}
	}
	return m, nil, false
}

// featureModeKey handles a key while the list is in a feature's mode: t's
// or e's prompt. ok says it is.
func (m model) featureModeKey(msg tea.KeyMsg) (next tea.Model, cmd tea.Cmd, ok bool) {
	switch m.mode {
	case modeTodo:
		next, cmd = m.updateTodoPrompt(msg)
	default:
		return m, nil, false
	}
	return next, cmd, true
}

// featureOwnedRowKeys is the first line of the key legend when a feature
// owns the selected row, in place of a PR's actions: a todo's or the todo
// section heading's. ok says one does.
func (m model) featureOwnedRowKeys() (keys []string, ok bool) {
	return m.todoRowKeys()
}

// featureGlobalKeys is what features add to the second line of the key
// legend, the keys that work anywhere: t, with todos on.
func (m model) featureGlobalKeys() []string {
	var keys []string
	if m.experimental.Todos {
		keys = append(keys, m.todoKeys()...)
	}
	return keys
}

// featureFooter is the footer's line and key legend while the list is in
// a feature's mode: t's or e's prompt. ok says it is.
func (m model) featureFooter() (status string, keys []string, ok bool) {
	return m.todoFooter()
}

// featureRows is what features change about the list's rows on tab t
// (see syncOptions): with todos on, headings can be selected, and each
// tab starts with its todos.
func (m model) featureRows(t tab) syncOptions {
	var opts syncOptions
	if m.experimental.Todos {
		opts.headings = true
		opts.todos = m.todoSection(t)
	}
	return opts
}

// featureFetches is what features load along with a tab's PRs: the todos,
// with todos on.
func (m model) featureFetches() []tea.Cmd {
	var cmds []tea.Cmd
	if m.experimental.Todos {
		cmds = append(cmds, m.fetchTodos())
	}
	return cmds
}
