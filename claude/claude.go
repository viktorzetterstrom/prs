// Package claude finds the Claude Code sessions linked to pull requests, and
// which of them are running, so prs can mark those PRs and open their
// sessions.
//
// It reads two things Claude Code keeps for itself. The links come from the
// session transcripts under projects/: when Claude opens a pull request it
// writes a "pr-link" record into the session's file. Which sessions are
// running comes from `claude agents --json`. Neither is a documented
// interface, so everything here fails soft: whatever cannot be read is
// skipped, and the worst case is that no PR shows a session.
package claude

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ConfigDir is Claude Code's own directory: $CLAUDE_CONFIG_DIR, which
// defaults to ~/.claude.
func ConfigDir() (string, error) {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude"), nil
}

// PRKey names a pull request: its OWNER/REPO, lower-cased since GitHub
// names are case-insensitive, and its number.
type PRKey struct {
	Repo   string
	Number int
}

// Key builds the PRKey for a PR in repo.
func Key(repo string, number int) PRKey {
	return PRKey{Repo: strings.ToLower(repo), Number: number}
}

// Session is a Claude Code session linked to a PR.
type Session struct {
	ID string
	// Dir is the directory the session ran in, and is resumed from. It can
	// be another repo's checkout than the PR's.
	Dir string
	// Updated is when the session's transcript last changed.
	Updated time.Time
	// Title is the session's name: the one it was given with --name or
	// /rename, or else the title Claude Code wrote for it. It is "" until
	// there is either.
	Title string
	// Named says Title is a name the session was given, with --name or
	// /rename, rather than the title Claude Code wrote for it.
	Named bool
}

// Index reads PR links from the session transcripts. Transcripts only
// grow, so it remembers how far it read in each one and later reads only
// what was appended since. It is safe for concurrent use.
type Index struct {
	mu    sync.Mutex
	files map[string]*transcript
}

// transcript is what Index has learned from one session file.
type transcript struct {
	offset      int64
	updated     time.Time
	sessionID   string
	dir         string
	prs         []PRKey
	customTitle string
	aiTitle     string
}

// session is what the transcript says about its session.
func (t *transcript) session() Session {
	title := t.customTitle
	if title == "" {
		title = t.aiTitle
	}
	return Session{ID: t.sessionID, Dir: t.dir, Updated: t.updated, Title: title, Named: t.customTitle != ""}
}

// NewIndex returns an empty Index; its first Links call reads every
// transcript.
func NewIndex() *Index {
	return &Index{files: map[string]*transcript{}}
}

// Links returns the sessions linked to each PR, most recently updated
// first. A transcript that cannot be read is skipped.
func (ix *Index) Links() map[PRKey][]Session {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	ix.scan()

	links := map[PRKey][]Session{}
	for _, t := range ix.files {
		for _, pr := range t.prs {
			links[pr] = append(links[pr], t.session())
		}
	}
	for _, sessions := range links {
		sort.Slice(sessions, func(a, b int) bool {
			if !sessions[a].Updated.Equal(sessions[b].Updated) {
				return sessions[a].Updated.After(sessions[b].Updated)
			}
			return sessions[a].ID < sessions[b].ID
		})
	}
	return links
}

// Find returns what the transcripts say about the sessions with the given
// IDs, by ID. A session without a transcript yet, which Claude Code writes
// with its first message, is left out.
func (ix *Index) Find(ids []string) map[string]Session {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	ix.scan()

	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	found := map[string]Session{}
	for _, t := range ix.files {
		if want[t.sessionID] {
			found[t.sessionID] = t.session()
		}
	}
	return found
}

// CustomTitle is the name the session whose transcript is at path was
// given, with --name or /rename, or "" when it was given none or the
// transcript cannot be read. A title Claude Code wrote for it does not
// count.
func CustomTitle(path string) string {
	if path == "" {
		return ""
	}
	t := &transcript{}
	if t.update(path) != nil {
		return ""
	}
	return t.customTitle
}

// Dirs returns the directories sessions ran in, the most recently used
// first.
func (ix *Index) Dirs() []string {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	ix.scan()

	latest := map[string]time.Time{}
	for _, t := range ix.files {
		if t.dir != "" && t.updated.After(latest[t.dir]) {
			latest[t.dir] = t.updated
		}
	}
	dirs := make([]string, 0, len(latest))
	for d := range latest {
		dirs = append(dirs, d)
	}
	sort.Slice(dirs, func(a, b int) bool { return latest[dirs[a]].After(latest[dirs[b]]) })
	return dirs
}

// scan brings every transcript up to date, and forgets transcripts that are
// gone or cannot be read. ix.mu must be held.
func (ix *Index) scan() {
	dir, err := ConfigDir()
	if err != nil {
		return
	}
	paths, _ := filepath.Glob(filepath.Join(dir, "projects", "*", "*.jsonl"))
	seen := map[string]bool{}
	for _, path := range paths {
		t := ix.files[path]
		if t == nil {
			t = &transcript{sessionID: strings.TrimSuffix(filepath.Base(path), ".jsonl")}
		}
		if t.update(path) != nil {
			continue
		}
		ix.files[path] = t
		seen[path] = true
	}
	for path := range ix.files {
		if !seen[path] {
			delete(ix.files, path)
		}
	}
}

// update reads what was appended to the transcript at path since the last
// call. A line still being written, with no newline yet, is left for the
// next call. A file that shrank was replaced and is read again from the
// start.
func (t *transcript) update(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	t.updated = info.ModTime()
	if info.Size() < t.offset {
		*t = transcript{sessionID: t.sessionID, updated: t.updated}
	}
	if info.Size() == t.offset {
		return nil
	}
	if _, err := f.Seek(t.offset, io.SeekStart); err != nil {
		return err
	}
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		line, err := r.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		t.offset += int64(len(line))
		t.read(line)
	}
}

var (
	cwdField        = []byte(`"cwd":`)
	prLinkType      = []byte(`"pr-link"`)
	customTitleType = []byte(`"custom-title"`)
	aiTitleType     = []byte(`"ai-title"`)
)

// read takes what it needs from one transcript line: the session's
// directory from the first line that has one, the latest of each kind of
// title, and any PR link. Lines are only decoded when a cheap byte search
// says they might matter, since most are large and irrelevant.
func (t *transcript) read(line []byte) {
	if bytes.Contains(line, customTitleType) || bytes.Contains(line, aiTitleType) {
		var rec struct {
			Type        string `json:"type"`
			CustomTitle string `json:"customTitle"`
			AITitle     string `json:"aiTitle"`
		}
		if json.Unmarshal(line, &rec) == nil {
			switch {
			case rec.Type == "custom-title" && rec.CustomTitle != "":
				t.customTitle = rec.CustomTitle
			case rec.Type == "ai-title" && rec.AITitle != "":
				t.aiTitle = rec.AITitle
			}
		}
	}
	if t.dir == "" && bytes.Contains(line, cwdField) {
		var rec struct {
			Cwd string `json:"cwd"`
		}
		if json.Unmarshal(line, &rec) == nil {
			t.dir = rec.Cwd
		}
	}
	if bytes.Contains(line, prLinkType) {
		var rec struct {
			Type         string `json:"type"`
			PRNumber     int    `json:"prNumber"`
			PRRepository string `json:"prRepository"`
		}
		if json.Unmarshal(line, &rec) != nil || rec.Type != "pr-link" || rec.PRRepository == "" || rec.PRNumber <= 0 {
			return
		}
		key := Key(rec.PRRepository, rec.PRNumber)
		for _, pr := range t.prs {
			if pr == key {
				return
			}
		}
		t.prs = append(t.prs, key)
	}
}

// Live is a session running right now in a terminal.
type Live struct {
	PID int
	// TTY is the session's terminal device, such as /dev/ttys072.
	TTY string
	// Busy is set while Claude is working.
	Busy bool
	// Waiting is set while Claude has stopped partway to ask for something,
	// such as a permission prompt or an answer to a question. With neither
	// set, Claude has finished and waits for the next message.
	Waiting bool
	// Dir is the folder the session runs in.
	Dir string
	// Name is what Claude Code calls the session: the name it was given, or
	// else the title Claude wrote for it. It is "" until there is either.
	Name string
}

// run runs a command and returns its stdout. Tests replace it.
var run = func(name string, args ...string) ([]byte, error) {
	return exec.Command(name, args...).Output()
}

// Running returns the sessions running in a terminal right now, by session
// ID. It asks `claude agents --json`, which also keeps listing sessions that
// have ended; those are left out by checking that their process is still
// there and has a terminal.
func Running() (map[string]Live, error) {
	out, err := run("claude", "agents", "--json")
	if err != nil {
		return nil, err
	}
	agents, err := parseAgents(out)
	if err != nil || len(agents) == 0 {
		return map[string]Live{}, err
	}
	pids := make([]string, 0, len(agents))
	for _, a := range agents {
		pids = append(pids, strconv.Itoa(a.PID))
	}
	// ps exits non-zero when some of the PIDs are gone, but still lists the
	// rest, so its output is used either way.
	psOut, _ := run("ps", "-o", "pid=,tty=", "-p", strings.Join(pids, ","))
	ttys := parsePS(psOut)

	running := map[string]Live{}
	for _, a := range agents {
		tty, ok := ttys[a.PID]
		if !ok || a.SessionID == "" {
			continue
		}
		running[a.SessionID] = Live{
			PID:     a.PID,
			TTY:     tty,
			Busy:    a.Status == "busy",
			Waiting: a.Status == "waiting",
			Dir:     a.Cwd,
			Name:    a.Name,
		}
	}
	return running, nil
}

// agent is one entry of `claude agents --json`.
type agent struct {
	SessionID string `json:"sessionId"`
	PID       int    `json:"pid"`
	Status    string `json:"status"`
	Cwd       string `json:"cwd"`
	Name      string `json:"name"`
}

func parseAgents(data []byte) ([]agent, error) {
	var agents []agent
	if err := json.Unmarshal(data, &agents); err != nil {
		return nil, err
	}
	return agents, nil
}

var psLine = regexp.MustCompile(`^\s*(\d+)\s+(\S+)`)

// parsePS reads `ps -o pid=,tty=` output into the terminal of each process
// that has one. ps shows "??" for a process without a terminal.
func parsePS(data []byte) map[int]string {
	ttys := map[int]string{}
	for _, line := range strings.Split(string(data), "\n") {
		m := psLine.FindStringSubmatch(line)
		if m == nil || m[2] == "??" || m[2] == "-" {
			continue
		}
		pid, _ := strconv.Atoi(m[1])
		ttys[pid] = "/dev/" + m[2]
	}
	return ttys
}
