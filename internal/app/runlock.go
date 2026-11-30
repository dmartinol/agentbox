package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const (
	runLockWait     = 30 * time.Second
	runLockPollWait = 10 * time.Millisecond
)

func (a *App) runLockPath(id string) string {
	return filepath.Join(a.Store.RunsDir(), id+".lock")
}

func (a *App) openRunLockFile(id string) (*os.File, error) {
	if !safeName.MatchString(id) {
		return nil, fmt.Errorf("invalid run ID")
	}
	if err := os.MkdirAll(a.Store.RunsDir(), 0700); err != nil {
		return nil, err
	}
	return os.OpenFile(a.runLockPath(id), os.O_CREATE|os.O_RDWR, 0600)
}

func releaseRunLock(file *os.File) {
	_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	_ = file.Close()
}

func (a *App) acquireRunLock(ctx context.Context, id string) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("run %s is busy; stopped waiting for its lock: %w", id, err)
	}
	file, err := a.openRunLockFile(id)
	if err != nil {
		return nil, err
	}

	deadline := time.Now().Add(runLockWait)
	for {
		err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { releaseRunLock(file) }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			_ = file.Close()
			return nil, err
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			_ = file.Close()
			return nil, fmt.Errorf("run %s is busy; stopped waiting for its lock: %w", id, ctxErr)
		}
		if !time.Now().Before(deadline) {
			_ = file.Close()
			return nil, fmt.Errorf("run %s is busy; another operation held its lock for more than %s", id, runLockWait)
		}

		timer := time.NewTimer(runLockPollWait)
		select {
		case <-ctx.Done():
			timer.Stop()
			_ = file.Close()
			return nil, fmt.Errorf("run %s is busy; stopped waiting for its lock: %w", id, ctx.Err())
		case <-timer.C:
		}
	}
}

// tryRunLock takes the per-run lock only when it is free. Fleet overview reads
// use it so a long sync or lifecycle operation never stalls every list
// refresh; a run that is already busy is reported from its persisted record.
func (a *App) tryRunLock(id string) (func(), bool, error) {
	file, err := a.openRunLockFile(id)
	if err != nil {
		return nil, false, err
	}
	err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		_ = file.Close()
		return nil, false, nil
	}
	if err != nil {
		_ = file.Close()
		return nil, false, err
	}
	return func() { releaseRunLock(file) }, true, nil
}

func withRunLock(ctx context.Context, a *App, id string, operation func() error) error {
	_, err := withRunLockValue(ctx, a, id, func() (struct{}, error) {
		return struct{}{}, operation()
	})
	return err
}

func withRunLockValue[T any](ctx context.Context, a *App, id string, operation func() (T, error)) (T, error) {
	release, err := a.acquireRunLock(ctx, id)
	if err != nil {
		var zero T
		return zero, err
	}
	defer release()
	return operation()
}
