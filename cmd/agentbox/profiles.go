package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/dmartinol/agentbox/internal/app"
)

func profileCmd(ctx context.Context, a *app.App, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("profile create|edit|show|list required")
	}
	switch args[0] {
	case "create":
		f := flags("profile create")
		agent := f.String("agent", "", "claude, codex, opencode")
		image := f.String("image", "", "local image reference")
		mode := f.String("mode", "standard", "standard or gateway")
		model := f.String("model", "", "exact default model")
		provider := f.String("provider", "", "OpenShell provider name")
		policy := f.String("policy", "", "deprecated legacy policy path; only network rules are added to derived runs")
		approval := f.String("approval", app.DefaultApproval, "prompted or unattended; unattended — no permission prompts")
		baseURL := f.String("base-url", "", "gateway model API base URL")
		apiKeyEnv := f.String("api-key-env", "", "environment variable holding the gateway API key")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		name := f.Args()[0]
		if *policy == "" {
			if err := a.Store.Ensure(); err != nil {
				return err
			}
			*policy = filepath.Join(a.Store.PolicyDir(), name+".yaml")
			if _, err := os.Stat(*policy); os.IsNotExist(err) {
				if err := os.WriteFile(*policy, app.DefaultPolicy(), 0600); err != nil {
					return err
				}
			}
		}
		if _, err := os.Stat(*policy); err != nil {
			return fmt.Errorf("policy file does not exist: %s", *policy)
		}
		p := app.Profile{Version: 1, Name: name, Agent: *agent, Image: *image, Mode: *mode, Model: *model, Provider: *provider, Policy: *policy, Approval: *approval, BaseURL: *baseURL, APIKeyEnv: *apiKeyEnv}
		if err := a.Store.SaveProfile(p); err != nil {
			return err
		}
		fmt.Println(a.Store.ProfilePath(name))
		return nil
	case "edit":
		f := flags("profile edit")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		name := f.Args()[0]
		return a.Store.EditProfile(ctx, name)
	case "list":
		f := flags("profile list")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		p, err := a.Store.ListProfiles()
		if err != nil {
			return err
		}
		if *jsonOut {
			return app.PrintJSON(p)
		}
		for _, v := range p {
			fmt.Printf("%-20s %-10s %-9s %s\n", v.Name, v.Agent, v.Mode, v.Model)
		}
		return nil
	case "show":
		f := flags("profile show")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		p, err := a.Store.LoadProfile(f.Args()[0])
		if err != nil {
			return err
		}
		if *jsonOut {
			return app.PrintJSON(p)
		}
		fmt.Printf("%+v\n", p)
		return nil
	default:
		return fmt.Errorf("unknown profile command")
	}
}
