package ui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/github"
)

// This file shows the Claude usage that `prs statusline` saves, on a line
// below the key legend.

// usageMsg carries the usage last saved; ok is false while there is none.
type usageMsg struct {
	usage config.Usage
	ok    bool
}

// loadUsage reads the saved usage. It is a small file, read on every tick,
// so a new report shows within a second.
func loadUsage() tea.Msg {
	if github.DemoMode {
		return usageMsg{usage: demoUsage(time.Now()), ok: true}
	}
	u, ok, _ := config.LoadUsage()
	return usageMsg{usage: u, ok: ok}
}

// demoUsage is a session well under way and a week close to its limit.
func demoUsage(now time.Time) config.Usage {
	return config.Usage{
		Updated: now,
		Session: &config.UsageWindow{Used: 32, Resets: now.Add(2*time.Hour + 20*time.Minute)},
		Week:    &config.UsageWindow{Used: 81, Resets: now.Add(3 * 24 * time.Hour)},
	}
}

// usageLines is how many lines the usage takes under the legend: a blank
// one and its own, or none when there is nothing to show.
func (m model) usageLines(now time.Time) int {
	if m.usageLine(now) == "" {
		return 0
	}
	return 2
}

// usageLine is the Claude usage under the legend:
//
//	claude  session 32% · resets 14:20   week 61% · resets thu 09:00
//
// It is "" when there is nothing to show: no usage saved yet, or only
// windows that have reset since, whose usage is not known until Claude
// Code reports again.
func (m model) usageLine(now time.Time) string {
	if !m.hasUsage {
		return ""
	}
	windows := []struct {
		name string
		w    *config.UsageWindow
	}{{"session", m.usage.Session}, {"week", m.usage.Week}}
	var parts []string
	for _, w := range windows {
		if w.w == nil || !now.Before(w.w.Resets) {
			continue
		}
		used := usageStyle(w.w.Used).Render(fmt.Sprintf("%.0f%%", w.w.Used))
		parts = append(parts, w.name+" "+used+" · resets "+resetTime(w.w.Resets, now))
	}
	if len(parts) == 0 {
		return ""
	}
	return hintStyle.Render(hintKeyStyle.Render("claude") + "  " + strings.Join(parts, hintGap))
}

// usageStyle colours a percentage used as GitHub colours a status: plain
// while there is room, attention yellow from 75%, and danger red from 90%.
func usageStyle(used float64) lipgloss.Style {
	switch {
	case used >= 90:
		return lipgloss.NewStyle().Foreground(ghDanger)
	case used >= 75:
		return lipgloss.NewStyle().Foreground(ghAttention)
	}
	return hintKeyStyle
}

// resetTime says when a window resets, in local time: the time of day when
// it is today, the weekday too when it is within the week, and the date
// when it is further off.
func resetTime(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	switch {
	case t.Year() == now.Year() && t.YearDay() == now.YearDay():
		return t.Format("15:04")
	case t.Sub(now) < 6*24*time.Hour:
		return strings.ToLower(t.Format("Mon 15:04"))
	}
	return strings.ToLower(t.Format("Jan 2"))
}
