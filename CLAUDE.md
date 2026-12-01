# prs

A terminal UI and CLI, in Go, that lists your open GitHub pull requests across the repos you track, built on Bubble Tea. It is a personal tool, so changes go straight to `main`.

## Working here

- Commit on `main` with plain git, one commit per logical change; no branches or pull requests. Push to `origin main` when a change is done, and reinstall with `go install github.com/viktorzetterstrom/prs@<commit>` (with `GOPROXY=direct GONOSUMDB=github.com/viktorzetterstrom` where the Go proxy is blocked).
- `scripts/check` runs gofmt, go vet and the tests with the race detector, as CI does on every push and the pre-push hook does before one (`git config core.hooksPath .githooks` turns the hook on). Run it before committing.
- `scripts/check-live` checks prs against the Claude Code, Ghostty and GitHub on this machine (see Live checks). Run it after changing what prs reads from them.
- `prs --demo` runs the UI on fake PRs and sessions and never writes a file, which is how to look at a change without touching real config. It is an `env` of its own (`ui/demo.go`), so it runs the same code as the real thing; never check for demo mode anywhere else.
- README.md documents every key, command and experimental feature. Change it in the same commit as the behaviour.

## Style

- British spelling everywhere: identifiers, comments, interface text and commits (`colour`, `TestUsageColoursAFillingLimit`).
- Text in the TUI is lowercase and short: `no claude session for #4`, `d remove`.
- Every function, type and file has a doc comment in plain sentences, starting with its name, that says what it is and why it is so. Comments wrap at about 76 columns.
- Commit messages: an imperative title under about 60 characters, then prose paragraphs on what changed and why, ending with the `Co-Authored-By` trailer. No bullet lists.

## Layout

- `main.go`, `list.go`, `repos.go`, `todo.go`, `statusline.go`, `tabtitle.go`, `skill.go`: the CLI and its subcommands. `statusline` and `tabtitle` run inside Claude Code, as its status line and as a hook, so they print nothing Claude would read and never fail loudly. `settings.go` edits Claude Code's `settings.json` one top-level setting at a time, leaving the rest of the file as the user wrote it.
- `skill/SKILL.md`: the Claude Code skill `prs skill install` installs, which teaches Claude the CLI. Keep it in step with the commands; an installed copy refreshes itself after an update.
- `config/`: the files under `~/.config/prs`: `config.json` (repos and experimental settings), `sessions.json`, `todos.json`, `usage.json`.
- `github/`: everything asked of GitHub, through `gh`.
- `claude/`: what prs reads from Claude Code: `claude agents --json` and the session transcripts. Neither is a documented interface, so everything there fails soft.
- `ghostty/`: what prs asks of Ghostty, as AppleScript run with osascript. Scripts live only here.
- `ui/`: the TUI.
  - `list.go`: the model, `Update` and `View`. `config.go`: the config screen. `row.go`: drawing a PR's row.
  - `env.go`: everything the model reaches outside prs for (GitHub, Claude Code, Ghostty, git, processes, prs's own files, clipboard, browser). `demo.go`: the demo's env.
  - `features.go`: the hooks through which the list calls into experimental features. `live.go`: the poll of running Claude sessions. `session.go`: Claude sessions, with a file per part: `sessionmarks.go`, `sessionopen.go` (`s`), `sessionnew.go` (`n`, `N`) and `sessionremove.go` (`d`). `todos.go`: todos, which `s` turns into sessions. `usage.go`: the Claude usage line.

## Adding an experimental feature

1. Add its setting to `config.Experimental`, as a `bool` with a camelCase JSON name and `omitempty`, and a row to `experiments` in `ui/config.go`.
2. Put the feature in a file of its own in `ui/`: a state struct that the model holds as one field, its messages and an `update<Feature>(msg) (tea.Cmd, bool)` for them, its keys and drawing.
3. Hook it in through `ui/features.go` only: register its update in `updateFeatures`, and add a line to each hook it needs (keys, legend, rows, fetches, live sessions). Each hook checks the setting, so the feature disappears when it is off. If no hook fits, add one there rather than reaching into `list.go`.
4. Anything it needs from outside prs goes into `env`, with the real one in `realEnv`, a canned or do-nothing one in `demoEnv`, and one that fails the test in `testEnv`.
5. Test it in `ui/<feature>_test.go`, and add its README entry under Experimental.
6. If it reads something undocumented from another tool, fail soft and add a live check.

## Tests

- `newTestModel` gives a model whose `env` fails the test on anything outside prs it was not set up for, outside Ghostty, with config and Claude Code directories in temporary folders. Set what a test needs on the model: `m.env.checkout = …`, `stubClipboard(&m, nil)`, `stubStopping(&m, …)`, and `useGhostty(&m)` for a fake Ghostty that records what it was asked.
- Drive the model as Bubble Tea would: `send(m, key("down"), someMsg{})`, then check `m.View()` or the model. Run returned commands yourself, with `runFor[T](cmd)` to dig a message out of a batch.
- Never let a test reach GitHub, Claude Code, Ghostty or the clipboard; the default env makes that a failure, so keep it that way.

## Live checks

Tests named `…Live…` run only with `PRS_LIVE=1` (`scripts/check-live`). They check that the installed Claude Code and Ghostty still have what prs reads: the fields of `claude agents --json`, what the transcripts record, and the classes, properties and commands the AppleScripts use. They must only read: a Ghostty script they run acts on a tty no terminal has. When prs starts reading something new from one of them, add it here.

## Gotchas

- Bubble Tea's model is a value. In `Update`, call a method that changes the model and returns a command before the `return`: `cmd := m.animate(); return m, cmd`. Go does not fix whether `m` or the call is evaluated first in `return m, m.animate()`, so the change can be lost.
- Commands run later, on other goroutines. A command takes what it needs from the model and its `env` when it is made, and never changes the model. Maps the model shares, such as `live.running`, are replaced, never changed in place.
- The footer always has the same number of lines, so messages never move the legend. The legend (`legend`) has two lines: the selected row's keys, and below them the keys that work anywhere, which must not change as the cursor moves. A feature adds to the first through `featureRowKeys` or, on a row it owns, `featureOwnedRowKeys`, and to the second through `featureGlobalKeys`.
- GitHub names are case-insensitive: compare repos with `strings.EqualFold`, and key maps by lower-cased `OWNER/REPO`.
