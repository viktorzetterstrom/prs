package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestUsageRoundTrip(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if _, ok, err := LoadUsage(); ok || err != nil {
		t.Fatalf("no file should mean no usage yet: %v %v", ok, err)
	}
	at := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	want := Usage{Updated: at, Session: &UsageWindow{Used: 32, Resets: at.Add(3 * time.Hour)}}
	if err := SaveUsage(want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := LoadUsage()
	if err != nil || !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip: %+v %v %v", got, ok, err)
	}
	path, _ := UsagePath()
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Errorf("only usage.json should be left, found %v", entries)
	}
}
