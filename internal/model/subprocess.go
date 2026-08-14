package model

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const defaultSubprocessTimeout = 5 * time.Minute

// subprocessRunner executes a CLI and returns its trimmed stdout. It is a
// variable so tests can substitute a fake without spawning a real binary.
type subprocessRunner func(ctx context.Context, name string, env []string, args ...string) (string, error)

func runCommand(ctx context.Context, name string, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = strings.TrimSpace(stdout.String())
		}
		if message == "" {
			message = err.Error()
		}
		return "", fmt.Errorf("%s: %s", name, message)
	}
	return stdout.String(), nil
}

// renderSubprocessPrompt flattens the provider-neutral instructions and message
// history into a single text prompt suitable for a headless agent CLI that runs
// its own loop. Tool calls and results are rendered as inline context.
func renderSubprocessPrompt(instructions string, messages []Message) string {
	var b strings.Builder
	if strings.TrimSpace(instructions) != "" {
		b.WriteString(instructions)
		b.WriteString("\n\n")
	}
	for _, message := range messages {
		role := string(message.Role)
		switch message.Role {
		case RoleUser:
			role = "User"
		case RoleAssistant:
			role = "Assistant"
		case RoleTool:
			role = "Tool result"
		}
		var parts []string
		for _, content := range message.Content {
			switch content.Type {
			case ContentText:
				if text := strings.TrimSpace(content.Text); text != "" {
					parts = append(parts, text)
				}
			case ContentToolCall:
				if content.ToolCall != nil {
					parts = append(parts, fmt.Sprintf(
						"[tool call: %s %s]",
						content.ToolCall.Name,
						strings.TrimSpace(string(content.ToolCall.Arguments)),
					))
				}
			case ContentToolResult:
				if content.ToolResult == nil {
					continue
				}
				if content.ToolResult.Error != "" {
					parts = append(parts, fmt.Sprintf("[tool result error: %s]", content.ToolResult.Error))
				} else {
					parts = append(parts, fmt.Sprintf("[tool result: %s]", strings.TrimSpace(string(content.ToolResult.Output))))
				}
			}
		}
		if len(parts) == 0 {
			continue
		}
		b.WriteString(role)
		b.WriteString(": ")
		b.WriteString(strings.Join(parts, "\n"))
		b.WriteString("\n\n")
	}
	return strings.TrimSpace(b.String())
}
