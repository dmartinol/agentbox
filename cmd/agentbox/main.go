package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime/debug"

	"github.com/dmartinol/agentbox/internal/app"
	"github.com/dmartinol/agentbox/internal/gui"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	a, err := app.New()
	if err != nil {
		fail(err)
	}
	a.Version = binaryVersion()
	if err := dispatch(context.Background(), a, os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fail(err)
	}
}

func fail(err error) { fmt.Fprintln(os.Stderr, "error:", err); os.Exit(1) }

func flags(name string) *flag.FlagSet {
	f := flag.NewFlagSet(name, flag.ContinueOnError)
	f.SetOutput(os.Stderr)
	return f
}

func dispatch(ctx context.Context, a *app.App, args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		usage()
		return nil
	}
	if args[0] == "version" || args[0] == "--version" || args[0] == "-version" {
		fmt.Println(versionString())
		return nil
	}
	switch args[0] {
	case "doctor":
		f := flags("doctor")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		checks := a.Doctor(ctx)
		if *jsonOut {
			return app.PrintJSON(checks)
		}
		for _, c := range checks {
			fmt.Printf("%-11s %-18s %s\n", checkStateLabel(c.State), c.Name, c.Detail)
		}
		return nil
	case "settings":
		return settingsCmd(ctx, a, args[1:])
	case "project":
		return projectCmd(ctx, a, args[1:])
	case "profile":
		return profileCmd(ctx, a, args[1:])
	case "image":
		return imageCmd(ctx, a, args[1:])
	case "repo":
		return repoCmd(ctx, a, args[1:])
	case "gateway":
		return gatewayCmd(ctx, a, args[1:])
	case "provider":
		return providerCmd(ctx, a, args[1:])
	case "policy":
		return policyCmd(ctx, a, args[1:])
	case "mcp":
		return mcpCmd(ctx, a, args[1:])
	case "skill":
		return skillCmd(ctx, a, args[1:])
	case "skills":
		return skillsCmd(args[1:])
	case "orchestrator":
		return orchestratorCmd(a, args[1:])
	case "agent":
		return agentCmd(ctx, a, args[1:])
	case "gui":
		return guiCmd(ctx, a, args[1:])
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func checkStateLabel(state app.CheckState) string {
	switch state {
	case app.CheckStateOK:
		return "OK"
	case app.CheckStateUnavailable:
		return "UNAVAILABLE"
	default:
		return "FAIL"
	}
}

func guiCmd(ctx context.Context, a *app.App, args []string) error {
	f := flags("gui")
	address := f.String("address", "127.0.0.1:8080", "GUI listen address")
	if err := f.Parse(args); err != nil {
		return err
	}
	return gui.Run(ctx, a, *address)
}

func usage() {
	fmt.Println("AgentBox — OpenShell agent runner")
	fmt.Println("  version")
	fmt.Println("  doctor [--json]")
	fmt.Println("  settings show|set")
	fmt.Println("  project create|edit|show|list")
	fmt.Println("  profile create|edit|show|list")
	fmt.Println("  image versions|build|list|push|pull|rm|prune|registry")
	fmt.Println("  repo setup [--agent codex,claude] [--dry]")
	fmt.Println("  gateway list|connect|start|info")
	fmt.Println("  provider setup|list")
	fmt.Println("  policy show|edit")
	fmt.Println("  mcp list|show|create|delete|servers")
	fmt.Println("  skill list|show|create|delete|available")
	fmt.Println("  skills install|update|remove|list|show|roles")
	fmt.Println("  orchestrator config path|show|validate · gate pr-body|pr-merge")
	fmt.Println("  agent start|list|show|attach|logs|denials|sleep|resume|finish|stop|sync|diff|delete|prune")
	fmt.Println("  gui [--address host:port]")
}

func versionString() string {
	v := binaryVersion()
	if commit != "" && commit != "none" {
		return fmt.Sprintf("%s (commit %s, built %s)", v, commit, date)
	}
	return v
}

func binaryVersion() string {
	v := version
	if v == "dev" {
		if info, ok := debug.ReadBuildInfo(); ok {
			if info.Main.Version != "" && info.Main.Version != "(devel)" {
				v = info.Main.Version
			}
		}
	}
	return v
}

func need(pos []string, n int) error {
	if len(pos) < n {
		return fmt.Errorf("expected %d positional argument(s)", n)
	}
	return nil
}

// stdinIsInteractive reports whether the command may prompt on stdin. Piped
// and redirected invocations must never block on a prompt. Character-device
// check plus an explicit /dev/null exclusion: go test and daemons run with
// /dev/null on stdin, which Stat alone reports as a terminal-like device.
func stdinIsInteractive() bool {
	info, err := os.Stdin.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	if null, nullErr := os.Stat(os.DevNull); nullErr == nil && os.SameFile(info, null) {
		return false
	}
	return true
}
