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
		updated, probed, err := a.inspectRunForRead(ctx, runs[i].ID, false)
		if err != nil {
			return nil, err
		}
		needsSync := updated.Status == StatusCompleted && !updated.Synced
		if updated.Status == StatusReady && updated.Exited && updated.SyncState == SyncStateNeedsSync {
			needsSync = true
		}
		// A busy run already owns its reconcile; waiting for its lock here
		// would stall the whole overview.
		if needsSync && probed {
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
	return withRunLockValue(ctx, a, r.ID, func() (Run, error) {
		return a.inspectRunLocked(ctx, r.ID, freshSyncProbe)
	})
}

// inspectRunForRead probes one run for a list or detail read. It never waits
// for a concurrent sync, provision, or lifecycle operation: when another
// operation owns the run, the persisted record and its derived sync state are
// reported instead. The bool reports whether the probe actually ran.
func (a *App) inspectRunForRead(ctx context.Context, id string, freshSyncProbe bool) (Run, bool, error) {
	release, acquired, err := a.tryRunLock(id)
	if err != nil {
		return Run{}, false, err
	}
	if !acquired {
		stored, err := a.Store.LoadRun(id)
		if err != nil {
			return Run{}, false, err
		}
		stored.SyncState = a.deriveSyncState(ctx, stored, freshSyncProbe)
		return stored, false, nil
	}
	defer release()
	updated, err := a.inspectRunLocked(ctx, id, freshSyncProbe)
	return updated, true, err
}

func (a *App) inspectRunLocked(ctx context.Context, id string, freshSyncProbe bool) (Run, error) {
	current, err := a.Store.LoadRun(id)
	if err != nil {
		return Run{}, err
	}
	return a.inspectRunWithSyncLocked(ctx, current, freshSyncProbe)
}

func (a *App) inspectRunByIDLocked(ctx context.Context, id string) (Run, error) {
	return a.inspectRunLocked(ctx, id, true)
}

func (a *App) inspectRunWithSyncLocked(ctx context.Context, r Run, freshSyncProbe bool) (Run, error) {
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
// sandbox inspect. Explicit detail reads bypass the bounded overview cache, and
// a run owned by another operation is reported from its persisted record
// instead of blocking the detail view.
func (a *App) GetRun(ctx context.Context, id string) (Run, error) {
	r, _, err := a.inspectRunForRead(ctx, id, true)
	return r, err
}

func (a *App) getRunWithSyncStateLocked(ctx context.Context, id string) (Run, error) {
	r, err := a.Store.LoadRun(id)
	if err != nil {
		return Run{}, err
	}
	r.SyncState = a.deriveSyncState(ctx, r, true)
	return r, nil
}

// GetRunWithSyncState returns one stored run with its derived sync state. It
// deliberately skips the status inspect so callers that just changed lifecycle
// state, such as Sleep, can report that state without overwriting it.
func (a *App) GetRunWithSyncState(ctx context.Context, id string) (Run, error) {
	return a.getRunWithSyncStateLocked(ctx, id)
}
