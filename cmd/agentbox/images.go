package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/dmartinol/agentbox/internal/app"
)

func imageCmd(ctx context.Context, a *app.App, args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		imageUsage()
		return nil
	}
	switch args[0] {
	case "versions":
		f := flags("image versions")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		v, err := a.ImageVersion(ctx, f.Args()[0])
		if err != nil {
			return err
		}
		if *jsonOut {
			return app.PrintJSON(map[string]string{"agent": f.Args()[0], "proposed": v})
		}
		fmt.Println(v)
		return nil
	case "build":
		f := flags("image build")
		f.Usage = func() { imageBuildUsage(f) }
		version := f.String("version", "", "exact agent version (default: proposed latest)")
		dry := f.Bool("dry-run", false, "preview")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		r, err := a.ImageBuild(ctx, f.Args()[0], *version, *dry)
		if err != nil {
			return err
		}
		return app.PrintJSON(r)
	case "list":
		f := flags("image list")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		b, err := a.ImageList(ctx)
		if err != nil {
			return err
		}
		if *jsonOut {
			_, err = os.Stdout.Write(b)
			return err
		}
		images, err := a.LocalImages(ctx)
		if err != nil {
			return err
		}
		printImageList(images)
		return nil
	case "push":
		f := flags("image push")
		dry := f.Bool("dry-run", false, "preview")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 2); err != nil {
			return err
		}
		return a.ImagePush(ctx, f.Args()[0], f.Args()[1], *dry)
	case "pull":
		f := flags("image pull")
		dry := f.Bool("dry-run", false, "preview")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		return a.ImagePull(ctx, f.Args()[0], *dry)
	case "rm":
		f := flags("image rm")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		return a.ImageRemove(ctx, f.Args()[0])
	case "prune":
		f := flags("image prune")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		removed, err := a.ImagePrune(ctx)
		if err != nil {
			return err
		}
		if len(removed) == 0 {
			fmt.Println("No unused or dangling AgentBox images to remove.")
			return nil
		}
		fmt.Printf("Removed %d AgentBox image(s):\n", len(removed))
		for _, reference := range removed {
			fmt.Println(reference)
		}
		return nil
	case "registry":
		return imageRegistryCmd(ctx, a, args[1:])
	default:
		return fmt.Errorf("unknown image command")
	}
}

func printImageList(images []app.ImageArtifact) {
	if len(images) == 0 {
		fmt.Println("No AgentBox images found.")
		return
	}
	writer := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(writer, "AGENT\tVERSION\tRECIPE\tPLATFORM\tREFERENCE")
	for _, image := range images {
		platform := strings.Trim(strings.Join([]string{image.OS, image.Arch}, "/"), "/")
		if platform == "" {
			platform = "-"
		}
		fmt.Fprintf(writer, "%s\t%s\t%d\t%s\t%s\n", image.Agent, image.Version, image.Recipe, platform, image.Reference)
	}
	_ = writer.Flush()
}

func imageRegistryCmd(ctx context.Context, a *app.App, args []string) error {
	if len(args) == 0 {
		args = []string{"show"}
	}
	switch args[0] {
	case "show":
		f := flags("image registry show")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		registry, err := a.Registry()
		if err != nil {
			return err
		}
		if *jsonOut {
			return app.PrintJSON(registry)
		}
		if registry.Reference == "" {
			fmt.Println("no external registry configured")
			return nil
		}
		fmt.Println(registry.NormalizedReference())
		return nil
	case "set":
		f := flags("image registry set")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		return a.SetRegistry(f.Args()[0])
	case "clear":
		f := flags("image registry clear")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		return a.ClearRegistry()
	case "discover":
		f := flags("image registry discover")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		images, err := a.RegistryDiscover(ctx)
		if err != nil {
			return err
		}
		if *jsonOut {
			return app.PrintJSON(images)
		}
		for _, image := range images {
			arch := strings.Trim(strings.Join([]string{image.OS, image.Arch}, "/"), "/")
			fmt.Printf("%-8s %-16s r%-4d %-16s %s\n", image.Agent, image.Version, image.Recipe, arch, image.Reference)
		}
		return nil
	case "push":
		f := flags("image registry push")
		dry := f.Bool("dry-run", false, "preview")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if err := need(f.Args(), 1); err != nil {
			return err
		}
		registry, err := a.Registry()
		if err != nil {
			return err
		}
		if registry.Reference == "" {
			return fmt.Errorf("no external registry configured")
		}
		artifact, err := a.LocalImage(ctx, f.Args()[0])
		if err != nil {
			return err
		}
		return a.ImagePush(ctx, artifact.Reference, app.RemoteReference(registry.NormalizedReference(), artifact), *dry)
	default:
		return fmt.Errorf("unknown image registry command")
	}
}

func imageUsage() {
	fmt.Println("AgentBox image commands")
	fmt.Println("  image versions [--json] <claude|codex|opencode>")
	fmt.Println("  image build [--version EXACT] [--dry-run] <claude|codex|opencode>")
	fmt.Println("  image list [--json]")
	fmt.Println("  image push [--dry-run] <local-image> <remote-reference>")
	fmt.Println("  image pull [--dry-run] <remote-reference>")
	fmt.Println("  image rm <local-image>")
	fmt.Println("  image prune")
	fmt.Println("  image registry show|set|clear|discover|push")
	fmt.Println()
	fmt.Println("Examples:")
	fmt.Println("  agentbox image versions codex")
	fmt.Println("  agentbox image build --version 0.167.0 codex")
	fmt.Println("  agentbox image build --version 0.167.0 --dry-run codex")
	fmt.Println("  agentbox image list --json")
}

func imageBuildUsage(f *flag.FlagSet) {
	fmt.Fprintln(f.Output(), "Build a revisioned AgentBox image for one agent.")
	fmt.Fprintln(f.Output(), "Usage: agentbox image build [--version EXACT] [--dry-run] <claude|codex|opencode>")
	fmt.Fprintln(f.Output(), "If --version is omitted, the latest official release is proposed and used.")
	fmt.Fprintf(f.Output(), "The base image is pinned to a digest and the build is tagged as localhost/openshell:<agent>-<version>-r%s.\n", app.CurrentImageRecipe())
	fmt.Fprintln(f.Output())
	fmt.Fprintln(f.Output(), "Flags:")
	f.PrintDefaults()
}

func repoCmd(ctx context.Context, a *app.App, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("repo setup required")
	}
	switch args[0] {
	case "setup":
		f := flags("repo setup")
		agent := f.String("agent", "", "comma-separated agents to build for (claude, codex, opencode; default: agents present in local profiles)")
		dry := f.Bool("dry", false, "validate the manifest and preview without building images or writing files")
		jsonOut := f.Bool("json", false, "JSON output")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		result, err := a.RepoSetup(ctx, app.RepoSetupOptions{Agents: splitList(*agent), Dry: *dry})
		if err != nil {
			return err
		}
		if *jsonOut {
			return app.PrintJSON(result)
		}
		printRepoSetup(result)
		return nil
	default:
		return fmt.Errorf("unknown repo command %q", args[0])
	}
}

func printRepoSetup(result app.RepoSetupResult) {
	fmt.Print(result.Summary())
}
