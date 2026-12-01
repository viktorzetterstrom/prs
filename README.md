<img src="assets/icon.svg" alt="" width="96" height="96">

# `prs`

A terminal UI for your open GitHub pull requests, and the ones merged or closed in the last 7 days.

## Install

Requires the [`gh` CLI](https://cli.github.com/), installed and logged in (`gh auth login`).

```bash
go install github.com/viktorzetterstrom/prs@latest
```

The binary lands in `$(go env GOPATH)/bin` (usually `~/go/bin`); make sure that is on your `PATH`. Re-run the same command to update.

## Usage

| Key   | PR list         | Config screen        |
| ----- | --------------- | -------------------- |
| ← / → | Switch tab      |                      |
| ↑ / ↓ | Move            | Move                 |
| Enter | Copy for Slack  | Done                 |
| Space |                 | Track / untrack repo |
| `a`   |                 | Add a repo by name   |
| `o`   | Open in browser |                      |
| `r`   | Refresh         |                      |
| `c`   | Open config     | Back to list         |
| `q`   | Quit            | Quit                 |

Tab and Shift+Tab switch tabs too, and vim keys work (`h`/`l`, `j`/`k`, `g`/`G`, `y` to copy).

The key legend at the foot of the list has two lines: the top one is what the selected row does, and the bottom one the keys that work anywhere, which stay put as you move.

Config is stored in `~/.config/prs/config.json`.

### Experimental

The config screen's experimental section has opt-in features that may change or go away. Space turns one on or off.

- **Stack support** asks GitHub which [stack](https://docs.github.com/en/pull-requests/get-started/about-stacked-prs) each open PR belongs to. A stack's layers are listed together, bottom layer first, under a header row with their combined size, how many PRs the stack has and the status that most needs attention across them, such as `ci failing` before `needs review` before `draft`. Each layer starts with its position, such as `2.`, in the list and in the copied Slack line, so the layers read as a numbered list. Enter on the header copies the whole stack as the list shows it: the header's line, then each layer's.
- **Claude sessions** marks PRs that have a [Claude Code](https://claude.com/claude-code) session with a `✻` after the status label: orange and pulsing like Claude Code's own spinner while Claude is busy in it, yellow when it has stopped partway to ask you something, such as a permission prompt or a question, white when it is done and waits for your next message, and dim when it is not running. While a session in the list runs, prs checks on it every few seconds, so the mark stops soon after Claude does. Claude Code links a session to a PR when Claude opens the PR with `gh pr create`. A stack is worked on in one session, so its mark is on the stack's header, and its layers have none. `s` opens the session, the newest when there are several, or a running one first: in [Ghostty](https://ghostty.org) it switches to the session's tab, or opens a new tab that resumes it; elsewhere it resumes the session in place, and the list comes back when Claude exits. On a stack's header or any of its layers, `s` opens the stack's session. `n` starts a session for new work in the repo the cursor is in; while this is on, repo headings can be selected too, so that works for a repo with no PRs. `N` on a PR or a stack starts a fresh session for that work instead, to replace one that has grown stale: it starts blank, in the folder the old one ran in if that is still a checkout of the repo, and from then on the mark and `s` follow it. The old session stays, so `claude --resume` can still find it. Name the session or leave the name empty; for new work, Tab picks another tracked repo. The prompt shows the folder the session will start in: the repo's local checkout, found from where prs and your Claude sessions have run and the folders beside those. A session for new work is listed in its repo, above the PRs, with the same mark and its name, which follows a `/rename` in Claude, or else the title Claude gives it, and `s` opens it. Once Claude opens a PR from it, the session's row gives way to the PR's, which gets its mark. `d` removes one from the list after asking, and stops it if it is running, and in Ghostty closes its tab once Claude has exited (only its split, if the tab has others); Claude's own record of the session is kept, so `claude --resume` can still find it. prs keeps these sessions in `~/.config/prs/sessions.json`, with the PR or stack a fresh session is for, since Claude Code links a session only to the PRs it opens. It forgets that a week after the session started, once none of those PRs is open. It reads Claude Code's own session files, whose format may change, so it is experimental.
- **Todos** lists the things you mean to do at the top of the open tab, under a `todo` heading that is there even when there are none, so they stay in sight. `t` notes one in the repo the cursor is in, or in no repo from the todo heading; Tab moves it to the next tracked repo, and after the last to none. Each todo shows its repo's name before it, and `todo` where a PR shows its session's mark, with how many days it has waited once it has, such as `todo 3d`. On a todo, `x` ticks it off, `e` changes its text, or with Tab its repo, and `d` removes it. A todo done today stays where it was, dimmed and marked `done`, until the day is out; the last 7 days tab starts with those done that week, and `x` there takes one up again. With Claude sessions on too, `s` on a todo in a repo starts a Claude session for it, named after the todo, as `n` does with that name typed: the session takes the todo's place, listed in its repo, and in time the PR Claude opens takes the session's. `prs todo add` notes a todo from the command line, or from Claude, in the repo of the folder it runs in, the one `--repo` names, or none with `--no-repo`, and `prs todo` lists those still to do; an open list shows a todo noted that way at its next refresh. Todos are kept in `~/.config/prs/todos.json`, and forgotten a week after they are done.

### Claude usage

`prs statusline install` sets prs up as Claude Code's status line, the one way Claude Code hands out your subscription's usage: each running session then reports it to prs, which shows it under the key legend, for the 5-hour session and the week, with when each resets. The figure turns yellow from 75% and red from 90%, and a window that has reset since the last report is left out until a session reports again. Claude Code's own status line stays empty. It has room for one status line, so install leaves one that is already set alone; to undo it, remove `statusLine` from `~/.claude/settings.json`. The latest report is kept in `~/.config/prs/usage.json`.

### Tab titles

`prs tabtitle install` has every Claude Code session title its terminal tab with the repo it is in, what Claude is doing, and the name you gave the session, such as `prs ✳ fix login`: `✳` when Claude is done, `◐` while it works, and `?` while it waits for an answer or for permission. A session you have not named, with `n` in prs, `--name` or `/rename`, shows just the repo and the glyph, never the title Claude makes up for it; a folder that is not a checkout of a GitHub repo goes by its own name. It works in any terminal that takes a title, and needs prs only as the hook: install turns Claude Code's own titles off, with `CLAUDE_CODE_DISABLE_TERMINAL_TITLE`, and adds `prs tabtitle` to the hooks in `~/.claude/settings.json` for the events that change what Claude is doing, leaving the rest of the file as it was. Each run takes about 50 ms. Sessions started after install use it; `prs tabtitle uninstall` takes it all out again. A `/rename` shows from the next prompt, and a turn cut short with esc, which runs no hook, shows as done once Claude has waited a minute for you.

## Scripts and agents

When stdout is not a terminal, `prs` prints a tab-separated list and exits instead of opening the UI.

| Command                     |                                                               |
| --------------------------- | ------------------------------------------------------------- |
| `prs --json`                | Your open PRs as JSON, with review and CI status and the Slack line |
| `prs repos`                 | List tracked repos                                            |
| `prs repos add OWNER/REPO…` | Start tracking repos                                          |
| `prs repos rm OWNER/REPO…`  | Stop tracking repos                                           |
| `prs todo`                  | List the todos still to do, with todos on                     |
| `prs todo add TEXT…`        | Note a todo in the current folder's repo; before the text, `--repo OWNER/REPO` picks another and `--no-repo` none |
| `prs skill install`         | Install a Claude Code skill that teaches Claude these commands |
| `prs statusline install`    | Have Claude Code report its usage limits to prs, as its status line |
| `prs tabtitle install`      | Have Claude Code sessions title their tabs with their repo, state and name |
| `prs tabtitle uninstall`    | Give Claude Code its own tab titles back                      |
| `prs --version`             | Print the installed version                                   |

`prs skill` prints the skill instead, to read it or to give it to another agent. Once installed, the skill stays in step with `prs`: after an update, the next run of `prs` refreshes it.

## Development

`scripts/check` runs what CI runs on every push to `main`: `gofmt`, `go vet` and the tests with the race detector. To have it run before each push, turn on the repo's hooks once per clone:

```sh
git config core.hooksPath .githooks
```

prs reads things that are not documented interfaces: Claude Code's `claude agents --json` and session transcripts, and Ghostty's AppleScript dictionary. The tests replace them, so an update to either can break prs without a test failing. `scripts/check-live` checks them against what is installed: that Claude Code still reports the fields prs reads, that Ghostty still has the classes, properties and commands its scripts use and that they compile and run, and that GitHub answers for the repos you track. It only reads; run it after updating Claude Code or Ghostty.
