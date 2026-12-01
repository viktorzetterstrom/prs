package ui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/github"
)

const refreshInterval = 30 * time.Second

var (
	itemStyle         = lipgloss.NewStyle().PaddingLeft(4)
	selectedItemStyle = lipgloss.NewStyle().PaddingLeft(2).Foreground(lipgloss.Color("255"))
	numberStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("33"))
	statsStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	emptyStyle        = lipgloss.NewStyle().PaddingLeft(4).Foreground(lipgloss.Color("241")).Italic(true)
	copiedStyle       = lipgloss.NewStyle().PaddingLeft(4).Foreground(lipgloss.Color("10")).Bold(true)
	timestampStyle    = lipgloss.NewStyle().PaddingLeft(4).Foreground(lipgloss.Color("241"))
	errorStyle        = lipgloss.NewStyle().PaddingLeft(4).Foreground(lipgloss.Color("9")).Bold(true)
	hintStyle         = lipgloss.NewStyle().PaddingLeft(4).Foreground(lipgloss.Color("241"))
	hintKeyStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("250"))
	titleStyle        = lipgloss.NewStyle().PaddingLeft(1).PaddingRight(1).Foreground(lipgloss.Color("255")).Background(lipgloss.Color("33")).Bold(true)
	tabStyle          = lipgloss.NewStyle().PaddingLeft(1).PaddingRight(1).Foreground(lipgloss.Color("245"))
	sectionStyle      = lipgloss.NewStyle().PaddingLeft(2).Foreground(lipgloss.Color("245")).Bold(true)
	// selectedHeadingStyle is a selected repo heading. Its arrow takes the
	// padding, so the name stays where it was.
	selectedHeadingStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Bold(true)
	headerStyle          = lipgloss.NewStyle().PaddingLeft(2).PaddingBottom(1)
	checkedStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	uncheckedStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
)

// listRow is one line of the PR list: a repo heading, a PR, the header of a
// stack, a session started with n, the todo section's heading or a todo,
// or a note, such as "empty repo". PRs, stacks, sessions and todos are
// selectable, and so are headings while Claude sessions or todos are on;
// prIndex indexes tabView.ordered.
type listRow struct {
	heading string
	// repo is the OWNER/REPO a heading row is for.
	repo    string
	prIndex int
	// stack holds a stack's layers, bottom first, on the row that heads them.
	stack []github.PR
	// indent goes in front of a PR row: stackIndent for a layer of a stack.
	indent string
	// session is set on the row of a session started with n, todo on a
	// todo's, and todoHeading on the todo section's heading.
	session     *config.Session
	todo        *config.Todo
	todoHeading bool
	// empty is the note a repo with nothing to list gets, and note any
	// other, such as the empty todo section's.
	empty  bool
	note   string
	spacer bool
}

// owned reports whether a feature owns the row, which then has no PR, Slack
// line or page of its own: a session's, a todo's or the todo section's
// heading.
func (r listRow) owned() bool { return r.session != nil || r.todo != nil || r.todoHeading }

type tickMsg time.Time

type refreshMsg struct {
	gen  int
	tab  tab
	prs  []github.PR
	errs []github.RepoError
}

type resetCopiedMsg struct{}

type openedMsg struct{ err error }

type viewState struct {
	prs         []github.PR
	loaded      bool
	loading     bool
	err         error
	lastUpdated time.Time
}

func (v *viewState) reset() {
	*v = viewState{}
}

// tab is one of the list's views. The open tab lists PRs still open; the
// history tab lists those merged or closed within historyWindow.
type tab int

const (
	tabOpen tab = iota
	tabHistory
	tabCount
)

const historyWindow = 7 * 24 * time.Hour

var tabTitles = [tabCount]string{"open prs", "last 7 days"}

// tabView is one tab's list: what was fetched for it, and ordered and rows,
// which regroup those PRs by tracked repo (in m.repos order) and lay out the
// lines over them. selectable lists the rows the cursor can land on, as
// indices into rows, and cursor indexes selectable. Each tab keeps its own,
// so switching back returns to the same place.
type tabView struct {
	viewState
	ordered    []github.PR
	rows       []listRow
	selectable []int
	cursor     int
}

type mode int

const (
	modeList mode = iota
	modeConfig
	modeAddRepo
	// modeNewSession is the list with n's prompt open, for the name of a
	// new Claude session.
	modeNewSession
	// modeConfirmRemove is the list asking whether to remove the session
	// in removing.
	modeConfirmRemove
	// modeTodo is the list with t's prompt open, for a todo's text, or e's,
	// to change it.
	modeTodo
)

type model struct {
	// env is everything the model reaches outside prs for. See env.go.
	env env

	tabs   [tabCount]tabView
	tab    tab
	copied bool
	// actionErr is the last copy or open-in-browser failure, shown in the
	// footer until the next key press.
	actionErr error

	width  int
	height int

	// repos is the effective list of tracked repositories. It starts from the
	// config file, falling back to the current directory's repo when the
	// config is empty, and is written back to the config file whenever the
	// user changes it on the config screen.
	repos       []string
	currentRepo string
	// gen is bumped whenever repos change so in-flight fetches for the old
	// repo set are discarded when they land.
	gen int

	// firstRun is set when no config file existed at startup. The app then
	// opens on the repo picker and saves whatever is selected when the user
	// leaves it, so the picker does not reappear on the next launch.
	firstRun bool

	// experimental is the opt-in features from the config file, toggled on
	// the config screen and saved with the repo list.
	experimental config.Experimental

	// What the experimental features keep, each in its own struct, defined
	// in the feature's file: live is which Claude sessions run, which the
	// session marks follow (live.go), sessions the Claude sessions
	// feature's (session.go), and todos the todos' (todos.go). features.go
	// is where the rest of the list calls into them.
	live     liveSessions
	sessions sessionsState
	todos    todosState

	// usage is the Claude usage `prs statusline` saved, once hasUsage is
	// set. See usage.go.
	usage    config.Usage
	hasUsage bool

	// notice is a passing note in the footer, such as "no claude session
	// for #142", cleared by the next key press.
	notice string

	mode      mode
	cfgCursor int
	cfgDirty  bool
	cfgErr    error
	input     textinput.Model
	spinner   spinner.Model
	// savedRepos is the "saved" section of the picker: the repos in the
	// config at startup plus anything added by name since. It is a frozen
	// snapshot so untracking a repo leaves its row in place.
	savedRepos []string

	// Repo suggestions come from the user's recent PR history and are fetched
	// once per session, the first time the config screen is shown.
	suggestions    []string
	suggestLoading bool
	suggestFetched bool
	suggestErr     error
}

func (m model) multiRepo() bool { return len(m.repos) > 1 }

// cur is the tab on screen.
func (m *model) cur() *tabView { return &m.tabs[m.tab] }

func (m model) openInBrowser(url string) tea.Cmd {
	browse := m.env.browse
	return func() tea.Msg { return openedMsg{err: browse(url)} }
}

// fetchPRs loads tab t's PRs for the tracked repos.
func (m model) fetchPRs(t tab) tea.Cmd {
	repos, gen, opts := slices.Clone(m.repos), m.gen, m.fetchOptions()
	openPRs, closedPRs := m.env.openPRs, m.env.closedPRs
	return func() tea.Msg {
		var prs []github.PR
		var errs []github.RepoError
		if t == tabHistory {
			prs, errs = closedPRs(repos, time.Now().Add(-historyWindow))
		} else {
			prs, errs = openPRs(repos, opts)
		}
		return refreshMsg{gen: gen, tab: t, prs: prs, errs: errs}
	}
}

// fetchOptions is what the experimental settings ask of a fetch.
func (m model) fetchOptions() github.Options {
	return github.Options{Stacks: m.experimental.Stacks}
}

// busy reports whether anything is in flight, which is when the spinner
// animates. Spinner ticks are dropped once nothing is loading.
func (m model) busy() bool {
	for _, v := range m.tabs {
		if v.loading {
			return true
		}
	}
	return m.suggestLoading
}

// startFetch loads the tab on screen.
func (m *model) startFetch() tea.Cmd {
	if len(m.repos) == 0 {
		return nil
	}
	m.cur().loading = true
	cmds := []tea.Cmd{m.fetchPRs(m.tab), m.spinner.Tick}
	return tea.Batch(append(cmds, m.featureFetches()...)...)
}

// Init only returns commands. The loading flags they correspond to are set
// by newModel, because Init runs on a copy of the model and any state it
// changed would be lost.
func (m model) Init() tea.Cmd {
	var cmds []tea.Cmd
	if m.cur().loading {
		cmds = append(cmds, m.fetchPRs(m.tab), m.spinner.Tick)
		cmds = append(cmds, m.featureFetches()...)
	}
	if m.suggestLoading {
		cmds = append(cmds, m.fetchSuggestions(), m.spinner.Tick)
	}
	cmds = append(cmds,
		tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) }),
		m.loadUsage(),
	)
	return tea.Batch(cmds...)
}

func formatTimeAgo(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < 5*time.Second:
		return "updated just now"
	case d < time.Minute:
		return fmt.Sprintf("updated %ds ago", int(d.Seconds()))
	default:
		return fmt.Sprintf("updated %dm ago", int(d.Minutes()))
	}
}

// syncList regroups every tab's fetched PRs by repo.
func (m *model) syncList() {
	for i := range m.tabs {
		m.tabs[i].sync(m.repos, m.syncOptions(tab(i)))
	}
}

// syncOptions is what the experimental settings change about the list's
// rows.
type syncOptions struct {
	// headings makes headings selectable, so n can start a session, or t
	// note a todo, in a repo with no PRs.
	headings bool
	// todos is the section of todos above the repos, if there is one, and
	// sessions the sessions started with n for new work, by lower-cased
	// repo, listed first in their repo.
	todos    *todoSection
	sessions map[string][]*config.Session
}

func (m model) syncOptions(t tab) syncOptions { return m.featureRows(t) }

// sync regroups the fetched PRs by repo, below the todo section if there
// is one. With several repos tracked each repo gets a heading (in tracked
// order) and repos with nothing to show say so; with one repo the list is
// flat. Within either, a stack's layers are gathered under a header row
// (see groupStacks). The cursor is clamped to the new length.
func (v *tabView) sync(repos []string, opts syncOptions) {
	v.ordered = v.ordered[:0]
	v.rows = v.rows[:0]
	v.selectable = v.selectable[:0]

	if t := opts.todos; t != nil {
		v.addSelectable(listRow{heading: t.heading, todoHeading: true})
		if len(t.todos) == 0 {
			v.rows = append(v.rows, listRow{note: t.note})
		}
		v.addTodos(t.todos)
		v.rows = append(v.rows, listRow{spacer: true})
	}

	if len(repos) <= 1 {
		var sessions []*config.Session
		if len(repos) == 1 {
			sessions = opts.sessions[strings.ToLower(repos[0])]
		}
		if opts.todos != nil && len(v.prs) == 0 && len(sessions) == 0 {
			// Below the todos, an empty list needs saying.
			v.rows = append(v.rows, listRow{empty: true})
		}
		v.addSessions(sessions)
		v.addPRs(v.prs)
	} else {
		for i, repo := range repos {
			if i > 0 {
				v.rows = append(v.rows, listRow{spacer: true})
			}
			heading := listRow{heading: github.PR{Repo: repo}.ShortRepo(), repo: repo}
			if opts.headings {
				v.addSelectable(heading)
			} else {
				v.rows = append(v.rows, heading)
			}
			var inRepo []github.PR
			for _, pr := range v.prs {
				if pr.Repo == repo {
					inRepo = append(inRepo, pr)
				}
			}
			sessions := opts.sessions[strings.ToLower(repo)]
			if len(inRepo) == 0 && len(sessions) == 0 {
				v.rows = append(v.rows, listRow{empty: true})
			}
			v.addSessions(sessions)
			v.addPRs(inRepo)
		}
	}

	if v.cursor >= len(v.selectable) {
		v.cursor = max(0, len(v.selectable)-1)
	}
}

// addPRs appends a row for each PR, with each stack's layers under a header
// row of its own.
func (v *tabView) addPRs(prs []github.PR) {
	for _, e := range groupStacks(prs) {
		if e.stack == nil {
			v.addPR(e.pr, "")
			continue
		}
		v.addSelectable(listRow{stack: e.stack})
		for _, pr := range e.stack {
			v.addPR(pr, stackIndent)
		}
	}
}

// addTodos appends a row for each todo, in the order given.
func (v *tabView) addTodos(todos []*config.Todo) {
	for _, t := range todos {
		v.addSelectable(listRow{todo: t})
	}
}

// addSessions appends a row for each session started with n, newest first.
func (v *tabView) addSessions(sessions []*config.Session) {
	for i := len(sessions) - 1; i >= 0; i-- {
		v.addSelectable(listRow{session: sessions[i]})
	}
}

func (v *tabView) addPR(pr github.PR, indent string) {
	v.addSelectable(listRow{prIndex: len(v.ordered), indent: indent})
	v.ordered = append(v.ordered, pr)
}

func (v *tabView) addSelectable(row listRow) {
	v.selectable = append(v.selectable, len(v.rows))
	v.rows = append(v.rows, row)
}

// selectedRow is the row under the cursor: a PR, a stack's header, a repo
// heading, a session started with n or a todo.
func (m model) selectedRow() (listRow, bool) {
	v := m.cur()
	if v.cursor < 0 || v.cursor >= len(v.selectable) {
		return listRow{}, false
	}
	return v.rows[v.selectable[v.cursor]], true
}

// selectedRepo is the repo of the row under the cursor: a heading's, a
// PR's, a stack's, a session's or a todo's. The todo section's heading,
// and a todo with no repo, have none.
func (m model) selectedRepo() (string, bool) {
	row, ok := m.selectedRow()
	switch {
	case !ok || row.todoHeading:
		return "", false
	case row.heading != "":
		return row.repo, true
	case row.session != nil:
		return row.session.Repo, true
	case row.todo != nil:
		return row.todo.Repo, row.todo.Repo != ""
	case row.stack != nil:
		return row.stack[0].Repo, true
	}
	return m.cur().ordered[row.prIndex].Repo, true
}

// selectedPR is the PR under the cursor. On a stack's header or a repo
// heading there is none.
func (m model) selectedPR() (github.PR, bool) {
	row, ok := m.selectedRow()
	if !ok || row.stack != nil || row.heading != "" || row.owned() {
		return github.PR{}, false
	}
	return m.cur().ordered[row.prIndex], true
}

// selectedSlack is what Enter copies: the selected PR's Slack line, or on a
// stack's header the whole stack, the header's line and then each layer's.
func (m model) selectedSlack() (string, bool) {
	row, ok := m.selectedRow()
	switch {
	case !ok || row.heading != "" || row.owned():
		return "", false
	case row.stack != nil:
		return github.FormatStackForSlack(row.stack), true
	}
	return m.cur().ordered[row.prIndex].FormatForSlack(), true
}

// selectedURL is what o opens: the selected PR, on a stack's header its
// bottom layer, where review starts, as every layer's page maps the stack,
// and on a repo heading the repo.
func (m model) selectedURL() (string, bool) {
	row, ok := m.selectedRow()
	switch {
	case !ok || row.owned():
		return "", false
	case row.heading != "":
		return "https://github.com/" + row.repo, true
	case row.stack != nil:
		return row.stack[0].URL, true
	}
	return m.cur().ordered[row.prIndex].URL, true
}

// ensureLoaded starts loading the tab on screen unless it has been loaded or
// is loading already.
func (m *model) ensureLoaded() tea.Cmd {
	if v := m.cur(); v.loaded || v.loading {
		return nil
	}
	return m.startFetch()
}

// setTab switches to tab t, loading it the first time it is shown.
func (m *model) setTab(t tab) tea.Cmd {
	if t == m.tab {
		return nil
	}
	m.tab = t
	m.copied = false
	m.actionErr = nil
	return m.ensureLoaded()
}

// moveCursor applies the shared navigation keys (arrows, vim j/k, g/G,
// Home/End, PgUp/PgDn, Ctrl+U/Ctrl+D) to a cursor over n rows. It reports
// whether the key was a navigation key.
func moveCursor(key string, cursor, n, page int) (int, bool) {
	if n == 0 {
		return 0, isNavKey(key)
	}
	switch key {
	case "up", "k":
		cursor--
	case "down", "j":
		cursor++
	case "pgup", "ctrl+u":
		cursor -= page
	case "pgdown", "ctrl+d":
		cursor += page
	case "home", "g":
		cursor = 0
	case "end", "G":
		cursor = n - 1
	default:
		return cursor, false
	}
	return min(max(cursor, 0), n-1), true
}

func isNavKey(key string) bool {
	switch key {
	case "up", "k", "down", "j", "pgup", "ctrl+u", "pgdown", "ctrl+d", "home", "g", "end", "G":
		return true
	}
	return false
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// The experimental features handle their own messages (see
	// features.go).
	if cmd, ok := m.updateFeatures(msg); ok {
		return m, cmd
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case spinner.TickMsg:
		if !m.busy() {
			// Nothing loading: let this tick chain die.
			return m, nil
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case tickMsg:
		cmds := []tea.Cmd{tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) }), m.loadUsage()}
		// Only the tab on screen refreshes; the other catches up when shown.
		v := m.cur()
		if m.mode == modeList && v.loaded && !v.loading && time.Since(v.lastUpdated) >= refreshInterval {
			cmds = append(cmds, m.startFetch())
		}
		if cmd := m.pollIfDue(); cmd != nil {
			cmds = append(cmds, cmd)
		}
		// A tab switch or leaving the config screen can bring other rows
		// into view.
		cmds = append(cmds, m.shownChanged())
		return m, tea.Batch(cmds...)

	case refreshMsg:
		if msg.gen != m.gen {
			// Result for a repo set the user has since changed; drop it.
			return m, nil
		}
		v := &m.tabs[msg.tab]
		v.loading = false
		v.lastUpdated = time.Now()
		allFailed := len(msg.errs) > 0 && len(msg.errs) == len(m.repos)
		if !allFailed {
			v.prs = msg.prs
			v.loaded = true
		}
		m.prsArrived(msg)
		v.err = nil
		if len(msg.errs) > 0 {
			errs := make([]error, len(msg.errs))
			for i, e := range msg.errs {
				errs[i] = e
			}
			v.err = errors.Join(errs...)
		}
		m.syncList()
		cmd := m.shownChanged()
		return m, cmd

	case usageMsg:
		m.usage, m.hasUsage = msg.usage, msg.ok
		return m, nil

	case suggestMsg:
		repoRows := len(m.configRows())
		m.suggestLoading = false
		m.suggestFetched = true
		m.suggestErr = msg.err
		m.suggestions = msg.repos
		// Suggestions land above the experimental section; keep a cursor
		// that was moved down there on the same setting. With no repo rows
		// yet the cursor has not moved, and stays at the top.
		if repoRows > 0 && m.cfgCursor >= repoRows {
			m.cfgCursor += len(m.configRows()) - repoRows
		}
		return m, nil

	case tea.KeyMsg:
		switch m.mode {
		case modeConfig:
			return m.updateConfig(msg)
		case modeAddRepo:
			return m.updateAddRepo(msg)
		}
		if next, cmd, ok := m.featureModeKey(msg); ok {
			return next, cmd
		}

		m.notice = ""
		key := msg.String()
		if next, cmd, ok := m.featureKey(key); ok {
			return next, cmd
		}
		if cursor, ok := moveCursor(key, m.cur().cursor, len(m.cur().selectable), m.pageSize()); ok {
			m.cur().cursor = cursor
			m.copied = false
			m.actionErr = nil
			return m, nil
		}

		switch key {
		case "q", "ctrl+c":
			return m, tea.Quit

		case "tab":
			return m, m.setTab((m.tab + 1) % tabCount)
		case "shift+tab":
			return m, m.setTab((m.tab + tabCount - 1) % tabCount)
		case "right", "l":
			return m, m.setTab(min(m.tab+1, tabCount-1))
		case "left", "h":
			return m, m.setTab(max(m.tab-1, 0))

		case "c":
			m.mode = modeConfig
			m.copied = false
			m.actionErr = nil
			m.cfgErr = nil
			m.cfgCursor = 0
			return m, m.ensureSuggestions()

		case "r":
			if !m.cur().loading {
				return m, m.startFetch()
			}
			return m, nil

		case "enter", "y":
			// Enter is the primary action; y is vim's "yank" for copy.
			if text, ok := m.selectedSlack(); ok {
				if err := m.env.copy(text); err != nil {
					m.copied = false
					m.actionErr = fmt.Errorf("could not copy: %w", err)
					return m, nil
				}
				m.copied = true
				m.actionErr = nil
				return m, tea.Tick(time.Millisecond*1500, func(t time.Time) tea.Msg {
					return resetCopiedMsg{}
				})
			}
			return m, nil

		case "o":
			if url, ok := m.selectedURL(); ok {
				m.actionErr = nil
				return m, m.openInBrowser(url)
			}
			return m, nil

		default:
			m.copied = false
			m.actionErr = nil
		}

	case resetCopiedMsg:
		m.copied = false
		return m, nil

	case openedMsg:
		m.actionErr = nil
		if msg.err != nil {
			m.actionErr = fmt.Errorf("could not open browser: %w", msg.err)
		}
		return m, nil
	}

	return m, nil
}

// hintRows is how many lines the key legend takes.
const hintRows = 2

// hintGap is the space between the legend's keys.
const hintGap = "   "

// legend renders the key legend from two lists of key, action pairs, a
// line each:
//
//	enter copy   o open   s claude   N pr
//	←/→ switch   ↑/↓ move   t todo   n repo   r refresh   c config
//
// The first line is what the selected row does, which changes as the
// cursor moves, and the second the keys that work anywhere, which stay
// put, so the keys used most never move and the row's own keys always
// start in the same place. Either may be empty: the legend always takes
// hintRows lines, so the footer does not jump. Only the primary key for
// each action is listed; vim-style aliases (j/k, g/G, y) and paging keys
// still work but are left to the README.
func legend(row, global []string) string {
	line := func(pairs []string) string {
		var cells []string
		for i := 0; i+1 < len(pairs); i += 2 {
			cells = append(cells, hintKeyStyle.Render(pairs[i])+" "+pairs[i+1])
		}
		return hintStyle.Render(strings.Join(cells, hintGap))
	}
	return line(row) + "\n" + line(global)
}

// renderHeader draws the tab titles, the one on screen highlighted.
func (m model) renderHeader() string {
	titles := make([]string, tabCount)
	for t := range tabCount {
		if t == m.tab {
			titles[t] = titleStyle.Render(tabTitles[t])
		} else {
			titles[t] = tabStyle.Render(tabTitles[t])
		}
	}
	return headerStyle.Render(strings.Join(titles, " "))
}

// emptyText is what a tab says when there is nothing to list, for the
// whole list (all) or under one repo's heading.
func (m model) emptyText(all bool) string {
	switch {
	case m.tab == tabHistory && all:
		return "nothing merged or closed in the last 7 days."
	case m.tab == tabHistory:
		return "nothing in the last 7 days"
	case all:
		return "no open pull requests."
	}
	return "no open pull requests"
}

func (m model) View() string {
	if m.mode == modeConfig || m.mode == modeAddRepo {
		return m.viewConfig()
	}

	v := m.cur()

	var body string
	switch {
	case m.rowsShown():
		body = m.renderRows()
	case len(m.repos) == 0:
		body = itemStyle.Render("no repos tracked yet. press c to pick some.")
	case v.loading && !v.loaded:
		body = m.renderLoading()
	case v.err != nil && !v.loaded:
		body = errorStyle.Render(fmt.Sprintf("⚠ could not load prs:\n%v", indent(v.err.Error(), 2)))
	default:
		body = itemStyle.Render(m.emptyText(true))
	}

	// The footer always occupies the same number of lines so transient
	// messages (copied, or a failed copy or open) never push the timestamp
	// or the key legend around. Persistent refresh errors are the one
	// exception: they are multi-line and stay until the next successful
	// fetch.
	var footer strings.Builder
	if v.err != nil && v.loaded {
		footer.WriteString("\n" + errorStyle.Render(fmt.Sprintf("⚠ refresh failed:\n%v", indent(v.err.Error(), 2))))
	}
	status := ""
	switch {
	case m.copied:
		status = copiedStyle.Render("✓ copied to clipboard!")
	case m.actionErr != nil:
		status = errorStyle.Render(fmt.Sprintf("⚠ %v", m.actionErr))
	case m.notice != "":
		status = timestampStyle.Render(m.notice)
	}
	featureStatus, rowKeys, inFeature := m.featureFooter()
	var globalKeys []string
	if inFeature {
		// The keys that work anywhere do not, while a feature's prompt
		// or question is open.
		status = featureStatus
	} else {
		rowKeys, globalKeys = m.rowKeys(), m.globalKeys()
	}
	footer.WriteString("\n" + status)
	timestamp := ""
	switch {
	case v.loading && v.loaded:
		timestamp = timestampStyle.Render(m.spinner.View())
	case v.loaded:
		timestamp = timestampStyle.Render(formatTimeAgo(v.lastUpdated))
	}
	footer.WriteString("\n" + timestamp)
	footer.WriteString("\n\n" + legend(rowKeys, globalKeys))
	if line := m.usageLine(time.Now()); line != "" {
		footer.WriteString("\n\n" + line)
	}

	return m.renderHeader() + "\n" + body + "\n" + footer.String()
}

// rowsShown reports whether the tab on screen shows its rows, rather than
// a note in their place: that no repo is tracked, that it is loading or
// failed to load, or that it has nothing to list. A session or a todo is
// something to list even when there are no PRs.
func (m model) rowsShown() bool {
	v := m.cur()
	switch {
	case len(m.repos) == 0, v.loading && !v.loaded, v.err != nil && !v.loaded:
		return false
	}
	return len(v.prs) > 0 || slices.ContainsFunc(v.rows, listRow.owned)
}

// rowKeys is the first line of the list's legend: what the selected row
// does, while the rows are shown. A repo heading opens the repo, and a PR
// or a stack is copied or opened too, which features can add to; a row a
// feature owns has the feature's keys instead.
func (m model) rowKeys() []string {
	if !m.rowsShown() {
		return nil
	}
	if own, ok := m.featureOwnedRowKeys(); ok {
		return own
	}
	row, ok := m.selectedRow()
	switch {
	case !ok:
		return nil
	case row.heading != "":
		return []string{"o", "open"}
	}
	return append([]string{"enter", "copy", "o", "open"}, m.featureRowKeys()...)
}

// globalKeys is the second line of the list's legend: the keys that work
// on any row, switching tabs and moving, what features add, and refresh
// and config, last.
func (m model) globalKeys() []string {
	keys := []string{"←/→", "switch", "↑/↓", "move"}
	keys = append(keys, m.featureGlobalKeys()...)
	return append(keys, "r", "refresh", "c", "config")
}

// windowHeight is how many list lines fit: the terminal height minus the
// header, footer and key legend. Before the first WindowSizeMsg it is 16.
func (m model) windowHeight() int {
	if m.height > 0 {
		// The header takes 2 lines, the footer 5 around the legend, and the
		// usage line its own below.
		return max(3, m.height-7-hintRows-m.usageLines(time.Now()))
	}
	return 16
}

// pageSize is how far PgUp/PgDn move: half a window, like less/vim.
func (m model) pageSize() int { return max(1, m.windowHeight()/2) }

// renderLoading is the startup skeleton: the same headings the loaded list
// will have, each with a bare spinner beneath, so nothing jumps when the
// results arrive. With a single repo it is one spinner.
func (m model) renderLoading() string {
	line := itemStyle.Render(strings.TrimRight(m.spinner.View(), " "))
	if !m.multiRepo() {
		return line
	}
	var b strings.Builder
	for i, repo := range m.repos {
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(sectionStyle.Render(github.PR{Repo: repo}.ShortRepo()))
		b.WriteString("\n")
		b.WriteString(line)
	}
	return b.String()
}

// renderRows draws the grouped list, scrolled so the selected row is visible.
func (m model) renderRows() string {
	// The layout spans every PR and session row, not just the visible
	// window, so the label column does not shift while scrolling.
	v := m.cur()
	tags := make([]sessionTag, len(v.ordered))
	widestTag := 0
	for i, pr := range v.ordered {
		tags[i] = m.sessionTag(pr)
		widestTag = max(widestTag, ansi.StringWidth(tags[i].text))
	}
	var titles []string
	now, repoWidth := time.Now(), todoRepoWidth(v.rows)
	for _, row := range v.rows {
		switch {
		case row.session != nil:
			titles = append(titles, m.sessionTitle(*row.session))
			widestTag = max(widestTag, ansi.StringWidth(m.startedTag(*row.session).text))
		case row.todo != nil:
			_, lead := todoLead(*row.todo, repoWidth)
			titles = append(titles, strings.Repeat(" ", lead)+row.todo.Text)
			widestTag = max(widestTag, ansi.StringWidth(todoTag(*row.todo, now).text))
		}
	}
	layout := newRowLayout(v.ordered, m.width, widestTag, titles...)
	lines := make([]string, len(v.rows))
	selectedLine := 0
	if v.cursor < len(v.selectable) {
		selectedLine = v.selectable[v.cursor]
	}
	for i, row := range v.rows {
		selected := i == selectedLine && len(v.selectable) > 0
		switch {
		case row.spacer:
			lines[i] = ""
		case row.heading != "" && selected:
			lines[i] = selectedHeadingStyle.Render("➤ " + row.heading)
		case row.heading != "":
			lines[i] = sectionStyle.Render(row.heading)
		case row.empty:
			lines[i] = emptyStyle.Render(m.emptyText(false))
		case row.note != "":
			lines[i] = emptyStyle.Render(row.note)
		case row.stack != nil:
			// A stack has one session, so its mark is on the header.
			lines[i] = renderStackHeader(row.stack, selected, layout, m.sessionTag(row.stack[0]))
		case row.session != nil:
			lines[i] = renderSessionRow(m.sessionTitle(*row.session), m.startedTag(*row.session), selected, layout)
		case row.todo != nil:
			lines[i] = renderTodoRow(*row.todo, repoWidth, now, selected, layout)
		case v.ordered[row.prIndex].Stack != nil:
			lines[i] = renderPR(v.ordered[row.prIndex], row.indent, selected, layout, sessionTag{})
		default:
			lines[i] = renderPR(v.ordered[row.prIndex], row.indent, selected, layout, tags[row.prIndex])
		}
	}

	window := m.windowHeight()
	start := 0
	if len(lines) > window {
		// Keep the selection roughly centred once the list scrolls.
		start = min(max(0, selectedLine-window/2), len(lines)-window)
		// Do not open on an orphaned heading's content: if the window starts
		// right after a repo heading or a stack's header, pull it in.
		if start > 0 && (v.rows[start-1].heading != "" || v.rows[start-1].stack != nil) {
			start--
		}
		// And never open on the spacer above a heading.
		if start < len(v.rows) && v.rows[start].spacer {
			start++
		}
	}
	end := min(len(lines), start+window)
	return strings.Join(lines[start:end], "\n")
}

func indent(s string, n int) string {
	pad := strings.Repeat(" ", n)
	return pad + strings.ReplaceAll(s, "\n", "\n"+pad)
}

// newModel wires up the initial state. e is what the model reaches outside
// prs for, and repos the tracked list; on a first run (no config file yet)
// the app opens on the repo picker. The current directory's repo is
// pre-tracked by resolveRepos on a first run, so it shows under "current
// directory" rather than "saved".
func newModel(e env, repos []string, currentRepo string, firstRun bool) model {
	sp := spinner.New()
	// A horizontal dot that bounces left to right, so the loader lies flat
	// on the line instead of the tall rotating braille block.
	sp.Spinner = spinner.Spinner{
		Frames: []string{"●∙∙", "∙●∙", "∙∙●", "∙●∙"},
		FPS:    time.Second / 5,
	}
	// Dim grey so the spinner reads as a quiet placeholder, not a highlight.
	sp.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))

	ti := textinput.New()
	ti.Placeholder = "owner/repo"
	ti.CharLimit = 200
	ti.Width = 40

	saved := slices.Clone(repos)
	if firstRun {
		saved = nil
	}

	m := model{
		env:         e,
		width:       80,
		repos:       repos,
		savedRepos:  saved,
		currentRepo: currentRepo,
		input:       ti,
		spinner:     sp,
		firstRun:    firstRun,
		sessions:    newSessionsState(e),
		todos:       newTodosState(e),
	}
	// Mark what Init will start loading so the first frame already shows
	// the spinners (see Init).
	if m.firstRun {
		m.mode = modeConfig
		m.suggestLoading = true
	} else if len(m.repos) > 0 {
		m.cur().loading = true
	}
	return m
}

// Run starts the interactive list. repos is the tracked set, currentRepo the
// repo of the current directory (offered on the config screen), firstRun
// opens on the repo picker and saves what is chosen when the user leaves it,
// experimental is the opt-in features from the config file, and demo runs
// it on the demo's canned data, saving nothing.
func Run(repos []string, currentRepo string, firstRun bool, experimental config.Experimental, demo bool) error {
	e := realEnv()
	if demo {
		e = demoEnv()
	}
	m := newModel(e, repos, currentRepo, firstRun)
	m.experimental = experimental

	p := tea.NewProgram(m, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		return fmt.Errorf("error running program: %w", err)
	}
	return nil
}
