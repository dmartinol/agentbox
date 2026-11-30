package app

import (
	"context"
	"fmt"
	"time"
)

// Sleep syncs outstanding work and stops the sandbox while keeping the run,
// worktree, and transcript. It replaces the old terminal Stop.
func (a *App) Sleep(ctx context.Context, id string, force bool) error {
	return withRunLock(ctx, a, id, func() error {
		return a.sleepLocked(ctx, id, force)
	})
}

func (a *App) sleepLocked(ctx context.Context, id string, force bool) error {
	r, err := a.inspectRunByIDLocked(ctx, id)
	if err != nil {
		return err
	}
	switch r.Status {
	case StatusReady, StatusWaiting:
	case StatusWorking:
		if !force {
			return fmt.Errorf("run %s is Working; wait for the turn to finish, or rerun with --force to interrupt it", id)
		}
		if _, err := a.sandboxExec(ctx, r, "tmux", "send-keys", "-t", agentSessionName, "C-c"); err != nil {
			return err
		}
		if err := a.waitForStatusLocked(ctx, id, func(r Run) bool { return r.Status != StatusWorking }); err != nil {
			return fmt.Errorf("agent did not stop; the sandbox is still running: %w", err)
		}
	default:
		return fmt.Errorf("run %s is %s; sleep applies to Ready, Working (with --force), or Waiting for input; remove it with `agentbox agent delete --discard %s`", id, r.Status.Label(), id)
	}
	if err := a.syncLocked(ctx, id); err != nil {
		return fmt.Errorf("sync before sleep failed; the sandbox is still running: %w", err)
	}
	r, err = a.Store.LoadRun(id)
	if err != nil {
		return err
	}
	if _, err := a.Runner.Output(ctx, "openshell", "sandbox", "stop", r.Sandbox, "--gateway", r.Gateway); err != nil {
		return err
	}
	r.Status = StatusStopped
	r.StatusDetail = "asleep; resume available"
	r.Synced = true
	r.Asleep = true
	return a.Store.SaveRun(r)
}

// Stop is the deprecated name for Sleep.
func (a *App) Stop(ctx context.Context, id string) error {
	return a.Sleep(ctx, id, false)
}

// Resume starts a stopped sandbox or relaunches an exited agent in the same
// sandbox and worktree. It never discards the run or the transcript.
func (a *App) Resume(ctx context.Context, id string) error {
	return withRunLock(ctx, a, id, func() error {
		return a.resumeLocked(ctx, id)
	})
}

func (a *App) resumeLocked(ctx context.Context, id string) error {
	r, err := a.inspectRunByIDLocked(ctx, id)
	if err != nil {
		return err
	}
	switch r.Status {
	case StatusStopped:
		if _, err := a.Runner.Output(ctx, "openshell", "sandbox", "start", r.Sandbox, "--gateway", r.Gateway); err != nil {
			return err
		}
		r.Asleep = false
		if err := a.Store.SaveRun(r); err != nil {
			return err
		}
		if err := a.requireResumeEntry(ctx, r); err != nil {
			// A record created before resumable runs cannot continue its
			// conversation; its bootstrap replays the original task prompt.
			// Stop that session and put the sandbox back to sleep.
			_, _ = a.sandboxExec(ctx, r, "/bin/sh", "-c", captureAgentScreen+"; tmux kill-session -t agent 2>/dev/null || true")
			if _, stopErr := a.Runner.Output(ctx, "openshell", "sandbox", "stop", r.Sandbox, "--gateway", r.Gateway); stopErr == nil {
				r.Asleep = true
				_ = a.Store.SaveRun(r)
			}
			return err
		}
		if err := a.waitForStatusLocked(ctx, id, func(r Run) bool {
			return !r.Exited && (r.Status == StatusWorking || r.Status == StatusWaiting || r.Status == StatusReady)
		}); err != nil {
			return fmt.Errorf("sandbox started, but the agent did not resume: %w", err)
		}
		return nil
	case StatusReady:
		if !r.Exited {
			return fmt.Errorf("run %s is Ready and its agent is still running; nothing to resume", id)
		}
		if err := a.requireResumeEntry(ctx, r); err != nil {
			return err
		}
	case StatusCreating:
		return fmt.Errorf("run %s is still Creating; wait for the sandbox to start", id)
	default:
		return fmt.Errorf("run %s is %s; resume applies to Stopped runs and Ready runs whose agent exited", id, r.Status.Label())
	}
	switch r.SyncState {
	case SyncStateNeedsSync, SyncStateWrongCheckout, SyncStateBlocked:
		// Pending work, including a side branch or detached checkout, is
		// resolved first. Sync itself refuses to overwrite host edits, and a
		// refusal leaves the run resumable.
		if err := a.syncLocked(ctx, id); err != nil {
			return fmt.Errorf("sync before resume failed; the run stays resumable: %w", err)
		}
	}
	launch := "if tmux has-session -t agent 2>/dev/null; then tmux send-keys -t agent '/bin/sh /workspace/state/agent-entry.sh' Enter; else tmux new-session -d -s agent /bin/sh /workspace/state/agent-entry.sh; fi"
	if _, err := a.sandboxExec(ctx, r, "/bin/sh", "-c", launch); err != nil {
		return err
	}
	if err := a.waitForStatusLocked(ctx, id, func(r Run) bool {
		return !r.Exited && (r.Status == StatusWorking || r.Status == StatusWaiting || r.Status == StatusReady)
	}); err != nil {
		return fmt.Errorf("agent did not resume: %w", err)
	}
	return nil
}

// requireResumeEntry verifies the sandbox carries the continue-or-fresh entry
// point written by PrepareAgent. Runs created by older AgentBox versions only
// hold the original launcher and would replay the task prompt on resume.
func (a *App) requireResumeEntry(ctx context.Context, r Run) error {
	if _, err := a.sandboxExec(ctx, r, "/bin/sh", "-c", "test -f /workspace/state/agent-entry.sh"); err != nil {
		return fmt.Errorf("run %s was created before resumable runs and cannot continue its conversation; finish it or delete it with --discard", r.ID)
	}
	return nil
}

// Finish ends a running run deliberately: it syncs outstanding work, marks the
// run Completed, and keeps the record, worktree, and transcript until delete.
func (a *App) Finish(ctx context.Context, id string) error {
	return withRunLock(ctx, a, id, func() error {
		return a.finishLocked(ctx, id)
	})
}

func (a *App) finishLocked(ctx context.Context, id string) error {
	r, err := a.inspectRunByIDLocked(ctx, id)
	if err != nil {
		return err
	}
	switch r.Status {
	case StatusReady, StatusWaiting:
		if err := a.syncLocked(ctx, id); err != nil {
			return fmt.Errorf("sync before finish failed; the run was not finished: %w", err)
		}
		if _, err := a.sandboxExec(ctx, r, "/bin/sh", "-c", captureAgentScreen+"; touch /workspace/finished; tmux kill-session -t agent 2>/dev/null || true"); err != nil {
			return err
		}
	case StatusStopped:
		// A sleeping sandbox has no live agent and nothing to sync: sleep
		// already synced the work. Finish only ends the record.
	case StatusWorking:
		return fmt.Errorf("run %s is Working; wait for the turn to finish or sleep with --force first", id)
	case StatusCompleted:
		return fmt.Errorf("run %s is already Completed", id)
	default:
		return fmt.Errorf("run %s is %s; finish applies to a running run", id, r.Status.Label())
	}
	r, err = a.Store.LoadRun(id)
	if err != nil {
		return err
	}
	wasStopped := r.Status == StatusStopped
	r.Status = StatusCompleted
	r.StatusDetail = "finished by user"
	if !wasStopped {
		r.Synced = true
	}
	return a.Store.SaveRun(r)
}

const lifecycleStatusWait = 30 * time.Second

// waitForStatus polls the derived status until done reports true. Lifecycle
// gates use it instead of sleeping for a fixed time.
func (a *App) waitForStatusLocked(ctx context.Context, id string, done func(Run) bool) error {
	deadline := time.Now().Add(lifecycleStatusWait)
	for {
		r, err := a.inspectRunByIDLocked(ctx, id)
		if err != nil {
			return err
		}
		if done(r) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out after %s", lifecycleStatusWait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}
