package ui

import tea "github.com/charmbracelet/bubbletea"

// This file is where the rest of the list calls into the experimental
// features. Each feature keeps its state, messages, keys and drawing in a
// file of its own: session.go for Claude sessions, tabtitles.go for repo
// names in tab titles, and live.go for the running sessions both follow. It hooks into
// the list only through the functions here, so a new feature is a new file
// and a line in each hook it needs, and the list, config screen and
// footer stay as they are. A hook checks the feature's setting, so a
// feature that is off is left out.

// updateFeatures hands msg to the feature whose message it is, and reports
// whether one took it.
func (m *model) updateFeatures(msg tea.Msg) (tea.Cmd, bool) {
	for _, update := range []func(tea.Msg) (tea.Cmd, bool){
		m.updateLive,
		m.updateSessions,
		m.updateTabTitles,
	} {
		if cmd, ok := update(msg); ok {
			return cmd, true
		}
	}
	return nil, false
}

// featureKey handles a key on the list that a feature owns, and reports
// whether one did: s, n, N and d, with Claude sessions on.
func (m model) featureKey(key string) (tea.Model, tea.Cmd, bool) {
	if m.experimental.ClaudeSessions {
		if next, cmd, ok := m.sessionKey(key); ok {
			return next, cmd, true
		}
	}
	return m, nil, false
}

// featureKeys is what features add to the list's key legend, after the
// selected row's own actions: Claude sessions' keys.
func (m model) featureKeys() []string {
	if !m.experimental.ClaudeSessions {
		return nil
	}
	return m.sessionKeys()
}

// featureRowKeys is the selected row's actions when a feature owns the
// row, in place of the PR's: a session started with n. ok says one does.
func (m model) featureRowKeys() (keys []string, ok bool) {
	return m.sessionRowKeys()
}

// featureFooter is the footer's line and key legend while the list is in
// a feature's mode: n's prompt, or d's question. ok says it is.
func (m model) featureFooter() (status string, keys []string, ok bool) {
	return m.sessionFooter()
}

// featureRows is what features change about the list's rows on tab t
// (see syncOptions): with Claude sessions on, repo headings can be
// selected, and the open tab lists the sessions started with n.
func (m model) featureRows(t tab) syncOptions {
	if !m.experimental.ClaudeSessions {
		return syncOptions{}
	}
	return m.sessionRows(t)
}

// featureFetches is what features load along with a tab's PRs: the
// Claude sessions, with that feature on.
func (m model) featureFetches() []tea.Cmd {
	if !m.experimental.ClaudeSessions {
		return nil
	}
	return []tea.Cmd{m.fetchSessions()}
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
// now, so they are polled (see live.go): the list shows a running session,
// or the tabs are named after their repos.
func (m model) wantsLive() bool {
	running, _ := m.shownLive()
	return running || m.namingTabs()
}

// liveChanged tells the features that follow the running sessions that
// they were asked about again: the session marks move or stop, and the
// tabs' titles follow.
func (m *model) liveChanged() tea.Cmd {
	animate := m.animate()
	tabs := m.syncTabs()
	return tea.Batch(animate, tabs)
}

// configChanged tells the features the tracked repos or the settings
// changed, as they are saved: the tabs are named, or given their own
// titles back.
func (m *model) configChanged() tea.Cmd {
	return m.syncTabs()
}

// quitting lets the features tidy up as prs quits: the tabs get their own
// titles back.
func (m model) quitting() {
	m.clearTabs()
}
