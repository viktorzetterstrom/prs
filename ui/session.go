package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/github"
)

// This file is the core of the experimental "claude sessions" feature:
// what it keeps, how it reads which sessions belong to which PRs, and how
// it hooks into the list. Its parts each have a file of their own:
// sessionmarks.go for the marks, sessionopen.go for s, sessionnew.go for n
// and N, and sessionremove.go for d. See package claude for where the
// sessions come from.

// sessionsState is what the Claude sessions feature keeps.
type sessionsState struct {
	// links is the sessions linked to each PR, started the sessions started
	// with n, kept in sessions.json, and info what their transcripts say,
	// by ID.
	links   map[claude.PRKey][]claude.Session
	started []config.Session
	info    map[string]claude.Session
	// frame is where the busy marks' animation is, and animating says its
	// frames are ticking.
	frame     int
	animating bool
	// prompt is n's, and removing the session d asks about removing.
	prompt   sessionPrompt
	removing config.Session
}

// sessionsMsg carries what fetchSessions found: the sessions linked to each
// PR, which sessions are running, and what the transcripts say about the
// sessions started with n, by ID.
type sessionsMsg struct {
	links   map[claude.PRKey][]claude.Session
	running map[string]claude.Live
	info    map[string]claude.Session
}

// refreshSessionsMsg asks for the sessions to be read again, a moment after
// one was opened, so its marker catches up without waiting for the next
// refresh.
type refreshSessionsMsg struct{}

// fetchSessions reads the PR links, asks which sessions are running, and
// looks up the sessions started with n. Whatever fails stays empty: the
// marks are a convenience, not worth an error on screen.
func (m model) fetchSessions() tea.Cmd {
	ix, started, runningNow := m.env.transcripts, m.startedIDs(), m.env.running
	return func() tea.Msg {
		running, _ := runningNow()
		return sessionsMsg{links: ix.Links(), running: running, info: ix.Find(started)}
	}
}

// newSessionsState is what the feature starts with: the sessions started
// with n, from e's sessions.json. A list that cannot be read starts empty;
// the next session started writes a fresh one.
func newSessionsState(e env) sessionsState {
	input := textinput.New()
	input.Placeholder = "name it, or leave empty"
	input.CharLimit = 100
	input.Width = 40
	s := sessionsState{prompt: sessionPrompt{input: input}}
	s.started, _ = e.loadSessions()
	return s
}

// sessionRows is what the feature changes about the list's rows on tab
// t: repo headings can be selected, so n can start a session in a repo
// with no PRs, and the open tab lists the sessions started with n for new
// work, by lower-cased repo. One started for a PR or a stack shows on its
// row instead.
func (m model) sessionRows(t tab) syncOptions {
	opts := syncOptions{headings: true}
	if t != tabOpen {
		return opts
	}
	opts.sessions = map[string][]*config.Session{}
	for i := range m.sessions.started {
		s := &m.sessions.started[i]
		if len(s.PRs) > 0 {
			continue
		}
		repo := strings.ToLower(s.Repo)
		opts.sessions[repo] = append(opts.sessions[repo], s)
	}
	return opts
}

// updateSessions handles the feature's messages.
func (m *model) updateSessions(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case sessionsMsg:
		m.applySessions(msg)
		return m.setRunning(msg.running), true

	case frameMsg:
		return m.nextFrameOrStop(), true

	case refreshSessionsMsg:
		if !m.experimental.ClaudeSessions {
			return nil, true
		}
		return m.fetchSessions(), true

	case sessionOpenedMsg:
		m.notice, m.actionErr = msg.notice, msg.err
		return afterOpening(), true

	case sessionRemovedMsg:
		switch {
		case msg.err != nil:
			m.actionErr = msg.err
		case msg.closed != "":
			m.notice = fmt.Sprintf("removed %q, stopped its claude session and closed its %s", msg.title, msg.closed)
		case msg.lingering:
			m.notice = fmt.Sprintf("removed %q and stopped its claude session, which has not exited yet, so its tab stays open", msg.title)
		case msg.stopped:
			m.notice = fmt.Sprintf("removed %q and stopped its claude session", msg.title)
		default:
			m.notice = fmt.Sprintf("removed %q", msg.title)
		}
		return afterOpening(), true

	case checkoutMsg:
		if msg.repo != m.sessions.prompt.repo {
			// A lookup for a repo tab has since moved away from.
			return nil, true
		}
		m.sessions.prompt.dir, m.sessions.prompt.found = msg.dir, true
		if m.sessions.prompt.pending {
			m.sessions.prompt.pending = false
			next, cmd := m.startSession()
			*m = next.(model)
			return cmd, true
		}
		return nil, true
	}
	return nil, false
}

// sessionKey handles the feature's keys on the list: s opens a session, n
// and N start one, and d removes one.
func (m model) sessionKey(key string) (tea.Model, tea.Cmd, bool) {
	m.copied, m.actionErr = false, nil
	var next tea.Model
	var cmd tea.Cmd
	switch key {
	case "s":
		next, cmd = m.openSession()
	case "n", "N":
		next, cmd = m.promptNewSession(key == "N")
	case "d":
		next, cmd = m.confirmRemove()
	default:
		return m, nil, false
	}
	return next, cmd, true
}

// sessionKeys is the feature's keys in the list's legend: s opens the
// session, n starts one for the repo, and, on a PR or a stack, N starts a
// fresh one for it.
func (m model) sessionKeys() []string {
	keys := []string{"s", "claude", "n", "repo"}
	if pr, ok := m.selectedWork(); ok {
		what := "pr"
		if pr.Stack != nil {
			what = "stack"
		}
		// The empty pair keeps r and c in a column of their own.
		keys = append(keys, "N", what, "", "")
	}
	return keys
}

// sessionRowKeys is the legend's actions on the row of a session started
// with n, which has no Slack line or page of its own. ok says the cursor
// is on one.
func (m model) sessionRowKeys() ([]string, bool) {
	if row, ok := m.selectedRow(); !ok || row.session == nil {
		return nil, false
	}
	// The empty pair keeps r and c in a column of their own.
	return []string{"s", "open", "n", "repo", "d", "remove", "", ""}, true
}

// sessionFooter is the footer's line and legend while n's prompt or d's
// question is open. ok says one is.
func (m model) sessionFooter() (string, []string, bool) {
	switch m.mode {
	case modeNewSession:
		keys := []string{"enter", "start", "esc", "cancel"}
		if len(m.repos) > 1 && m.sessions.prompt.work == "" {
			keys = append(keys, "tab", "next repo")
		}
		return itemStyle.Render(m.sessionPrompt() + m.sessions.prompt.input.View()), keys, true
	case modeConfirmRemove:
		return itemStyle.Render(m.removeQuestion()), []string{"y", "remove", "any other key", "keep"}, true
	}
	return "", nil, false
}

// startedIDs is the IDs of the sessions started with n.
func (m model) startedIDs() []string {
	ids := make([]string, len(m.sessions.started))
	for i, s := range m.sessions.started {
		ids[i] = s.ID
	}
	return ids
}

// applySessions takes in what fetchSessions found. A session started with n
// for new work that Claude Code has since linked to a PR is dropped from the
// list: its PR row carries its mark from now on. One started for open work
// stays, as Claude Code does not link it to that work.
func (m *model) applySessions(msg sessionsMsg) {
	m.sessions.links, m.sessions.info = msg.links, msg.info
	linked := map[string]bool{}
	for _, sessions := range msg.links {
		for _, s := range sessions {
			linked[s.ID] = true
		}
	}
	kept := m.sessions.started[:0:0]
	for _, s := range m.sessions.started {
		if len(s.PRs) > 0 || !linked[s.ID] {
			kept = append(kept, s)
		}
	}
	if len(kept) != len(m.sessions.started) {
		m.sessions.started = kept
		m.saveSessions()
	}
	m.syncList()
}

// forgetDone forgets each session started with n for open work once it is
// older than the history tab reaches back and none of its PRs is open any
// more, so sessions.json does not keep every PR's for ever. open is every
// open PR, from a fetch with no errors; a session in a repo no longer
// tracked is kept, as there is nothing to tell.
func (m *model) forgetDone(open []github.PR) {
	isOpen := map[claude.PRKey]bool{}
	for _, pr := range open {
		isOpen[claude.Key(pr.Repo, pr.Number)] = true
	}
	kept := m.sessions.started[:0:0]
	for _, s := range m.sessions.started {
		tracked := slices.ContainsFunc(m.repos, func(r string) bool { return strings.EqualFold(r, s.Repo) })
		stillOpen := slices.ContainsFunc(s.PRs, func(n int) bool { return isOpen[claude.Key(s.Repo, n)] })
		if len(s.PRs) == 0 || !tracked || stillOpen || time.Since(s.Started) < historyWindow {
			kept = append(kept, s)
		}
	}
	if len(kept) != len(m.sessions.started) {
		m.sessions.started = kept
		m.saveSessions()
	}
}

// saveSessions writes the sessions started with n.
func (m *model) saveSessions() {
	if err := m.env.saveSessions(m.sessions.started); err != nil {
		m.actionErr = fmt.Errorf("could not save the session list: %w", err)
	}
}

// prSession is the session prs offers for a PR: a running one if there is
// one, so s goes to it instead of opening a second copy, and otherwise the
// most recently updated.
type prSession struct {
	claude.Session
	live    claude.Live
	running bool
}

func (m model) sessionFor(pr github.PR) (prSession, bool) {
	if !m.experimental.ClaudeSessions {
		return prSession{}, false
	}
	sessions := m.sessionsFor(pr)
	if len(sessions) == 0 {
		return prSession{}, false
	}
	for _, s := range sessions {
		if l, ok := m.live.running[s.ID]; ok {
			return prSession{Session: s, live: l, running: true}, true
		}
	}
	return prSession{Session: sessions[0]}, true
}

// sessionsFor is every session of pr, the most recently updated first: the
// ones Claude Code linked to it and the ones started with n for it. A layer
// of a stack has the stack's sessions, those of every layer, since a stack
// is worked on in one session.
func (m model) sessionsFor(pr github.PR) []claude.Session {
	var sessions []claude.Session
	seen := map[string]bool{}
	add := func(s claude.Session) {
		if !seen[s.ID] {
			seen[s.ID] = true
			sessions = append(sessions, s)
		}
	}
	for _, p := range m.stackOf(pr) {
		for _, s := range m.sessions.links[claude.Key(p.Repo, p.Number)] {
			add(s)
		}
		for _, s := range m.sessions.started {
			if strings.EqualFold(s.Repo, p.Repo) && slices.Contains(s.PRs, p.Number) {
				add(m.startedSession(s))
			}
		}
	}
	slices.SortStableFunc(sessions, func(a, b claude.Session) int { return b.Updated.Compare(a.Updated) })
	return sessions
}

// stackOf is pr and, when it is a layer of a stack, the stack's other
// layers in the tab on screen, bottom first.
func (m model) stackOf(pr github.PR) []github.PR {
	layers := []github.PR{pr}
	if pr.Stack == nil {
		return layers
	}
	for _, p := range m.cur().prs {
		if p.Stack != nil && p.Repo == pr.Repo && p.Stack.Number == pr.Stack.Number && p.Number != pr.Number {
			layers = append(layers, p)
		}
	}
	slices.SortFunc(layers, func(a, b github.PR) int { return a.Stack.Position - b.Stack.Position })
	return layers
}

// startedSession is what is known of a session started with n: what its
// transcript says, or until it has one, what prs saved.
func (m model) startedSession(s config.Session) claude.Session {
	if info, ok := m.sessions.info[s.ID]; ok {
		return info
	}
	return claude.Session{ID: s.ID, Dir: s.Dir, Updated: s.Started, Title: s.Name, Named: s.Name != ""}
}

// sessionTitle is what a session started with n is called in the list: its
// name as Claude Code has it, which follows a /rename, or until the
// transcript says, the name it was given at n, or else the title Claude Code
// wrote for it.
func (m model) sessionTitle(s config.Session) string {
	info := m.sessions.info[s.ID]
	switch {
	case info.Named:
		return info.Title
	case s.Name != "":
		return s.Name
	case info.Title != "":
		return info.Title
	}
	return "new session"
}

// afterOpening refreshes the sessions a moment after one was opened: Claude
// needs a second to register as running.
func afterOpening() tea.Cmd {
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return refreshSessionsMsg{} })
}
