package claude

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"testing"
)

// These tests check that the Claude Code installed here still reports what
// this package reads: `claude agents --json`, and the session transcripts
// under its projects directory. Both are Claude Code's own and
// undocumented, and the package fails soft when they change, so prs would
// just stop showing marks, titles or colours. They only read.
//
// Opt in with PRS_LIVE=1, or scripts/check-live, after updating Claude
// Code. They need at least one Claude Code session running.

func liveOnly(t *testing.T) {
	t.Helper()
	if os.Getenv("PRS_LIVE") == "" {
		t.Skip("set PRS_LIVE=1 to check against the Claude Code installed here")
	}
}

// liveAgents is `claude agents --json`, each entry as its raw fields.
func liveAgents(t *testing.T) []map[string]json.RawMessage {
	t.Helper()
	out, err := run("claude", "agents", "--json")
	if err != nil {
		t.Fatalf("claude agents --json: %v", err)
	}
	var agents []map[string]json.RawMessage
	if err := json.Unmarshal(out, &agents); err != nil {
		t.Fatalf("claude agents --json is no longer a list of objects: %v\n%s", err, out)
	}
	if len(agents) == 0 {
		t.Skip("no Claude Code session is running, so there is nothing to check")
	}
	return agents
}

func TestLiveAgentsReportWhatRunningReads(t *testing.T) {
	liveOnly(t)
	agents := liveAgents(t)
	named := 0
	for _, a := range agents {
		for _, field := range []string{"sessionId", "pid", "status", "cwd"} {
			if _, ok := a[field]; !ok {
				t.Errorf("an entry has no %q; it has %v", field, slices.Sorted(maps.Keys(a)))
			}
		}
		var status string
		_ = json.Unmarshal(a["status"], &status)
		if status != "busy" && status != "idle" && status != "waiting" {
			t.Errorf("status %q is none of the busy, idle and waiting prs knows", status)
		}
		if _, ok := a["name"]; ok {
			named++
		}
	}
	if named == 0 {
		t.Errorf("no running session has a \"name\"; a session has one once Claude titles it, so try again in one that has had a message")
	}

	running, err := Running()
	if err != nil {
		t.Fatal(err)
	}
	if len(running) == 0 {
		t.Error("claude agents lists sessions, but Running found none of them in a terminal")
	}
	for id, l := range running {
		t.Logf("%s: pid %d on %s in %s, %q, busy=%v waiting=%v", id, l.PID, l.TTY, l.Dir, l.Name, l.Busy, l.Waiting)
	}
}

func TestLiveTranscriptsHaveWhatIndexReads(t *testing.T) {
	liveOnly(t)
	ix := NewIndex()
	if len(ix.Dirs()) == 0 {
		t.Fatal("no transcript says which folder its session ran in (cwd)")
	}
	links := ix.Links()
	if len(links) == 0 {
		t.Error("no transcript links a session to a PR (a pr-link record); fine only if Claude has never opened a PR here")
	}
	ix.mu.Lock()
	total, titled := len(ix.files), 0
	for _, tr := range ix.files {
		if tr.session().Title != "" {
			titled++
		}
	}
	ix.mu.Unlock()
	if titled == 0 {
		t.Errorf("none of %d transcripts has a title (an ai-title or custom-title record)", total)
	}
	t.Logf("%d transcripts, %d with a title, %d PRs linked", total, titled, len(links))

	// Claude Code writes a session's transcript, named after its ID, with
	// its first message, so a session still waiting for one has none yet,
	// even with a name it was started with. Any other should be found.
	running, err := Running()
	if err != nil {
		t.Fatal(err)
	}
	ids := slices.Collect(maps.Keys(running))
	found := ix.Find(ids)
	for _, id := range ids {
		if _, ok := found[id]; !ok {
			t.Logf("running session %s (%q) has no transcript yet; fine if it has had no message", id, running[id].Name)
		}
	}
	if len(ids) > 0 && len(found) == 0 {
		t.Errorf("none of the %d running sessions has a transcript named after its ID", len(ids))
	}
}
