package main

import (
	"context"
	"fmt"

	"github.com/dmartinol/agentbox/internal/app"
)

func policyCmd(ctx context.Context, a *app.App, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("policy show|edit required")
	}
	switch args[0] {
	case "show":
		f := flags("policy show")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		m, err := a.PolicyShow(ctx, f.Args()[0])
		if err != nil {
			return err
		}
		if *jsonOut {
			return app.PrintJSON(m)
		}
		for _, key := range []string{"base", "effective", "global"} {
			fmt.Printf("%s:\n%s\n", key, m[key])
		}
		return nil
	case "edit":
		f := flags("policy edit")
		host := f.String("allow-host", "", "add an exact host rule for one binary")
		port := f.Int("port", 443, "port for --allow-host")
		binary := f.String("binary", "", "exact binary path that made the denied request")
		dry := f.Bool("dry-run", false, "preview")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		result, err := a.PolicyEdit(ctx, f.Args()[0], *host, *port, *binary, *dry)
		if result.Diff != "" {
			fmt.Print(result.Diff)
		}
		switch result.Outcome {
		case app.PolicyEditNetworkPreview:
			fmt.Println("network change: apply live on save")
		case app.PolicyEditStaticPreview:
			fmt.Println("static change: pending for a future sandbox")
		}
		return err
	default:
		return fmt.Errorf("unknown policy command")
	}
}
