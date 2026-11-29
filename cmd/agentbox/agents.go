package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/dmartinol/agentbox/internal/app"
)

// printRunState reports the derived state after a lifecycle command.
func printRunState(ctx context.Context, a *app.App, id, message string) error {
	r, err := a.GetRun(ctx, id)
	if err != nil {
		return err
	}
	if strings.Contains(message, "%s") {
		message = fmt.Sprintf(message, r.ID)
	}
	fmt.Printf("%s %s: %s\n", r.ID, r.Status.Label(), message)
	if r.StatusDetail != "" {
		fmt.Printf("detail:  %s\n", r.StatusDetail)
	}
	return nil
}

const agentSyncUsage = `Usage: agentbox agent sync ID

Sync a run's results into its isolated run worktree. The exact path is
printed by ` + "`agentbox agent sync`" + ` and shown as ` + "`worktree`" + ` by
` + "`agentbox agent show ID`" + `.

The default destination is ` + "`~/.agentbox/worktrees/<project>/<name>`" + ` for
a project run, or ` + "`~/.agentbox/worktrees/<name>`" + ` without a project. The
root is configurable with ` + "`agentbox settings set --worktree-root`" + ` or
` + "`AGENTBOX_HOME`" + `.

The --source option to ` + "`agentbox agent start`" + ` names only the input
checkout; it is not the sync destination.
`

func agentCmd(ctx context.Context, a *app.App, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("agent start|list|show|attach|logs|denials|sleep|resume|finish|stop|sync|diff|delete|prune required")
	}
	switch args[0] {
	case "start":
		f := flags("agent start")
		profile := f.String("profile", "", "saved profile name")
		project := f.String("project", "", "registered project name")
		name := f.String("name", "", "optional unique agent name")
		source := f.String("source", "", "Git source checkout; defaults to the project root with --project, otherwise .")
		gateway := f.String("gateway", "", "OpenShell gateway name")
		image := f.String("image", "", "image override tag, or `profile` to force the profile image")
		model := f.String("model", "", "model override")
		approval := f.String("approval", "", "approval override")
		prompt := f.String("prompt", "", "task prompt; empty opens interactive agent")
		mcp := f.String("mcp", "", "MCP tools entry name (see `agentbox mcp`)")
		skills := f.String("skills", "", "skills entry name (see `agentbox skill`)")
		requireHead := f.String("require-head", "", "full source commit SHA required before run creation")
		dry := f.Bool("dry-run", false, "preview")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		var requiredHead *string
		f.Visit(func(visited *flag.Flag) {
			if visited.Name == "require-head" {
				supplied := *requireHead
				requiredHead = &supplied
			}
		})
		r, err := a.Start(ctx, app.StartOptions{Profile: *profile, Project: *project, Name: *name, Source: *source, Gateway: *gateway, Image: *image, Model: *model, Approval: *approval, Prompt: *prompt, MCP: *mcp, Skills: *skills, RequireHead: requiredHead, Dry: *dry})
		if err != nil {
			return err
		}
		if *jsonOut || *dry {
			return app.PrintJSON(r)
		}
		fmt.Printf("%s %s %s\n", r.ID, r.Agent, r.Worktree)
		if r.Project == "" {
			fmt.Fprintln(os.Stderr, "warning: run is not assigned to a project; pass --project to group it in Fleet")
		}
		for _, warning := range r.MCPWarnings {
			fmt.Fprintf(os.Stderr, "warning: %s\n", warning)
		}
		for _, warning := range r.SkillsWarnings {
			fmt.Fprintf(os.Stderr, "warning: %s\n", warning)
		}
		for _, warning := range r.ImageWarnings {
			fmt.Fprintf(os.Stderr, "warning: %s\n", warning)
		}
		return nil
	case "list":
		f := flags("agent list")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		runs, err := a.ListAndReconcile(ctx)
		if err != nil {
			return err
		}
		if *jsonOut {
			return app.PrintJSON(runs)
		}
		for _, r := range runs {
			isolation := "direct"
			if r.Isolated() {
				isolation = "worktree"
			}
			name := r.Name
			if name == "" {
				name = r.ID
			}
			status := r.Status.Label()
			if r.StatusDetail != "" {
				status += " (" + r.StatusDetail + ")"
			}
			fmt.Printf("%-16s %-20s %-14s %-9s %-9s %-10s %-32s %s\n", name, r.ID, r.Project, r.Agent, isolation, r.Mode, status, r.Worktree)
		}
		return nil
	case "show":
		f := flags("agent show")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		r, err := a.GetRun(ctx, f.Args()[0])
		if err != nil {
			return err
		}
		if *jsonOut {
			return app.PrintJSON(r)
		}
		fmt.Printf("id:       %s\n", r.ID)
		fmt.Printf("name:     %s\n", r.Name)
		fmt.Printf("project:  %s\n", r.Project)
		fmt.Printf("agent:    %s\n", r.Agent)
		fmt.Printf("status:   %s\n", r.Status.Label())
		if r.StatusDetail != "" {
			fmt.Printf("detail:   %s\n", r.StatusDetail)
		}
		fmt.Printf("worktree: %s\n", r.Worktree)
		fmt.Printf("branch:   %s\n", r.Branch)
		fmt.Printf("sandbox:  %s\n", r.Sandbox)
		fmt.Printf("synced:   %t\n", r.Synced)
		return nil
	case "attach":
		if err := need(args[1:], 1); err != nil {
			return err
		}
		return a.Attach(ctx, args[1])
	case "logs":
		f := flags("agent logs")
		raw := f.Bool("raw", false, "read the raw agent stream instead of the rendered terminal output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		var b []byte
		var err error
		if *raw {
			b, err = a.RawLogs(ctx, f.Args()[0])
		} else {
			b, err = a.Logs(ctx, f.Args()[0])
		}
		if err != nil {
			return err
		}
		fmt.Print(string(b))
		return nil
	case "denials":
		f := flags("agent denials")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		runID := f.Args()[0]
		denials, err := a.RunDenials(ctx, runID)
		if err != nil {
			return err
		}
		if *jsonOut {
			return app.PrintJSON(denials)
		}
		return runDenialsCommand(ctx, a, runID, denials, stdinIsInteractive(), os.Stdin)
	case "sleep":
		f := flags("agent sleep")
		force := f.Bool("force", false, "interrupt a working agent before sleeping")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		if err := a.Sleep(ctx, f.Args()[0], *force); err != nil {
			return err
		}
		return printRunState(ctx, a, f.Args()[0], "asleep; resume with `agentbox agent resume %s`")
	case "resume":
		f := flags("agent resume")
		noAttach := f.Bool("no-attach", false, "do not attach after resuming")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		if err := a.Resume(ctx, f.Args()[0]); err != nil {
			return err
		}
		if *noAttach {
			return printRunState(ctx, a, f.Args()[0], "resumed")
		}
		return a.Attach(ctx, f.Args()[0])
	case "finish":
		if err := need(args[1:], 1); err != nil {
			return err
		}
		if err := a.Finish(ctx, args[1]); err != nil {
			return err
		}
		return printRunState(ctx, a, args[1], "finished; the run is Completed and cannot be resumed")
	case "stop":
		fmt.Fprintln(os.Stderr, "warning: `agentbox agent stop` is deprecated; use `agentbox agent sleep`")
		if err := need(args[1:], 1); err != nil {
			return err
		}
		if err := a.Sleep(ctx, args[1], false); err != nil {
			return err
		}
		return printRunState(ctx, a, args[1], "asleep; resume with `agentbox agent resume %s`")
	case "sync":
		if len(args) > 1 && (args[1] == "--help" || args[1] == "-h") {
			fmt.Print(agentSyncUsage)
			return nil
		}
		if err := need(args[1:], 1); err != nil {
			return err
		}
		result, err := a.SyncWithResult(ctx, args[1])
		if err != nil {
			return err
		}
		fmt.Printf("synced to %s\n", result.Worktree)
		return nil
	case "diff":
		if err := need(args[1:], 1); err != nil {
			return err
		}
		r, err := a.Store.LoadRun(args[1])
		if err != nil {
			return err
		}
		b, err := a.Diff(ctx, r)
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(b)
		return err
	case "delete":
		f := flags("agent delete")
		discard := f.Bool("discard", false, "acknowledge discarding agent results")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		return a.Delete(ctx, f.Args()[0], *discard)
	case "prune":
		f := flags("agent prune")
		dryRun := f.Bool("dry-run", false, "list matches without removing them")
		yes := f.Bool("yes", false, "delete the selected runs; without it the command only lists them")
		completed := f.Bool("completed", false, "select completed runs")
		failed := f.Bool("failed", false, "select failed runs")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if len(f.Args()) != 0 {
			return fmt.Errorf("unexpected positional argument(s): %s", strings.Join(f.Args(), " "))
		}
		if *completed || *failed {
			if *dryRun && *yes {
				return fmt.Errorf("--dry-run and --yes are mutually exclusive")
			}
			result, err := a.PruneRuns(ctx, app.PruneRunsOptions{Completed: *completed, Failed: *failed, DryRun: !*yes})
			if *jsonOut {
				if err == nil || len(result.Runs) > 0 {
					if printErr := app.PrintJSON(result); printErr != nil {
						return printErr
					}
				}
				return err
			}
			if err != nil && len(result.Runs) == 0 {
				return err
			}
			if len(result.Runs) == 0 {
				fmt.Println("No matching runs.")
				return nil
			}
			if *yes {
				if len(result.Failed) == 0 {
					fmt.Printf("Deleted %d run(s):\n", len(result.Runs))
				} else {
					fmt.Printf("Deleted %d of %d run(s):\n", len(result.Runs)-len(result.Failed), len(result.Runs))
				}
			} else {
				fmt.Printf("Would delete %d run(s):\n", len(result.Runs))
			}
			for _, run := range result.Runs {
				fmt.Printf("%-24s %-20s %-12s %s\n", run.Name, run.ID, run.Project, run.Status)
			}
			if !*yes {
				fmt.Println("Pass --yes to delete these runs.")
			}
			return err
		}
		result, err := a.PruneRunArtifacts(*dryRun)
		if err != nil {
			return err
		}
		if *jsonOut {
			return app.PrintJSON(result)
		}
		if len(result.Artifacts) == 0 {
			if *dryRun {
				fmt.Println("No orphaned run artifacts found.")
			} else {
				fmt.Println("No orphaned run artifacts to remove.")
			}
			return nil
		}
		action := "Removed"
		if *dryRun {
			action = "Would remove"
		}
		fmt.Printf("%s %d orphaned run artifact(s), freeing %d bytes:\n", action, len(result.Artifacts), result.FreedBytes)
		for _, artifact := range result.Artifacts {
			fmt.Println(artifact.Path)
		}
		return nil
	default:
		return fmt.Errorf("unknown agent command %q", strings.Join(args, " "))
	}
}

// runDenialsCommand prints one run's network denials and, when interactive,
// offers to turn a selection into run-only host rules through the same
// verified flow as the GUI's Add host action.
func runDenialsCommand(ctx context.Context, a *app.App, runID string, denials []app.PolicyDenial, interactive bool, input io.Reader) error {
	if len(denials) == 0 {
		fmt.Println("No network denials.")
		return nil
	}
	name := runID
	if run, err := a.Store.LoadRun(runID); err == nil && run.Name != "" {
		name = fmt.Sprintf("%s (%s)", run.Name, runID)
	}
	fmt.Printf("Run %s — %d network denial(s)\n\n", name, len(denials))
	printDenialTable(denials)
	valid := 0
	for _, denial := range denials {
		if denial.Valid {
			valid++
		}
	}
	if valid == 0 {
		fmt.Println("No denial can be turned into a host rule.")
		return nil
	}
	if !interactive {
		return nil
	}
	fmt.Print("Allow which? (e.g. 1,2 · all · Enter to skip): ")
	line, err := bufio.NewReader(input).ReadString('\n')
	if err != nil && line == "" {
		fmt.Println()
		return nil // end of input without a selection skips
	}
	selection, err := app.ResolveDenialSelection(line, denials)
	if err != nil {
		return err
	}
	if len(selection) == 0 {
		fmt.Println("Skipped.")
		return nil
	}
	failed := 0
	for _, pick := range selection {
		target := fmt.Sprintf("%s:%d", pick.Request.Host, pick.Request.Port)
		result, err := a.ApplyDenial(ctx, runID, pick.Request)
		if err != nil {
			failed++
			rollback := ""
			if result.RolledBack {
				rollback = " (rolled back)"
			}
			if result.Outcome != "" {
				fmt.Printf("  %-2d %s %s%s: %v\n", pick.Row, target, result.Outcome, rollback, err)
			} else {
				fmt.Printf("  %-2d %s failed: %v\n", pick.Row, target, err)
			}
			continue
		}
		rollback := ""
		if result.RolledBack {
			rollback = " (rolled back)"
		}
		fmt.Printf("  %-2d %s %s%s\n", pick.Row, target, result.Outcome, rollback)
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d host rule(s) failed", failed, len(selection))
	}
	fmt.Println("run-only: applies to this run; add the host to .agentbox/config.yaml for future runs")
	return nil
}

// printDenialTable renders one row per denial with the columns an allow
// decision needs: destination, calling binary, and why it was refused.
func printDenialTable(denials []app.PolicyDenial) {
	writer := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(writer, " #\tHOST\tPORT\tBINARY\tSTATUS\tREASON")
	for i, denial := range denials {
		status, reason := "ok", denial.Reason
		if !denial.Valid {
			status, reason = "invalid", denial.InvalidReason
		}
		fmt.Fprintf(writer, " %d\t%s\t%d\t%s\t%s\t%s\n", i+1, denial.Host, denial.Port, denial.Binary, status, reason)
	}
	_ = writer.Flush()
}
