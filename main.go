package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"slices"

	"github.com/mattn/go-isatty"
	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/github"
	"github.com/viktorzetterstrom/prs/ui"
)

const usage = `prs shows your open GitHub pull requests across the repos you track.

Usage:
  prs                        interactive list (a plain list when stdout is not a terminal)
  prs --json                 print the list as JSON and exit
  prs repos                  list tracked repos
  prs repos add OWNER/REPO…  start tracking repos
  prs repos rm OWNER/REPO…   stop tracking repos
  prs todo                   list the todos still to do (experimental)
  prs todo add TEXT…         note a todo in the current directory's repo; before
                             the text, --repo OWNER/REPO picks another, --no-repo none
  prs skill                  print a Claude Code skill that teaches an agent to use prs
  prs skill install          install that skill as ~/.claude/skills/prs/SKILL.md
  prs statusline install     have Claude Code report its usage limits to prs, as its status line

Flags:
`

// usageError is a malformed command line. main prints it with a pointer to
// --help and exits 2 instead of 1.
type usageError string

func (e usageError) Error() string { return string(e) }

func main() {
	fd := os.Stdout.Fd()
	interactive := isatty.IsTerminal(fd) || isatty.IsCygwinTerminal(fd)

	err := run(os.Args[1:], os.Stdout, os.Stderr, interactive)
	if err == nil {
		return
	}
	fmt.Fprintf(os.Stderr, "Error: %v\n", err)
	if errors.As(err, new(usageError)) {
		fmt.Fprintln(os.Stderr, "Run 'prs --help' for usage.")
		os.Exit(2)
	}
	os.Exit(1)
}

// retired stands in for a command prs no longer has that Claude Code may
// still run: tabtitle was one of its hooks. A Claude session started
// before the hooks were uninstalled keeps running them until it ends, and
// Claude Code takes the usage error an unknown command exits with as a
// hook blocking what it was about to do, so the command quietly does
// nothing instead. It can go once no such session is left.
func retired() error { return nil }

// run is main without the process plumbing. interactive reports whether
// stdout is a terminal; without one the list is printed instead of opening
// the TUI, which could not start anyway.
func run(args []string, stdout, stderr io.Writer, interactive bool) error {
	fs := flag.NewFlagSet("prs", flag.ExitOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), usage)
		fs.PrintDefaults()
	}
	demo := fs.Bool("demo", false, "Populate with fake PRs from fake repos; never touches the config")
	reset := fs.Bool("reset", false, "Delete the saved config and start over with the repo picker")
	asJSON := fs.Bool("json", false, "Print the PR list as JSON and exit")
	showVersion := fs.Bool("version", false, "Print the version and exit")
	fs.Parse(args) // ExitOnError: exits itself on a bad flag or --help.

	if *showVersion {
		info, _ := debug.ReadBuildInfo()
		fmt.Fprintln(stdout, formatVersion(info))
		return nil
	}

	if !*demo {
		refreshSkill()
	}

	if *reset {
		if err := config.Remove(); err != nil {
			return fmt.Errorf("could not remove config: %w", err)
		}
	}

	if cmd := fs.Args(); len(cmd) > 0 {
		switch cmd[0] {
		case "repos":
			return runRepos(cmd[1:], stdout, stderr, *demo)
		case "todo":
			return runTodo(cmd[1:], stdout, stderr, github.CurrentRepo, *demo)
		case "skill":
			return runSkill(cmd[1:], stdout)
		case "statusline":
			return runStatusline(cmd[1:], stdout)
		case "tabtitle":
			return retired()
		default:
			return usageError(fmt.Sprintf("unknown command %q", cmd[0]))
		}
	}

	currentRepo := ""
	if !*demo {
		currentRepo = github.CurrentRepo()
	}
	cfg, configExists, err := resolveConfig(currentRepo, *demo)
	if err != nil {
		return err
	}
	if interactive && !*asJSON {
		return ui.Run(cfg.Repos, currentRepo, !configExists, cfg.Experimental, *demo)
	}
	fetch := github.GetPRs
	if *demo {
		fetch = github.DemoPRs
	}
	return printPRs(cfg.Repos, github.Options{Stacks: cfg.Experimental.Stacks}, fetch, stdout, stderr, *asJSON)
}

// resolveConfig loads the config and settles its tracked-repo list: the
// config file's list wins, otherwise fall back to the repo of the current
// directory. The bool reports whether a config file existed, which decides
// if the repo picker opens first. Demo mode never reads the file, so every
// experimental setting starts off there.
func resolveConfig(currentRepo string, demo bool) (cfg config.Config, configExists bool, err error) {
	if demo {
		return config.Config{Repos: slices.Clone(github.DemoRepos)}, true, nil
	}
	cfg, found, err := config.Load()
	if err != nil {
		return config.Config{}, found, fmt.Errorf("could not read config: %w", err)
	}
	if len(cfg.Repos) > 0 {
		return cfg, true, nil
	}
	if currentRepo != "" {
		cfg.Repos = []string{currentRepo}
	}
	return cfg, found, nil
}

// formatVersion names the build. `go install …@version` and, since Go 1.24,
// `go build` in a git checkout both stamp the module version: a tag, or a
// pseudo-version ending in the commit, with +dirty for uncommitted changes.
func formatVersion(info *debug.BuildInfo) string {
	if info == nil || info.Main.Version == "" {
		return "prs (devel)"
	}
	return "prs " + info.Main.Version
}
