package github

import (
	"os"
	"testing"

	"github.com/viktorzetterstrom/prs/config"
)

// TestGetPRsLive hits GitHub through gh, for the repos in
// PRS_LIVE_REPOS=owner/a,owner/b, or with PRS_LIVE=1 the repos the config
// tracks. Add PRS_LIVE_STACKS=1 to ask for stacks too.
func TestGetPRsLive(t *testing.T) {
	repos := splitComma(os.Getenv("PRS_LIVE_REPOS"))
	if len(repos) == 0 && os.Getenv("PRS_LIVE") != "" {
		cfg, _, err := config.Load()
		if err != nil {
			t.Fatalf("could not read the config: %v", err)
		}
		repos = cfg.Repos
	}
	if len(repos) == 0 {
		t.Skip("set PRS_LIVE=1 to run against GitHub for the repos you track, or PRS_LIVE_REPOS=owner/a,owner/b")
	}
	prs, errs := GetPRs(repos, Options{Stacks: os.Getenv("PRS_LIVE_STACKS") != ""})
	for _, e := range errs {
		t.Errorf("%v", e)
	}
	t.Logf("%d open PRs", len(prs))
	for _, pr := range prs {
		t.Logf("  %-17s %-16s #%d %s %s", pr.Status(), pr.ShortRepo(), pr.Number, pr.StackTag(), pr.Title)
	}

	suggested, err := SuggestRepos()
	if err != nil {
		t.Fatalf("SuggestRepos: %v", err)
	}
	t.Logf("suggested repos: %v", suggested)
}

func splitComma(s string) []string {
	var out []string
	for _, p := range splitOn(s, ',') {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func splitOn(s string, sep rune) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == sep {
			out = append(out, cur)
			cur = ""
			continue
		}
		cur += string(r)
	}
	return append(out, cur)
}
