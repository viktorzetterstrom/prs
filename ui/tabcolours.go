package ui

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/github"
)

// This file is the experimental "tab colours" feature: each tracked repo
// gets a colour, and in Ghostty the tab of every running Claude Code session
// in a tracked repo gets a title that starts with a dot in that colour. The
// list's repo headings get the same dot. Ghostty has no colours for tabs of
// its own, but macOS draws emoji in a tab's title in colour.
//
// Ghostty's title override replaces the title Claude Code keeps setting, and
// once it is set Ghostty no longer says what Claude's title is. So prs
// writes the whole title itself, from what `claude agents` says about the
// session, and puts Claude's own back when it is done.

// tabColourState is what the tab colours feature keeps: dirRepos is the
// repo each session's folder is a checkout of, and titles the title each
// Ghostty terminal was last given, by tty, once synced. syncing says a sync
// is in flight, and again that another was asked for meanwhile.
type tabColourState struct {
	dirRepos *repoCache
	titles   map[string]string
	synced   bool
	syncing  bool
	again    bool
}

// tabColour is one of the colours a repo can have: its name, as the config
// file keeps it, and its dot.
type tabColour struct {
	name string
	dot  string
}

// palette is every colour a repo can have, in the order they are handed
// out, the most different first.
var palette = []tabColour{
	{"blue", "🔵"},
	{"green", "🟢"},
	{"purple", "🟣"},
	{"orange", "🟠"},
	{"yellow", "🟡"},
	{"red", "🔴"},
	{"brown", "🟤"},
}

// colourDot is the dot of the colour called name, or "" when there is no
// such colour.
func colourDot(name string) string {
	for _, c := range palette {
		if c.name == name {
			return c.dot
		}
	}
	return ""
}

// assignColours gives every repo in repos a colour: the one it has in have,
// if that is one of palette, or else the one the fewest repos have, the
// earliest in palette on a tie. It returns the colours by lower-cased
// repo, for repos only, so a repo no longer tracked gives its colour back.
func assignColours(repos []string, have map[string]string) map[string]string {
	colours := map[string]string{}
	used := map[string]int{}
	for _, r := range repos {
		k := strings.ToLower(r)
		if c := have[k]; colourDot(c) != "" && colours[k] == "" {
			colours[k] = c
			used[c]++
		}
	}
	for _, r := range repos {
		k := strings.ToLower(r)
		if colours[k] != "" {
			continue
		}
		c := leastUsed(used, "")
		colours[k] = c
		used[c]++
	}
	return colours
}

// leastUsed is the colour the fewest repos have, by used, leaving out skip:
// the earliest in palette on a tie.
func leastUsed(used map[string]int, skip string) string {
	best := ""
	for _, c := range palette {
		if c.name != skip && (best == "" || used[c.name] < used[best]) {
			best = c.name
		}
	}
	return best
}

// newColour is another colour for repo than the one it has in colours: one
// no other repo there has, while there is one left, picked at random with
// pick, which picks one of n choices.
func newColour(repo string, colours map[string]string, pick func(n int) int) string {
	k := strings.ToLower(repo)
	used := map[string]int{}
	for r, c := range colours {
		if r != k {
			used[c]++
		}
	}
	fewest := used[leastUsed(used, colours[k])]
	var choices []string
	for _, c := range palette {
		if c.name != colours[k] && used[c.name] == fewest {
			choices = append(choices, c.name)
		}
	}
	return choices[pick(len(choices))]
}

// ensureColours gives every tracked repo a colour while tab colours are on,
// and reports whether that changed any, so they need saving.
func (m *model) ensureColours() bool {
	if !m.experimental.TabColours {
		return false
	}
	colours := assignColours(m.repos, m.experimental.RepoColours)
	if maps.Equal(colours, m.experimental.RepoColours) {
		return false
	}
	m.experimental.RepoColours = colours
	return true
}

// recolour gives repo a new colour, picked at random, saves it, and
// recolours the tabs.
func (m *model) recolour(repo string) tea.Cmd {
	colours := maps.Clone(m.experimental.RepoColours)
	if colours == nil {
		colours = map[string]string{}
	}
	colours[strings.ToLower(repo)] = newColour(repo, colours, m.env.pick)
	m.experimental.RepoColours = colours
	m.saveConfig()
	return m.syncTabs()
}

// repoDot is the dot of repo's colour while tab colours are on, or "".
func (m model) repoDot(repo string) string {
	if !m.experimental.TabColours {
		return ""
	}
	return colourDot(m.experimental.RepoColours[strings.ToLower(repo)])
}

// withDot puts dot in front of text, unless it is "".
func withDot(dot, text string) string {
	if dot == "" {
		return text
	}
	return dot + " " + text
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

// tabTitle is the title the tab of session l gets: its repo's dot, then
// what Claude Code itself shows there, its glyph and the session's name.
// Claude animates its glyph while it works; this one stays put until the
// next poll.
func tabTitle(dot string, l claude.Live) string {
	glyph := claudeIdleGlyph
	if l.Busy {
		glyph = claudeBusyGlyph
	}
	name := l.Name
	if name == "" {
		name = "Claude Code"
	}
	return dot + " " + glyph + " " + name
}

// tabsMsg reports how colouring the tabs went: titles is the title each
// Ghostty terminal it set one for got, by tty.
type tabsMsg struct {
	titles map[string]string
	err    error
}

// colouringTabs reports whether prs colours tabs: tab colours are on, and
// prs runs in Ghostty, outside demo mode.
func (m model) colouringTabs() bool {
	return m.experimental.TabColours && m.env.ghostty != nil && !github.DemoMode
}

// syncTabs brings the Ghostty tabs of the running sessions in step with
// their repos' colours, or, with tab colours turned off, gives them their
// own titles back. It asks Ghostty only when a title changes, and on
// its first run, which also clears titles a prs that did not quit cleanly
// left behind. One sync runs at a time; one asked for meanwhile runs when
// it is done.
func (m *model) syncTabs() tea.Cmd {
	colouring := m.colouringTabs()
	if m.env.ghostty == nil || !colouring && len(m.tabColours.titles) == 0 {
		return nil
	}
	if m.tabColours.syncing {
		m.tabColours.again = true
		return nil
	}
	m.tabColours.syncing = true
	dots := map[string]string{}
	if colouring {
		for _, r := range m.repos {
			if d := m.repoDot(r); d != "" {
				dots[strings.ToLower(r)] = d
			}
		}
	}
	running, applied, first, repos := m.live.running, m.tabColours.titles, !m.tabColours.synced, m.tabColours.dirRepos
	g, checkout := m.env.ghostty, m.env.checkout
	return func() tea.Msg {
		titles := map[string]string{}
		for _, l := range running {
			if len(dots) == 0 || l.TTY == "" {
				continue
			}
			if d := dots[strings.ToLower(repos.repoOf(l.Dir, checkout))]; d != "" {
				titles[l.TTY] = tabTitle(d, l)
			}
		}
		if !first && maps.Equal(titles, applied) {
			return tabsMsg{titles: titles}
		}
		err := g.SetTitles(titles, tabPrefixes())
		return tabsMsg{titles: titles, err: err}
	}
}

// updateTabColours handles the feature's messages.
func (m *model) updateTabColours(msg tea.Msg) (tea.Cmd, bool) {
	t, ok := msg.(tabsMsg)
	if !ok {
		return nil, false
	}
	return m.applyTabs(t), true
}

// colouredRepoName is how repo reads on the config screen: with tab
// colours on, after its colour if it is tracked, or else after a blank as
// wide, a dot and a space, so the names line up.
func (m model) colouredRepoName(repo string) string {
	if !m.experimental.TabColours {
		return repo
	}
	dot := m.repoDot(repo)
	if dot == "" || !slices.Contains(m.repos, repo) {
		dot = "  "
	}
	return dot + " " + repo
}

// recolourable is the repo r gives a new colour: the tracked repo under the
// config screen's cursor, while tab colours are on.
func (m model) recolourable() (string, bool) {
	rows := m.configRows()
	if !m.experimental.TabColours || m.cfgCursor >= len(rows) || !slices.Contains(m.repos, rows[m.cfgCursor]) {
		return "", false
	}
	return rows[m.cfgCursor], true
}

// recolourKey is r on the config screen, which gives the tracked repo
// under the cursor a new colour.
func (m *model) recolourKey(key string) (tea.Cmd, bool) {
	repo, ok := m.recolourable()
	if key != "r" || !ok {
		return nil, false
	}
	return m.recolour(repo), true
}

// recolourKeys is r in the config screen's legend, on a tracked repo.
func (m model) recolourKeys() []string {
	if _, ok := m.recolourable(); ok {
		return []string{"r", "new colour"}
	}
	return nil
}

// applyTabs takes in how a sync went, and starts the one asked for while it
// ran, if any. A sync that failed is tried again on the next change.
func (m *model) applyTabs(msg tabsMsg) tea.Cmd {
	m.tabColours.syncing = false
	if msg.err != nil {
		m.actionErr = fmt.Errorf("could not colour the ghostty tabs: %w", msg.err)
	} else {
		m.tabColours.titles, m.tabColours.synced = msg.titles, true
	}
	if m.tabColours.again {
		m.tabColours.again = false
		return m.syncTabs()
	}
	return nil
}

// clearTabs gives the tabs prs coloured their own titles back, as it quits.
func (m model) clearTabs() {
	if m.env.ghostty != nil && (len(m.tabColours.titles) > 0 || m.tabColours.syncing) {
		_ = m.env.ghostty.SetTitles(nil, tabPrefixes())
	}
}

// tabPrefixes is how every title prs gives a tab starts: one of
// palette' dots and a space. Ghostty clears a title that starts so when
// prs no longer wants it, which also catches one left from a prs that did
// not quit cleanly.
func tabPrefixes() []string {
	prefixes := make([]string, len(palette))
	for i, c := range palette {
		prefixes[i] = c.dot + " "
	}
	return prefixes
}
