package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// captureAgentScreen renders the agent pane to a readable snapshot. The
// agent.log stream is raw terminal output: a full-screen TUI repaints it with
// cursor addressing and escape sequences, so replaying it as text produces one
// unreadable blob. Capture the rendered pane before the session disappears so
// finished runs still have a readable log. The temporary file protects an older
// snapshot from being truncated when the session is already gone.
const captureAgentScreen = `tmux capture-pane -p -S - -t agent > /workspace/state/agent.screen.tmp 2>/dev/null && mv /workspace/state/agent.screen.tmp /workspace/state/agent.screen || rm -f /workspace/state/agent.screen.tmp`

const provisioningGrace = 2 * time.Minute
const provisioningUnreachableRecovery = "run agentbox doctor, then retry or delete this run"

const bootstrapScript = `#!/bin/sh
set -eu
export LANG=C.UTF-8
export LC_ALL=C.UTF-8
if [ -f /workspace/finished ]; then
  exec sleep infinity
fi
if [ -f /workspace/state/agent-started ]; then
  # A stopped or restarted sandbox keeps /workspace/state, so the agent comes
  # back through the continue-or-fresh entry point instead of replaying the
  # original task prompt.
  tmux new-session -d -s agent /bin/sh /workspace/state/agent-entry.sh
else
  touch /workspace/state/agent-started
  tmux new-session -d -s agent /bin/sh /workspace/state/session.sh initial
fi
# The first tmux client command starts the server, so remain-on-exit can only
# be set after new-session; on a fresh sandbox set-option before it fails with
# "error connecting" and ends the run.
tmux set-option -g remain-on-exit on
tmux pipe-pane -t agent -o 'cat >> /workspace/state/agent.log'
# Finish or resume may remove the session while this loop is running, so poll
# the session before the pane instead of using a command substitution that
# would keep failing forever once it is gone.
while tmux has-session -t agent 2>/dev/null; do
  if [ "$(tmux display-message -p -t agent '#{pane_dead}' 2>/dev/null || echo 1)" = 1 ]; then
    break
  fi
  sleep 1
done
# Keep a rendered snapshot before the session is removed; the raw stream stays
# only as a fallback for records written before snapshots existed.
` + captureAgentScreen + `
tmux kill-session -t agent 2>/dev/null || true
exec sleep infinity
`

type StartOptions struct {
	Profile     string
	Project     string
	Name        string
	Source      string
	Gateway     string
	Image       string
	Model       string
	Approval    string
	Prompt      string
	MCP         string
	Skills      string
	RequireHead *string
	Dry         bool
}

func (a *App) Start(ctx context.Context, opt StartOptions) (Run, error) {
	p, err := a.Store.LoadProfile(opt.Profile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Run{}, fmt.Errorf("profile %q not found; create it from the Profiles page or with `agentbox profile create`", opt.Profile)
		}
		return Run{}, err
	}
	override := strings.TrimSpace(opt.Image)
	forceProfileImage := false
	if override == "profile" {
		override, forceProfileImage = "", true
	}
	if override != "" {
		p.Image = override
	}
	if opt.Model != "" {
		p.Model = opt.Model
	}
	if opt.Approval != "" {
		p.Approval = opt.Approval
	}
	if err := p.Validate(); err != nil {
		return Run{}, fmt.Errorf("profile %q is invalid: %w", p.Name, err)
	}
	sourceRoot, projectName, useWorktree, err := a.resolveStartSource(ctx, opt)
	if err != nil {
		return Run{}, err
	}
	if err := a.validateRequiredSourceHead(ctx, sourceRoot, opt.RequireHead); err != nil {
		return Run{}, err
	}
	if opt.Gateway == "" {
		return Run{}, fmt.Errorf("explicit gateway name required")
	}
	gw, err := a.GatewayInfo(ctx, opt.Gateway)
	if err != nil {
		return Run{}, err
	}
	if !strings.Contains(strings.ToLower(string(gw)), "podman") {
		return Run{}, fmt.Errorf("selected gateway does not report the Podman driver")
	}
	if definition, ok := BuiltinProviderByName(p.Provider); ok {
		status := a.ensureBuiltinProvider(ctx, definition, opt.Gateway)
		if !status.Registered {
			if !status.CredentialPresent {
				return Run{}, fmt.Errorf("provider %q is built in but %s is not set in the environment where AgentBox and the OpenShell gateway run", p.Provider, definition.Credential)
			}
			detail := status.Error
			if detail == "" {
				detail = "not registered with OpenShell"
			}
			return Run{}, fmt.Errorf("provider %q is built in but could not be registered: %s", p.Provider, detail)
		}
	}
	if _, err := a.Runner.Output(ctx, "openshell", "provider", "get", p.Provider, "--gateway", opt.Gateway); err != nil {
		return Run{}, fmt.Errorf("provider %q unavailable: %w", p.Provider, err)
	}
	providerKind, err := a.providerKind(ctx, p.Provider, opt.Gateway)
	if err != nil {
		return Run{}, err
	}
	expectedMode, err := ProviderKindMode(providerKind)
	if err != nil {
		return Run{}, fmt.Errorf("provider %q has unsupported kind %q; supported kinds are anthropic, gateway-bearer, gateway-header, and openai", p.Provider, providerKind)
	}
	if p.Mode != expectedMode {
		return Run{}, fmt.Errorf("profile %q declares mode %q but provider %q has kind %q; set profile mode to %q", p.Name, p.Mode, p.Provider, providerKind, expectedMode)
	}
	if _, err := deriveProviderEndpoint(p); err != nil {
		return Run{}, err
	}
	legacyNetwork, legacyPath, err := a.legacyPolicyNetwork(p)
	if err != nil {
		return Run{}, err
	}
	var selection *MCPSelection
	if opt.MCP != "" {
		resolved, err := a.ResolveMCPSelection(opt.MCP, p.Agent)
		if err != nil {
			return Run{}, err
		}
		selection = &resolved
	}
	var skillSelection *SkillsSelection
	if opt.Skills != "" {
		resolved, err := a.ResolveSkillsSelection(opt.Skills, p.Agent)
		if err != nil {
			return Run{}, err
		}
		skillSelection = &resolved
	}
	if err := a.validateRunName(projectName, opt.Name); err != nil {
		return Run{}, err
	}
	if !useWorktree {
		if err := a.requireDirectRunAvailable(ctx, sourceRoot); err != nil {
			return Run{}, err
		}
	}

	runImage := RunImage{Image: p.Image, BaseImage: p.Image, Source: ImageSourceProfile}
	switch {
	case override != "":
		runImage = RunImage{Image: override, Source: ImageSourceOverride}
	case !forceProfileImage:
		runImage = a.ResolveRunImage(ctx, p, sourceRoot)
	}
	policy, provenance, err := deriveRunPolicy(p, opt.Gateway, legacyNetwork, legacyPath, runImage)
	if err != nil {
		return Run{}, err
	}
	if _, err := a.Runner.Output(ctx, "podman", "image", "inspect", runImage.Image); err != nil {
		return Run{}, fmt.Errorf("image unavailable locally: %w", err)
	}
	id, err := NewID()
	if err != nil {
		return Run{}, err
	}
	runName := strings.TrimSpace(opt.Name)
	if runName == "" {
		runName = id
	}
	preview := Run{ID: id, Name: runName, Source: sourceRoot, Project: projectName, ProfileName: p.Name, Gateway: opt.Gateway, Agent: p.Agent, Image: runImage.Image, BaseImage: runImage.BaseImage, ImageSource: string(runImage.Source), ImageRepo: runImage.Repo, ManifestDigest: runImage.ManifestDigest, ImageWarnings: runImage.Warnings, PolicyProvenance: provenance, Mode: p.Mode, Model: p.Model, Approval: p.Approval, Policy: p.Policy, Status: StatusCreating, StatusDetail: "dry run preview", WorktreeIsolated: useWorktree, SyncState: SyncStateUnknown}
	if runImage.Source == ImageSourceRepo {
		preview.PolicyFragment = runImage.FragmentPath
		preview.PolicyFragmentDigest = runImage.FragmentDigest
	}
	if selection != nil {
		preview.MCP = selection.Entry.Name
		preview.MCPWarnings = selection.Warnings()
	}
	if skillSelection != nil {
		preview.Skills = skillSelection.Entry.Name
		preview.SkillsWarnings = skillSelection.Warnings()
	}
	if opt.Dry {
		return preview, nil
	}
	var r Run
	if useWorktree {
		worktree, branch, err := a.WorktreeLocation(projectName, runName, id)
		if err != nil {
			return Run{}, err
		}
		r, err = a.CreateWorktreeAt(ctx, sourceRoot, id, worktree, branch)
		if err != nil {
			return Run{}, err
		}
	} else {
		r, err = a.CreateDirectRun(ctx, sourceRoot, id)
		if err != nil {
			return Run{}, err
		}
	}
	r.Name = runName
	r.Project = projectName
	r.ProfileName = p.Name
	r.WorktreeIsolated = useWorktree
	r.Created = time.Now().UTC()
	r.Gateway = opt.Gateway
	r.Agent = p.Agent
	r.Image = runImage.Image
	r.BaseImage = runImage.BaseImage
	r.ImageSource = string(runImage.Source)
	r.ImageRepo = runImage.Repo
	r.ManifestDigest = runImage.ManifestDigest
	r.ImageWarnings = runImage.Warnings
	r.PolicyProvenance = provenance
	if runImage.Source == ImageSourceRepo {
		r.PolicyFragment = runImage.FragmentPath
		r.PolicyFragmentDigest = runImage.FragmentDigest
	}
	r.Mode = p.Mode
	r.Model = p.Model
	r.Approval = p.Approval
	r.Policy = filepath.Join(a.Store.PolicyDir(), id+".yaml")
	if selection != nil {
		r.MCP = selection.Entry.Name
		r.MCPWarnings = selection.Warnings()
	}
	if skillSelection != nil {
		r.Skills = skillSelection.Entry.Name
		r.SkillsWarnings = skillSelection.Warnings()
	}
	if err := atomicWrite(r.Policy, policy); err != nil {
		return r, err
	}
	if err := a.Store.SaveRun(r); err != nil {
		return r, err
	}
	failRun := func(err error) (Run, error) {
		r.Status = StatusFailed
		r.StatusDetail = truncateDetail(err.Error())
		_ = a.Store.SaveRun(r)
		return r, err
	}
	bundle, err := a.MakeBundle(ctx, r)
	if err != nil {
		return failRun(err)
	}
	config, err := a.PrepareAgent(ctx, r, p, opt.Prompt, selection, skillSelection)
	if err != nil {
		return failRun(err)
	}
	bootstrap := []byte(bootstrapScript)
	bootPath := filepath.Join(config, "bootstrap.sh")
	if err := os.WriteFile(bootPath, bootstrap, 0700); err != nil {
		return failRun(err)
	}
	args := sandboxCreateArgs(r, p, opt.Gateway)
	if _, err := a.Runner.Output(ctx, "openshell", args...); err != nil {
		return a.failProvisioningRun(ctx, r, err)
	}
	r.Status = StatusCreating
	r.StatusDetail = "sandbox created; starting agent"
	r.Synced = false
	if err := a.Store.SaveRun(r); err != nil {
		return r, err
	}
	if err := a.upload(ctx, r, bundle, "/workspace/source.bundle"); err != nil {
		return failRun(err)
	}
	tarPath := runArtifactPath(a.Store, id, runArtifactConfigTar)
	if _, err := a.Runner.Output(ctx, "tar", "-C", config, "-cf", tarPath, "."); err != nil {
		return failRun(err)
	}
	if err := a.upload(ctx, r, tarPath, "/workspace/config.tar"); err != nil {
		return failRun(err)
	}
	prep := "set -eu; mkdir -p /workspace/state; tar -xf /workspace/config.tar -C /workspace/state; git clone /workspace/source.bundle /workspace/project; git -C /workspace/project checkout " + shellQuote(r.Branch)
	if _, err := a.sandboxExec(ctx, r, "/bin/sh", "-c", prep); err != nil {
		return failRun(err)
	}
	if err := a.VerifyEffectivePolicy(ctx, r, p); err != nil {
		r.Status = StatusFailed
		r.StatusDetail = "policy check failed: " + err.Error()
		_ = a.Store.SaveRun(r)
		return r, err
	}
	if _, err := a.sandboxExec(ctx, r, "/bin/sh", "-c", "touch /workspace/ready"); err != nil {
		return failRun(err)
	}
	r.Status = StatusReady
	updated, err := a.inspectRun(ctx, r)
	if err != nil {
		return r, err
	}
	return updated, nil
}
