package config

import (
	"testing"
	"time"
)

func TestSessionsRoundTrip(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if got, err := LoadSessions(); err != nil || got != nil {
		t.Fatalf("no file should mean no sessions: %v %v", got, err)
	}
	want := []Session{{ID: "a", Repo: "o/r", Name: "Fix it", Dir: "/w", Started: time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)}}
	if err := SaveSessions(want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadSessions()
	if err != nil || len(got) != 1 || got[0] != want[0] {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	if err := SaveSessions(nil); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadSessions(); err != nil || len(got) != 0 {
		t.Fatalf("saving none should leave none: %+v %v", got, err)
	}
}
