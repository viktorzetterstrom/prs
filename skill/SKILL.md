---
name: prs
description: Look up the user's own open GitHub pull requests across the repos they track, with review and CI status and a ready-made Slack line for each, using the `prs` CLI, and note todos in it. Use when the user asks about their open PRs, which of their PRs need attention or are waiting on review, wants their PRs listed or posted in Slack, wants to change which repos prs tracks, or wants a todo noted in prs.
---

# prs

`prs` lists the pull requests the user authored that are still open, across the repos they track. It wraps the `gh` CLI, which must be installed and logged in.

Always run `prs --json` or one of the subcommands below. Bare `prs` is a full-screen interface for a human; without a terminal it prints a plain tab-separated list instead, which has less in it than the JSON.

## List open PRs

```bash
prs --json
```

```json
{
  "repos": ["owner/platform", "owner/config"],
  "prs": [
    {
      "repo": "owner/platform",
      "number": 142,
      "title": "Retry failed webhooks",
      "url": "https://github.com/owner/platform/pull/142",
      "status": "approved",
      "draft": false,
      "review": "APPROVED",
      "ci": "SUCCESS",
      "mergeable": "MERGEABLE",
      "unresolvedThreads": 0,
      "additions": 12,
      "deletions": 3,
      "updatedAt": "2026-11-19T09:12:44Z",
      "slack": "`(+12/-3)` [#142](https://github.com/owner/platform/pull/142) Retry failed webhooks"
    }
  ],
  "errors": []
}
```

- `repos`: the repos that were queried. A repo listed here with no entry in `prs` has no open PRs by the user.
- `prs`: most recently updated first.
  - `status`: what most needs attention, first match wins:
    - `draft`: still a draft.
    - `queued`: in the merge queue. GitHub merges it once the queue's checks pass, and takes it out of the queue if they fail.
    - `conflicting`: has merge conflicts with its base branch.
    - `ci_failing`: at least one check failed.
    - `changes_requested`: a reviewer asked for changes.
    - `unresolved`: review threads are still open, from a person or a review bot, waiting on an answer or a fix. `unresolvedThreads` says how many.
    - `approved`: approved, CI not failing. Check `ci` for `PENDING` before calling it ready to merge.
    - `review_required`: waiting on a reviewer.
    - `open`: nothing flagged.
  - `ci`: GitHub's combined result for the latest run of each check: `SUCCESS`, `PENDING`, `FAILURE`, or `""` when the repo runs no checks.
  - `review`: GitHub's review decision: `APPROVED`, `CHANGES_REQUESTED`, `REVIEW_REQUIRED`, or `""` when GitHub gives none, usually because the repo does not require reviews or because review threads are unresolved.
  - `mergeable`: `MERGEABLE`, `CONFLICTING`, or `UNKNOWN` when GitHub has not computed it yet.
  - `unresolvedThreads`: how many of the PR's review threads are still open, up to 100.
  - `slack`: the line the user posts in Slack for this PR. When they ask for Slack lines, give these exactly as they are, one per line.
  - `stack`: only on a layer of a GitHub stack (see below).
- `errors`: repos that could not be fetched, each with gh's message. When there are any, the exit code is 1, but the other repos' PRs are still in `prs`.

### Stacked PRs

A PR that is a layer of a GitHub stack also has a `stack` field, and its `slack` line starts with its position:

```json
"stack": { "number": 7, "size": 3, "position": 2, "base": "main" },
"slack": "\u200b2. `(+120/-8)` [#156](https://github.com/owner/platform/pull/156) Retry failed webhooks from the queue"
```

- `position`: the PR's layer. 1 is the bottom, the one that targets `base`; each layer above targets the branch of the one below. Layers are reviewed and merged from the bottom up, and merging a layer merges every layer below it.
- `size`: how many PRs the stack has. Layers the user did not author are counted but are not in `prs`.
- `number`: identifies the stack within its repo; layers with the same `repo` and `number` belong together.

To post a stack, give its layers' `slack` lines bottom first. Each starts with a zero-width space, `\u200b`, which cannot be seen; keep it, as it stops Slack from turning the layers into a list of its own.

## Tracked repos

```bash
prs repos                         # one per line
prs repos add OWNER/REPO [...]    # start tracking
prs repos rm OWNER/REPO [...]     # stop tracking
```

The list is the user's own setting, stored in `~/.config/prs/config.json`. Change it only when they ask, and with these commands rather than by editing the file. Adding a repo that is already tracked, or removing one that is not, does nothing, so the commands are safe to repeat.

When no repos are tracked, prs falls back to the repo of the current directory. Look at `repos` in the output before telling the user they have no open PRs anywhere else.

## Todos (experimental)

When the user has turned on todos in the experimental section of prs's config screen, prs lists the things they mean to do at the top of its list, so they stay in sight. Note one when the user asks to be reminded of something in prs, or to put a todo in it:

```bash
prs todo add "bump the sdk once #142 merges"                    # in the current directory's repo
prs todo add --repo OWNER/REPO "answer the question on the rfc" # in another tracked repo
prs todo add --no-repo "reply to erik about the plan"           # in none
prs todo                                                        # those still to do: OWNER/REPO, a tab, the text
```

The flags go before the text. Give a todo the repo the work is in, and none for anything that is not work in a repo; outside a checkout, with no flag, it goes in none. Write the todo the way the user would note it: short, lowercase, saying what to do. It shows in prs at its next refresh. The user ticks todos off in prs itself; there is no command for that.

While todos are off, both commands fail and say so: tell the user how to turn them on rather than noting the todo some other way. A repo that is not tracked is refused; offer to track it with `prs repos add`, and only do so if the user wants it, or note the todo with `--no-repo`.

## What prs does not cover

It lists only open PRs, only ones the user authored, and only in tracked repos. For anything else, such as other people's PRs, merged PRs, diffs, comments or checks in detail, use `gh` directly, for example `gh pr view 142 --repo owner/platform --comments`.
