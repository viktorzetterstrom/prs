package ghostty

import (
	"errors"
	"strings"
	"testing"
)

// stubRun replaces osascript: every script run is recorded, and returns
// result and err.
func stubRun(t *testing.T, result string, err error) *[]string {
	t.Helper()
	orig := run
	t.Cleanup(func() { run = orig })
	var scripts []string
	run = func(s string) (string, error) {
		scripts = append(scripts, s)
		return result, err
	}
	return &scripts
}

func contains(t *testing.T, script string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(script, w) {
			t.Errorf("script lacks %q:\n%s", w, script)
		}
	}
}

func TestFocusFindsTheTerminalByItsTTY(t *testing.T) {
	scripts := stubRun(t, "focused", nil)
	found, err := App{}.Focus("/dev/ttys010")
	if err != nil || !found {
		t.Fatalf("Focus = %v, %v", found, err)
	}
	contains(t, (*scripts)[0], `if tty of s is "/dev/ttys010" then`, "focus s")

	stubRun(t, "missing", nil)
	if found, _ := (App{}).Focus("/dev/ttys010"); found {
		t.Error("a tty with no Ghostty terminal is not found")
	}
}

func TestCloseSaysWhatItClosed(t *testing.T) {
	for res, want := range map[string]Closed{"tab": ClosedTab, "split": ClosedSplit, "missing": ClosedNothing} {
		scripts := stubRun(t, res, nil)
		got, err := App{}.Close("/dev/ttys040")
		if err != nil || got != want {
			t.Errorf("Close with %q = %q, %v; want %q", res, got, err, want)
		}
		contains(t, (*scripts)[0], `if tty of s is "/dev/ttys040" then`, "close s")
	}

	stubRun(t, "", errors.New("not allowed"))
	if _, err := (App{}).Close("/dev/ttys040"); err == nil {
		t.Error("a failed script is an error")
	}
}

func TestNewTabTypesTheCommandInDir(t *testing.T) {
	scripts := stubRun(t, "", nil)
	if err := (App{}).NewTab("/work/two", `claude --name 'it'\''s "x"'`); err != nil {
		t.Fatal(err)
	}
	contains(t, (*scripts)[0],
		`initial working directory:"/work/two"`,
		`initial input:"claude --name 'it'\\''s \"x\"'" & linefeed`,
		"new tab in front window",
		"new window with configuration",
	)
}

func TestSetTitlesSetsSomeAndClearsTheRestOfOurs(t *testing.T) {
	scripts := stubRun(t, "", nil)
	err := App{}.SetTitles(map[string]string{"/dev/ttys002": "🟢 two", "/dev/ttys001": "🔵 one"}, []string{"🔵 ", "🟢 "})
	if err != nil {
		t.Fatal(err)
	}
	s := (*scripts)[0]
	contains(t, s,
		`if y is "/dev/ttys001" then`,
		`set name override of s to "🔵 one"`,
		`else if y is "/dev/ttys002" then`,
		`else if o starts with "🔵 " or o starts with "🟢 " then`,
		`set name override of s to ""`,
	)
	if strings.Index(s, "ttys001") > strings.Index(s, "ttys002") {
		t.Error("terminals should be listed in tty order, so the script is the same each time")
	}

	stubRun(t, "", nil)
	if err := (App{}).SetTitles(nil, []string{"🔵 "}); err != nil {
		t.Fatal(err)
	}

	scripts = stubRun(t, "", nil)
	if err := (App{}).SetTitles(nil, nil); err != nil || len(*scripts) != 0 {
		t.Errorf("with nothing to set or clear there is nothing to run: %v %v", *scripts, err)
	}
}

func TestQuoteEscapes(t *testing.T) {
	if got := quote(`a "b" \c`); got != `"a \"b\" \\c"` {
		t.Fatalf("quote = %s", got)
	}
}
