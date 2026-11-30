package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/github"
)

// This file is `prs tabtitle`, which Claude Code runs as a hook on the
// events that change what a session is doing, so that the session's
// terminal tab is titled with its repo, what it is doing, and the name it
// was given, such as "prs ✳ fix login". `prs tabtitle install` sets that
// up in Claude Code's user settings, with Claude's own titles turned off,
// and `prs tabtitle uninstall` takes it out again. It needs prs to run
// only as the hook, and works in any terminal that takes a title.

// disableTitles is the setting that keeps Claude Code from setting the
// terminal's title itself.
const disableTitles = "CLAUDE_CODE_DISABLE_TERMINAL_TITLE"

// titleHooks is the events prs runs on, each with the matcher it takes,
// "" for none: a session starting, a prompt sent, Claude asking a question
// or for permission, a tool done, which is Claude back at work after
// being given it, and Claude done.
var titleHooks = []struct{ event, matcher string }{
	{"SessionStart", ""},
	{"UserPromptSubmit", ""},
	{"PreToolUse", "AskUserQuestion"},
	{"PostToolUse", "*"},
	{"Notification", ""},
	{"Stop", ""},
}

// The glyphs a title shows for what Claude is doing: Claude Code's own,
// its asterisk when it is done and one of its spinner's while it works,
// and a question mark while it waits for an answer or for permission.
const (
	glyphDone    = "✳"
	glyphBusy    = "◐"
	glyphWaiting = "?"
)

// runTabTitle handles `prs tabtitle`, and its install and uninstall.
func runTabTitle(args []string, stdout io.Writer) error {
	switch {
	case len(args) == 0:
		setTabTitle(stdin)
		return nil
	case len(args) == 1 && args[0] == "install":
		return installTabTitle(stdout)
	case len(args) == 1 && (args[0] == "uninstall" || args[0] == "remove"):
		return uninstallTabTitle(stdout)
	}
	return usageError(fmt.Sprintf("unknown tabtitle command %q (want install or uninstall)", strings.Join(args, " ")))
}

// hookInput is the part of what Claude Code hands a hook that prs reads.
type hookInput struct {
	SessionID        string `json:"session_id"`
	TranscriptPath   string `json:"transcript_path"`
	Cwd              string `json:"cwd"`
	Event            string `json:"hook_event_name"`
	ToolName         string `json:"tool_name"`
	NotificationType string `json:"notification_type"`
}

// glyphFor is the glyph for what the event leaves Claude doing, or "" for
// an event that changes nothing, such as a login notice.
func glyphFor(in hookInput) string {
	switch in.Event {
	case "SessionStart", "Stop":
		return glyphDone
	case "UserPromptSubmit", "PostToolUse":
		return glyphBusy
	case "PreToolUse":
		if in.ToolName == "AskUserQuestion" {
			return glyphWaiting
		}
	case "Notification":
		switch in.NotificationType {
		case "permission_prompt", "elicitation_dialog":
			return glyphWaiting
		case "idle_prompt":
			// Claude has waited a while for the next message, which also
			// puts right a title left busy by a turn cut short with esc,
			// which runs no Stop hook.
			return glyphDone
		}
	}
	return ""
}

// repoOf is github.RepoOf; tests replace it.
var repoOf = github.RepoOf

// tabTitle is the session's title, with glyph for what Claude is doing:
// the name of the repo its folder is a checkout of, or else the folder's,
// the glyph, and the name the session was given, if any.
func tabTitle(in hookInput, glyph string) string {
	where := filepath.Base(in.Cwd)
	if repo := repoOf(in.Cwd); repo != "" {
		where = github.PR{Repo: repo}.ShortRepo()
	}
	title := where + " " + glyph
	if name := sessionName(in); name != "" {
		title += " " + name
	}
	return printable(title)
}

// sessionName is the name the session was given: with --name or /rename,
// as its transcript says, or until it has one, with n's prompt in prs, as
// sessions.json says. A title Claude Code wrote for it does not count.
func sessionName(in hookInput) string {
	if name := claude.CustomTitle(in.TranscriptPath); name != "" {
		return name
	}
	sessions, _ := config.LoadSessions()
	for _, s := range sessions {
		if s.ID == in.SessionID {
			return s.Name
		}
	}
	return ""
}

// printable is s without control characters, which would end the title's
// escape sequence early.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

// setTabTitle titles the terminal of the session the hook input on r is
// from. It prints nothing, since what some hooks print goes to Claude, and
// it ignores errors, since a hook that fails gets in the way of the
// session more than a stale title does.
func setTabTitle(r io.Reader) {
	var in hookInput
	if err := json.NewDecoder(io.LimitReader(r, 1<<20)).Decode(&in); err != nil {
		return
	}
	glyph := glyphFor(in)
	if glyph == "" {
		return
	}
	tty, err := sessionTTY()
	if err != nil {
		return
	}
	_ = writeTitle(tty, tabTitle(in, glyph))
}

// sessionTTY is the terminal of the Claude Code session that runs this
// hook: that of the nearest process above this one that has a terminal,
// as Claude Code runs its hooks without one. Tests replace it.
var sessionTTY = func() (string, error) {
	pid := os.Getppid()
	for range 10 {
		if pid <= 1 {
			break
		}
		out, err := exec.Command("ps", "-o", "ppid=,tty=", "-p", strconv.Itoa(pid)).Output()
		if err != nil {
			return "", err
		}
		f := strings.Fields(string(out))
		if len(f) != 2 {
			break
		}
		if f[1] != "??" && f[1] != "-" {
			return "/dev/" + f[1], nil
		}
		pid, _ = strconv.Atoi(f[0])
	}
	return "", errors.New("no process above this one has a terminal")
}

// writeTitle sets the title of the terminal at tty, with the escape
// sequence terminals take for one. Tests replace it.
var writeTitle = func(tty, title string) error {
	f, err := os.OpenFile(tty, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	if _, err := f.WriteString("\x1b]2;" + title + "\x07"); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// claudeSettings is the path of Claude Code's user settings, and what is
// in it: "{}" for a file that is not there yet. A settings file kept
// elsewhere and linked in is read and written where it is.
func claudeSettings() (string, []byte, error) {
	dir, err := claude.ConfigDir()
	if err != nil {
		return "", nil, err
	}
	path := filepath.Join(dir, "settings.json")
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return path, []byte("{}\n"), nil
	}
	return path, data, err
}

// isTabTitleHook reports whether a hook's command is prs tabtitle's, from
// this binary or an earlier one somewhere else.
func isTabTitleHook(command string) bool {
	command = strings.Trim(strings.TrimSpace(command), "'")
	return strings.HasSuffix(command, " tabtitle") && strings.Contains(filepath.Base(strings.TrimSuffix(command, " tabtitle")), "prs")
}

// withTabTitleHooks is the hooks setting raw, with prs tabtitle's taken
// out and, unless command is "", put back in running command. Other hooks
// are kept as they are, and an event or matcher left with none is taken
// out.
func withTabTitleHooks(raw json.RawMessage, command string) (map[string][]json.RawMessage, error) {
	hooks := map[string][]json.RawMessage{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &hooks); err != nil {
			return nil, fmt.Errorf("could not read the hooks setting: %w", err)
		}
	}
	for event, groups := range hooks {
		var kept []json.RawMessage
		for _, g := range groups {
			var group map[string]json.RawMessage
			var entries []json.RawMessage
			if json.Unmarshal(g, &group) != nil || json.Unmarshal(group["hooks"], &entries) != nil {
				kept = append(kept, g)
				continue
			}
			var others []json.RawMessage
			for _, e := range entries {
				var entry struct {
					Command string `json:"command"`
				}
				if json.Unmarshal(e, &entry) != nil || !isTabTitleHook(entry.Command) {
					others = append(others, e)
				}
			}
			switch {
			case len(others) == len(entries):
				kept = append(kept, g)
			case len(others) > 0:
				group["hooks"], _ = json.Marshal(others)
				changed, _ := json.Marshal(group)
				kept = append(kept, changed)
			}
		}
		if len(kept) == 0 {
			delete(hooks, event)
		} else {
			hooks[event] = kept
		}
	}
	if command == "" {
		return hooks, nil
	}
	for _, h := range titleHooks {
		group := map[string]any{"hooks": []map[string]any{{"type": "command", "command": command, "timeout": 5}}}
		if h.matcher != "" {
			group["matcher"] = h.matcher
		}
		g, _ := json.Marshal(group)
		hooks[h.event] = append(hooks[h.event], g)
	}
	return hooks, nil
}

// withEnv is the env setting raw, with name set to value, or with value ""
// taken out.
func withEnv(raw json.RawMessage, name, value string) (map[string]json.RawMessage, error) {
	env := map[string]json.RawMessage{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &env); err != nil {
			return nil, fmt.Errorf("could not read the env setting: %w", err)
		}
	}
	if value == "" {
		delete(env, name)
	} else {
		env[name], _ = json.Marshal(value)
	}
	return env, nil
}

// changeTabTitle rewrites the hooks and env settings in Claude Code's
// user settings: with prs tabtitle's hooks and Claude's own titles off
// when command is set, or without them when it is "". It reports where
// the settings are, and whether that changed anything.
func changeTabTitle(command string) (string, bool, error) {
	path, data, err := claudeSettings()
	if err != nil {
		return "", false, err
	}
	var settings map[string]json.RawMessage
	if err := json.Unmarshal(data, &settings); err != nil {
		return path, false, fmt.Errorf("could not read %s: %w", path, err)
	}
	hooks, err := withTabTitleHooks(settings["hooks"], command)
	if err != nil {
		return path, false, err
	}
	value := ""
	if command != "" {
		value = "1"
	}
	env, err := withEnv(settings["env"], disableTitles, value)
	if err != nil {
		return path, false, err
	}

	out := data
	for _, s := range []struct {
		key   string
		value []byte
	}{{"hooks", indented(hooks)}, {"env", indented(env)}} {
		if string(s.value) == "{}" {
			s.value = nil
		}
		if s.value != nil && json.Valid(settings[s.key]) && jsonEqual(settings[s.key], s.value) {
			continue
		}
		if out, err = setMember(out, s.key, s.value); err != nil {
			return path, false, fmt.Errorf("%s: %w", path, err)
		}
	}
	if string(out) == string(data) {
		return path, false, nil
	}
	return path, true, writeKeepingMode(path, out)
}

// jsonEqual reports whether a and b are the same JSON value, however they
// are spaced.
func jsonEqual(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	ja, _ := json.Marshal(x)
	jb, _ := json.Marshal(y)
	return string(ja) == string(jb)
}

// installTabTitle sets up prs tabtitle in Claude Code's user settings.
func installTabTitle(stdout io.Writer) error {
	command, err := prsCommand("tabtitle")
	if err != nil {
		return err
	}
	path, changed, err := changeTabTitle(command)
	switch {
	case err != nil:
		return err
	case !changed:
		fmt.Fprintf(stdout, "already installed in %s\n", path)
	default:
		fmt.Fprintf(stdout, "installed in %s: Claude Code sessions started from now on title their tabs with %s, and leave their own titles off\n", path, command)
	}
	return nil
}

// uninstallTabTitle takes prs tabtitle out of Claude Code's user
// settings, and gives Claude its own titles back.
func uninstallTabTitle(stdout io.Writer) error {
	path, changed, err := changeTabTitle("")
	switch {
	case err != nil:
		return err
	case !changed:
		fmt.Fprintf(stdout, "not installed in %s\n", path)
	default:
		fmt.Fprintf(stdout, "uninstalled from %s: Claude Code sessions started from now on title their tabs themselves\n", path)
	}
	return nil
}
