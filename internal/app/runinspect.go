package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

func (a *App) ListAndReconcile(ctx context.Context) ([]Run, error) {
	runs, err := a.Store.ListRuns()
	if err != nil {
		return nil, err
	}
	for i := range runs {
		updated, err := a.inspectRun(ctx, runs[i])
		if err != nil {
			return nil, err
		}
		needsSync := updated.Status == StatusCompleted && !updated.Synced
		if updated.Status == StatusReady && updated.Exited && updated.SyncState == SyncStateNeedsSync {
			needsSync = true
		}
		if needsSync {
			// Reconcile retries an observed exit on every read. A failed sync
			// stays visible through the derived sync state instead of being
			// swallowed or reported as up to date.
			if syncErr := a.Sync(ctx, updated.ID); syncErr == nil {
				if reloaded, loadErr := a.Store.LoadRun(updated.ID); loadErr == nil {
					updated = reloaded
					updated.SyncState = a.deriveSyncState(ctx, updated, false)
				}
			}
		}
		runs[i] = updated
	}
	return runs, nil
}

// inspectRun derives the authoritative status for one run. Failed runs keep
// their terminal failure until the record is deleted; every other run is
// probed so the cache never outlives the sandbox.
func (a *App) inspectRun(ctx context.Context, r Run) (Run, error) {
	return a.inspectRunWithSync(ctx, r, false)
}

func (a *App) inspectRunWithSync(ctx context.Context, r Run, freshSyncProbe bool) (Run, error) {
	if r.Status == StatusFailed {
		r.SyncState = SyncStateUnknown
		return r, nil
	}
	evidence := runEvidence{Agent: r.Agent}
	probed := false
	b, err := a.Runner.Output(ctx, "openshell", a.sandboxArgs(r, "sandbox", "get", r.Sandbox, "-o", "json")...)
	if err != nil {
		if sandboxNotFound(err) {
			// A prepared record has no sandbox yet; keep Creating instead of
			// reporting the missing sandbox, which is the expected state.
			if r.Status == StatusCreating && withinProvisioningGrace(r.Created, time.Now()) {
				r.SyncState = SyncStateUnknown
				return r, nil
			}
			if r.Status == StatusUnreachable && isProvisioningUnreachableDetail(r.StatusDetail) {
				r.SyncState = SyncStateUnknown
				return r, a.Store.SaveRun(r)
			}
			r.Status = StatusUnreachable
			r.StatusDetail = provisioningUnreachableDetail(fmt.Sprintf("sandbox %s not found after 2m; provisioning may have failed", r.Sandbox))
			r.SyncState = SyncStateUnknown
			if err := a.Store.SaveRun(r); err != nil {
				return Run{}, err
			}
			return r, nil
		}
		evidence.InspectErr = err.Error()
	} else {
		var status struct {
			Phase string `json:"phase"`
		}
		if unmarshalErr := json.Unmarshal(b, &status); unmarshalErr != nil {
			evidence.Unreadable = true
		} else {
			evidence.Phase = strings.ToLower(status.Phase)
			switch evidence.Phase {
			case "stopped", "exited", "error":
				// A stopped sandbox cannot run the probe; probing it would
				// turn a deliberate stop into Unreachable.
				evidence.Agent = r.Agent
			default:
				probeOut, probeErr := a.sandboxExec(ctx, r, "/bin/sh", "-c", statusProbeScript)
				if probeErr != nil {
					evidence.InspectErr = probeErr.Error()
				} else if parsed, parseErr := parseRunProbe(probeOut); parseErr != nil {
					evidence.InspectErr = parseErr.Error()
				} else {
					evidence = parsed
					evidence.Phase = strings.ToLower(status.Phase)
					evidence.Agent = r.Agent
					probed = true
				}
			}
		}
	}
	previousStatus, previousDetail := r.Status, r.StatusDetail
	status, detail := classifyRunStatus(evidence, time.Now())
	if r.Asleep && status == StatusStopped && (r.Status == StatusStopped || r.Status == StatusCompleted) {
		// AgentBox stopped this sandbox itself, and a stopped sandbox reports
		// nothing else. The record is authoritative: Finish closes a sleeping
		// run without restarting the sandbox, so the phase alone cannot tell
		// Stopped from Completed.
		status, detail = r.Status, r.StatusDetail
	}
	if status == StatusCompleted && previousStatus == StatusCompleted && previousDetail == "finished by user" {
		// A user finish keeps its reason even though the sandbox probe can
		// only see the exit marker. Otherwise the next refresh rewrites the
		// record as if the agent had exited on its own.
		detail = previousDetail
	}
	if probed {
		// The exit marker is part of the probe evidence, so only a successful
		// probe may replace the cached value. A running sandbox also proves the
		// run is awake, even when it was started outside AgentBox.
		r.Exited = evidence.ExitCode != nil
		r.ExitCode = evidence.ExitCode
		r.Asleep = false
	}
	r.Status, r.StatusDetail = status, detail
	r.SyncState = a.deriveSyncState(ctx, r, freshSyncProbe)
	return r, a.Store.SaveRun(r)
}

// GetRun returns one run with its status and sync state recomputed by a fresh
// sandbox inspect. Explicit detail reads bypass the bounded overview cache.
func (a *App) GetRun(ctx context.Context, id string) (Run, error) {
	r, err := a.Store.LoadRun(id)
	if err != nil {
		return Run{}, err
	}
	return a.inspectRunWithSync(ctx, r, true)
}

// GetRunWithSyncState returns one stored run with its derived sync state. It
// deliberately skips the status inspect so callers that just changed lifecycle
// state, such as Sleep, can report that state without overwriting it.
func (a *App) GetRunWithSyncState(ctx context.Context, id string) (Run, error) {
	r, err := a.Store.LoadRun(id)
	if err != nil {
		return Run{}, err
	}
	r.SyncState = a.deriveSyncState(ctx, r, true)
	return r, nil
}
