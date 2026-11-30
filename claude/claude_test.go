package claude

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeTranscript writes lines as session id's transcript in project, under
// a throwaway CLAUDE_CONFIG_DIR, and returns its path.
func writeTranscript(t *testing.T, project, id string, lines ...string) string {
	t.Helper()
	dir := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", project)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, id+".jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "")), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func appendTo(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

const (
	userLine = `{"type":"user","cwd":"/work/platform","gitBranch":"gitbutler/workspace","message":{"content":"hi"}}` + "\n"
	link33   = `{"type":"pr-link","sessionId":"s1","prNumber":33,"prUrl":"https://github.com/Acme/Platform/pull/33","prRepository":"Acme/Platform"}` + "\n"
	link44   = `{"type":"pr-link","sessionId":"s1","prNumber":44,"prUrl":"u","prRepository":"acme/platform"}` + "\n"
)

func TestIndexFindsPRLinksAndTheSessionsDirectory(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	writeTranscript(t, "-work-platform", "s1", userLine, link33, link33)
	writeTranscript(t, "-work-other", "s2", `{"type":"user","cwd":"/work/other"}`+"\n", `{"type":"assistant","message":{"content":"mentions \"pr-link\" in text"}}`+"\n")

	links := NewIndex().Links()
	got := links[Key("ACME/platform", 33)]
	if len(got) != 1 || got[0].ID != "s1" || got[0].Dir != "/work/platform" {
		t.Fatalf("links for #33 = %+v", got)
	}
	if len(links) != 1 {
		t.Fatalf("only the real pr-link record counts, got %v", links)
	}
}

func TestIndexReadsOnlyWhatWasAppended(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	path := writeTranscript(t, "-work-platform", "s1", userLine)
	ix := NewIndex()
	if links := ix.Links(); len(links) != 0 {
		t.Fatalf("no links yet, got %v", links)
	}

	// Half a line is still being written: it waits for its newline.
	appendTo(t, path, strings.TrimSuffix(link33, "\n"))
	if links := ix.Links(); len(links) != 0 {
		t.Fatalf("a line without its newline should wait, got %v", links)
	}
	appendTo(t, path, "\n"+link44)
	links := ix.Links()
	if len(links[Key("acme/platform", 33)]) != 1 || len(links[Key("acme/platform", 44)]) != 1 {
		t.Fatalf("appended links should be found: %v", links)
	}
}

func TestIndexRereadsAFileThatShrank(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	path := writeTranscript(t, "-work-platform", "s1", userLine, link33)
	ix := NewIndex()
	ix.Links()
	if err := os.WriteFile(path, []byte(link44), 0o644); err != nil {
		t.Fatal(err)
	}
	links := ix.Links()
	if len(links[Key("acme/platform", 33)]) != 0 || len(links[Key("acme/platform", 44)]) != 1 {
		t.Fatalf("a replaced file should be read afresh: %v", links)
	}
}

func TestLinksAreNewestSessionFirst(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	older := writeTranscript(t, "-work-platform", "old", userLine, link33)
	writeTranscript(t, "-work-platform", "new", userLine, link33)
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(older, past, past); err != nil {
		t.Fatal(err)
	}
	got := NewIndex().Links()[Key("acme/platform", 33)]
	if len(got) != 2 || got[0].ID != "new" || got[1].ID != "old" {
		t.Fatalf("sessions should be newest first: %+v", got)
	}
}

func TestFindGivesASessionsTitle(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	writeTranscript(t, "-work", "named", userLine,
		`{"type":"ai-title","aiTitle":"Generated","sessionId":"named"}`+"\n",
		`{"type":"custom-title","customTitle":"Chosen","sessionId":"named"}`+"\n")
	writeTranscript(t, "-work", "generated", userLine,
		`{"type":"ai-title","aiTitle":"First"}`+"\n", `{"type":"ai-title","aiTitle":"Latest"}`+"\n")
	writeTranscript(t, "-work", "other", userLine)
	got := NewIndex().Find([]string{"named", "generated", "missing"})
	if len(got) != 2 {
		t.Fatalf("only the asked-for sessions that exist should be found: %v", got)
	}
	if got["named"].Title != "Chosen" || got["generated"].Title != "Latest" || got["named"].Dir != "/work/platform" {
		t.Fatalf("titles: a given name wins, else the latest generated one: %+v", got)
	}
	if !got["named"].Named || got["generated"].Named {
		t.Errorf("only a given name should count as named: %+v", got)
	}
}

func TestDirsAreNewestFirst(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	older := writeTranscript(t, "-work-old", "a", `{"type":"user","cwd":"/work/old"}`+"\n")
	writeTranscript(t, "-work-new", "b", `{"type":"user","cwd":"/work/new"}`+"\n")
	writeTranscript(t, "-nowhere", "c", `{"type":"system"}`+"\n")
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(older, past, past); err != nil {
		t.Fatal(err)
	}
	got := NewIndex().Dirs()
	if len(got) != 2 || got[0] != "/work/new" || got[1] != "/work/old" {
		t.Fatalf("dirs = %v, want /work/new then /work/old", got)
	}
}

func TestRunningKeepsOnlySessionsInATerminal(t *testing.T) {
	orig := run
	t.Cleanup(func() { run = orig })
	run = func(name string, args ...string) ([]byte, error) {
		switch name {
		case "claude":
			return []byte(`[
				{"kind":"interactive","sessionId":"busy","pid":100,"status":"busy","cwd":"/src/one","name":"fix login"},
				{"kind":"interactive","sessionId":"idle","pid":200,"status":"idle"},
				{"kind":"interactive","sessionId":"ended","pid":300,"status":"idle"},
				{"kind":"interactive","sessionId":"gone","pid":400,"status":"idle"},
				{"kind":"interactive","sessionId":"asking","pid":500,"status":"waiting","waitingFor":"permission prompt"}
			]`), nil
		case "ps":
			// 300 has no terminal any more and 400 has exited, which makes
			// ps fail while still listing the others.
			return []byte("  100 ttys072\n  200 ttys068\n  300 ??\n  500 ttys070\n"), errors.New("exit status 1")
		}
		return nil, errors.New("unexpected command " + name)
	}
	got, err := Running()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("only the three sessions in a terminal should count: %+v", got)
	}
	if b := got["busy"]; !b.Busy || b.Waiting || b.TTY != "/dev/ttys072" || b.PID != 100 || b.Dir != "/src/one" || b.Name != "fix login" {
		t.Errorf("busy session = %+v", b)
	}
	if i := got["idle"]; i.Busy || i.Waiting || i.TTY != "/dev/ttys068" {
		t.Errorf("idle session = %+v", i)
	}
	if a := got["asking"]; a.Busy || !a.Waiting {
		t.Errorf("a session at a permission prompt is waiting, not busy: %+v", a)
	}
}

func TestRunningWithoutClaudeIsAnError(t *testing.T) {
	orig := run
	t.Cleanup(func() { run = orig })
	run = func(string, ...string) ([]byte, error) { return nil, errors.New("not found") }
	if _, err := Running(); err == nil {
		t.Fatal("expected an error when claude cannot be run")
	}
}

func TestCustomTitleIsOnlyANameTheSessionWasGiven(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, lines ...string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	named := write("named.jsonl",
		`{"type":"custom-title","customTitle":"first name","sessionId":"s"}`,
		`{"type":"ai-title","aiTitle":"what claude thinks","sessionId":"s"}`,
		`{"type":"custom-title","customTitle":"fix login","sessionId":"s"}`,
	)
	if got := CustomTitle(named); got != "fix login" {
		t.Errorf("CustomTitle = %q, want the latest name it was given", got)
	}
	if got := CustomTitle(write("titled.jsonl", `{"type":"ai-title","aiTitle":"what claude thinks","sessionId":"s"}`)); got != "" {
		t.Errorf("a title Claude wrote is no name: got %q", got)
	}
	if got := CustomTitle(filepath.Join(dir, "missing.jsonl")); got != "" {
		t.Errorf("a missing transcript has no name: got %q", got)
	}
}
