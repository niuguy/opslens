package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/niuguy/opslens/internal/mcp"
	"github.com/spf13/cobra"
)

func newMCPCommand(version string) *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Start OpsLens MCP server (stdio)",
		Long: `Start an MCP-compatible stdio server that exposes OpsLens read-only
investigation tools to external agents. Codex, Claude Code, and other
MCP-capable tools can call search_runbooks, query_prometheus,
query_kubernetes and more through this transport.

The server reads newline-delimited JSON-RPC 2.0 from stdin and writes
responses to stdout. Logging goes to stderr.`,
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()

			tools, err := newInvestigationTools(cmd.Context(), r)
			if err != nil {
				return err
			}

			serverTools := make([]mcp.Tool, 0, len(tools))
			for _, tool := range tools {
				def := tool.Definition()
				t := tool
				serverTools = append(serverTools, mcp.Tool{
					Name:        def.Name,
					Description: def.Description,
					InputSchema: def.InputSchema,
					ReadOnly:    true,
					Execute: func(ctx context.Context, arguments json.RawMessage) (json.RawMessage, error) {
						return t.Execute(ctx, arguments)
					},
				})
			}

			server := mcp.NewServer("opslens", version, serverTools)
			server.SetInstructions(strings.Join([]string{
				"OpsLens read-only investigation tools.",
				"Use only read-only operations for evidence-grounded diagnosis.",
				"Distinguish observed facts from hypotheses.",
				"Do not claim to execute remediation or create an incident.",
			}, " "))

			if err := server.Serve(
				cmd.Context(),
				cmd.InOrStdin(),
				cmd.OutOrStdout(),
				cmd.ErrOrStderr(),
			); err != nil {
				return fmt.Errorf("MCP server: %w", err)
			}
			return nil
		},
	}
}
