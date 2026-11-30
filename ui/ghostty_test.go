package ui

import "github.com/viktorzetterstrom/prs/ghostty"

// fakeGhostty stands in for Ghostty, and records what prs asks of it.
type fakeGhostty struct {
	// found is what Focus finds, closes what Close closes, and err what
	// every call fails with.
	found  bool
	closes ghostty.Closed
	err    error

	// What was asked: the ttys focused and closed, and each new tab as
	// "dir: command".
	focused []string
	closed  []string
	tabs    []string
}

// calls is how many calls Ghostty got.
func (f *fakeGhostty) calls() int {
	return len(f.focused) + len(f.closed) + len(f.tabs)
}

func (f *fakeGhostty) Focus(tty string) (bool, error) {
	f.focused = append(f.focused, tty)
	return f.found, f.err
}

func (f *fakeGhostty) Close(tty string) (ghostty.Closed, error) {
	f.closed = append(f.closed, tty)
	return f.closes, f.err
}

func (f *fakeGhostty) NewTab(dir, command string) error {
	f.tabs = append(f.tabs, dir+": "+command)
	return f.err
}

// useGhostty puts m in Ghostty, a fake one, which it returns. A model is
// outside Ghostty until then.
func useGhostty(m *model) *fakeGhostty {
	g := &fakeGhostty{}
	m.env.ghostty = g
	return g
}
