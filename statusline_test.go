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

// statusReport is what Claude Code sends its status line, cut down to what
// matters here and a little around it.
const statusReport = `{"session_id":"s","model":{"id":"claude-opus-5-5"},
	"rate_limits":{"five_hour":{"used_percentage":32.4,"resets_at":1796040000},
	"seven_day":{"used_percentage":61,"resets_at":1796400000}}}`

func TestStatuslineSavesTheUsageAndPrintsNothing(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	stdin = strings.NewReader(statusReport)
	t.Cleanup(func() { stdin = os.Stdin })
	out, errOut, err := runCLI(t, "statusline")
	if err != nil || out != "" || errOut != "" {
		t.Fatalf("the status line should print nothing: %q %q %v", out, errOut, err)
	}
	u, ok, err := config.LoadUsage()
	if !ok || err != nil || u.Session == nil || u.Week == nil {
		t.Fatalf("both windows should be saved: %+v %v %v", u, ok, err)
	}
	if u.Session.Used != 32.4 || !u.Session.Resets.Equal(time.Unix(1796040000, 0)) || u.Week.Used != 61 {
		t.Errorf("saved %+v %+v", *u.Session, *u.Week)
	}
}

func TestStatuslineKeepsTheUsageWhenAReportHasNone(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Cleanup(func() { stdin = os.Stdin })
	stdin = strings.NewReader(statusReport)
	runCLI(t, "statusline")
	for _, report := range []string{`{"session_id":"s"}`, `{"rate_limits":{}}`, `not json`} {
		stdin = strings.NewReader(report)
		if _, _, err := runCLI(t, "statusline"); err != nil {
			t.Fatalf("a status line should never fail, got %v for %s", err, report)
		}
	}
	if u, ok, _ := config.LoadUsage(); !ok || u.Session == nil || u.Session.Used != 32.4 {
		t.Fatalf("reports without usage should leave the saved usage alone: %+v", u)
	}
}

func TestStatuslineInstallAddsOnlyTheSetting(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	path := filepath.Join(dir, "settings.json")
	before := "{\n  \"model\": \"opus\",\n  \"theme\": \"auto\"\n}\n"
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _, err := runCLI(t, "statusline", "install")
	// The temp folder is behind a link on macOS, which install follows.
	resolved, _ := filepath.EvalSymlinks(path)
	if err != nil || !strings.Contains(out, "installed in "+resolved) {
		t.Fatalf("install: %q %v", out, err)
	}
	data, _ := os.ReadFile(path)
	command, _ := prsCommand("statusline")
	quoted, _ := json.Marshal(command)
	want := "{\n  \"statusLine\": {\"type\": \"command\", \"command\": " + string(quoted) + "}," + before[1:]
	if string(data) != want {
		t.Fatalf("only the status line should be added:\n%s\nwant:\n%s", data, want)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("the file's permissions should be kept, got %v", info.Mode().Perm())
	}
	if out, _, err := runCLI(t, "statusline", "install"); err != nil || !strings.Contains(out, "already installed") {
		t.Fatalf("installing again should change nothing: %q %v", out, err)
	}
	if again, _ := os.ReadFile(path); string(again) != want {
		t.Fatalf("installing again changed the file:\n%s", again)
	}
}

func TestStatuslineInstallIntoAnEmptyOrMissingFile(t *testing.T) {
	for _, before := range []string{"", "{}\n"} {
		dir := t.TempDir()
		t.Setenv("CLAUDE_CONFIG_DIR", dir)
		path := filepath.Join(dir, "settings.json")
		if before != "" {
			os.WriteFile(path, []byte(before), 0o644)
		}
		if _, _, err := runCLI(t, "statusline", "install"); err != nil {
			t.Fatal(err)
		}
		var settings struct {
			StatusLine struct{ Type, Command string } `json:"statusLine"`
		}
		data, _ := os.ReadFile(path)
		if err := json.Unmarshal(data, &settings); err != nil || settings.StatusLine.Type != "command" || !strings.HasSuffix(settings.StatusLine.Command, " statusline") {
			t.Fatalf("from %q: %s %v", before, data, err)
		}
	}
}

func TestStatuslineInstallLeavesAnotherStatusLineAlone(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	path := filepath.Join(dir, "settings.json")
	before := `{"statusLine": {"type": "command", "command": "~/bin/my-line"}}`
	os.WriteFile(path, []byte(before), 0o644)
	_, _, err := runCLI(t, "statusline", "install")
	if err == nil || !strings.Contains(err.Error(), "already has a status line") {
		t.Fatalf("expected a refusal, got %v", err)
	}
	if data, _ := os.ReadFile(path); string(data) != before {
		t.Fatalf("the other status line should be untouched: %s", data)
	}
}
