package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/viktorzetterstrom/prs/claude"
	"github.com/viktorzetterstrom/prs/config"
)

// stdin is what `prs statusline` reads Claude Code's report from; tests
// replace it.
var stdin io.Reader = os.Stdin

// runStatusline handles `prs statusline`, which Claude Code runs as its
// status line to hand prs the usage it reports, and `prs statusline
// install`, which sets that up.
func runStatusline(args []string, stdout io.Writer) error {
	switch {
	case len(args) == 0:
		recordUsage(stdin, time.Now())
		return nil
	case len(args) == 1 && args[0] == "install":
		return installStatusline(stdout)
	default:
		return usageError(fmt.Sprintf("unknown statusline command %q (want install)", args[0]))
	}
}

// statusInput is the part of what Claude Code sends its status line that
// prs keeps: the subscription's usage limits.
type statusInput struct {
	RateLimits *struct {
		FiveHour *rateWindow `json:"five_hour"`
		SevenDay *rateWindow `json:"seven_day"`
	} `json:"rate_limits"`
}

// rateWindow is one limit as the status line reports it.
type rateWindow struct {
	UsedPercentage *float64 `json:"used_percentage"`
	// ResetsAt is in Unix seconds.
	ResetsAt *float64 `json:"resets_at"`
}

func (w *rateWindow) window() *config.UsageWindow {
	if w == nil || w.UsedPercentage == nil || w.ResetsAt == nil {
		return nil
	}
	return &config.UsageWindow{Used: *w.UsedPercentage, Resets: time.Unix(int64(*w.ResetsAt), 0)}
}

// recordUsage saves the usage in Claude Code's report on r. It prints
// nothing, so the status line stays empty, and it ignores errors, since a
// status line that fails is worse than usage that is a little old. A report
// without usage, such as one from before a session's first reply, leaves
// the saved usage as it was.
func recordUsage(r io.Reader, now time.Time) {
	var in statusInput
	if err := json.NewDecoder(io.LimitReader(r, 1<<20)).Decode(&in); err != nil || in.RateLimits == nil {
		return
	}
	u := config.Usage{Updated: now, Session: in.RateLimits.FiveHour.window(), Week: in.RateLimits.SevenDay.window()}
	if u.Session == nil && u.Week == nil {
		return
	}
	_ = config.SaveUsage(u)
}

// prsCommand is the command Claude Code runs to run prs's subcommand sub,
// as its status line or as a hook: this binary, by its full path, as
// Claude Code may not have its folder on its PATH.
func prsCommand(sub string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	if strings.ContainsAny(exe, " '\"\\$`") {
		exe = "'" + strings.ReplaceAll(exe, "'", `'\''`) + "'"
	}
	return exe + " " + sub, nil
}

// installStatusline makes `prs statusline` Claude Code's status line in its
// user settings. Claude Code has room for one, so a status line that is
// already there is left alone. The setting is put in as text at the top of
// the file, so the rest of it stays as it was.
func installStatusline(stdout io.Writer) error {
	dir, err := claude.ConfigDir()
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "settings.json")
	command, err := prsCommand("statusline")
	if err != nil {
		return err
	}
	quoted, _ := json.Marshal(command)
	entry := `{"type": "command", "command": ` + string(quoted) + `}`

	// A settings file kept elsewhere and linked in is written where it is.
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		data, err = []byte("{}\n"), nil
	}
	if err != nil {
		return err
	}
	var settings map[string]json.RawMessage
	if err := json.Unmarshal(data, &settings); err != nil {
		return fmt.Errorf("could not read %s: %w", path, err)
	}
	if raw, ok := settings["statusLine"]; ok {
		var current struct {
			Command string `json:"command"`
		}
		_ = json.Unmarshal(raw, &current)
		if current.Command == command {
			fmt.Fprintf(stdout, "already installed in %s\n", path)
			return nil
		}
		return fmt.Errorf("%s already has a status line, %s, and Claude Code takes only one; remove it to use prs's", path, raw)
	}

	open := bytes.IndexByte(data, '{')
	sep := ","
	if bytes.HasPrefix(bytes.TrimSpace(data[open+1:]), []byte("}")) {
		sep = ""
	}
	var out bytes.Buffer
	out.Write(data[:open+1])
	out.WriteString("\n  \"statusLine\": " + entry + sep)
	out.Write(data[open+1:])
	if !json.Valid(out.Bytes()) {
		return fmt.Errorf("could not add the status line to %s without breaking it", path)
	}
	if err := writeKeepingMode(path, out.Bytes()); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "installed in %s: Claude Code now runs %s as its status line\n", path, command)
	return nil
}

// writeKeepingMode replaces the file at path with data, keeping its
// permissions, or 0644 for a new file.
func writeKeepingMode(path string, data []byte) error {
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".settings-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
