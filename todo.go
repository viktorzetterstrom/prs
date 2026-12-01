package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/viktorzetterstrom/prs/config"
	"github.com/viktorzetterstrom/prs/github"
)

// runTodo handles `prs todo`, which lists the todos still to do, and `prs
// todo add [--repo OWNER/REPO | --no-repo] TEXT…`, which notes one, so a
// todo can be noted from a script or by Claude in the middle of other
// work. Todos are experimental, so both refuse until the user has turned
// them on in prs. currentRepo is the repo of the current directory, which
// add notes the todo in unless a flag says otherwise.
func runTodo(args []string, stdout, stderr io.Writer, currentRepo func() string, demo bool) error {
	if len(args) > 0 && args[0] != "add" {
		return usageError(fmt.Sprintf("unknown todo command %q (want add)", args[0]))
	}
	if demo {
		return errors.New("demo mode keeps no todos")
	}
	cfg, _, err := config.Load()
	if err != nil {
		return fmt.Errorf("could not read config: %w", err)
	}
	if !cfg.Experimental.Todos {
		return errors.New("todos are experimental and turned off; turn them on in the experimental section of prs's config screen")
	}
	if len(args) == 0 {
		return listTodos(stdout, stderr)
	}
	return addTodo(args[1:], cfg.Repos, stdout, stderr, currentRepo)
}

// listTodos prints the todos still to do, one per line, as OWNER/REPO and
// the todo's text separated by a tab, in the order they were noted. A
// todo in no repo has nothing before the tab.
func listTodos(stdout, stderr io.Writer) error {
	todos, err := config.LoadTodos()
	if err != nil {
		return fmt.Errorf("could not read the todos: %w", err)
	}
	n := 0
	for _, t := range todos {
		if t.Done.IsZero() {
			fmt.Fprintf(stdout, "%s\t%s\n", t.Repo, t.Text)
			n++
		}
	}
	if n == 0 {
		fmt.Fprintln(stderr, "nothing to do")
	}
	return nil
}

// addTodo notes a todo in the repo --repo names, in none with --no-repo,
// or else in currentRepo's, or none outside a checkout. A todo's repo is
// where s in prs starts it as a Claude session, so it must be one of
// tracked, which s can find, unless none is tracked, when prs falls back
// to the current directory's repo, so any may be.
func addTodo(args, tracked []string, stdout, stderr io.Writer, currentRepo func() string) error {
	fs := flag.NewFlagSet("prs todo add", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repoFlag := fs.String("repo", "", "the repo the todo is in, as OWNER/REPO (default the current directory's)")
	noRepo := fs.Bool("no-repo", false, "note the todo in no repo")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return usageError(err.Error())
	}
	text := strings.Join(strings.Fields(strings.Join(fs.Args(), " ")), " ")
	repo := *repoFlag
	switch {
	case text == "":
		return usageError("prs todo add needs the todo's text")
	case *noRepo && repo != "":
		return usageError("--repo and --no-repo say different things")
	case repo == "" && !*noRepo:
		repo = currentRepo()
	}
	if repo != "" && !github.ValidRepo(repo) {
		return usageError(fmt.Sprintf("expected OWNER/REPO, got %q", repo))
	}
	if repo != "" && len(tracked) > 0 {
		i := slices.IndexFunc(tracked, func(r string) bool { return strings.EqualFold(r, repo) })
		if i < 0 {
			return fmt.Errorf("%s is not tracked, so prs could not start the todo in it; track it with `prs repos add %s`, or note it with --no-repo", repo, repo)
		}
		repo = tracked[i]
	}

	todos, err := config.LoadTodos()
	if err != nil {
		return fmt.Errorf("could not read the todos: %w", err)
	}
	t, err := config.NewTodo(repo, text, time.Now())
	if err != nil {
		return err
	}
	if err := config.SaveTodos(append(todos, t)); err != nil {
		return fmt.Errorf("could not save the todos: %w", err)
	}
	if repo == "" {
		fmt.Fprintf(stdout, "added: %s\n", text)
	} else {
		fmt.Fprintf(stdout, "added to %s: %s\n", repo, text)
	}
	return nil
}
