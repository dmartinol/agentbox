package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/dmartinol/agentbox/internal/app"
	"github.com/dmartinol/agentbox/internal/skills"
)

func skillCmd(ctx context.Context, a *app.App, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("skill list|show|create|delete|available required")
	}
	switch args[0] {
	case "list":
		f := flags("skill list")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		entries, err := a.Store.ListSkills()
		if err != nil {
			return err
		}
		if *jsonOut {
			return app.PrintJSON(entries)
		}
		for _, entry := range entries {
			fmt.Printf("%-20s %-10s skills=%s plugins=%s\n", entry.Name, entry.Agent, strings.Join(entry.Skills, ","), strings.Join(entry.Plugins, ","))
		}
		return nil
	case "show":
		f := flags("skill show")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		entry, err := a.Store.LoadSkills(f.Args()[0])
		if err != nil {
			return err
		}
		if *jsonOut {
			return app.PrintJSON(entry)
		}
		fmt.Printf("%s %s skills=%s plugins=%s\n", entry.Name, entry.Agent, strings.Join(entry.Skills, ","), strings.Join(entry.Plugins, ","))
		return nil
	case "create":
		f := flags("skill create")
		agent := f.String("agent", "", "agent the entry selects skills for (claude, codex, opencode)")
		skills := f.String("skills", "", "comma-separated standalone skill names")
		plugins := f.String("plugins", "", "comma-separated plugin@marketplace bundles")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		entry := app.Skills{Version: 1, Name: f.Args()[0], Agent: strings.TrimSpace(*agent), Skills: splitList(*skills), Plugins: splitList(*plugins)}
		if err := a.Store.SaveSkills(entry); err != nil {
			return err
		}
		fmt.Printf("%s %s skills=%s plugins=%s\n", entry.Name, entry.Agent, strings.Join(entry.Skills, ","), strings.Join(entry.Plugins, ","))
		return nil
	case "delete":
		f := flags("skill delete")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		return a.Store.DeleteSkills(f.Args()[0])
	case "available":
		f := flags("skill available")
		agent := f.String("agent", "", "agent to list available skills for (claude, codex, opencode)")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*agent) == "" {
			return fmt.Errorf("--agent is required")
		}
		available, err := a.DiscoverSkills(strings.TrimSpace(*agent))
		if err != nil {
			return err
		}
		if *jsonOut {
			return app.PrintJSON(available)
		}
		for _, skill := range available.Skills {
			if skill.Description == "" {
				fmt.Println(skill.Name)
				continue
			}
			fmt.Printf("%s\t%s\n", skill.Name, skill.Description)
		}
		for _, plugin := range available.Plugins {
			fmt.Printf("%s\t%d bundled skills\n", plugin.ID, plugin.Skills)
		}
		return nil
	}
	return fmt.Errorf("unknown skill command %q", args[0])
}

func splitList(value string) []string {
	var out []string
	for _, part := range strings.Split(value, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func skillsCmd(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("skills install|update|remove|list|show|roles required")
	}
	switch args[0] {
	case "install":
		f := flags("skills install")
		agent := f.String("agent", "", "comma-separated harnesses to install for (claude, codex, opencode; default: detected harnesses)")
		target := f.String("target", "", "deprecated alias for --agent: agents, codex, claude, opencode, or all")
		all := f.Bool("all", false, "install for every harness regardless of detection")
		local := f.Bool("local", false, "install into ./.agents/skills for the current project")
		dir := f.String("dir", "", "write plain copies under this directory (no links or manifest)")
		force := f.Bool("force", false, "replace modified copies and foreign destinations, backing up first")
		dry := f.Bool("dry-run", false, "report the planned changes without touching the filesystem")
		skipRoles := f.Bool("skip-roles", false, "install only the usage skills, not the harness agent roles")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if *target != "" {
			fmt.Fprintln(os.Stderr, "warning: --target is deprecated; use --agent")
		}
		results, err := skills.Install(skills.Options{
			Agents: splitList(*agent), Target: strings.TrimSpace(*target), All: *all,
			Local: *local, Dir: *dir, Force: *force, DryRun: *dry, Version: binaryVersion(),
			SkipRoles: *skipRoles,
		})
		return printSkillsOutput(results, err, *jsonOut)
	case "update":
		f := flags("skills update")
		agent := f.String("agent", "", "comma-separated harnesses to relink for (claude, codex, opencode; default: detected harnesses)")
		all := f.Bool("all", false, "relink for every harness regardless of detection")
		local := f.Bool("local", false, "update the project-scoped ./.agents/skills root")
		force := f.Bool("force", false, "replace modified copies, backing up first")
		dry := f.Bool("dry-run", false, "report the planned changes without touching the filesystem")
		skipRoles := f.Bool("skip-roles", false, "update only the usage skills, not the harness agent roles")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		results, err := skills.Update(skills.Options{
			Agents: splitList(*agent), All: *all, Local: *local,
			Force: *force, DryRun: *dry, Version: binaryVersion(), SkipRoles: *skipRoles,
		})
		return printSkillsOutput(results, err, *jsonOut)
	case "remove":
		f := flags("skills remove")
		agent := f.String("agent", "", "remove only the links of these harnesses (claude, codex, opencode); default removes everything recorded")
		all := f.Bool("all", false, "remove every recorded copy and link")
		local := f.Bool("local", false, "remove from the project-scoped ./.agents/skills root")
		force := f.Bool("force", false, "remove modified copies, backing up first")
		dry := f.Bool("dry-run", false, "report the planned removals without touching the filesystem")
		skipRoles := f.Bool("skip-roles", false, "remove only the usage skills, not the harness agent roles")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		results, err := skills.Remove(skills.Options{
			Agents: splitList(*agent), All: *all, Local: *local,
			Force: *force, DryRun: *dry, Version: binaryVersion(), SkipRoles: *skipRoles,
		})
		return printSkillsOutput(results, err, *jsonOut)
	case "list":
		f := flags("skills list")
		local := f.Bool("local", false, "read the project-scoped ./.agents/skills root")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		options := skills.ListOptions{Version: binaryVersion(), Local: *local}
		statuses, err := skills.List(options)
		if err != nil {
			return err
		}
		roles, err := skills.ListRoles(options)
		if err != nil {
			return err
		}
		statuses = append(statuses, roles...)
		if *jsonOut {
			return app.PrintJSON(statuses)
		}
		versionWidth := skillStatusVersionWidth(statuses)
		for _, status := range statuses {
			kind := ""
			if status.Kind == "role" {
				kind = " (role)"
			}
			fmt.Printf("%s %s%s\n", status.Name, status.Version, kind)
			if len(status.Installations) == 0 {
				fmt.Println("  home directory unavailable; no installed copies checked")
				continue
			}
			for _, installation := range status.Installations {
				version := installation.Version
				if version == "" {
					version = "-"
				}
				fmt.Println(formatSkillStatusRow(installation.Target, installation.State, version, installation.Path, versionWidth))
			}
			for _, file := range status.Files {
				fmt.Println(formatSkillStatusRow("file:"+file.Name, file.State, "-", file.Path, versionWidth))
			}
		}
		return nil
	case "show":
		f := flags("skills show")
		jsonOut := f.Bool("json", false, "JSON output")
		roleOut := f.Bool("role", false, "show the canonical role definition instead of a skill")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		// A skill and the orchestrator controller role share the name
		// agentbox-orchestrator. The skill keeps that name by default; --role
		// selects the role definition explicitly.
		if *roleOut || (!skills.ValidName(f.Args()[0]) && skills.ValidRoleName(f.Args()[0])) {
			role, err := skills.RoleByName(f.Args()[0])
			if err != nil {
				return err
			}
			raw, err := skills.RoleYAML(f.Args()[0])
			if err != nil {
				return err
			}
			if *jsonOut {
				return app.PrintJSON(struct {
					Name        string `json:"name"`
					Kind        string `json:"kind"`
					Description string `json:"description"`
					Content     string `json:"content"`
				}{Name: role.Name, Kind: "role", Description: role.Description, Content: string(raw)})
			}
			_, err = os.Stdout.Write(raw)
			return err
		}
		content, err := skills.Embedded(f.Args()[0], binaryVersion())
		if err != nil {
			return err
		}
		if *jsonOut {
			fm, err := skills.ParseFrontMatter(content)
			if err != nil {
				return err
			}
			return app.PrintJSON(struct {
				Name        string `json:"name"`
				Version     string `json:"version"`
				Description string `json:"description"`
				Content     string `json:"content"`
			}{Name: fm.Name, Version: fm.Version, Description: fm.Description, Content: string(content)})
		}
		_, err = os.Stdout.Write(content)
		return err
	case "roles":
		if len(args) < 2 || args[1] != "render" {
			return fmt.Errorf("skills roles render <role> --harness claude|codex|opencode required")
		}
		f := flags("skills roles render")
		harness := f.String("harness", "", "harness format to render (claude, codex, or opencode)")
		model := f.String("model", "", "model override for this rendering only")
		effort := f.String("effort", "", "reasoning-effort override for this rendering only")
		rest := append([]string(nil), args[2:]...)
		// Accept the documented <role> before the flags; the flag package
		// stops at the first positional argument, so move it after them.
		if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			rest = append(rest[1:], rest[0])
		}
		if err := f.Parse(rest); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		if strings.TrimSpace(*harness) == "" {
			return fmt.Errorf("--harness is required")
		}
		role, err := skills.RoleByName(f.Args()[0])
		if err != nil {
			return err
		}
		content, err := skills.RenderRole(role, strings.TrimSpace(*harness), strings.TrimSpace(*model), strings.TrimSpace(*effort), binaryVersion())
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(content)
		return err
	}
	return fmt.Errorf("unknown skills command %q", args[0])
}

// formatSkillStatusRow keeps installation and template rows aligned. The
// target column fits the longest template label, "file:review-task.md".
func formatSkillStatusRow(target, state, version, path string, versionWidth int) string {
	return fmt.Sprintf("  %-19s %-12s %-*s %s", target, state, versionWidth, version, path)
}

func skillStatusVersionWidth(statuses []skills.Status) int {
	width := 8
	for _, status := range statuses {
		for _, installation := range status.Installations {
			version := installation.Version
			if version == "" {
				version = "-"
			}
			if len(version) > width {
				width = len(version)
			}
		}
		for range status.Files {
			if len("-") > width {
				width = len("-")
			}
		}
	}
	return width
}

// printSkillsOutput renders lifecycle results as text or JSON and returns the
// collected error after the report, so a refusal still shows every action.
func printSkillsOutput(results []skills.Result, err error, jsonOut bool) error {
	if jsonOut {
		if printErr := app.PrintJSON(results); printErr != nil {
			return printErr
		}
		return err
	}
	writer := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	for _, result := range results {
		detail := ""
		if result.Detail != "" {
			detail = " (" + result.Detail + ")"
		}
		label := result.Skill
		if result.File != "" && result.File != "SKILL.md" {
			label += "/" + result.File
		}
		if _, err := fmt.Fprintf(writer, "%s\t%s\t%s%s\n", result.Action, label, result.Path, detail); err != nil {
			return err
		}
	}
	return errors.Join(err, writer.Flush())
}
