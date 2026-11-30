package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/viktorzetterstrom/prs/config"
)

// stubTitles makes the tab title hook find its terminal at /dev/ttys001,
// take /work/prs for a checkout of viktorzetterstrom/prs, and record the
// titles it writes instead of writing them. prs's config is a temporary
// one, for the sessions started with n.
func stubTitles(t *testing.T) *[]string {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	origTTY, origWrite, origRepo := sessionTTY, writeTitle, repoOf
	t.Cleanup(func() { sessionTTY, writeTitle, repoOf = origTTY, origWrite, origRepo })
	var titles []string
	sessionTTY = func() (string, error) { return "/dev/ttys001", nil }
	writeTitle = func(tty, title string) error {
		if tty != "/dev/ttys001" {
			t.Errorf("title written to %s, not the session's terminal", tty)
		}
		titles = append(titles, title)
		return nil
	}
	repoOf = func(dir string) string {
		if dir == "/work/prs" {
			return "viktorzetterstrom/prs"
		}
		return ""
	}
	return &titles
}

// hook runs `prs tabtitle` on the input Claude Code would send for event,
// in a session in dir, with more fields from extra, and returns what it
// printed.
func hook(t *testing.T, event, dir, transcript string, extra map[string]string) string {
	t.Helper()
	in := map[string]string{"session_id": "s1", "transcript_path": transcript, "cwd": dir, "hook_event_name": event}
	for k, v := range extra {
		in[k] = v
	}
	data, _ := json.Marshal(in)
	orig := stdin
	t.Cleanup(func() { stdin = orig })
	stdin = strings.NewReader(string(data))
	out, errOut, err := runCLI(t, "tabtitle")
	if err != nil || errOut != "" {
		t.Fatalf("the hook should never fail or complain: %v %q", err, errOut)
	}
	return out
}

func TestTabTitleFollowsWhatClaudeIsDoing(t *testing.T) {
	titles := stubTitles(t)
	for _, c := range []struct {
		event string
		extra map[string]string
		want  string
	}{
		{"SessionStart", nil, "prs ✳"},
		{"UserPromptSubmit", nil, "prs ◐"},
		{"PreToolUse", map[string]string{"tool_name": "AskUserQuestion"}, "prs ?"},
		{"PostToolUse", map[string]string{"tool_name": "AskUserQuestion"}, "prs ◐"},
		{"Notification", map[string]string{"notification_type": "permission_prompt"}, "prs ?"},
		{"PostToolUse", map[string]string{"tool_name": "Bash"}, "prs ◐"},
		{"Stop", nil, "prs ✳"},
		{"Notification", map[string]string{"notification_type": "idle_prompt"}, "prs ✳"},
	} {
		*titles = nil
		if out := hook(t, c.event, "/work/prs", "", c.extra); out != "" {
			t.Errorf("%s: the hook should print nothing, as Claude reads it: %q", c.event, out)
		}
		if len(*titles) != 1 || (*titles)[0] != c.want {
			t.Errorf("%s %v: titles %q, want %q", c.event, c.extra, *titles, c.want)
		}
	}

	*titles = nil
	hook(t, "Notification", "/work/prs", "", map[string]string{"notification_type": "auth_success"})
	hook(t, "PreToolUse", "/work/prs", "", map[string]string{"tool_name": "Bash"})
	hook(t, "SubagentStop", "/work/prs", "", nil)
	if len(*titles) != 0 {
		t.Errorf("events that change nothing should leave the title alone: %q", *titles)
	}
}

func TestTabTitleShowsOnlyANameTheSessionWasGiven(t *testing.T) {
	titles := stubTitles(t)
	dir := t.TempDir()
	transcript := filepath.Join(dir, "s1.jsonl")
	if err := os.WriteFile(transcript, []byte(`{"type":"ai-title","aiTitle":"Ok","sessionId":"s1"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hook(t, "Stop", "/work/prs", transcript, nil)

	// A session started with n's prompt has its name in sessions.json
	// until its transcript has one.
	if err := config.SaveSessions([]config.Session{{ID: "s1", Name: "from n", Started: time.Now()}}); err != nil {
		t.Fatal(err)
	}
	hook(t, "Stop", "/work/prs", transcript, nil)

	f, _ := os.OpenFile(transcript, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"type":"custom-title","customTitle":"fix \u0007login","sessionId":"s1"}` + "\n")
	f.Close()
	hook(t, "Stop", "/work/prs", transcript, nil)

	hook(t, "Stop", "/tmp/scratch", "", map[string]string{"session_id": "s2"})

	want := []string{"prs ✳", "prs ✳ from n", "prs ✳ fix login", "scratch ✳"}
	if strings.Join(*titles, "|") != strings.Join(want, "|") {
		t.Errorf("titles %q, want %q: Claude's own title never shows, a /rename wins, control characters go, and a folder that is no checkout goes by its name", *titles, want)
	}
}

func TestTabTitleIgnoresInputItCannotRead(t *testing.T) {
	titles := stubTitles(t)
	orig := stdin
	t.Cleanup(func() { stdin = orig })
	stdin = strings.NewReader("not json")
	if out, errOut, err := runCLI(t, "tabtitle"); err != nil || out != "" || errOut != "" || len(*titles) != 0 {
		t.Errorf("bad input should be ignored quietly: %q %q %v %q", out, errOut, err, *titles)
	}
}

func TestTabTitleInstallAddsHooksAndTurnsClaudesTitlesOff(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	path := filepath.Join(dir, "settings.json")
	other := `{"matcher": "Bash", "hooks": [{"type": "command", "command": "my-linter"}]}`
	before := "{\n  \"model\": \"opus\",\n  \"env\": {\"VISUAL\": \"code --wait\"},\n" +
		"  \"hooks\": {\"PostToolUse\": [" + other + "],\n" +
		"    \"Stop\": [{\"hooks\": [{\"type\": \"command\", \"command\": \"/old/place/prs tabtitle\"}]}]},\n" +
		"  \"theme\": \"auto\"\n}\n"
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _, err := runCLI(t, "tabtitle", "install")
	if err != nil || !strings.Contains(out, "installed in") {
		t.Fatalf("install: %q %v", out, err)
	}
	data, _ := os.ReadFile(path)
	text := string(data)
	if !strings.HasPrefix(text, "{\n  \"model\": \"opus\",\n  \"env\": ") || !strings.HasSuffix(text, ",\n  \"theme\": \"auto\"\n}\n") {
		t.Errorf("the settings around hooks and env should stay as they were:\n%s", text)
	}
	var settings struct {
		Env   map[string]string `json:"env"`
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Command string `json:"command"`
				Timeout int    `json:"timeout"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatalf("the settings should still be JSON: %v\n%s", err, text)
	}
	if settings.Env[disableTitles] != "1" || settings.Env["VISUAL"] != "code --wait" {
		t.Errorf("Claude's own titles should be off, and the other env kept: %v", settings.Env)
	}
	command, _ := prsCommand("tabtitle")
	for _, h := range titleHooks {
		found := 0
		for _, g := range settings.Hooks[h.event] {
			for _, e := range g.Hooks {
				if e.Command == command && g.Matcher == h.matcher && e.Timeout > 0 {
					found++
				}
				if strings.HasPrefix(e.Command, "/old/place") {
					t.Errorf("%s: an earlier prs's hook should be replaced", h.event)
				}
			}
		}
		if found != 1 {
			t.Errorf("%s should run %s once with matcher %q, found %d", h.event, command, h.matcher, found)
		}
	}
	if g := settings.Hooks["PostToolUse"][0]; g.Matcher != "Bash" || g.Hooks[0].Command != "my-linter" {
		t.Errorf("other hooks should be kept: %+v", settings.Hooks["PostToolUse"])
	}

	if out, _, err := runCLI(t, "tabtitle", "install"); err != nil || !strings.Contains(out, "already installed") {
		t.Fatalf("installing again should change nothing: %q %v", out, err)
	}
	if again, _ := os.ReadFile(path); string(again) != text {
		t.Fatalf("installing again changed the file:\n%s", again)
	}

	if out, _, err := runCLI(t, "tabtitle", "uninstall"); err != nil || !strings.Contains(out, "uninstalled") {
		t.Fatalf("uninstall: %q %v", out, err)
	}
	data, _ = os.ReadFile(path)
	settings.Env, settings.Hooks = nil, nil
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatal(err)
	}
	if _, ok := settings.Env[disableTitles]; ok || settings.Env["VISUAL"] != "code --wait" {
		t.Errorf("uninstall should give Claude its titles back and keep the other env: %v", settings.Env)
	}
	if len(settings.Hooks) != 1 || len(settings.Hooks["PostToolUse"]) != 1 || settings.Hooks["PostToolUse"][0].Hooks[0].Command != "my-linter" {
		t.Errorf("uninstall should leave only the other hooks: %s", data)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("the file's permissions should be kept, got %v", info.Mode().Perm())
	}
}

func TestTabTitleInstallIntoAMissingFileAndBackOut(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	if _, _, err := runCLI(t, "tabtitle", "install"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil || !json.Valid(data) || !strings.Contains(string(data), disableTitles) {
		t.Fatalf("install should write a new settings file: %v\n%s", err, data)
	}
	if _, _, err := runCLI(t, "tabtitle", "uninstall"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "settings.json")); strings.TrimSpace(string(data)) != "{}" {
		t.Errorf("uninstall should leave nothing of it:\n%s", data)
	}
	if out, _, err := runCLI(t, "tabtitle", "uninstall"); err != nil || !strings.Contains(out, "not installed") {
		t.Errorf("uninstalling again should say there is nothing to do: %q %v", out, err)
	}
}

func TestIsTabTitleHook(t *testing.T) {
	for command, want := range map[string]bool{
		"/Users/me/go/bin/prs tabtitle":        true,
		"'/Users/me/my apps/prs' tabtitle":     true,
		"prs tabtitle":                         true,
		"/Users/me/go/bin/prs statusline":      false,
		"my-own-thing tabtitle":                false,
		"/Users/me/bin/prs tabtitle --verbose": false,
	} {
		if got := isTabTitleHook(command); got != want {
			t.Errorf("isTabTitleHook(%q) = %v, want %v", command, got, want)
		}
	}
}
