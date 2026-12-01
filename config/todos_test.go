package config

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestTodosRoundTrip(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if got, err := LoadTodos(); err != nil || got != nil {
		t.Fatalf("no file should mean no todos: %v %v", got, err)
	}
	added := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	want := []Todo{
		{ID: "a", Repo: "o/r", Text: "bump the sdk", Added: added},
		{ID: "b", Repo: "o/r", Text: "write the update", Added: added, Done: added.Add(time.Hour)},
	}
	if err := SaveTodos(want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadTodos()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	path, _ := TodosPath()
	data, _ := os.ReadFile(path)
	if strings.Count(string(data), `"done"`) != 1 {
		t.Errorf("a todo still to do should have no done time in the file:\n%s", data)
	}
	if err := SaveTodos(nil); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadTodos(); err != nil || len(got) != 0 {
		t.Fatalf("saving none should leave none: %+v %v", got, err)
	}
}

func TestNewTodosHaveTheirOwnIDs(t *testing.T) {
	now := time.Now()
	a, err := NewTodo("o/r", "one", now)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := NewTodo("o/r", "two", now)
	if a.ID == "" || a.ID == b.ID {
		t.Fatalf("each todo should get an ID of its own: %q %q", a.ID, b.ID)
	}
	if a.Repo != "o/r" || a.Text != "one" || !a.Added.Equal(now) || !a.Done.IsZero() {
		t.Errorf("unexpected todo: %+v", a)
	}
}
