package ui

import (
	"testing"

	"github.com/viktorzetterstrom/prs/ghostty"
)

// fakeGhostty stands in for Ghostty, and records what prs asks of it. With
// refuse set, any call fails the test.
type fakeGhostty struct {
	t      *testing.T
	refuse bool
	// found is what Focus finds, closes what Close closes, and err what
	// every call fails with.
	found  bool
	closes ghostty.Closed
	err    error

	// What was asked: the ttys focused and closed, each new tab as
	// "dir: command", and each SetTitles call's titles, with the last one's
	// prefixes in ours.
	focused []string
	closed  []string
	tabs    []string
	titles  []map[string]string
	ours    []string
}

func (f *fakeGhostty) asked(what string) {
	if f.refuse {
		f.t.Helper()
		f.t.Errorf("unexpected call to Ghostty: %s", what)
	}
}

// calls is how many calls Ghostty got.
func (f *fakeGhostty) calls() int {
	return len(f.focused) + len(f.closed) + len(f.tabs) + len(f.titles)
}

func (f *fakeGhostty) Focus(tty string) (bool, error) {
	f.asked("focus " + tty)
	f.focused = append(f.focused, tty)
	return f.found, f.err
}

func (f *fakeGhostty) Close(tty string) (ghostty.Closed, error) {
	f.asked("close " + tty)
	f.closed = append(f.closed, tty)
	return f.closes, f.err
}

func (f *fakeGhostty) NewTab(dir, command string) error {
	f.asked("new tab in " + dir)
	f.tabs = append(f.tabs, dir+": "+command)
	return f.err
}

func (f *fakeGhostty) SetTitles(titles map[string]string, ours []string) error {
	f.asked("set titles")
	f.titles = append(f.titles, titles)
	f.ours = ours
	return f.err
}

// refuseGhostty keeps a test out of the real Ghostty, which the tests may
// well run in: the model thinks it runs elsewhere, and any call to Ghostty
// fails the test. stubGhostty lets one in.
func refuseGhostty(t *testing.T) {
	t.Helper()
	origIn, origApp := inGhostty, ghosttyApp
	t.Cleanup(func() { inGhostty, ghosttyApp = origIn, origApp })
	inGhostty = func() bool { return false }
	ghosttyApp = &fakeGhostty{t: t, refuse: true}
}

// stubGhostty makes the model think it runs in Ghostty or not, and returns
// the fake Ghostty it talks to.
func stubGhostty(t *testing.T, in bool) *fakeGhostty {
	t.Helper()
	origIn, origApp := inGhostty, ghosttyApp
	t.Cleanup(func() { inGhostty, ghosttyApp = origIn, origApp })
	g := &fakeGhostty{t: t}
	inGhostty = func() bool { return in }
	ghosttyApp = g
	return g
}
