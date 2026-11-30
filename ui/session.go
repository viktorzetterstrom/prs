package ui

import (
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/ghostty"
	"github.com/viktorzetterstrom/prs/github"
)

// This file is the experimental "claude sessions" feature: PRs that have a
// Claude Code session get a mark, and s opens that session. See package
// claude for where the sessions come from.

// sessionsState is what the Claude sessions feature keeps.
type sessionsState struct {
	// index reads the session transcripts, links is the sessions linked to
	// each PR, started the sessions started with n, kept in sessions.json,
	// and info what their transcripts say, by ID.
	index   *claude.Index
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

// sessionPrompt is n's prompt: the name typed so far, in input, the repo
// the new session starts in, and its checkout, dir, which findCheckout
// looks up while the name is typed, in prefer first. found says the lookup
// for repo is done, and pending that enter came first, so the session
// starts as soon as it is, named name. For a fresh session for a PR or a
// stack, prs is their numbers and work what the prompt calls them; both
// are empty for new work.
type sessionPrompt struct {
	input   textinput.Model
	repo    string
	prefer  string
	dir     string
	found   bool
	pending bool
	name    string
	prs     []int
	work    string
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

// sessionOpenedMsg reports how opening a session went.
type sessionOpenedMsg struct {
	notice string
	err    error
}

// fetchSessions reads the PR links, asks which sessions are running, and
// looks up the sessions started with n. Whatever fails stays empty: the
// marks are a convenience, not worth an error on screen.
func (m model) fetchSessions() tea.Cmd {
	ix, started, runningNow := m.sessions.index, m.startedIDs(), m.env.running
	return func() tea.Msg {
		if github.DemoMode {
			return demoSessions()
		}
		running, _ := runningNow()
		return sessionsMsg{links: ix.Links(), running: running, info: ix.Find(started)}
	}
}

// newSessionsState is what the feature starts with: the sessions started
// with n, from sessions.json, except in demo mode, which reads nothing. A
// list that cannot be read starts empty; the next session started writes a
// fresh one.
func newSessionsState() sessionsState {
	input := textinput.New()
	input.Placeholder = "name it, or leave empty"
	input.CharLimit = 100
	input.Width = 40
	s := sessionsState{index: claude.NewIndex(), prompt: sessionPrompt{input: input}}
	if !github.DemoMode {
		s.started, _ = config.LoadSessions()
	}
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

// saveSessions writes the sessions started with n, except in demo mode,
// which never writes anything.
func (m *model) saveSessions() {
	if github.DemoMode {
		return
	}
	if err := config.SaveSessions(m.sessions.started); err != nil {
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

// sessionTag is what a PR's row shows about its Claude session, after the
// status label: one mark, whose colour says how the session is doing. The
// zero value shows nothing.
type sessionTag struct {
	text  string
	style lipgloss.Style
}

// The mark's colours. A session asking for something gets GitHub's
// attention yellow, as the queued label does: something you are waited on
// for.
var (
	sessionSavedStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	sessionIdleStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	sessionAskingStyle  = lipgloss.NewStyle().Foreground(ghAttention).Bold(true)
	sessionWorkingStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("173")).Bold(true)
)

// sessionMark is the mark a PR with a session gets: the asterisk Claude
// Code itself shows.
const sessionMark = "✻"

// sessionFrames is the mark while Claude is busy: Claude Code's own
// spinner, which swells from · to ✽ and back. It starts on sessionMark, so
// the mark only starts to move. Every frame is one cell wide, so the column
// stays put.
var sessionFrames = []string{"✻", "✽", "✻", "✶", "✳", "✢", "·", "✢", "✳", "✶"}

// frameInterval is how long each frame shows, as in Claude Code.
const frameInterval = 120 * time.Millisecond

// busyTag is the mark of a session Claude is busy in, on the frame the
// animation is at.
func (m model) busyTag() sessionTag {
	return sessionTag{sessionFrames[m.sessions.frame%len(sessionFrames)], sessionWorkingStyle}
}

// sessionTag is the mark of the PR's session, if it has one.
func (m model) sessionTag(pr github.PR) sessionTag {
	s, ok := m.sessionFor(pr)
	if !ok {
		return sessionTag{}
	}
	return m.liveTag(s.live, s.running)
}

// liveTag is a session's mark: orange and animated while Claude is busy in
// it, yellow while it has stopped to ask for something, white while it
// waits for the next message, and dim when it is not running but can be
// resumed.
func (m model) liveTag(l claude.Live, running bool) sessionTag {
	switch {
	case running && l.Busy:
		return m.busyTag()
	case running && l.Waiting:
		return sessionTag{sessionMark, sessionAskingStyle}
	case running:
		return sessionTag{sessionMark, sessionIdleStyle}
	}
	return sessionTag{sessionMark, sessionSavedStyle}
}

var sessionID = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)

// openSession is what s does: it opens the session of the PR, or the
// session row, under the cursor.
func (m model) openSession() (tea.Model, tea.Cmd) {
	row, ok := m.selectedRow()
	if ok && row.session != nil {
		s := prSession{Session: claude.Session{ID: row.session.ID, Dir: row.session.Dir}}
		if l, ok := m.live.running[row.session.ID]; ok {
			s.live, s.running = l, true
		}
		return m.open(s, fmt.Sprintf("%q", m.sessionTitle(*row.session)))
	}
	pr, ok := m.selectedWork()
	if !ok {
		m.notice = "claude sessions open from a pr's, a stack's or a session's row"
		return m, nil
	}
	s, ok := m.sessionFor(pr)
	if !ok {
		m.notice = fmt.Sprintf("no claude session for %s", m.workName(pr))
		return m, nil
	}
	return m.open(s, m.workName(pr)+"'s claude session")
}

// selectedWork is the PR under the cursor, or on a stack's header its
// bottom layer, which stands for the stack.
func (m model) selectedWork() (github.PR, bool) {
	if row, ok := m.selectedRow(); ok && row.stack != nil {
		return row.stack[0], true
	}
	return m.selectedPR()
}

// workName is what notices call pr's work: the PR, or its stack.
func (m model) workName(pr github.PR) string {
	if pr.Stack != nil {
		return fmt.Sprintf("#%d's stack", m.stackOf(pr)[0].Number)
	}
	return fmt.Sprintf("#%d", pr.Number)
}

// open opens session s, which notices call what. In Ghostty it goes to the
// tab the session runs in, or opens a new tab that resumes it. Elsewhere it
// resumes the session in this terminal, and the list comes back when Claude
// exits; a session already running in another terminal is left alone there.
func (m model) open(s prSession, what string) (tea.Model, tea.Cmd) {
	switch {
	case github.DemoMode:
		m.notice = "demo mode: s would open " + what
		return m, nil
	case !sessionID.MatchString(s.ID):
		m.actionErr = fmt.Errorf("unexpected claude session id %q", s.ID)
		return m, nil
	case m.env.ghostty != nil:
		return m, openInGhostty(m.env.ghostty, s, what)
	case s.running:
		m.notice = fmt.Sprintf("%s is already open in %s", what, s.live.TTY)
		return m, nil
	}
	if _, err := os.Stat(s.Dir); err != nil {
		m.actionErr = fmt.Errorf("the session's folder is gone: %s", s.Dir)
		return m, nil
	}
	return m, runHere(s.Dir, "--resume", s.ID)
}

// openInGhostty switches to the Ghostty tab a running session is in, found
// by its terminal, or opens a new tab in the session's folder that resumes
// it. Notices call the session what.
func openInGhostty(g terminal, s prSession, what string) tea.Cmd {
	return func() tea.Msg {
		if s.running {
			found, err := g.Focus(s.live.TTY)
			switch {
			case err != nil:
				return sessionOpenedMsg{err: fmt.Errorf("could not switch to the session's tab: %w", err)}
			case !found:
				return sessionOpenedMsg{notice: fmt.Sprintf("%s is open in %s, outside ghostty", what, s.live.TTY)}
			}
			return sessionOpenedMsg{}
		}
		if _, err := os.Stat(s.Dir); err != nil {
			return sessionOpenedMsg{err: fmt.Errorf("the session's folder is gone: %s", s.Dir)}
		}
		return openTab(g, s.Dir, "claude --resume "+s.ID)
	}
}

// openTab opens a Ghostty tab in dir that runs command, and reports how it
// went.
func openTab(g terminal, dir, command string) tea.Msg {
	if err := g.NewTab(dir, command); err != nil {
		return sessionOpenedMsg{err: fmt.Errorf("could not open a ghostty tab: %w", err)}
	}
	return sessionOpenedMsg{}
}

// runHere hands this terminal to claude, run with args in dir, and gives it
// back to the list when Claude exits.
func runHere(dir string, args ...string) tea.Cmd {
	cmd := exec.Command("claude", args...)
	cmd.Dir = dir
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		if err != nil {
			err = fmt.Errorf("claude: %w", err)
		}
		return sessionOpenedMsg{err: err}
	})
}

// checkoutMsg says where a new session in repo starts: dir, the checkout
// findCheckout found, or "" when there is none.
type checkoutMsg struct {
	repo, dir string
}

// findCheckout looks for a local checkout of repo, for a new session: first
// prefer, the folder of the session a fresh one replaces, unless it is "",
// then the directory prs was started in, then the directories Claude
// sessions ran in, the most recently used first, and last a directory named
// after the repo beside each of those, since repos tend to be cloned side
// by side. Each is asked for its git origin, with checkoutOf, which is
// quick and needs no network.
func findCheckout(repo, prefer string, ix *claude.Index, checkoutOf func(string) (string, string)) tea.Cmd {
	return func() tea.Msg {
		dirs := ix.Dirs()
		if wd, err := os.Getwd(); err == nil {
			dirs = append([]string{wd}, dirs...)
		}
		if prefer != "" {
			dirs = append([]string{prefer}, dirs...)
		}
		_, repoName, _ := strings.Cut(repo, "/")
		var siblings []string
		seen := map[string]bool{}
		for _, d := range dirs {
			root, r := checkoutOf(d)
			if root == "" {
				continue
			}
			if strings.EqualFold(r, repo) {
				return checkoutMsg{repo: repo, dir: root}
			}
			if s := filepath.Join(filepath.Dir(root), repoName); !seen[s] {
				seen[s] = true
				siblings = append(siblings, s)
			}
		}
		for _, s := range siblings {
			if root, r := checkoutOf(s); root != "" && strings.EqualFold(r, repo) {
				return checkoutMsg{repo: repo, dir: root}
			}
		}
		return checkoutMsg{repo: repo}
	}
}

// promptNewSession is what n does, and N when fresh is set: it asks for a
// name for a new session and starts looking up its checkout while the name
// is typed. n starts new work in the repo the cursor is in. N starts a fresh
// session for the PR or stack under the cursor, to replace one grown stale,
// in the folder of its current session if that is still a checkout of the
// repo.
func (m model) promptNewSession(fresh bool) (tea.Model, tea.Cmd) {
	if len(m.repos) == 0 {
		m.notice = "track a repo first"
		return m, nil
	}
	repo, prefer := m.repos[0], ""
	m.sessions.prompt.prs, m.sessions.prompt.work = nil, ""
	if fresh {
		pr, ok := m.selectedWork()
		if !ok {
			m.notice = "N starts a fresh claude session for a pr or a stack"
			return m, nil
		}
		repo, m.sessions.prompt.work = pr.Repo, m.workName(pr)
		for _, p := range m.stackOf(pr) {
			m.sessions.prompt.prs = append(m.sessions.prompt.prs, p.Number)
		}
		if s, ok := m.sessionFor(pr); ok {
			prefer = s.Dir
		}
	} else if row, ok := m.selectedRow(); ok {
		switch {
		case row.heading != "":
			repo = row.repo
		case row.session != nil:
			repo = row.session.Repo
		default:
			pr, _ := m.selectedWork()
			repo = pr.Repo
		}
	}
	m.mode = modeNewSession
	m.sessions.prompt.input.SetValue("")
	return m, tea.Batch(m.sessions.prompt.input.Focus(), m.lookUpCheckout(repo, prefer))
}

// lookUpCheckout points the new session at repo and starts looking for its
// checkout, in prefer first unless it is "".
func (m *model) lookUpCheckout(repo, prefer string) tea.Cmd {
	m.sessions.prompt.repo, m.sessions.prompt.prefer, m.sessions.prompt.dir, m.sessions.prompt.found, m.sessions.prompt.pending = repo, prefer, "", false, false
	return findCheckout(repo, prefer, m.sessions.index, m.env.checkout)
}

// sessionPrompt is n's prompt, before the name typed so far.
func (m model) sessionPrompt() string {
	if m.sessions.prompt.work != "" {
		return "new claude session for " + m.sessions.prompt.work + " in " + m.sessionWhere() + ": "
	}
	return "new claude session in " + m.sessionWhere() + ": "
}

// sessionWhere is where n's prompt says the session will start: the
// checkout's folder once it is known.
func (m model) sessionWhere() string {
	short := github.PR{Repo: m.sessions.prompt.repo}.ShortRepo()
	switch {
	case !m.sessions.prompt.found:
		return short + " (finding its folder…)"
	case m.sessions.prompt.dir == "":
		return short + " (no checkout found)"
	}
	return tildePath(m.sessions.prompt.dir)
}

// tildePath writes a path in the home directory as ~/….
func tildePath(path string) string {
	if home, err := os.UserHomeDir(); err == nil {
		if rest, ok := strings.CutPrefix(path, home); ok && (rest == "" || strings.HasPrefix(rest, "/")) {
			return "~" + rest
		}
	}
	return path
}

// updateNewSession handles keys while n's prompt is open: tab moves a
// session for new work to the next tracked repo, enter starts it, esc gives
// up.
func (m model) updateNewSession(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.mode = modeList
		m.sessions.prompt.input.Blur()
		return m, nil
	case "tab":
		if m.sessions.prompt.work != "" {
			// A session for a PR or a stack starts in its repo.
			return m, nil
		}
		i := slices.Index(m.repos, m.sessions.prompt.repo)
		return m, m.lookUpCheckout(m.repos[(i+1)%len(m.repos)], "")
	case "enter":
		m.mode = modeList
		m.sessions.prompt.input.Blur()
		m.sessions.prompt.name = strings.TrimSpace(m.sessions.prompt.input.Value())
		if github.DemoMode {
			if m.sessions.prompt.work != "" {
				m.notice = "demo mode: n would start a fresh claude session for " + m.sessions.prompt.work
			} else {
				m.notice = fmt.Sprintf("demo mode: n would start a claude session in %s", m.sessions.prompt.repo)
			}
			return m, nil
		}
		if !m.sessions.prompt.found {
			m.sessions.prompt.pending = true
			return m, nil
		}
		return m.startSession()
	}
	var cmd tea.Cmd
	m.sessions.prompt.input, cmd = m.sessions.prompt.input.Update(msg)
	return m, cmd
}

// startSession starts the session n's prompt set up, in its checkout and
// named unless the name was left empty: in a Ghostty tab of its own, or else
// in this terminal. It gives the session an ID of its own choosing and
// remembers it, with the PRs it is for, so the list can show it: on its own
// row until it has a PR, or on its PR's or stack's.
func (m model) startSession() (tea.Model, tea.Cmd) {
	dir, name := m.sessions.prompt.dir, m.sessions.prompt.name
	if dir == "" {
		m.notice = fmt.Sprintf("found no checkout of %s on this machine", m.sessions.prompt.repo)
		return m, nil
	}
	id, err := newSessionID()
	if err != nil {
		m.actionErr = fmt.Errorf("could not make a session id: %w", err)
		return m, nil
	}
	m.sessions.started = append(m.sessions.started, config.Session{ID: id, Repo: m.sessions.prompt.repo, Name: name, Dir: dir, Started: time.Now(), PRs: m.sessions.prompt.prs})
	m.saveSessions()
	m.syncList()

	args := []string{"--session-id", id}
	command := "claude --session-id " + id
	if name != "" {
		args = append(args, "--name", name)
		command += " --name " + shellQuote(name)
	}
	g := m.env.ghostty
	if g == nil {
		return m, runHere(dir, args...)
	}
	return m, func() tea.Msg { return openTab(g, dir, command) }
}

// confirmRemove is what d does on a session started with n: it asks before
// removing it, saying whether that also stops it.
func (m model) confirmRemove() (tea.Model, tea.Cmd) {
	row, ok := m.selectedRow()
	if !ok || row.session == nil {
		m.notice = "d removes sessions started with n"
		return m, nil
	}
	m.sessions.removing = *row.session
	m.mode = modeConfirmRemove
	return m, nil
}

// removeQuestion is what the footer asks while confirmRemove waits.
func (m model) removeQuestion() string {
	q := fmt.Sprintf("remove %q", m.sessionTitle(m.sessions.removing))
	if _, running := m.live.running[m.sessions.removing.ID]; running {
		if m.env.ghostty != nil {
			return q + ", stop its claude session and close its tab?"
		}
		q += " and stop its claude session"
	}
	return q + "?"
}

// updateConfirmRemove handles the answer: y removes the session, anything
// else keeps it.
func (m model) updateConfirmRemove(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.mode = modeList
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "y":
		s, title := m.sessions.removing, m.sessionTitle(m.sessions.removing)
		m.sessions.started = slices.DeleteFunc(m.sessions.started, func(o config.Session) bool { return o.ID == s.ID })
		m.saveSessions()
		m.syncList()
		return m, stopSession(m.env, s.ID, title)
	}
	return m, nil
}

// sessionRemovedMsg reports a removal: whether the session was running and
// was stopped, and what of its Ghostty terminal was closed. lingering says
// Claude had not exited in time, so its terminal was left open.
type sessionRemovedMsg struct {
	title     string
	stopped   bool
	closed    ghostty.Closed
	lingering bool
	err       error
}

// stopSession stops session id if it runs, and in Ghostty closes the
// terminal it ran in. It asks Claude Code afresh which process that is,
// rather than trusting what the last refresh saw, so it never signals a
// process that has since become something else.
func stopSession(e env, id, title string) tea.Cmd {
	return func() tea.Msg {
		running, err := e.running()
		if err != nil {
			return sessionRemovedMsg{title: title}
		}
		l, ok := running[id]
		if !ok {
			return sessionRemovedMsg{title: title}
		}
		if err := e.stop(l.PID); err != nil {
			return sessionRemovedMsg{title: title, err: fmt.Errorf("removed %q but could not stop it: %w", title, err)}
		}
		msg := sessionRemovedMsg{title: title, stopped: true}
		if e.ghostty != nil {
			msg.closed, msg.lingering, msg.err = closeTerminal(e, l, title)
		}
		return msg
	}
}

// closeTerminal closes the Ghostty terminal of session l once Claude has
// exited, when only the shell that ran it is left, so Ghostty has no
// running program to ask about. It waits up to e.exitWait, and says what it
// closed, as sessionRemovedMsg does, and whether Claude was still running
// when it gave up waiting.
func closeTerminal(e env, l claude.Live, title string) (closed ghostty.Closed, lingering bool, err error) {
	deadline := time.Now().Add(e.exitWait)
	for !e.exited(l.PID) {
		if time.Now().After(deadline) {
			return ghostty.ClosedNothing, true, nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	closed, err = e.ghostty.Close(l.TTY)
	if err != nil {
		return ghostty.ClosedNothing, false, fmt.Errorf("removed %q and stopped it, but could not close its tab: %w", title, err)
	}
	return closed, false, nil
}

// newSessionID makes a random version 4 UUID, which is what Claude Code
// takes as a session ID.
func newSessionID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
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

// startedTag is the mark of a session started with n, coloured like a PR's.
func (m model) startedTag(s config.Session) sessionTag {
	l, running := m.live.running[s.ID]
	return m.liveTag(l, running)
}

// renderSessionRow draws a session started with n like a PR's row ends: its
// title, cut like a PR's to end before the label column, and its mark in the
// column the PRs have theirs in.
func renderSessionRow(title string, tag sessionTag, selected bool, layout rowLayout) string {
	title = fitTitle(title, layout.labelCol-labelGap, layout)
	return selectable(labelAndTag(title, ansi.StringWidth(title), statusLabel{}, false, tag, layout), selected)
}

// shellQuote quotes s as one word for the shell the new tab runs.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// shownLive reports whether the list on screen shows a running session, and
// whether Claude is busy in any it shows.
func (m model) shownLive() (running, busy bool) {
	if !m.experimental.ClaudeSessions || m.mode == modeConfig || m.mode == modeAddRepo {
		return false, false
	}
	v := m.cur()
	for _, pr := range v.ordered {
		if s, ok := m.sessionFor(pr); ok && s.running {
			running, busy = true, busy || s.live.Busy
		}
	}
	for _, row := range v.rows {
		if l, ok := m.live.running[sessionRowID(row)]; ok {
			running, busy = true, busy || l.Busy
		}
	}
	return running, busy
}

// sessionRowID is the ID of the session a row of one started with n is
// for, and "" on any other row.
func sessionRowID(row listRow) string {
	if row.session == nil {
		return ""
	}
	return row.session.ID
}

// frameMsg moves the busy marks on a frame.
type frameMsg struct{}

func nextFrame() tea.Cmd {
	return tea.Tick(frameInterval, func(time.Time) tea.Msg { return frameMsg{} })
}

// animate starts the busy marks moving if the list shows one and they are
// not moving already. The frames stop by themselves once none is shown.
func (m *model) animate() tea.Cmd {
	if _, busy := m.shownLive(); m.sessions.animating || !busy {
		return nil
	}
	m.sessions.animating = true
	return nextFrame()
}

// nextFrameOrStop moves the busy marks on a frame, or stops them, back on
// sessionMark, when the list shows no busy session any more.
func (m *model) nextFrameOrStop() tea.Cmd {
	if _, busy := m.shownLive(); !busy {
		m.sessions.animating, m.sessions.frame = false, 0
		return nil
	}
	m.sessions.frame = (m.sessions.frame + 1) % len(sessionFrames)
	return nextFrame()
}

// afterOpening refreshes the sessions a moment after one was opened: Claude
// needs a second to register as running.
func afterOpening() tea.Cmd {
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return refreshSessionsMsg{} })
}

// demoSessions gives the demo PRs a session each in every state.
func demoSessions() sessionsMsg {
	working := claude.Session{ID: "00000000-0000-4000-8000-000000000156", Dir: "/tmp", Updated: time.Now()}
	waiting := claude.Session{ID: "00000000-0000-4000-8000-000000000141", Dir: "/tmp", Updated: time.Now()}
	saved := claude.Session{ID: "00000000-0000-4000-8000-000000000142", Dir: "/tmp", Updated: time.Now()}
	asking := claude.Session{ID: "00000000-0000-4000-8000-000000000140", Dir: "/tmp", Updated: time.Now()}
	return sessionsMsg{
		links: map[claude.PRKey][]claude.Session{
			claude.Key(github.DemoRepos[0], 156): {working},
			claude.Key(github.DemoRepos[1], 141): {waiting},
			claude.Key(github.DemoRepos[0], 142): {saved},
			claude.Key(github.DemoRepos[0], 140): {asking},
		},
		running: map[string]claude.Live{
			working.ID: {PID: 1, TTY: "/dev/ttys001", Busy: true},
			waiting.ID: {PID: 2, TTY: "/dev/ttys002"},
			asking.ID:  {PID: 3, TTY: "/dev/ttys003", Waiting: true},
		},
	}
}
