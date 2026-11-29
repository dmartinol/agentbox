package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

func (a *App) Attach(ctx context.Context, id string) error {
	r, err := a.Store.LoadRun(id)
	if err != nil {
		return err
	}
	if err := a.waitForAttachSession(ctx, r, agentSessionName); err != nil {
		return err
	}
	// The CLI attaches the user's real terminal, so the process streams
	// straight through: OpenShell detects the local terminal and sizes the
	// remote pty from it. Routing through the fixed-size pty bridge instead
	// renders tmux at an arbitrary size on top of the user's terminal.
	return a.Runner.Stream(ctx, os.Stdin, os.Stdout, os.Stderr, "openshell", attachArgs(r, agentSessionName)...)
}

const agentTerminalColumns = 120
const agentTerminalRows = 36

// DefaultTerminalSize is the fallback attach size when the client does not
// report its viewport.
var DefaultTerminalSize = TerminalSize{Columns: agentTerminalColumns, Rows: agentTerminalRows}

func attachArgs(r Run, session string) []string {
	args := []string{"sandbox", "exec", "-n", r.Sandbox, "--tty"}
	args = append(args, sandboxLocaleArgs()...)
	args = append(args, "--", "tmux", "attach", "-t", session)
	if r.Gateway != "" {
		args = append([]string{"--gateway", r.Gateway}, args...)
	}
	return args
}

const (
	attachSessionWait  = 30 * time.Second
	attachPollInterval = 250 * time.Millisecond
)

// waitForAttachSession blocks until the tmux session exists. The GUI attaches
// as soon as a run reports running, which is slightly before the sandbox
// bootstrap creates the tmux session; without the wait the attach fails with
// "no sessions" and the terminal stays dead.
func (a *App) waitForAttachSession(ctx context.Context, r Run, session string) error {
	if r.Status != StatusCreating && !r.Status.IsAttachable() {
		detail := r.StatusDetail
		if detail != "" {
			detail = ": " + detail
		}
		return fmt.Errorf("run %s is %s%s; attach requires a live sandbox", r.ID, r.Status.Label(), detail)
	}
	deadline := time.Now().Add(attachSessionWait)
	for {
		_, err := a.sandboxExec(ctx, r, "tmux", "has-session", "-t", session)
		if err == nil {
			return nil
		}
		if !sessionMissing(err) {
			return err
		}
		output, err := a.sandboxExec(ctx, r, "/bin/sh", "-c", "if test -f /workspace/finished; then printf ended; fi")
		if err != nil {
			return err
		}
		if strings.TrimSpace(string(output)) == "ended" {
			return fmt.Errorf("session %q has ended", session)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("session %q did not start", session)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(attachPollInterval):
		}
	}
}

func sessionMissing(err error) bool {
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "no sessions") ||
		strings.Contains(message, "no such session") ||
		strings.Contains(message, "session not found") ||
		strings.Contains(message, "no server running")
}

// AttachStream attaches the run's agent session.
func (a *App) AttachStream(ctx context.Context, id string, in io.Reader, out, errOut io.Writer, size TerminalSize, resizes <-chan TerminalSize) error {
	return a.AttachSessionStream(ctx, id, agentSessionName, in, out, errOut, size, resizes)
}

// AttachSessionStream attaches a tmux session inside the run's sandbox.
// Shell sessions share the run's worktree and sandbox policy.
func (a *App) AttachSessionStream(ctx context.Context, id, session string, in io.Reader, out, errOut io.Writer, size TerminalSize, resizes <-chan TerminalSize) error {
	if !ValidSession(session) {
		return fmt.Errorf("invalid session %q", session)
	}
	r, err := a.Store.LoadRun(id)
	if err != nil {
		return err
	}
	if err := a.waitForAttachSession(ctx, r, session); err != nil {
		return err
	}
	if !size.Valid() {
		size = DefaultTerminalSize
	}
	if terminalRunner, ok := a.Runner.(TerminalCommandRunner); ok {
		return terminalRunner.StreamTerminal(ctx, in, out, errOut, size.Columns, size.Rows, resizes, "openshell", attachArgs(r, session)...)
	}
	return a.Runner.Stream(ctx, in, out, errOut, "openshell", attachArgs(r, session)...)
}
