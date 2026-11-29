package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/dmartinol/agentbox/internal/app"
)

func gatewayCmd(ctx context.Context, a *app.App, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("gateway list|connect|start|info required")
	}
	switch args[0] {
	case "list":
		b, err := a.GatewayList(ctx)
		if err != nil {
			return err
		}
		fmt.Print(string(b))
		return nil
	case "info":
		f := flags("gateway info")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		name := ""
		if len(f.Args()) > 0 {
			name = f.Args()[0]
		}
		b, err := a.GatewayInfo(ctx, name)
		if err != nil {
			return err
		}
		if *jsonOut {
			_, err = os.Stdout.Write(b)
			return err
		}
		var parsed any
		if json.Unmarshal(b, &parsed) == nil {
			return app.PrintJSON(parsed)
		}
		fmt.Print(string(b))
		return nil
	case "connect":
		f := flags("gateway connect")
		name := f.String("name", "", "registration name")
		dry := f.Bool("dry-run", false, "preview")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		return a.GatewayConnect(ctx, f.Args()[0], *name, *dry)
	case "start":
		f := flags("gateway start")
		dry := f.Bool("dry-run", false, "preview")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		return a.GatewayStart(ctx, *dry)
	default:
		return fmt.Errorf("unknown gateway command")
	}
}
