package ui

import tea "github.com/charmbracelet/bubbletea"

// This file is where the rest of the list calls into the experimental
// features. Each feature keeps its state, messages, keys and drawing in a
// file of its own: session.go for Claude sessions, with live.go for asking
// which sessions run, and todos.go for todos. Each hooks into the list
// only through the functions here, so a new feature is a new file and a
// line in each hook it needs, and the list, config screen and footer stay
// as they are. A hook checks the feature's setting, so a feature that is
// off is left out.

// updateFeatures hands msg to the feature whose message it is, and reports
// whether one took it.
func (m *model) updateFeatures(msg tea.Msg) (tea.Cmd, bool) {
	for _, update := range []func(tea.Msg) (tea.Cmd, bool){
		m.updateLive,
		m.updateSessions,
		m.updateTodos,
	} {
		if cmd, ok := update(msg); ok {
			return cmd, true
		}
	}
	return nil, false
}

// featureKey handles a key on the list that a feature owns, and reports
// whether one did: t, and x, e, d and s on a todo, with todos on; s, n, N
// and d, with Claude sessions on. Todos go first, so their row's d and s
// are theirs.
func (m model) featureKey(key string) (tea.Model, tea.Cmd, bool) {
	if m.experimental.Todos {
		if next, cmd, ok := m.todoKey(key); ok {
			return next, cmd, true
		}
	}
	if m.experimental.ClaudeSessions {
		if next, cmd, ok := m.sessionKey(key); ok {
			return next, cmd, true
		}
	}
	return m, nil, false
}

// featureModeKey handles a key while the list is in a feature's mode: n's
// prompt, d's question, or t's prompt. ok says it is.
func (m model) featureModeKey(msg tea.KeyMsg) (next tea.Model, cmd tea.Cmd, ok bool) {
	switch m.mode {
	case modeNewSession:
		next, cmd = m.updateNewSession(msg)
	case modeConfirmRemove:
		next, cmd = m.updateConfirmRemove(msg)
	case modeTodo:
		next, cmd = m.updateTodoPrompt(msg)
	default:
		return m, nil, false
	}
	return next, cmd, true
}

// featureRowKeys is what features add to the first line of the key
// legend, after a PR's or a stack's own actions: s and N, with Claude
// sessions on.
func (m model) featureRowKeys() []string {
	if !m.experimental.ClaudeSessions {
		return nil
	}
	return m.sessionKeys()
}

// featureOwnedRowKeys is the first line of the key legend when a feature
// owns the selected row, in place of a PR's actions: a todo's or the todo
// section heading's, or a session's started with n. ok says one does.
func (m model) featureOwnedRowKeys() (keys []string, ok bool) {
	if keys, ok = m.todoRowKeys(); ok {
		return keys, ok
	}
	return m.sessionRowKeys()
}

// featureGlobalKeys is what features add to the second line of the key
// legend, the keys that work anywhere: t, with todos on, and n, with
// Claude sessions on.
func (m model) featureGlobalKeys() []string {
	var keys []string
	if m.experimental.Todos {
		keys = append(keys, m.todoKeys()...)
	}
	if m.experimental.ClaudeSessions {
		keys = append(keys, m.sessionGlobalKeys()...)
	}
	return keys
}

// featureFooter is the footer's line and key legend while the list is in
// a feature's mode: n's prompt, d's question, or t's prompt. ok says it
// is.
func (m model) featureFooter() (status string, keys []string, ok bool) {
	if status, keys, ok = m.todoFooter(); ok {
		return status, keys, ok
	}
	return m.sessionFooter()
}

// featureRows is what features change about the list's rows on tab t
// (see syncOptions): with Claude sessions or todos on, headings can be
// selected; the open tab lists the sessions started with n, and with
// todos on, each tab starts with its todos.
func (m model) featureRows(t tab) syncOptions {
	var opts syncOptions
	if m.experimental.ClaudeSessions {
		opts = m.sessionRows(t)
	}
	if m.experimental.Todos {
		opts.headings = true
		opts.todos = m.todoSection(t)
	}
	return opts
}

// featureFetches is what features load along with a tab's PRs: the
// Claude sessions and the todos, with those features on.
func (m model) featureFetches() []tea.Cmd {
	var cmds []tea.Cmd
	if m.experimental.ClaudeSessions {
		cmds = append(cmds, m.fetchSessions())
	}
	if m.experimental.Todos {
		cmds = append(cmds, m.fetchTodos())
	}
	return cmds
}

// prsArrived tells the features a tab's PRs came in, before the list is
// laid out again: the sessions started for PRs that are done are
// forgotten.
func (m *model) prsArrived(msg refreshMsg) {
	if msg.tab == tabOpen && len(msg.errs) == 0 && m.experimental.ClaudeSessions {
		m.forgetDone(msg.prs)
	}
}

// shownChanged tells the features the list on screen may show other rows,
// as after a fetch, a tab switch or leaving the config screen: a busy
// session that came into view starts its mark moving.
func (m *model) shownChanged() tea.Cmd { return m.animate() }

// wantsLive reports whether a feature follows the running sessions right
// now, so they are polled (see live.go): the list shows a running
// session.
func (m model) wantsLive() bool {
	running, _ := m.shownLive()
	return running
}

// liveChanged tells the features that follow the running sessions that
// they were asked about again: the session marks move or stop.
func (m *model) liveChanged() tea.Cmd {
	return m.animate()
}
