package app

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestInspectRefreshDoesNotOverwriteFinishState(t *testing.T) {
	ctx := context.Background()
	app, run, _ := createSyncFixture(t)
	run.Status = StatusStopped
	run.StatusDetail = "asleep; resume available"
	run.Asleep = true
	run.SyncedSandboxFingerprint = hashBytes(nil)
	if err := app.Store.SaveRun(run); err != nil {
		t.Fatal(err)
	}

	inspectBlocked := make(chan struct{})
	releaseInspect := make(chan struct{})
	var sandboxInspects atomic.Int32
	inspectRunner := &fakeRunner{output: func(call recordedCommand) ([]byte, error) {
		if call.name == "git" {
			return OSRunner{}.Output(context.Background(), "git", call.args...)
		}
		if call.name == "openshell" && containsCommand(call.args, "sandbox", "get") {
			if sandboxInspects.Add(1) == 1 {
				close(inspectBlocked)
				<-releaseInspect
			}
			return []byte(`{"phase":"stopped"}`), nil
		}
		return nil, nil
	}}
	lifecycleRunner := &fakeRunner{output: func(call recordedCommand) ([]byte, error) {
		if call.name == "git" {
			return OSRunner{}.Output(context.Background(), "git", call.args...)
		}
		if call.name == "openshell" && containsCommand(call.args, "sandbox", "get") {
			return []byte(`{"phase":"stopped"}`), nil
		}
		return nil, nil
	}}
	inspectApp := App{Store: app.Store, Runner: inspectRunner}
	lifecycleApp := App{Store: app.Store, Runner: lifecycleRunner}

	inspectDone := make(chan error, 1)
	go func() {
		_, err := inspectApp.inspectRunWithSync(ctx, run, false)
		inspectDone <- err
	}()
	<-inspectBlocked

	lifecycleDone := make(chan error, 1)
	go func() {
		lifecycleDone <- lifecycleApp.Finish(ctx, run.ID)
	}()

	lifecycleWriteDeadline := time.Now().Add(200 * time.Millisecond)
	for {
		finished, loadErr := app.Store.LoadRun(run.ID)
		if loadErr != nil {
			t.Fatal(loadErr)
		}
		if finished.Status == StatusCompleted && finished.StatusDetail == "finished by user" {
			break
		}
		if time.Now().After(lifecycleWriteDeadline) {
			break
		}
		time.Sleep(time.Millisecond)
	}

	close(releaseInspect)
	if err := <-lifecycleDone; err != nil {
		t.Fatal(err)
	}
	if err := <-inspectDone; err != nil {
		t.Fatal(err)
	}
	persisted, err := app.Store.LoadRun(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.Status != StatusCompleted || persisted.StatusDetail != "finished by user" {
		t.Fatalf("refresh overwrote lifecycle state: got %s/%q, want Completed/finished by user", persisted.Status, persisted.StatusDetail)
	}
}

func TestSyncSyncSameRunDoesNotMutateWorktreeConcurrently(t *testing.T) {
	ctx := context.Background()
	app, run, _ := createSyncFixture(t)
	artifacts, sandbox := createAgentExportWithRepo(t, run, t.TempDir())

	var activeMutations atomic.Int32
	var overlapped atomic.Bool
	newRunner := func() *fakeRunner {
		runner := newSandboxSyncRunner(t, artifacts, sandbox, run.Branch)
		base := runner.output
		return &fakeRunner{output: func(call recordedCommand) ([]byte, error) {
			if call.name != "git" || len(call.args) < 3 || call.args[2] != "fetch" {
				return base(call)
			}

			active := activeMutations.Add(1)
			if active > 1 {
				overlapped.Store(true)
			}
			if active == 1 {
				deadline := time.Now().Add(200 * time.Millisecond)
				for activeMutations.Load() == 1 && time.Now().Before(deadline) {
					time.Sleep(time.Millisecond)
				}
			}
			output, err := base(call)
			activeMutations.Add(-1)
			return output, err
		}}
	}

	results := make(chan error, 2)
	for range 2 {
		syncApp := App{Store: app.Store, Runner: newRunner()}
		go func() {
			results <- syncApp.Sync(ctx, run.ID)
		}()
	}
	var syncErrors []error
	for range 2 {
		if err := <-results; err != nil {
			syncErrors = append(syncErrors, err)
		}
	}
	if overlapped.Load() {
		t.Fatal("two Sync calls mutated the same run worktree concurrently")
	}
	if len(syncErrors) != 0 {
		t.Fatalf("serialized Sync calls failed: %v", syncErrors)
	}
}

func TestListRefreshDoesNotWaitForBusyRun(t *testing.T) {
	ctx := context.Background()
	app, run, _ := createSyncFixture(t)
	run.Status = StatusStopped
	run.StatusDetail = "asleep; resume available"
	run.Asleep = true
	run.SyncedSandboxFingerprint = hashBytes(nil)
	if err := app.Store.SaveRun(run); err != nil {
		t.Fatal(err)
	}

	release, err := app.acquireRunLock(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	listCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	start := time.Now()
	runs, err := app.ListAndReconcile(listCtx)
	if err != nil {
		t.Fatalf("list refresh failed while a run was busy: %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("list refresh waited %s for a busy run", elapsed)
	}
	if len(runs) != 1 || runs[0].ID != run.ID || runs[0].Status != StatusStopped {
		t.Fatalf("list refresh = %+v; want the persisted stopped run", runs)
	}
}

func TestListRefreshDoesNotSyncBusyPendingRun(t *testing.T) {
	ctx := context.Background()
	app, run, _ := createSyncFixture(t)
	run.Status = StatusCompleted
	run.StatusDetail = "agent exited; sync pending"
	run.Synced = false
	run.Asleep = true
	run.SyncedSandboxFingerprint = hashBytes(nil)
	if err := app.Store.SaveRun(run); err != nil {
		t.Fatal(err)
	}
	var syncAttempts atomic.Int32
	app.Runner = &fakeRunner{output: func(call recordedCommand) ([]byte, error) {
		if call.name == "git" && len(call.args) > 2 && call.args[2] == "fetch" {
			syncAttempts.Add(1)
		}
		return OSRunner{}.Output(context.Background(), call.name, call.args...)
	}}

	release, err := app.acquireRunLock(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	start := time.Now()
	if _, err := app.ListAndReconcile(ctx); err != nil {
		t.Fatalf("list refresh failed while a run was busy: %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("list refresh waited %s for a busy run's reconcile", elapsed)
	}
	if got := syncAttempts.Load(); got != 0 {
		t.Fatalf("list refresh started %d syncs for a busy run", got)
	}
}
