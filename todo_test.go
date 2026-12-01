package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/viktorzetterstrom/prs/config"
)

// withTodos is a config that tracks repos, with todos on or off.
func withTodos(t *testing.T, on bool, repos ...string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg := config.Config{Repos: repos, Experimental: config.Experimental{Todos: on}}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
}

func TestTodoAddAndList(t *testing.T) {
	withTodos(t, true, "Owner/Platform", "owner/config")
	stdout, _, err := runCLI(t, "todo", "add", "--repo", "owner/platform", "bump the", "sdk")
	if err != nil {
		t.Fatal(err)
	}
	if stdout != "added to Owner/Platform: bump the sdk\n" {
		t.Errorf("add output = %q", stdout)
	}
	todos, _ := config.LoadTodos()
	if len(todos) != 1 || todos[0].Repo != "Owner/Platform" || todos[0].Text != "bump the sdk" || todos[0].ID == "" || time.Since(todos[0].Added) > time.Minute {
		t.Fatalf("the todo should be saved in the repo as it is tracked: %+v", todos)
	}

	stdout, _, err = runCLI(t, "todo", "add", "--no-repo", "reply to erik")
	if err != nil || stdout != "added: reply to erik\n" {
		t.Fatalf("--no-repo should note a todo in no repo: %q, %v", stdout, err)
	}

	// One done in prs is no longer listed.
	todos, _ = config.LoadTodos()
	done, _ := config.NewTodo("owner/config", "write the update", time.Now())
	done.Done = time.Now()
	if err := config.SaveTodos(append(todos, done)); err != nil {
		t.Fatal(err)
	}
	stdout, _, err = runCLI(t, "todo")
	if err != nil || stdout != "Owner/Platform\tbump the sdk\n\treply to erik\n" {
		t.Errorf("list = %q, %v", stdout, err)
	}
}

func TestTodoListWithNoneSaysSo(t *testing.T) {
	withTodos(t, true, "owner/platform")
	stdout, stderr, err := runCLI(t, "todo")
	if err != nil || stdout != "" || !strings.Contains(stderr, "nothing to do") {
		t.Errorf("stdout=%q stderr=%q err=%v", stdout, stderr, err)
	}
}

func TestTodoRefusesWhileTodosAreOff(t *testing.T) {
	withTodos(t, false, "owner/platform")
	for _, args := range [][]string{{"todo"}, {"todo", "add", "--repo", "owner/platform", "bump the sdk"}} {
		if _, _, err := runCLI(t, args...); err == nil || !strings.Contains(err.Error(), "experimental") {
			t.Errorf("%v should say todos are off, got %v", args, err)
		}
	}
	if todos, _ := config.LoadTodos(); len(todos) != 0 {
		t.Errorf("nothing should be saved: %+v", todos)
	}
}

func TestTodoAddNeedsATrackedRepoAndText(t *testing.T) {
	withTodos(t, true, "owner/platform")
	_, _, err := runCLI(t, "todo", "add", "--repo", "owner/other", "bump the sdk")
	if err == nil || !strings.Contains(err.Error(), "prs repos add owner/other") || !strings.Contains(err.Error(), "--no-repo") {
		t.Errorf("an untracked repo should be refused with ways out, got %v", err)
	}
	for _, args := range [][]string{
		{"todo", "add", "--repo", "owner/platform"},
		{"todo", "add", "--repo", "not-a-repo", "bump the sdk"},
		{"todo", "add", "--repo", "owner/platform", "--no-repo", "bump the sdk"},
		{"todo", "done"},
	} {
		if _, _, err := runCLI(t, args...); !errors.As(err, new(usageError)) {
			t.Errorf("%v should be a usage error, got %v", args, err)
		}
	}
	if todos, _ := config.LoadTodos(); len(todos) != 0 {
		t.Errorf("nothing should be saved: %+v", todos)
	}
}

func TestTodoAddDefaultsToTheCurrentRepo(t *testing.T) {
	withTodos(t, true)
	var out, errOut bytes.Buffer
	here := func() string { return "owner/here" }
	if err := runTodo([]string{"add", "bump the sdk"}, &out, &errOut, here, false); err != nil {
		t.Fatal(err)
	}
	if todos, _ := config.LoadTodos(); len(todos) != 1 || todos[0].Repo != "owner/here" {
		t.Fatalf("with no --repo, and none tracked, the todo should go in the current repo: %+v", todos)
	}
	nowhere := func() string { return "" }
	if err := runTodo([]string{"add", "reply to erik"}, &out, &errOut, nowhere, false); err != nil {
		t.Fatal(err)
	}
	if todos, _ := config.LoadTodos(); len(todos) != 2 || todos[1].Repo != "" {
		t.Fatalf("outside a checkout the todo should go in no repo: %+v", todos)
	}
}

func TestTodoDemoKeepsNone(t *testing.T) {
	withTodos(t, true, "owner/platform")
	if _, _, err := runCLI(t, "--demo", "todo", "add", "--repo", "owner/platform", "bump the sdk"); err == nil {
		t.Fatal("expected demo mode to refuse")
	}
	if todos, _ := config.LoadTodos(); len(todos) != 0 {
		t.Errorf("demo mode saved a todo: %+v", todos)
	}
}
