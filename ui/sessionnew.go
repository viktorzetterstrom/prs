package ui

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/github"
)

// This file is n and N, which start a Claude session: n for new work in a
// repo, N afresh for a PR or a stack. Both ask for a name while they look
// for the repo's checkout to start it in.

// sessionPrompt is n's prompt: the name typed so far, in input, the repo
// the new session starts in, and its checkout, dir, which findCheckout
// looks up while the name is typed, in prefer first. found says the lookup
// for repo is done, and pending that enter came first, so the session
// starts as soon as it is, named name. For a fresh session for a PR or a
// stack, prs is their numbers and work what the prompt calls them; both
// are empty for new work. todo is the ID of the todo s starts the session
// for, which the session takes the place of, or "".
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
	todo    string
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
func findCheckout(repo, prefer string, ix transcripts, checkoutOf func(string) (string, string)) tea.Cmd {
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
	} else if r, ok := m.selectedRepo(); ok {
		repo = r
	}
	m.sessions.prompt.todo = ""
	m.mode = modeNewSession
	m.sessions.prompt.input.SetValue("")
	return m, tea.Batch(m.sessions.prompt.input.Focus(), m.lookUpCheckout(repo, prefer))
}

// lookUpCheckout points the new session at repo and starts looking for its
// checkout, in prefer first unless it is "".
func (m *model) lookUpCheckout(repo, prefer string) tea.Cmd {
	m.sessions.prompt.repo, m.sessions.prompt.prefer, m.sessions.prompt.dir, m.sessions.prompt.found, m.sessions.prompt.pending = repo, prefer, "", false, false
	return findCheckout(repo, prefer, m.env.transcripts, m.env.checkout)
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

// startSession starts the session n's prompt set up, or s on a todo, in
// its checkout and named unless the name was left empty: in a Ghostty tab
// of its own, or else in this terminal. It gives the session an ID of its
// own choosing and remembers it, with the PRs it is for, so the list can
// show it: on its own row until it has a PR, or on its PR's or stack's. A
// session started from a todo takes the todo's place.
func (m model) startSession() (tea.Model, tea.Cmd) {
	dir, name, todo := m.sessions.prompt.dir, m.sessions.prompt.name, m.sessions.prompt.todo
	m.sessions.prompt.todo = ""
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
	if todo != "" {
		m.todoStarted(todo, id)
	}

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

// shellQuote quotes s as one word for the shell the new tab runs.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
