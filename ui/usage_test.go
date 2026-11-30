package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/github"
)

func TestUsageShowsBelowTheLegend(t *testing.T) {
	m := newTestModel(t, []string{"a/one"}, "")
	m, _ = send(m, tea.WindowSizeMsg{Width: 100, Height: 30}, refreshMsg{prs: []github.PR{{Number: 1, Title: "x", Repo: "a/one"}}})
	without, window := ansi.Strip(m.View()), m.windowHeight()
	if strings.Contains(without, "claude  session") {
		t.Fatalf("with no usage saved there should be no usage line:\n%s", without)
	}

	now := time.Now()
	session := now.Add(2 * time.Hour).Truncate(time.Minute)
	m, _ = send(m, usageMsg{ok: true, usage: config.Usage{
		Session: &config.UsageWindow{Used: 32.4, Resets: session},
		Week:    &config.UsageWindow{Used: 91, Resets: now.Add(3 * 24 * time.Hour)},
	}})
	v := ansi.Strip(m.View())
	lines := strings.Split(v, "\n")
	last := lines[len(lines)-1]
	if !strings.HasPrefix(last, "    claude  session 32% · resets "+resetTime(session, now)) || !strings.Contains(last, "week 91% · resets ") {
		t.Fatalf("the usage should be the last line, below the legend:\n%s", v)
	}
	if !strings.Contains(lines[len(lines)-3], "config") {
		t.Errorf("a blank line should part the usage from the legend:\n%s", v)
	}
	if m.windowHeight() != window-2 {
		t.Errorf("the list should give up the usage's two lines: window %d, was %d", m.windowHeight(), window)
	}

	// A window that has reset is not known until Claude reports again.
	m, _ = send(m, usageMsg{ok: true, usage: config.Usage{
		Session: &config.UsageWindow{Used: 99, Resets: now.Add(-time.Minute)},
		Week:    &config.UsageWindow{Used: 40, Resets: now.Add(time.Hour)},
	}})
	if v := ansi.Strip(m.View()); strings.Contains(v, "session") || !strings.Contains(v, "claude  week 40%") {
		t.Errorf("a reset window should be left out:\n%s", v)
	}
	m, _ = send(m, usageMsg{ok: true, usage: config.Usage{Session: &config.UsageWindow{Used: 99, Resets: now.Add(-time.Minute)}}})
	if v := ansi.Strip(m.View()); strings.Contains(v, "claude  ") || m.windowHeight() != window {
		t.Errorf("with every window reset the line and its room should go:\n%s", v)
	}
}

func TestUsageColoursAFillingLimit(t *testing.T) {
	if usageStyle(50).GetForeground() != hintKeyStyle.GetForeground() ||
		usageStyle(75).GetForeground() != ghAttention ||
		usageStyle(90).GetForeground() != ghDanger {
		t.Error("usage should turn yellow at 75% and red at 90%")
	}
}

func TestResetTime(t *testing.T) {
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.Local) // a Monday
	for _, c := range []struct {
		at   time.Time
		want string
	}{
		{now.Add(5*time.Hour + 20*time.Minute), "14:20"},
		{now.Add(3*24*time.Hour + time.Hour), "thu 10:00"},
		{now.Add(10 * 24 * time.Hour), "dec 10"},
	} {
		if got := resetTime(c.at, now); got != c.want {
			t.Errorf("resetTime(%v) = %q, want %q", c.at, got, c.want)
		}
	}
}
