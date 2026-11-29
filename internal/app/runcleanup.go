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

const (
	sandboxDeleteTimeout      = 2 * time.Minute
	sandboxDeletePollInterval = 2 * time.Second
)

func (a *App) deleteSandboxAndWait(ctx context.Context, r Run) error {
	_, err := a.Runner.Output(ctx, "openshell", "sandbox", "delete", r.Sandbox, "--gateway", r.Gateway)
	if err != nil {
		if sandboxNotFound(err) {
			return nil
		}
		return err
	}
	return a.waitForSandboxDeletedWith(ctx, r, sandboxDeleteTimeout, sandboxDeletePollInterval)
}

func (a *App) waitForSandboxDeletedWith(ctx context.Context, r Run, timeout, interval time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		_, err := a.Runner.Output(ctx, "openshell", "sandbox", "get", r.Sandbox, "-o", "json", "--gateway", r.Gateway)
		if err != nil && sandboxNotFound(err) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("sandbox %s deletion still pending after %s; run record retained", r.Sandbox, timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}

func sandboxNotFound(err error) bool {
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "sandbox not found") ||
		strings.Contains(message, "was not found") ||
		strings.Contains(message, "not found")
}

// removeRunWorktree removes the run's worktree. Delete must be repeatable:
// when the worktree is no longer registered with the source repository
// (removed out of band, or by an earlier partially completed delete), git
// refuses with "is not a working tree" and the run record could never be
// deleted. Clear the stale metadata and drop any leftover directory
// directly so deletion still completes.
func (a *App) removeRunWorktree(ctx context.Context, r Run) error {
	_, err := a.git(ctx, r.Source, "worktree", "remove", "--force", r.Worktree)
	if err == nil {
		return nil
	}
	if !worktreeAlreadyGone(err) {
		return err
	}
	if _, err := a.git(ctx, r.Source, "worktree", "prune"); err != nil {
		return err
	}
	return removeLeftoverWorktree(r)
}

// removeRunBranch removes the run's branch, treating an already-deleted
// branch as success so a repeated delete cannot get stuck on it either.
func (a *App) removeRunBranch(ctx context.Context, r Run) error {
	_, err := a.git(ctx, r.Source, "branch", "-D", r.Branch)
	if err == nil || branchAlreadyGone(err) {
		return nil
	}
	return err
}

// worktreeAlreadyGone reports whether a failed worktree removal means the
// worktree is no longer registered with its repository.
func worktreeAlreadyGone(err error) bool {
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "is not a working tree") ||
		strings.Contains(message, "does not exist")
}

// branchAlreadyGone reports whether a failed branch deletion means the
// branch no longer exists.
func branchAlreadyGone(err error) bool {
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "branch") && strings.Contains(message, "not found")
}

// removeLeftoverWorktree deletes a worktree directory that git no longer
// tracks. Only a path that still looks like a linked worktree of the run's
// source repository is removed, so an unrelated directory recorded in a run
// file is never deleted.
func removeLeftoverWorktree(r Run) error {
	link := filepath.Join(r.Worktree, ".git")
	info, err := os.Lstat(link)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	// A .git directory is a main checkout, never a linked worktree.
	if info.IsDir() {
		return nil
	}
	// Linked worktrees point back at their repository through a "gitdir:" file.
	body, err := os.ReadFile(link)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(strings.TrimSpace(string(body)), "gitdir: "+filepath.Join(r.Source, ".git")) {
		return nil
	}
	return os.RemoveAll(r.Worktree)
}

func (a *App) Delete(ctx context.Context, id string, discard bool) error {
	return withRunLock(ctx, a, id, func() error {
		return a.deleteLocked(ctx, id, discard)
	})
}

func (a *App) deleteLocked(ctx context.Context, id string, discard bool) error {
	r, err := a.getRunWithSyncStateLocked(ctx, id)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("run record %q does not exist; run agentbox agent prune for artifacts: %w", id, err)
		}
		return err
	}
	if r.Status.IsAttachable() && !discard {
		return fmt.Errorf("run is %s; sleep it or pass --discard", r.Status.Label())
	}
	if !discard {
		// Gate on the derived sync state. The persisted Synced flag only
		// records that a sync succeeded once, not whether newer sandbox work
		// exists.
		switch r.SyncState {
		case SyncStateNeedsSync:
			return fmt.Errorf("run has unsynced results; sync first or pass --discard")
		case SyncStateWrongCheckout:
			return fmt.Errorf("run is on the wrong checkout; move the intended commit onto run branch %q in the sandbox, then retry sync before deleting (or pass --discard)", r.Branch)
		case SyncStateUnknown:
			return fmt.Errorf("cannot verify that the run is synced; restore the sandbox or pass --discard")
		}
	}
	if !discard {
		diff, err := a.Diff(ctx, r)
		if err != nil {
			return err
		}
		if len(diff) > 0 {
			return fmt.Errorf("run has review changes; pass --discard to acknowledge deletion")
		}
	}
	// Prepared records never had a sandbox; every other record is attempted
	// so a partially created sandbox is not orphaned.
	if !(r.Status == StatusCreating && r.Synced) {
		if err := a.deleteSandboxAndWait(ctx, r); err != nil {
			return fmt.Errorf("sandbox cleanup failed: %v; run record retained: %s; every run artifact retained: %s", err, a.Store.RunPath(id), strings.Join(runArtifactPaths(a.Store, id), ", "))
		}
	}
	if r.Isolated() {
		if err := a.removeRunWorktree(ctx, r); err != nil {
			return a.deleteCleanupFailure("worktree cleanup failed", err, r)
		}
		if err := a.removeRunBranch(ctx, r); err != nil {
			return a.deleteCleanupFailure("branch cleanup failed", err, r)
		}
	}
	cleanupPaths := runArtifactPaths(a.Store, id)
	cleanupPaths = append(cleanupPaths, retainedPolicyPaths(r)...)
	cleanupPaths = append(cleanupPaths, a.runLockPath(id))
	for _, path := range cleanupPaths {
		if path == "" {
			continue
		}
		if err := os.RemoveAll(path); err != nil {
			return fmt.Errorf("failed to remove run-owned path %q: %w; run record retained: %s", path, err, a.Store.RunPath(id))
		}
	}
	a.invalidateSyncProbe(id)
	if err := os.Remove(a.Store.RunPath(id)); err != nil {
		return fmt.Errorf("failed to remove run record %q: %w", a.Store.RunPath(id), err)
	}
	return nil
}

func (a *App) deleteCleanupFailure(stage string, cause error, r Run) error {
	paths := append([]string{a.Store.RunPath(r.ID)}, runArtifactPaths(a.Store, r.ID)...)
	paths = append(paths, retainedPolicyPaths(r)...)
	return fmt.Errorf("%s: %w; retained paths: %s", stage, cause, strings.Join(paths, ", "))
}

func retainedPolicyPaths(r Run) []string {
	paths := make([]string, 0, 2)
	for _, path := range []string{r.Policy, r.PendingPolicy} {
		if path != "" {
			paths = append(paths, path)
		}
	}
	return paths
}
