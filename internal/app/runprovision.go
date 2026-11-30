package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

func (a *App) failProvisioningRun(ctx context.Context, r Run, err error) (Run, error) {
	diagnosis, diagnosed := a.provisioningClockDiagnosis(ctx, err)
	classifiedError := strings.TrimSpace(err.Error())
	returnError := err
	if diagnosed {
		classifiedError = strings.TrimSpace(diagnosis.Detail)
		returnError = fmt.Errorf("%s: %w", diagnosis.Detail, err)
	}
	r.Status = StatusUnreachable
	r.StatusDetail = provisioningUnreachableDetail(fmt.Sprintf("sandbox %s provisioning failed: %s", r.Sandbox, classifiedError))
	_ = a.Store.SaveRun(r)
	return r, returnError
}

// provisionLocked creates the sandbox and materializes the agent files for a
// run record the caller holds the per-run lock for. Holding it for the whole
// phase keeps a concurrent inspect from persisting a stale status over a
// provisioning transition.
func (a *App) provisionLocked(ctx context.Context, r Run, p Profile, opt StartOptions, selection *MCPSelection, skillSelection *SkillsSelection) (Run, error) {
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
	bootPath := filepath.Join(config, "bootstrap.sh")
	if err := os.WriteFile(bootPath, []byte(bootstrapScript), 0700); err != nil {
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
	tarPath := runArtifactPath(a.Store, r.ID, runArtifactConfigTar)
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
	updated, err := a.inspectRunLocked(ctx, r.ID, false)
	if err != nil {
		return r, err
	}
	return updated, nil
}

func (a *App) provisioningClockDiagnosis(ctx context.Context, err error) (Check, bool) {
	if !isProvisioningClockFailure(err) {
		return Check{}, false
	}
	check := a.podmanClockCheck(ctx, time.Now)
	if check.State != CheckStateFail && check.State != CheckStateUnavailable {
		return Check{}, false
	}
	return check, true
}

func withinProvisioningGrace(created, now time.Time) bool {
	if created.IsZero() || created.After(now.Add(provisioningGrace)) {
		return false
	}
	return now.Sub(created) < provisioningGrace
}

func provisioningUnreachableDetail(prefix string) string {
	prefix = strings.TrimSpace(prefix)
	detail := prefix + "; " + provisioningUnreachableRecovery
	if len(detail) <= statusDetailLimit {
		return detail
	}
	suffix := "; " + provisioningUnreachableRecovery
	limit := statusDetailLimit - len(suffix) - len("…")
	for limit > 0 && !utf8.ValidString(prefix[:limit]) {
		limit--
	}
	if limit <= 0 {
		return detail[:statusDetailLimit]
	}
	return prefix[:limit] + "…" + suffix
}

func isProvisioningUnreachableDetail(detail string) bool {
	return strings.HasSuffix(strings.TrimSpace(detail), "; "+provisioningUnreachableRecovery)
}

func isProvisioningClockFailure(err error) bool {
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "session token was issued in the future") ||
		strings.Contains(message, "containerexited")
}

func sandboxCreateArgs(r Run, p Profile, gateway string) []string {
	args := []string{"sandbox", "create", "--name", r.Sandbox, "--from", r.Image, "--provider", p.Provider}
	args = append(args, "--policy", r.Policy, "--detach", "--no-auto-providers", "--approval-mode", "manual", "--label", "agentbox-run="+r.ID, "--gateway", gateway, "--", "/bin/sh", "-c", "while [ ! -f /workspace/ready ]; do sleep 1; done; exec /bin/sh /workspace/state/bootstrap.sh")
	return args
}

func (a *App) VerifyEffectivePolicy(ctx context.Context, r Run, p Profile) error {
	b, err := a.Runner.Output(ctx, "openshell", "policy", "get", r.Sandbox, "--full", "-o", "json", "--gateway", r.Gateway)
	if err != nil {
		return err
	}
	s := strings.ToLower(string(b))
	endpoint, err := deriveProviderEndpoint(p)
	if err != nil {
		return err
	}
	// OpenShell wraps the policy document in an envelope with metadata such as
	// active_version and policy_source. Older releases returned the document
	// at the top level, so accept both shapes.
	var envelope struct {
		Policy *Policy `yaml:"policy"`
	}
	if err := yaml.Unmarshal(b, &envelope); err != nil {
		return fmt.Errorf("effective policy could not be parsed: %w", err)
	}
	var effective Policy
	if envelope.Policy != nil {
		effective = *envelope.Policy
	} else if err := yaml.Unmarshal(b, &effective); err != nil {
		return fmt.Errorf("effective policy could not be parsed: %w", err)
	}
	endpointAllowed := false
	for _, rule := range effective.Network {
		for _, candidate := range rule.Endpoints {
			if strings.EqualFold(candidate.Host, endpoint.host) && candidate.Port == endpoint.port {
				endpointAllowed = true
			}
		}
	}
	if !endpointAllowed {
		return fmt.Errorf("effective policy lacks provider endpoint %q; provider %q is not ready", fmt.Sprintf("%s:%d", endpoint.host, endpoint.port), p.Provider)
	}
	if p.Mode == "gateway" && (strings.Contains(s, "api.openai.com") || strings.Contains(s, "api.anthropic.com")) {
		return fmt.Errorf("effective policy allows direct model-provider egress in gateway mode")
	}
	if r.Approval == "unattended" {
		if !strings.Contains(s, "hard_requirement") {
			return fmt.Errorf("unattended run lacks hard Landlock requirement")
		}
		if !strings.Contains(s, "network_policies") {
			return fmt.Errorf("unattended run lacks verified network policy")
		}
	}
	return nil
}

func (a *App) requireDirectRunAvailable(ctx context.Context, root string) error {
	runs, err := a.Store.ListRuns()
	if err != nil {
		return err
	}
	for _, run := range runs {
		if run.Isolated() || filepath.Clean(run.Source) != root {
			continue
		}
		updated, err := a.inspectRun(ctx, run)
		if err != nil {
			return err
		}
		switch updated.Status {
		case StatusCreating, StatusReady, StatusWorking, StatusWaiting:
			return fmt.Errorf("direct worktree mode already has active run %s (%s); wait for it to finish or enable worktree isolation", updated.ID, updated.Status.Label())
		case StatusUnreachable:
			// Never start a second direct run on a checkout we cannot verify.
			return fmt.Errorf("cannot verify that direct run %s is idle: %s; restore the gateway or enable worktree isolation", updated.ID, updated.StatusDetail)
		}
	}
	return nil
}

func (a *App) resolveStartSource(ctx context.Context, opt StartOptions) (string, string, bool, error) {
	source := strings.TrimSpace(opt.Source)
	projectName := ""
	useWorktree := true
	if opt.Project != "" {
		project, err := a.Store.LoadProject(opt.Project)
		if err != nil {
			return "", "", false, fmt.Errorf("project %q not found; create it from the Projects page or with `agentbox project create`", opt.Project)
		}
		projectName = project.Name
		// A project supplies attribution and the worktree root. An explicit
		// source still wins so a pinned checkout, such as a detached worktree
		// at a pull request head, keeps its commit while the run stays grouped
		// under the project.
		if source == "" {
			source = project.Root
		}
		useWorktree = project.UseWorktree()
	}
	if source == "" {
		source = "."
	}
	sourceRoot, err := a.ProjectRoot(ctx, source)
	if err != nil {
		return "", "", false, err
	}
	if projectName == "" {
		if project, ok, err := a.Store.ProjectRoot(sourceRoot); err != nil {
			return "", "", false, err
		} else if ok {
			projectName = project.Name
			useWorktree = project.UseWorktree()
		}
	}
	return sourceRoot, projectName, useWorktree, nil
}

func (a *App) validateRequiredSourceHead(ctx context.Context, sourceRoot string, requireHead *string) error {
	if requireHead == nil {
		return nil
	}
	body, err := a.Runner.Output(ctx, "git", "-C", sourceRoot, "rev-parse", "HEAD")
	if err != nil {
		return fmt.Errorf("could not read source HEAD at %q for --require-head: %w", sourceRoot, err)
	}
	actual := strings.TrimSpace(string(body))
	requested := *requireHead
	trimmed := strings.TrimSpace(requested)
	if trimmed == "" || !isFullCommitSHA(trimmed) {
		return fmt.Errorf("--require-head requires a full 40-character commit SHA; required HEAD %q, source HEAD %q", requested, actual)
	}
	if !strings.EqualFold(trimmed, actual) {
		return fmt.Errorf("source HEAD %q does not match --require-head %q; dispatch from the checkout at the required commit", actual, requested)
	}
	return nil
}
