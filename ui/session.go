package ui

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/github"
)

// This file is the experimental "claude sessions" feature: PRs that have a
// Claude Code session get a mark, and s opens that session. See package
// claude for where the sessions come from.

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
// looks up the sessions started with n, whose IDs are started. Whatever
// fails stays empty: the marks are a convenience, not worth an error on
// screen.
func fetchSessions(ix *claude.Index, started []string) tea.Cmd {
	return func() tea.Msg {
		if github.DemoMode {
			return demoSessions()
		}
		running, _ := claude.Running()
		return sessionsMsg{links: ix.Links(), running: running, info: ix.Find(started)}
	}
}

// startedIDs is the IDs of the sessions started with n.
func (m model) startedIDs() []string {
	ids := make([]string, len(m.started))
	for i, s := range m.started {
		ids[i] = s.ID
	}
	return ids
}

// applySessions takes in what fetchSessions found. A session started with n
// for new work that Claude Code has since linked to a PR is dropped from the
// list: its PR row carries its mark from now on. One started for open work
// stays, as Claude Code does not link it to that work.
func (m *model) applySessions(msg sessionsMsg) {
	m.links, m.running, m.sessionInfo = msg.links, msg.running, msg.info
	linked := map[string]bool{}
	for _, sessions := range msg.links {
		for _, s := range sessions {
			linked[s.ID] = true
		}
	}
	kept := m.started[:0:0]
	for _, s := range m.started {
		if len(s.PRs) > 0 || !linked[s.ID] {
			kept = append(kept, s)
		}
	}
	if len(kept) != len(m.started) {
		m.started = kept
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
	kept := m.started[:0:0]
	for _, s := range m.started {
		tracked := slices.ContainsFunc(m.repos, func(r string) bool { return strings.EqualFold(r, s.Repo) })
		stillOpen := slices.ContainsFunc(s.PRs, func(n int) bool { return isOpen[claude.Key(s.Repo, n)] })
		if len(s.PRs) == 0 || !tracked || stillOpen || time.Since(s.Started) < historyWindow {
			kept = append(kept, s)
		}
	}
	if len(kept) != len(m.started) {
		m.started = kept
		m.saveSessions()
	}
}

// saveSessions writes the sessions started with n, except in demo mode,
// which never writes anything.
func (m *model) saveSessions() {
	if github.DemoMode {
		return
	}
	if err := config.SaveSessions(m.started); err != nil {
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
		if l, ok := m.running[s.ID]; ok {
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
		for _, s := range m.links[claude.Key(p.Repo, p.Number)] {
			add(s)
		}
		for _, s := range m.started {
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
	if info, ok := m.sessionInfo[s.ID]; ok {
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
	return sessionTag{sessionFrames[m.frame%len(sessionFrames)], sessionWorkingStyle}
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

// inGhostty reports whether prs runs in Ghostty, where s opens a session in
// a tab of its own. Tests replace it.
var inGhostty = func() bool { return os.Getenv("TERM_PROGRAM") == "ghostty" }

// runAppleScript runs script with osascript and returns what it returned.
// Tests replace it.
var runAppleScript = func(script string) (string, error) {
	out, err := exec.Command("osascript", "-e", script).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

var sessionID = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)

// openSession is what s does: it opens the session of the PR, or the
// session row, under the cursor.
func (m model) openSession() (tea.Model, tea.Cmd) {
	row, ok := m.selectedRow()
	if ok && row.session != nil {
		s := prSession{Session: claude.Session{ID: row.session.ID, Dir: row.session.Dir}}
		if l, ok := m.running[row.session.ID]; ok {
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
	case inGhostty():
		return m, openInGhostty(s, what)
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
func openInGhostty(s prSession, what string) tea.Cmd {
	return func() tea.Msg {
		if s.running {
			res, err := runAppleScript(focusScript(s.live.TTY))
			switch {
			case err != nil:
				return sessionOpenedMsg{err: fmt.Errorf("could not switch to the session's tab: %w", err)}
			case res != "focused":
				return sessionOpenedMsg{notice: fmt.Sprintf("%s is open in %s, outside ghostty", what, s.live.TTY)}
			}
			return sessionOpenedMsg{}
		}
		if _, err := os.Stat(s.Dir); err != nil {
			return sessionOpenedMsg{err: fmt.Errorf("the session's folder is gone: %s", s.Dir)}
		}
		return openTab(s.Dir, "claude --resume "+s.ID)
	}
}

// openTab opens a Ghostty tab in dir that runs command, and reports how it
// went.
func openTab(dir, command string) tea.Msg {
	if _, err := runAppleScript(newTabScript(dir, command)); err != nil {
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

// checkoutOf is github.Checkout; tests replace it.
var checkoutOf = github.Checkout

// findCheckout looks for a local checkout of repo, for a new session: first
// prefer, the folder of the session a fresh one replaces, unless it is "",
// then the directory prs was started in, then the directories Claude
// sessions ran in, the most recently used first, and last a directory named
// after the repo beside each of those, since repos tend to be cloned side
// by side. Each is asked for its git origin, which is quick and needs no
// network.
func findCheckout(repo, prefer string, ix *claude.Index) tea.Cmd {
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
	m.sessionPRs, m.sessionWork = nil, ""
	if fresh {
		pr, ok := m.selectedWork()
		if !ok {
			m.notice = "N starts a fresh claude session for a pr or a stack"
			return m, nil
		}
		repo, m.sessionWork = pr.Repo, m.workName(pr)
		for _, p := range m.stackOf(pr) {
			m.sessionPRs = append(m.sessionPRs, p.Number)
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
	m.sessionInput.SetValue("")
	return m, tea.Batch(m.sessionInput.Focus(), m.lookUpCheckout(repo, prefer))
}

// lookUpCheckout points the new session at repo and starts looking for its
// checkout, in prefer first unless it is "".
func (m *model) lookUpCheckout(repo, prefer string) tea.Cmd {
	m.sessionRepo, m.sessionPrefer, m.sessionDir, m.sessionFound, m.sessionPending = repo, prefer, "", false, false
	return findCheckout(repo, prefer, m.sessionIndex)
}

// sessionPrompt is n's prompt, before the name typed so far.
func (m model) sessionPrompt() string {
	if m.sessionWork != "" {
		return "new claude session for " + m.sessionWork + " in " + m.sessionWhere() + ": "
	}
	return "new claude session in " + m.sessionWhere() + ": "
}

// sessionWhere is where n's prompt says the session will start: the
// checkout's folder once it is known.
func (m model) sessionWhere() string {
	short := github.PR{Repo: m.sessionRepo}.ShortRepo()
	switch {
	case !m.sessionFound:
		return short + " (finding its folder…)"
	case m.sessionDir == "":
		return short + " (no checkout found)"
	}
	return tildePath(m.sessionDir)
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
		m.sessionInput.Blur()
		return m, nil
	case "tab":
		if m.sessionWork != "" {
			// A session for a PR or a stack starts in its repo.
			return m, nil
		}
		i := slices.Index(m.repos, m.sessionRepo)
		return m, m.lookUpCheckout(m.repos[(i+1)%len(m.repos)], "")
	case "enter":
		m.mode = modeList
		m.sessionInput.Blur()
		m.sessionName = strings.TrimSpace(m.sessionInput.Value())
		if github.DemoMode {
			if m.sessionWork != "" {
				m.notice = "demo mode: n would start a fresh claude session for " + m.sessionWork
			} else {
				m.notice = fmt.Sprintf("demo mode: n would start a claude session in %s", m.sessionRepo)
			}
			return m, nil
		}
		if !m.sessionFound {
			m.sessionPending = true
			return m, nil
		}
		return m.startSession()
	}
	var cmd tea.Cmd
	m.sessionInput, cmd = m.sessionInput.Update(msg)
	return m, cmd
}

// startSession starts the session n's prompt set up, in its checkout and
// named unless the name was left empty: in a Ghostty tab of its own, or else
// in this terminal. It gives the session an ID of its own choosing and
// remembers it, with the PRs it is for, so the list can show it: on its own
// row until it has a PR, or on its PR's or stack's.
func (m model) startSession() (tea.Model, tea.Cmd) {
	dir, name := m.sessionDir, m.sessionName
	if dir == "" {
		m.notice = fmt.Sprintf("found no checkout of %s on this machine", m.sessionRepo)
		return m, nil
	}
	id, err := newSessionID()
	if err != nil {
		m.actionErr = fmt.Errorf("could not make a session id: %w", err)
		return m, nil
	}
	m.started = append(m.started, config.Session{ID: id, Repo: m.sessionRepo, Name: name, Dir: dir, Started: time.Now(), PRs: m.sessionPRs})
	m.saveSessions()
	m.syncList()

	args := []string{"--session-id", id}
	command := "claude --session-id " + id
	if name != "" {
		args = append(args, "--name", name)
		command += " --name " + shellQuote(name)
	}
	if !inGhostty() {
		return m, runHere(dir, args...)
	}
	return m, func() tea.Msg { return openTab(dir, command) }
}

// confirmRemove is what d does on a session started with n: it asks before
// removing it, saying whether that also stops it.
func (m model) confirmRemove() (tea.Model, tea.Cmd) {
	row, ok := m.selectedRow()
	if !ok || row.session == nil {
		m.notice = "d removes sessions started with n"
		return m, nil
	}
	m.removing = *row.session
	m.mode = modeConfirmRemove
	return m, nil
}

// removeQuestion is what the footer asks while confirmRemove waits.
func (m model) removeQuestion() string {
	q := fmt.Sprintf("remove %q", m.sessionTitle(m.removing))
	if _, running := m.running[m.removing.ID]; running {
		if inGhostty() {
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
		s, title := m.removing, m.sessionTitle(m.removing)
		m.started = slices.DeleteFunc(m.started, func(o config.Session) bool { return o.ID == s.ID })
		m.saveSessions()
		m.syncList()
		return m, stopSession(s.ID, title)
	}
	return m, nil
}

// sessionRemovedMsg reports a removal: whether the session was running and
// was stopped, and what of its Ghostty terminal was closed: "tab", "split"
// when other terminals stay in the tab, or "" for nothing. lingering says
// Claude had not exited in time, so its terminal was left open.
type sessionRemovedMsg struct {
	title     string
	stopped   bool
	closed    string
	lingering bool
	err       error
}

// runningSessions is claude.Running, stopProcess sends a process SIGTERM,
// which ends Claude like closing its terminal would, and processExited
// says whether a process has ended; tests replace all three.
var (
	runningSessions = claude.Running
	stopProcess     = func(pid int) error { return syscall.Kill(pid, syscall.SIGTERM) }
	processExited   = func(pid int) bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }
)

// exitWait is how long stopSession waits for Claude to exit before it
// closes the terminal Claude ran in. Tests shorten it.
var exitWait = 5 * time.Second

// stopSession stops session id if it runs, and in Ghostty closes the
// terminal it ran in. It asks Claude Code afresh which process that is,
// rather than trusting what the last refresh saw, so it never signals a
// process that has since become something else.
func stopSession(id, title string) tea.Cmd {
	return func() tea.Msg {
		running, err := runningSessions()
		if err != nil {
			return sessionRemovedMsg{title: title}
		}
		l, ok := running[id]
		if !ok {
			return sessionRemovedMsg{title: title}
		}
		if err := stopProcess(l.PID); err != nil {
			return sessionRemovedMsg{title: title, err: fmt.Errorf("removed %q but could not stop it: %w", title, err)}
		}
		msg := sessionRemovedMsg{title: title, stopped: true}
		if inGhostty() {
			msg.closed, msg.lingering, msg.err = closeTerminal(l, title)
		}
		return msg
	}
}

// closeTerminal closes the Ghostty terminal of session l once Claude has
// exited, when only the shell that ran it is left, so Ghostty has no
// running program to ask about. It says what it closed, as
// sessionRemovedMsg does, and whether Claude was still running when it gave
// up waiting.
func closeTerminal(l claude.Live, title string) (closed string, lingering bool, err error) {
	deadline := time.Now().Add(exitWait)
	for !processExited(l.PID) {
		if time.Now().After(deadline) {
			return "", true, nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	res, err := runAppleScript(closeScript(l.TTY))
	switch {
	case err != nil:
		return "", false, fmt.Errorf("removed %q and stopped it, but could not close its tab: %w", title, err)
	case res == "tab" || res == "split":
		return res, false, nil
	}
	return "", false, nil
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
	info := m.sessionInfo[s.ID]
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
	l, running := m.running[s.ID]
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

// appleString quotes s as an AppleScript string literal.
func appleString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// focusScript brings the Ghostty terminal on tty to the front. It returns
// "focused", or "missing" when no Ghostty terminal is on that tty.
func focusScript(tty string) string {
	return `tell application "Ghostty"
	repeat with w in windows
		repeat with t in tabs of w
			repeat with s in terminals of t
				if tty of s is ` + appleString(tty) + ` then
					focus s
					activate
					return "focused"
				end if
			end repeat
		end repeat
	end repeat
end tell
return "missing"`
}

// closeScript closes the Ghostty terminal on tty. It returns "tab" when that
// was its tab's only terminal, so the tab closed with it, "split" when other
// terminals stay in the tab, and "missing" when no Ghostty terminal is on
// that tty.
func closeScript(tty string) string {
	return `tell application "Ghostty"
	repeat with w in windows
		repeat with t in tabs of w
			repeat with s in terminals of t
				if tty of s is ` + appleString(tty) + ` then
					set onlyOne to (count of terminals of t) is 1
					close s
					if onlyOne then return "tab"
					return "split"
				end if
			end repeat
		end repeat
	end repeat
end tell
return "missing"`
}

// newTabScript opens a Ghostty tab in dir, in the front window or a new one
// if there is none, and types command into its shell, so the shell is left
// behind when the command exits.
func newTabScript(dir, command string) string {
	cfg := `{initial working directory:` + appleString(dir) +
		`, initial input:` + appleString(command) + ` & linefeed}`
	return `tell application "Ghostty"
	if (count of windows) > 0 then
		new tab in front window with configuration ` + cfg + `
	else
		new window with configuration ` + cfg + `
	end if
	activate
end tell`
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
		if l, ok := m.running[sessionRowID(row)]; ok {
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
	if _, busy := m.shownLive(); m.animating || !busy {
		return nil
	}
	m.animating = true
	return nextFrame()
}

// nextFrameOrStop moves the busy marks on a frame, or stops them, back on
// sessionMark, when the list shows no busy session any more.
func (m *model) nextFrameOrStop() tea.Cmd {
	if _, busy := m.shownLive(); !busy {
		m.animating, m.frame = false, 0
		return nil
	}
	m.frame = (m.frame + 1) % len(sessionFrames)
	return nextFrame()
}

// livePoll is how often prs asks which sessions run, while the list shows a
// running session, so a busy mark stops soon after Claude does. The full
// refresh asks too, but only every refreshInterval.
const livePoll = 5 * time.Second

// runningMsg carries which sessions are running, polled between refreshes.
type runningMsg struct {
	running map[string]claude.Live
}

// fetchRunning asks which sessions are running. Like fetchSessions, it
// takes a failure for none.
func fetchRunning() tea.Cmd {
	return func() tea.Msg {
		if github.DemoMode {
			return runningMsg{running: demoSessions().running}
		}
		running, _ := runningSessions()
		return runningMsg{running: running}
	}
}

// pollLive reports whether it is time to ask which sessions run: the list
// shows a running session or prs colours the tabs of every session, the
// last answer is livePoll old, and no question is in flight.
func (m model) pollLive() bool {
	running, _ := m.shownLive()
	return (running || m.colouringTabs()) && !m.polling && time.Since(m.runningAt) >= livePoll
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
