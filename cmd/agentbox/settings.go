package main

import (
	"context"
	"fmt"

	"github.com/dmartinol/agentbox/internal/app"
)

func settingsCmd(ctx context.Context, a *app.App, args []string) error {
	if len(args) == 0 {
		args = []string{"show"}
	}
	switch args[0] {
	case "show":
		f := flags("settings show")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		settings, err := a.EffectiveSettings()
		if err != nil {
			return err
		}
		if *jsonOut {
			return app.PrintJSON(settings)
		}
		fmt.Printf("Worktree root: %s\nBranch prefix: %s\n", settings.Worktrees.Root, settings.Worktrees.BranchPrefix)
		return nil
	case "set":
		f := flags("settings set")
		root := f.String("worktree-root", "", "root directory for Git worktrees")
		prefix := f.String("branch-prefix", "", "branch namespace for run branches")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		current, err := a.EffectiveSettings()
		if err != nil {
			return err
		}
		if *root == "" {
			*root = current.Worktrees.Root
		}
		if *prefix == "" {
			*prefix = current.Worktrees.BranchPrefix
		}
		_, err = a.SaveGlobalSettings(*root, *prefix)
		return err
	default:
		return fmt.Errorf("unknown settings command")
	}
}
