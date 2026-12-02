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
	m.experimental.Todos = true

	rm, ok := runForRefresh(m.Init())
	if !ok || len(rm.prs) == 0 || len(rm.errs) != 0 {
		t.Fatalf("the demo should load its canned PRs: %+v", rm)
	}
	m, _ = send(m, rm)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "raise the webhook retry limit") {
		t.Errorf("the demo should list its todos:\n%s", v)
	}

	// t notes a todo through the same code as the real thing, and the
	// demo keeps it in memory.
	m, _ = send(m, key("t"))
	m = typeIn(m, "try the demo")
	m, _ = send(m, key("enter"))
	if m.actionErr != nil || !strings.Contains(m.View(), "try the demo") {
		t.Fatalf("the new todo should be listed, without an error: %v\n%s", m.actionErr, ansi.Strip(m.View()))
	}

	if _, found, _ := config.Load(); found {
		t.Error("the demo must not write the config")
	}
	if saved, _ := config.LoadTodos(); len(saved) != 0 {
		t.Errorf("the demo must not write todos.json: %+v", saved)
	}
}
