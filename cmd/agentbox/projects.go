package main

import (
	"context"
	"fmt"

	"github.com/dmartinol/agentbox/internal/app"
)

func projectCmd(ctx context.Context, a *app.App, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("project create|edit|show|list required")
	}
	switch args[0] {
	case "create":
		f := flags("project create")
		root := f.String("root", ".", "Git project root")
		noWorktree := f.Bool("no-worktree", false, "run directly in the checkout instead of an isolated worktree")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		project, err := a.RegisterProject(ctx, f.Args()[0], *root, !*noWorktree)
		if err != nil {
			return err
		}
		fmt.Println(project.Root)
		return nil
	case "edit":
		f := flags("project edit")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		return a.Store.EditProject(ctx, f.Args()[0])
	case "list":
		f := flags("project list")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		projects, err := a.Store.ListProjects()
		if err != nil {
			return err
		}
		if *jsonOut {
			return app.PrintJSON(projects)
		}
		for _, project := range projects {
			isolation := "worktree"
			if !project.UseWorktree() {
				isolation = "direct"
			}
			fmt.Printf("%-20s %-10s %s\n", project.Name, isolation, project.Root)
		}
		return nil
	case "show":
		f := flags("project show")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		project, err := a.Store.LoadProject(f.Args()[0])
		if err != nil {
			return err
		}
		if *jsonOut {
			return app.PrintJSON(project)
		}
		isolation := "worktree"
		if !project.UseWorktree() {
			isolation = "direct"
		}
		fmt.Printf("Name: %s\nRoot: %s\nIsolation: %s\n", project.Name, project.Root, isolation)
		return nil
	default:
		return fmt.Errorf("unknown project command")
	}
}
