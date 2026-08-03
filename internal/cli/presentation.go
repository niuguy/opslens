package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/x/term"
	clioutput "github.com/niuguy/opslens/internal/tui/output"
	"github.com/spf13/cobra"
)

type presentedError struct {
	err error
}

func (e presentedError) Error() string { return e.err.Error() }
func (e presentedError) Unwrap() error { return e.err }

func ErrorWasPresented(err error) bool {
	var presented presentedError
	return errors.As(err, &presented)
}

func executeRootCommand(
	root *cobra.Command,
	args []string,
	input io.Reader,
	output io.Writer,
	errorOutput io.Writer,
) error {
	root.SetArgs(args)
	root.SetIn(input)
	root.SetOut(output)
	root.SetErr(errorOutput)
	if !shouldUseTerminalPresentation(args, input, output) {
		return root.Execute()
	}

	title := commandPresentationTitle(root, args)
	var captured bytes.Buffer
	root.SetOut(&captured)
	commandErr := root.Execute()
	if captured.Len() > 0 {
		if err := clioutput.Run(root.Context(), clioutput.Config{
			Title:  title,
			Body:   captured.String(),
			Output: output,
		}); err != nil {
			return fmt.Errorf("render terminal output: %w", err)
		}
	}
	if commandErr == nil {
		return nil
	}
	if !terminalFile(errorOutput) {
		return commandErr
	}
	if err := clioutput.Run(context.Background(), clioutput.Config{
		Title:  title + " failed",
		Body:   commandErr.Error(),
		Kind:   clioutput.KindError,
		Output: errorOutput,
	}); err != nil {
		return commandErr
	}
	return presentedError{err: commandErr}
}

func shouldUseTerminalPresentation(
	args []string,
	input io.Reader,
	output io.Writer,
) bool {
	if !terminalFile(output) || cliFlagEnabled(args, "--json") {
		return false
	}
	if len(args) == 0 && terminalFile(input) {
		return false
	}
	topLevel := firstCommandArgument(args)
	if topLevel == "ui" || topLevel == "eval" || topLevel == "completion" || topLevel == "__complete" {
		return false
	}
	if topLevel != "inv" {
		return true
	}
	if investigationSubcommand(args) {
		return true
	}
	if cliFlagEnabled(args, "--once") || cliFlagEnabled(args, "--record-only") {
		return true
	}
	return !cliFlagEnabled(args, "--interactive") && !terminalFile(input)
}

func terminalFile(value any) bool {
	file, ok := value.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(file.Fd())
}

func cliFlagEnabled(args []string, name string) bool {
	for _, arg := range args {
		if arg == name {
			return true
		}
		if value, found := strings.CutPrefix(arg, name+"="); found {
			return value != "false" && value != "0"
		}
	}
	return false
}

func firstCommandArgument(args []string) string {
	for _, arg := range args {
		if !strings.HasPrefix(arg, "-") {
			return arg
		}
	}
	return ""
}

func investigationSubcommand(args []string) bool {
	foundInvestigation := false
	for _, arg := range args {
		if !foundInvestigation {
			if arg == "inv" {
				foundInvestigation = true
			}
			continue
		}
		switch arg {
		case "list", "show", "resolve":
			return true
		}
		if !strings.HasPrefix(arg, "-") {
			return false
		}
	}
	return false
}

func commandPresentationTitle(root *cobra.Command, args []string) string {
	command, _, err := root.Find(args)
	if err != nil || command == nil {
		return "opslens"
	}
	return command.CommandPath()
}
