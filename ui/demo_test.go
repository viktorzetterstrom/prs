package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/github"
)

func TestDemoRunsTheListOnCannedDataAndSavesNothing(t *testing.T) {
	m := newDemoModel(t, github.DemoRepos, "", false)
	m.experimental.ClaudeSessions = true

	rm, ok := runForRefresh(m.Init())
	if !ok || len(rm.prs) == 0 || len(rm.errs) != 0 {
		t.Fatalf("the demo should load its canned PRs: %+v", rm)
	}
	m, _ = send(m, rm, m.fetchSessions()())
	if len(m.live.running) != 3 {
		t.Fatalf("the demo should have sessions running in every state: %v", m.live.running)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, sessionMark) {
		t.Errorf("the demo PRs should show their sessions' marks:\n%s", v)
	}

	// n on the first repo's heading starts a session in its made-up
	// checkout, through the same code as the real thing.
	m, _ = send(m, key("home"), key("n"))
	m, _ = lookUp(m)
	if m.sessions.prompt.dir != "/demo/platform" {
		t.Fatalf("n should find the demo repo's checkout, got %q", m.sessions.prompt.dir)
	}
	m, cmd := send(m, key("enter"))
	if cmd == nil || len(m.sessions.started) != 1 {
		t.Fatalf("enter should start the session: %+v", m.sessions.started)
	}
	m, _ = send(m, cmd())
	if m.actionErr != nil || !hasSessionRow(m.View(), "new session", sessionMark) {
		t.Fatalf("the new session should be listed, without an error: %v\n%s", m.actionErr, ansi.Strip(m.View()))
	}

	m, _ = send(m, key("down"), key("d"), key("y"))
	if len(m.sessions.started) != 0 {
		t.Errorf("d should remove the session again: %+v", m.sessions.started)
	}

	if _, found, _ := config.Load(); found {
		t.Error("the demo must not write the config")
	}
	if saved, _ := config.LoadSessions(); len(saved) != 0 {
		t.Errorf("the demo must not write sessions.json: %+v", saved)
	}
}
