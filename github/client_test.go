package github

import (
	"strings"
	"testing"
	"time"
)

func TestValidRepo(t *testing.T) {
	cases := map[string]bool{
		"sanalabs/sierra-platform": true,
		"a/b":                      true,
		"sierra-platform":          false,
		"a/b/c":                    false,
		"/b":                       false,
		"a/":                       false,
		"a b/c":                    false,
		"":                         false,
	}
	for in, want := range cases {
		if got := ValidRepo(in); got != want {
			t.Errorf("ValidRepo(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestRemoteRepoRegex(t *testing.T) {
	cases := map[string]string{
		"git@github.com:sanalabs/sierra-platform.git": "sanalabs/sierra-platform",
		"https://github.com/sanalabs/sierra-config":   "sanalabs/sierra-config",
		"https://github.com/foo/bar.git":              "foo/bar",
		"https://github.com/foo/bar/":                 "foo/bar",
		"ssh://git@github.com/foo/bar.git":            "foo/bar",
		"https://gitlab.com/foo/bar.git":              "",
	}
	for in, want := range cases {
		got := ""
		if m := remoteRepoRe.FindStringSubmatch(in); m != nil {
			got = m[1]
		}
		if got != want {
			t.Errorf("remote %q -> %q, want %q", in, got, want)
		}
	}
}

func TestGetPRsDemoMergesAndSortsAcrossRepos(t *testing.T) {
	prs, errs := DemoPRs(DemoRepos)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if len(prs) != len(demoAll()) {
		t.Fatalf("expected all %d demo PRs across repos, got %d", len(demoAll()), len(prs))
	}

	seen := map[string]bool{}
	for i, pr := range prs {
		if pr.Repo == "" {
			t.Errorf("PR #%d has no repo stamped", pr.Number)
		}
		seen[pr.Repo] = true
		if i > 0 && prs[i-1].UpdatedAt.Before(pr.UpdatedAt) {
			t.Errorf("PRs not sorted newest first at index %d", i)
		}
	}
	if len(seen) != 2 {
		t.Fatalf("expected PRs from both demo repos, got %v", seen)
	}
}

func TestDemoHasOneStack(t *testing.T) {
	prs, _ := DemoPRs(DemoRepos)
	var got []PR
	for _, pr := range prs {
		if pr.Stack != nil {
			got = append(got, pr)
		}
	}
	if len(got) != 3 {
		t.Fatalf("expected the 3 layers of the demo stack, got %d", len(got))
	}
	for _, pr := range got {
		if pr.Repo != got[0].Repo || pr.Stack.Number != got[0].Stack.Number {
			t.Errorf("#%d is not in the same repo and stack as #%d", pr.Number, got[0].Number)
		}
	}
}

func TestOpenFieldsAreOnlyInTheQueryThatAsksForThem(t *testing.T) {
	if q := buildPRQuery(false); strings.Contains(q, "stack") || strings.Contains(q, "reviewThreads") || strings.Contains(q, "%!") {
		t.Errorf("query for closed PRs should not ask for stacks or threads:\n%s", q)
	}
	q := buildPRQuery(true)
	for _, field := range []string{"stack { number size baseRefName }", "stackEntry { position }", "reviewThreads(first: 100) { nodes { isResolved } }"} {
		if !strings.Contains(q, field) {
			t.Errorf("query for open PRs is missing %q:\n%s", field, q)
		}
	}
}

func TestGetPRsNoRepos(t *testing.T) {
	prs, errs := GetPRs(nil)
	if len(prs) != 0 || len(errs) != 0 {
		t.Fatalf("expected empty result, got %v / %v", prs, errs)
	}
}

func TestShortRepoAndSlackFormat(t *testing.T) {
	pr := PR{Number: 42, Title: "Fix thing", Additions: 1, Deletions: 2, URL: "u", Repo: "sanalabs/sierra-config"}
	if pr.ShortRepo() != "sierra-config" {
		t.Fatalf("ShortRepo = %q", pr.ShortRepo())
	}
	if got, want := pr.FormatForSlack(), "`(+1/-2)` [#42](u) Fix thing"; got != want {
		t.Errorf("slack = %q, want %q", got, want)
	}

	if got, want := pr.FormatLayerForSlack(), pr.FormatForSlack(); got != want {
		t.Errorf("outside a stack the layer line = %q, want %q", got, want)
	}

	// A layer has its position only in the line that goes with its stack.
	pr.Stack = &Stack{Number: 7, Size: 3, Position: 2, Base: "main"}
	if got, want := pr.FormatForSlack(), "`(+1/-2)` [#42](u) Fix thing"; got != want {
		t.Errorf("a layer's own slack = %q, want %q", got, want)
	}
	if got, want := pr.FormatLayerForSlack(), "\u200b2. `(+1/-2)` [#42](u) Fix thing"; got != want {
		t.Errorf("a layer's slack in its stack = %q, want %q", got, want)
	}
}

func TestStackURL(t *testing.T) {
	pr := PR{Number: 42, URL: "https://github.com/Sanalabs/sierra-config/pull/42"}
	if got := pr.StackURL(); got != "" {
		t.Errorf("a PR outside a stack has no stack page, got %q", got)
	}
	pr.Stack = &Stack{Number: 7, Size: 3, Position: 2, Base: "main"}
	if got, want := pr.StackURL(), "https://github.com/Sanalabs/sierra-config/stack/7"; got != want {
		t.Errorf("StackURL = %q, want %q", got, want)
	}
	pr.URL = "u42"
	if got := pr.StackURL(); got != "u42" {
		t.Errorf("a link without /pull/ should fall back to the PR's, got %q", got)
	}
}

func TestFormatStackForSlack(t *testing.T) {
	stack := func(pos int) *Stack { return &Stack{Number: 7, Size: 3, Position: pos, Base: "main"} }
	layers := []PR{
		{Number: 5, Title: "Bottom", Additions: 10, Deletions: 1, URL: "u5", Stack: stack(1)},
		{Number: 6, Title: "Middle", Additions: 20, Deletions: 2, URL: "u6", Stack: stack(2)},
	}
	// Each layer starts with a zero-width space, or Slack would make a
	// list of them, with a gap between it and the heading.
	want := "`(+30/-3)` Stack of 3\n" +
		"\u200b1. `(+10/-1)` [#5](u5) Bottom\n" +
		"\u200b2. `(+20/-2)` [#6](u6) Middle"
	if got := FormatStackForSlack(layers); got != want {
		t.Errorf("stack slack =\n%s\nwant\n%s", got, want)
	}
}

func TestSuggestReposDemo(t *testing.T) {
	repos, err := DemoSuggestRepos()
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) < len(DemoRepos)+1 {
		t.Fatalf("expected demo suggestions beyond the tracked set, got %v", repos)
	}
}

func TestStatusOfEachDemoPR(t *testing.T) {
	want := map[int]string{
		143: "queued",
		156: "review_required",
		154: "approved",
		158: "draft",
		142: "approved",
		141: "ci_failing",
		140: "changes_requested",
		144: "unresolved",
		139: "review_required",
		138: "conflicting",
		137: "draft",
		136: "open",
	}
	for _, pr := range demoAll() {
		if got := pr.Status(); got != want[pr.Number] {
			t.Errorf("#%d status = %q, want %q", pr.Number, got, want[pr.Number])
		}
	}
}

// Unresolved threads are something to answer, so they come before the
// review decision, but a request for changes says more.
func TestUnresolvedThreadsRankAfterChangesRequested(t *testing.T) {
	cases := map[string]string{
		"":                  "unresolved",
		"REVIEW_REQUIRED":   "unresolved",
		"APPROVED":          "unresolved",
		"CHANGES_REQUESTED": "changes_requested",
	}
	for decision, want := range cases {
		pr := PR{State: "OPEN", ReviewDecision: decision, UnresolvedThreads: 1}
		if got := pr.Status(); got != want {
			t.Errorf("decision %q with a thread open: status = %q, want %q", decision, got, want)
		}
	}
	if got := (PR{State: "OPEN", CheckState: "FAILURE", UnresolvedThreads: 1}).Status(); got != "ci_failing" {
		t.Errorf("failing CI should come before threads, got %q", got)
	}
}

func TestCIStatusUsesGitHubsCombinedState(t *testing.T) {
	cases := map[string]string{
		"SUCCESS":  "SUCCESS",
		"FAILURE":  "FAILURE",
		"ERROR":    "FAILURE",
		"PENDING":  "PENDING",
		"EXPECTED": "PENDING",
		"":         "",
	}
	for state, want := range cases {
		if got := (PR{CheckState: state}).CIStatus(); got != want {
			t.Errorf("CheckState %q: CIStatus = %q, want %q", state, got, want)
		}
	}
}

// The response below is trimmed from a real one for a PR in the merge queue
// whose head commit had cancelled, superseded check runs. GitHub's combined
// state ignores those, so the PR must come out queued with CI passing.
func TestParsePRsReadsQueueAndCheckState(t *testing.T) {
	out := []byte(`{"data":{"repository":{"id":"R_1"},"search":{"nodes":[
		{"number":33529,"title":"Queued","additions":10,"deletions":2,"url":"u","state":"OPEN",
		 "isDraft":false,"mergeable":"MERGEABLE","reviewDecision":"APPROVED",
		 "updatedAt":"2026-11-24T07:57:42Z","isInMergeQueue":true,
		 "commits":{"nodes":[{"commit":{"statusCheckRollup":{"state":"SUCCESS"}}}]}},
		{"number":2,"title":"No checks","additions":0,"deletions":0,"url":"u2","state":"OPEN",
		 "isDraft":true,"mergeable":"UNKNOWN","reviewDecision":null,
		 "updatedAt":"2026-11-20T08:00:00Z","isInMergeQueue":false,
		 "commits":{"nodes":[{"commit":{"statusCheckRollup":null}}]}},
		{}
	]}}}`)
	prs, err := parsePRs(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(prs) != 2 {
		t.Fatalf("expected 2 PRs (the empty node skipped), got %d: %+v", len(prs), prs)
	}
	if q := prs[0]; !q.InMergeQueue || q.CIStatus() != "SUCCESS" || q.Status() != "queued" {
		t.Errorf("queued PR: inQueue=%v ci=%q status=%q", q.InMergeQueue, q.CIStatus(), q.Status())
	}
	if d := prs[1]; d.CheckState != "" || d.ReviewDecision != "" || d.Status() != "draft" {
		t.Errorf("draft PR: checks=%q review=%q status=%q", d.CheckState, d.ReviewDecision, d.Status())
	}
}

// The stack fields below follow GitHub's schema: stack is the stack as a
// whole, stackEntry this PR's place in it, and both are null outside one.
func TestParsePRsReadsStack(t *testing.T) {
	out := []byte(`{"data":{"repository":{"id":"R_1"},"search":{"nodes":[
		{"number":144,"title":"Layer","url":"u","state":"OPEN",
		 "updatedAt":"2026-11-24T07:57:42Z","commits":{"nodes":[]},
		 "stack":{"number":7,"size":3,"baseRefName":"main"},"stackEntry":{"position":2}},
		{"number":150,"title":"On its own","url":"u2","state":"OPEN",
		 "updatedAt":"2026-11-20T08:00:00Z","commits":{"nodes":[]},
		 "stack":null,"stackEntry":null}
	]}}}`)
	prs, err := parsePRs(out)
	if err != nil {
		t.Fatal(err)
	}
	want := Stack{Number: 7, Size: 3, Position: 2, Base: "main"}
	if s := prs[0].Stack; s == nil || *s != want {
		t.Errorf("layer stack = %+v, want %+v", s, want)
	}
	if prs[0].StackTag() != "2." {
		t.Errorf("layer tag = %q, want 2.", prs[0].StackTag())
	}
	if prs[1].Stack != nil || prs[1].StackTag() != "" {
		t.Errorf("a PR outside a stack should have none: %+v", prs[1].Stack)
	}
}

// The response below has the shape of a real one for a PR whose review
// bot left threads: GitHub gives no review decision while any is open.
func TestParsePRsCountsUnresolvedThreads(t *testing.T) {
	out := []byte(`{"data":{"repository":{"id":"R_1"},"search":{"nodes":[
		{"number":34885,"title":"Commented","url":"u","state":"OPEN","reviewDecision":null,
		 "updatedAt":"2026-12-18T09:00:00Z","commits":{"nodes":[]},
		 "reviewThreads":{"nodes":[{"isResolved":false},{"isResolved":true},{"isResolved":false}]}},
		{"number":34875,"title":"All resolved","url":"u2","state":"OPEN","reviewDecision":"REVIEW_REQUIRED",
		 "updatedAt":"2026-12-18T08:00:00Z","commits":{"nodes":[]},
		 "reviewThreads":{"nodes":[{"isResolved":true}]}}
	]}}}`)
	prs, err := parsePRs(out)
	if err != nil {
		t.Fatal(err)
	}
	if p := prs[0]; p.UnresolvedThreads != 2 || p.Status() != "unresolved" {
		t.Errorf("commented PR: threads=%d status=%q, want 2 unresolved", p.UnresolvedThreads, p.Status())
	}
	if p := prs[1]; p.UnresolvedThreads != 0 || p.Status() != "review_required" {
		t.Errorf("resolved PR: threads=%d status=%q, want 0 review_required", p.UnresolvedThreads, p.Status())
	}
}

func TestGetClosedSinceDemoIsNewestClosedFirst(t *testing.T) {
	prs, errs := DemoClosedSince(DemoRepos, time.Now().Add(-7*24*time.Hour))
	if len(errs) != 0 || len(prs) != len(demoClosedAll()) {
		t.Fatalf("expected all %d demo history PRs, got %d (errs %v)", len(demoClosedAll()), len(prs), errs)
	}
	for i, pr := range prs {
		if s := pr.Status(); s != "merged" && s != "closed" {
			t.Errorf("#%d has status %q", pr.Number, s)
		}
		if i > 0 && prs[i-1].ClosedAt.Before(pr.ClosedAt) {
			t.Errorf("not sorted newest closed first at index %d", i)
		}
	}
}
