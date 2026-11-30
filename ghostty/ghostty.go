// Package ghostty drives the Ghostty terminal on macOS through its
// AppleScript dictionary, Ghostty.app/Contents/Resources/Ghostty.sdef, by
// running osascript. It finds terminals by their tty, which is how prs
// knows where a Claude Code session runs.
//
// The dictionary is new in Ghostty and may change between releases. The
// live test, run with PRS_LIVE=1, checks that the installed Ghostty still
// has everything this package uses.
package ghostty

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Running reports whether this process runs in Ghostty.
func Running() bool { return os.Getenv("TERM_PROGRAM") == "ghostty" }

// App is the Ghostty app. Its zero value is ready to use.
type App struct{}

// run runs script with osascript and returns what it returned. Tests
// replace it.
var run = func(script string) (string, error) {
	out, err := exec.Command("osascript", "-e", script).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// Focus brings the terminal on tty to the front, and reports whether
// Ghostty has a terminal on tty.
func (App) Focus(tty string) (bool, error) {
	res, err := run(focusScript(tty))
	return res == "focused", err
}

// Closed is what closing a terminal closed.
type Closed string

const (
	// ClosedNothing means Ghostty has no terminal on that tty.
	ClosedNothing Closed = ""
	// ClosedTab means the terminal was its tab's only one, so the tab
	// closed with it.
	ClosedTab Closed = "tab"
	// ClosedSplit means other terminals stay in the tab.
	ClosedSplit Closed = "split"
)

// Close closes the terminal on tty, and says what that closed.
func (App) Close(tty string) (Closed, error) {
	res, err := run(closeScript(tty))
	if err != nil {
		return ClosedNothing, err
	}
	if c := Closed(res); c == ClosedTab || c == ClosedSplit {
		return c, nil
	}
	return ClosedNothing, nil
}

// NewTab opens a tab in dir, in the front window or a new one if there is
// none, and types command into its shell, so the shell is left behind when
// the command exits.
func (App) NewTab(dir, command string) error {
	_, err := run(newTabScript(dir, command))
	return err
}

// quote writes s as an AppleScript string literal.
func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// focusScript brings the Ghostty terminal on tty to the front. It returns
// "focused", or "missing" when no Ghostty terminal is on that tty.
func focusScript(tty string) string {
	return `tell application "Ghostty"
	repeat with w in windows
		repeat with t in tabs of w
			repeat with s in terminals of t
				if tty of s is ` + quote(tty) + ` then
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
				if tty of s is ` + quote(tty) + ` then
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
// if there is none, and types command into its shell.
func newTabScript(dir, command string) string {
	cfg := `{initial working directory:` + quote(dir) +
		`, initial input:` + quote(command) + ` & linefeed}`
	return `tell application "Ghostty"
	if (count of windows) > 0 then
		new tab in front window with configuration ` + cfg + `
	else
		new window with configuration ` + cfg + `
	end if
	activate
end tell`
}
