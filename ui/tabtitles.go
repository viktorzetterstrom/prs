package ui

import (
	"fmt"
	"maps"
	"slices"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/github"
)

// This file is the experimental "repo in tab titles" feature: in Ghostty,
// the tab of every running Claude Code session in a checkout of a GitHub
// repo gets a title that starts with the repo's name, such as
// "prs ✳ fix login", so a tab says which repo it is working in.
//
// Ghostty's title override replaces the title Claude Code keeps setting, and
// once it is set Ghostty no longer says what Claude's title is. So prs
// writes the whole title itself, from what `claude agents` says about the
// session, and puts Claude's own back when it is done.

// tabTitleState is what the feature keeps: dirRepos is the repo each
// session's folder is a checkout of, and titles what each Ghostty terminal
// was last given, by tty, once synced. syncing says a sync is in flight,
// and again that another was asked for meanwhile.
type tabTitleState struct {
	dirRepos *repoCache
	titles   map[string]tabTitle
	synced   bool
	syncing  bool
	again    bool
}

// tabTitle is a title prs gives a session's tab, and the name of the repo
// it starts with.
type tabTitle struct {
	repo  string
	title string
}

// repoCache remembers which repo each folder is a checkout of, since
// sessions keep running in the same folders. A folder that is no checkout
// is remembered as "". It is safe for concurrent use.
type repoCache struct {
	mu    sync.Mutex
	repos map[string]string
}

func newRepoCache() *repoCache { return &repoCache{repos: map[string]string{}} }

// repoOf is the OWNER/REPO dir is a checkout of, as checkoutOf says the
// first time it is asked about dir, or "" when it is none.
func (c *repoCache) repoOf(dir string, checkoutOf func(string) (string, string)) string {
	if dir == "" {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	repo, ok := c.repos[dir]
	if !ok {
		_, repo = checkoutOf(dir)
		c.repos[dir] = repo
	}
	return repo
}

// The glyphs Claude Code starts its own title with: one of its spinner's
// while it works, and an asterisk otherwise.
const (
	claudeBusyGlyph = "◐"
	claudeIdleGlyph = "✳"
)

// titleFor is the title the tab of session l gets, in the repo called
// repo: the repo's name, then what Claude Code itself shows there, its
// glyph and the session's name. Claude animates its glyph while it works;
// this one stays put until the next poll.
func titleFor(repo string, l claude.Live) tabTitle {
	glyph := claudeIdleGlyph
	if l.Busy {
		glyph = claudeBusyGlyph
	}
	name := l.Name
	if name == "" {
		name = "Claude Code"
	}
	return tabTitle{repo: repo, title: repo + " " + glyph + " " + name}
}

// ownPrefixes is how the titles prs gives tabs in the repos called names
// start: the name, a space and one of Claude's glyphs. Claude's own titles
// start with the glyph, so Ghostty can tell prs's apart, and clear the
// ones prs no longer wants.
func ownPrefixes(names []string) []string {
	var prefixes []string
	for _, n := range names {
		prefixes = append(prefixes, n+" "+claudeIdleGlyph+" ", n+" "+claudeBusyGlyph+" ")
	}
	slices.Sort(prefixes)
	return slices.Compact(prefixes)
}

// tabsMsg reports how naming the tabs went: titles is what each Ghostty
// terminal it set a title for got, by tty.
type tabsMsg struct {
	titles map[string]tabTitle
	err    error
}

// namingTabs reports whether prs names tabs: the feature is on, and prs
// runs in Ghostty, outside demo mode.
func (m model) namingTabs() bool {
	return m.experimental.RepoInTabTitles && m.env.ghostty != nil && !github.DemoMode
}

// trackedNames is the names of the tracked repos, as tabs show them.
func (m model) trackedNames() []string {
	names := make([]string, len(m.repos))
	for i, r := range m.repos {
		names[i] = github.PR{Repo: r}.ShortRepo()
	}
	return names
}

// syncTabs gives the Ghostty tab of each running session its repo's name,
// or, with the feature turned off, gives the tabs their own titles back.
// It asks Ghostty only when a title changes, and on its first run, which
// also clears titles that a prs that did not quit cleanly left in a
// tracked repo. One sync runs at a time; one asked for meanwhile runs when
// it is done.
func (m *model) syncTabs() tea.Cmd {
	naming := m.namingTabs()
	if m.env.ghostty == nil || !naming && len(m.tabTitles.titles) == 0 {
		return nil
	}
	if m.tabTitles.syncing {
		m.tabTitles.again = true
		return nil
	}
	m.tabTitles.syncing = true
	running, applied, first, repos := m.live.running, m.tabTitles.titles, !m.tabTitles.synced, m.tabTitles.dirRepos
	g, checkout, tracked := m.env.ghostty, m.env.checkout, m.trackedNames()
	return func() tea.Msg {
		titles := map[string]tabTitle{}
		for _, l := range running {
			if !naming || l.TTY == "" {
				continue
			}
			if repo := repos.repoOf(l.Dir, checkout); repo != "" {
				titles[l.TTY] = titleFor(github.PR{Repo: repo}.ShortRepo(), l)
			}
		}
		if !first && maps.Equal(titles, applied) {
			return tabsMsg{titles: titles}
		}
		names := slices.Clone(tracked)
		for _, t := range applied {
			names = append(names, t.repo)
		}
		err := g.SetTitles(titleTexts(titles), ownPrefixes(names))
		return tabsMsg{titles: titles, err: err}
	}
}

// titleTexts is the text of each title, by tty.
func titleTexts(titles map[string]tabTitle) map[string]string {
	texts := make(map[string]string, len(titles))
	for tty, t := range titles {
		texts[tty] = t.title
	}
	return texts
}

// updateTabTitles handles the feature's messages.
func (m *model) updateTabTitles(msg tea.Msg) (tea.Cmd, bool) {
	t, ok := msg.(tabsMsg)
	if !ok {
		return nil, false
	}
	return m.applyTabs(t), true
}

// applyTabs takes in how a sync went, and starts the one asked for while it
// ran, if any. A sync that failed is tried again on the next change.
func (m *model) applyTabs(msg tabsMsg) tea.Cmd {
	m.tabTitles.syncing = false
	if msg.err != nil {
		m.actionErr = fmt.Errorf("could not name the ghostty tabs: %w", msg.err)
	} else {
		m.tabTitles.titles, m.tabTitles.synced = msg.titles, true
	}
	if m.tabTitles.again {
		m.tabTitles.again = false
		return m.syncTabs()
	}
	return nil
}

// clearTabs gives the tabs prs named their own titles back, as it quits.
func (m model) clearTabs() {
	if m.env.ghostty == nil || len(m.tabTitles.titles) == 0 && !m.tabTitles.syncing {
		return
	}
	names := m.trackedNames()
	for _, t := range m.tabTitles.titles {
		names = append(names, t.repo)
	}
	_ = m.env.ghostty.SetTitles(nil, ownPrefixes(names))
}
