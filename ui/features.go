package ui

import tea "github.com/charmbracelet/bubbletea"

// This file is where the rest of the list calls into the experimental
// features. Each feature keeps its state, messages, keys and drawing in a
// file of its own: session.go for Claude sessions, tabcolours.go for tab
// colours, and live.go for the running sessions both follow. It hooks into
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
		m.updateTabColours,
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
// or the tabs are coloured.
func (m model) wantsLive() bool {
	running, _ := m.shownLive()
	return running || m.colouringTabs()
}

// liveChanged tells the features that follow the running sessions that
// they were asked about again: the session marks move or stop, and the
// tabs are coloured to match.
func (m *model) liveChanged() tea.Cmd {
	animate := m.animate()
	tabs := m.syncTabs()
	return tea.Batch(animate, tabs)
}

// configChanged tells the features the tracked repos or the settings
// changed, before they are saved: a newly tracked repo gets a colour, and
// the tabs follow.
func (m *model) configChanged() tea.Cmd {
	m.ensureColours()
	return m.syncTabs()
}

// repoHeading is how a repo's heading in the list reads: its name, after
// its colour with tab colours on.
func (m model) repoHeading(repo, name string) string {
	return withDot(m.repoDot(repo), name)
}

// configRepoName is how a repo reads on the config screen, after its
// checkmark: its name, after its colour with tab colours on.
func (m model) configRepoName(repo string) string {
	return m.colouredRepoName(repo)
}

// configKey handles a key on the config screen that a feature owns, and
// reports whether one did: r, with tab colours on.
func (m *model) configKey(key string) (tea.Cmd, bool) {
	return m.recolourKey(key)
}

// configKeys is what features add to the config screen's key legend.
func (m model) configKeys() []string {
	return m.recolourKeys()
}

// quitting lets the features tidy up as prs quits: the tabs get their own
// titles back.
func (m model) quitting() {
	m.clearTabs()
}
