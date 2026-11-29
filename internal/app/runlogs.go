package app

import (
	"context"
	"fmt"
	"strings"
)

// Log sources reported with the text. Only LogSourceStream is raw terminal
// output; the other two are already rendered by tmux.
const (
	LogSourceScreen   = "screen"
	LogSourceSnapshot = "snapshot"
	LogSourceStream   = "stream"
)

// RunLogs is a log response plus the source it came from, so the GUI can
// explain a raw stream instead of presenting it as normal output.
type RunLogs struct {
	Text   string
	Source string
}

const logSourceMarker = "agentbox-source:"

const rawAgentLogPath = "/workspace/state/agent.log"

// logSourcePrint reports the source the log script chose. The GUI splits this
// line from the text so it can label a fallback instead of presenting it as
// normal output.
func logSourcePrint(source string) string {
	return "echo " + logSourceMarker + source
}

// agentLogScript picks the most readable log a run has. A live or retained
// tmux session is rendered first, then the snapshot saved when the session
// ended, and finally the raw agent.log stream for records older than the
// snapshot.
func agentLogScript(limit int) string {
	emit := "cat"
	if limit > 0 {
		emit = fmt.Sprintf("tail -n %d", limit)
	}
	return fmt.Sprintf(`set -u
screen=/tmp/agentbox-screen.$$
if tmux has-session -t agent 2>/dev/null && tmux capture-pane -p -S - -t agent >"$screen" 2>/dev/null; then
  %[1]s
  %[2]s "$screen"
  rm -f "$screen"
  exit 0
fi
rm -f "$screen"
if [ -s /workspace/state/agent.screen ]; then
  %[3]s
  %[2]s /workspace/state/agent.screen
  exit 0
fi
%[4]s
if [ -s /workspace/state/agent.log ]; then
  %[2]s /workspace/state/agent.log
fi
`, logSourcePrint(LogSourceScreen), emit, logSourcePrint(LogSourceSnapshot), logSourcePrint(LogSourceStream))
}

// parseAgentLogOutput splits the source marker from the script output. Output
// without a marker is treated as plain text so older callers keep working.
func parseAgentLogOutput(out []byte) RunLogs {
	text := string(out)
	if !strings.HasPrefix(text, logSourceMarker) {
		return RunLogs{Text: text}
	}
	line, rest, found := strings.Cut(text, "\n")
	if !found {
		return RunLogs{Text: ""}
	}
	return RunLogs{Text: rest, Source: strings.TrimPrefix(line, logSourceMarker)}
}

// trimRenderedLog drops the padding tmux adds and the blank lines around the
// rendered screen. It is not applied to the raw stream, which is not
// line-oriented.
func trimRenderedLog(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for index := range lines {
		lines[index] = strings.TrimRight(lines[index], " \t\r")
	}
	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

func (a *App) runLogs(ctx context.Context, id string, limit int) (RunLogs, error) {
	r, err := a.Store.LoadRun(id)
	if err != nil {
		return RunLogs{}, err
	}
	out, err := a.sandboxExec(ctx, r, "/bin/sh", "-c", agentLogScript(limit))
	if err != nil {
		return RunLogs{}, err
	}
	logs := parseAgentLogOutput(out)
	if logs.Source != "" && logs.Source != LogSourceStream {
		logs.Text = trimRenderedLog(logs.Text)
	}
	return logs, nil
}

// Logs returns the run's rendered output, falling back to the raw stream.
func (a *App) Logs(ctx context.Context, id string) ([]byte, error) {
	logs, err := a.LogOutput(ctx, id)
	return []byte(logs.Text), err
}

// RawLogs returns the agent's raw stream without terminal rendering.
func (a *App) RawLogs(ctx context.Context, id string) ([]byte, error) {
	r, err := a.Store.LoadRun(id)
	if err != nil {
		return nil, err
	}
	if _, err := a.sandboxExec(ctx, r, "test", "-f", rawAgentLogPath); err != nil {
		return nil, fmt.Errorf("raw stream is missing for run %s; expected %s in sandbox %s: %w", id, rawAgentLogPath, r.Sandbox, err)
	}
	out, err := a.sandboxExec(ctx, r, "cat", rawAgentLogPath)
	if err != nil {
		return nil, fmt.Errorf("read raw stream for run %s (%s): %w", id, rawAgentLogPath, err)
	}
	return out, nil
}

// LogOutput is Logs with the source that produced the text.
func (a *App) LogOutput(ctx context.Context, id string) (RunLogs, error) {
	return a.runLogs(ctx, id, 0)
}

// TailLogs returns the last lines of the run's log. Unfocused workspace tabs
// render this snapshot instead of holding a live terminal.
func (a *App) TailLogs(ctx context.Context, id string, lines int) ([]byte, error) {
	logs, err := a.TailLogOutput(ctx, id, lines)
	return []byte(logs.Text), err
}

// TailLogOutput is TailLogs with the source that produced the text.
func (a *App) TailLogOutput(ctx context.Context, id string, lines int) (RunLogs, error) {
	if lines <= 0 {
		return a.LogOutput(ctx, id)
	}
	if lines > 2000 {
		lines = 2000
	}
	return a.runLogs(ctx, id, lines)
}
