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

After its title each PR shows the status that most needs attention, such as `ci failing`, `approved` or `needs review`. Review threads still waiting to be resolved show as how many there are, such as `2 unresolved`, ahead of the review decision, which GitHub usually leaves out while there are any.

The layers of a GitHub [stack](https://docs.github.com/en/pull-requests/get-started/about-stacked-prs) are listed together on the open tab, bottom layer first, under a header row with their combined size, how many PRs the stack has and the status that most needs attention across them, such as `ci failing` before `needs review` before `draft`. Each layer starts with its position, such as `2.`, so the layers read as a numbered list. Enter on the header copies the whole stack as the list shows it: the header's line, then each layer's, position first. In the copied stack an invisible zero-width space comes before each position, which keeps Slack from making a list of its own out of the layers, with a gap between it and the header. Enter on a layer copies that PR's line alone, without the position. `o` on the header opens the stack's own page on GitHub, which shows every layer, yours or not.

Config is stored in `~/.config/prs/config.json`.

### Experimental

The config screen's experimental section has opt-in features that may change or go away. Space turns one on or off.

- **Todos** lists the things you mean to do at the top of the open tab, under a `todo` heading that is there even when there are none, so they stay in sight, and a rule that sets them apart from the repos and their PRs. Their keys work only there: on the heading or a todo, `t` notes one, in no repo until Tab moves it to the next tracked repo, and after the last back to none. Each todo shows its repo's name before it. On a todo, `x` ticks it off, `e` changes its text, or with Tab its repo, and `d` removes it. A todo done today stays where it was, dimmed, until the day is out; the last 7 days tab starts with those done that week, and `x` there takes one up again. `prs todo add` notes a todo from the command line, or from Claude, in the repo of the folder it runs in, the one `--repo` names, or none with `--no-repo`, and `prs todo` lists those still to do; an open list shows a todo noted that way at its next refresh. Todos are kept in `~/.config/prs/todos.json`, and forgotten a week after they are done.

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
| `prs --version`             | Print the installed version                                   |

`prs skill` prints the skill instead, to read it or to give it to another agent. Once installed, the skill stays in step with `prs`: after an update, the next run of `prs` refreshes it.

## Development

`scripts/check` runs what CI runs on every push to `main`: `gofmt`, `go vet` and the tests with the race detector. To have it run before each push, turn on the repo's hooks once per clone:

```sh
git config core.hooksPath .githooks
```

The tests stand in for GitHub, so a change in what it answers can break prs without a test failing. `scripts/check-live` asks GitHub for the PRs in the repos you track, as prs does; it only reads.
