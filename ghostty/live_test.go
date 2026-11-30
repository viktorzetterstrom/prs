package ghostty

import (
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// These tests check that the Ghostty installed here still has what this
// package's scripts use. Its AppleScript dictionary is new and may change
// between releases, and prs would only find out when a script fails. They
// change nothing: they read the dictionary, compile the scripts against it,
// and run only the ones that act on a tty no terminal has.
//
// Opt in with PRS_LIVE=1, or scripts/check-live, after updating Ghostty.
// GHOSTTY_APP names the app when it is not /Applications/Ghostty.app.

func liveOnly(t *testing.T) {
	t.Helper()
	if os.Getenv("PRS_LIVE") == "" {
		t.Skip("set PRS_LIVE=1 to check against the Ghostty installed here")
	}
}

func appPath() string {
	if app := os.Getenv("GHOSTTY_APP"); app != "" {
		return app
	}
	return "/Applications/Ghostty.app"
}

// noTTY is a tty no terminal has, so a script looking for it changes
// nothing.
const noTTY = "/dev/prs-live-check"

// dictionary is the part of an sdef file the checks read.
type dictionary struct {
	Suites []struct {
		Classes []struct {
			Name       string  `xml:"name,attr"`
			Properties []named `xml:"property"`
			Elements   []struct {
				Type string `xml:"type,attr"`
			} `xml:"element"`
		} `xml:"class"`
		Records []struct {
			Name       string  `xml:"name,attr"`
			Properties []named `xml:"property"`
		} `xml:"record-type"`
		Commands []struct {
			Name       string  `xml:"name,attr"`
			Parameters []named `xml:"parameter"`
		} `xml:"command"`
	} `xml:"suite"`
}

type named struct {
	Name   string `xml:"name,attr"`
	Access string `xml:"access,attr"`
}

func TestLiveDictionaryHasWhatTheScriptsUse(t *testing.T) {
	liveOnly(t)
	path := filepath.Join(appPath(), "Contents", "Resources", "Ghostty.sdef")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("no Ghostty dictionary to check: %v", err)
	}
	var d dictionary
	if err := xml.Unmarshal(data, &d); err != nil {
		t.Fatalf("%s: %v", path, err)
	}

	elements, properties, params := map[string][]string{}, map[string][]named{}, map[string][]string{}
	for _, s := range d.Suites {
		for _, c := range s.Classes {
			for _, e := range c.Elements {
				elements[c.Name] = append(elements[c.Name], e.Type)
			}
			properties[c.Name] = append(properties[c.Name], c.Properties...)
		}
		for _, r := range s.Records {
			properties[r.Name] = append(properties[r.Name], r.Properties...)
		}
		for _, c := range s.Commands {
			params[c.Name] = []string{}
			for _, p := range c.Parameters {
				params[c.Name] = append(params[c.Name], p.Name)
			}
		}
	}

	// The scripts go through windows, their tabs and the tabs' terminals.
	for class, element := range map[string]string{"application": "window", "window": "tab", "tab": "terminal"} {
		if !slices.Contains(elements[class], element) {
			t.Errorf("a %s no longer has %ss", class, element)
		}
	}
	has := func(class, property string, writable bool) {
		t.Helper()
		i := slices.IndexFunc(properties[class], func(p named) bool { return p.Name == property })
		switch {
		case i < 0:
			t.Errorf("a %s no longer has a %q", class, property)
		case writable && properties[class][i].Access != "rw":
			t.Errorf("a %s's %q can no longer be set", class, property)
		}
	}
	has("application", "front window", false)
	has("terminal", "tty", false)
	has("terminal", "name override", true)
	has("surface configuration", "initial working directory", false)
	has("surface configuration", "initial input", false)
	for command, want := range map[string][]string{
		"focus":      nil,
		"close":      nil,
		"new tab":    {"in", "with configuration"},
		"new window": {"with configuration"},
	} {
		got, ok := params[command]
		if !ok {
			t.Errorf("there is no %q command any more", command)
		}
		for _, p := range want {
			if !slices.Contains(got, p) {
				t.Errorf("%q no longer takes %q", command, p)
			}
		}
	}
}

// TestLiveScriptsCompile compiles every script against the dictionary,
// without running it, which catches a command or a parameter that is gone.
// A property that is gone still compiles, as AppleScript takes an unknown
// word for a variable, so the dictionary test checks those.
func TestLiveScriptsCompile(t *testing.T) {
	liveOnly(t)
	if _, err := os.Stat(appPath()); err != nil {
		t.Skipf("no Ghostty to compile against: %v", err)
	}
	dir := t.TempDir()
	for name, script := range map[string]string{
		"focus":   focusScript(noTTY),
		"close":   closeScript(noTTY),
		"new tab": newTabScript(dir, "true"),
		"titles":  titlesScript(map[string]string{noTTY: "🔵 x"}, []string{"🔵 "}),
	} {
		out, err := exec.Command("osacompile", "-o", filepath.Join(dir, "s.scpt"), "-e", script).CombinedOutput()
		if err != nil {
			t.Errorf("the %s script no longer compiles: %v\n%s\n%s", name, err, out, script)
		}
	}
}

func TestLiveScriptsRun(t *testing.T) {
	liveOnly(t)
	if !Running() {
		t.Skip("not running in Ghostty; a script would start it")
	}
	app := App{}
	if found, err := app.Focus(noTTY); err != nil || found {
		t.Errorf("Focus on a tty no terminal has = %v, %v; want false, nil", found, err)
	}
	if closed, err := app.Close(noTTY); err != nil || closed != ClosedNothing {
		t.Errorf("Close on a tty no terminal has = %q, %v; want nothing closed", closed, err)
	}
	// A prefix no title has, so nothing is cleared, and a title for a tty
	// no terminal has, so nothing is set; the script still reads every
	// terminal's tty and title override.
	if err := app.SetTitles(map[string]string{noTTY: "x"}, []string{"⁣prs live check "}); err != nil {
		t.Errorf("SetTitles: %v", err)
	}
}
