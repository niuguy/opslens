package cli

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	catalogpkg "github.com/niuguy/opslens/internal/catalog"
	catalogprometheus "github.com/niuguy/opslens/internal/catalog/prometheus"
	"github.com/niuguy/opslens/internal/config"
	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/evaluation"
	evidencepkg "github.com/niuguy/opslens/internal/evidence"
	incidentpkg "github.com/niuguy/opslens/internal/incident"
	"github.com/niuguy/opslens/internal/ingest"
	"github.com/niuguy/opslens/internal/investigation"
	"github.com/niuguy/opslens/internal/model"
	playbookpkg "github.com/niuguy/opslens/internal/playbook"
	remediationpkg "github.com/niuguy/opslens/internal/remediation"
	"github.com/niuguy/opslens/internal/retrieval"
	storepkg "github.com/niuguy/opslens/internal/store"
	storesqlite "github.com/niuguy/opslens/internal/store/sqlite"
	"github.com/niuguy/opslens/internal/telemetry"
	telemetryjsonl "github.com/niuguy/opslens/internal/telemetry/jsonl"
	telemetryloki "github.com/niuguy/opslens/internal/telemetry/loki"
	telemetryquery "github.com/niuguy/opslens/internal/telemetry/query"
	telemetrytempo "github.com/niuguy/opslens/internal/telemetry/tempo"
	investigationtui "github.com/niuguy/opslens/internal/tui/investigation"
	"github.com/spf13/cobra"
)

func Execute(version string) error {
	return executeRootCommand(
		newRootCommand(version),
		os.Args[1:],
		os.Stdin,
		os.Stdout,
		os.Stderr,
	)
}

func newRootCommand(version string) *cobra.Command {
	investigationCommand := newInvestigationCommand()
	root := &cobra.Command{
		Use:   "opslens",
		Short: "Investigate operational failures from local project evidence",
		Long: `OpsLens is a local-first operational investigation assistant.

Run "opslens" in an initialized project to open the investigation chat. The
agent accepts a symptom, exact error, alert, or piped log dump; uses read-only
evidence tools; preserves an auditable session; and asks for an explicit
numbered choice before creating an incident or issue. Run "opslens ui" to browse
the local workspace. Advanced subcommands remain available for scripts and
automation.`,
		Example: `  opslens
  kubectl logs deployment/checkout | opslens
  opslens inv -s latest "What remains unproven?"
  opslens ui`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
	}
	root.RunE = func(cmd *cobra.Command, _ []string) error {
		input := cmd.InOrStdin()
		if !terminalFile(input) {
			data, err := io.ReadAll(io.LimitReader(
				input,
				investigation.MaxIntakeBytes+1,
			))
			if err != nil {
				return fmt.Errorf("read investigation input: %w", err)
			}
			if len(data) > investigation.MaxIntakeBytes {
				return errors.New("investigation input exceeds 256 KiB")
			}
			if strings.TrimSpace(string(data)) == "" {
				return cmd.Help()
			}
			investigationCommand.SetIn(bytes.NewReader(data))
		} else if !terminalFile(cmd.OutOrStdout()) {
			return cmd.Help()
		} else {
			investigationCommand.SetIn(input)
		}
		investigationCommand.SetContext(cmd.Context())
		investigationCommand.SetOut(cmd.OutOrStdout())
		investigationCommand.SetErr(cmd.ErrOrStderr())
		return investigationCommand.RunE(investigationCommand, nil)
	}
	root.Version = version
	root.SetVersionTemplate("opslens {{.Version}}\n")
	root.AddCommand(
		newInitCommand(),
		newDoctorCommand(),
		newIngestCommand(),
		newPlaybookCommand(),
		newPluginCommand(),
		investigationCommand,
		newUICommand(),
		newExportCommand(),
	)
	root.AddCommand(hiddenCommands(
		newSearchCommand(),
		newAskCommand(),
		newStatsCommand(),
		newCatalogCommand(),
		newIncidentCommand(),
		newIssueCommand(),
		newTelemetryCommand(),
		newEvaluationCommand(),
		newMCPCommand(version),
	)...)
	return root
}

func hiddenCommands(commands ...*cobra.Command) []*cobra.Command {
	for _, command := range commands {
		command.Hidden = true
	}
	return commands
}

func newPlaybookCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "playbook",
		Short: "Validate portable OpsLens investigation playbooks",
	}
	cmd.AddCommand(newPlaybookValidateCommand())
	return cmd
}

func newPlaybookValidateCommand() *cobra.Command {
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "validate [path]",
		Short: "Validate OpsLens playbook YAML without calling a model",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cwd, err := os.Getwd()
			if err != nil {
				return err
			}
			root := cwd
			if configuredRoot, findErr := config.FindRoot(cwd); findErr == nil {
				root = configuredRoot
			}
			path := root
			if len(args) == 1 {
				path = args[0]
			}
			playbooks, err := playbookpkg.Discover(root, path)
			if err != nil {
				return err
			}
			if len(playbooks) == 0 {
				return errors.New(
					"no *.opslens-playbook.yaml or *.opslens-playbook.yml files found",
				)
			}
			results := playbookpkg.ValidationResults(playbooks)
			if outputJSON {
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(results)
			}
			for _, result := range results {
				fmt.Fprintf(
					cmd.OutOrStdout(),
					"valid  %s  %s@%s  queries=%d\n",
					result.Path,
					result.ID,
					result.Version,
					result.Queries,
				)
			}
			fmt.Fprintf(
				cmd.OutOrStdout(),
				"Validated %d %s.\n",
				len(results),
				plural(len(results), "playbook", "playbooks"),
			)
			return nil
		},
	}
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func newEvaluationCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "eval",
		Short: "Run deterministic quality evaluations",
	}
	cmd.AddCommand(newInvestigationEvaluationCommand())
	return cmd
}

func newInvestigationEvaluationCommand() *cobra.Command {
	var allowFailures bool
	cmd := &cobra.Command{
		Use:   "investigation [fixture]",
		Short: "Replay and score scripted investigation trajectories",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "eval/investigations.json"
			if len(args) == 1 {
				path = args[0]
			}
			fixture, err := evaluation.LoadInvestigationFixture(path)
			if err != nil {
				return err
			}
			report := evaluation.EvaluateInvestigations(
				cmd.Context(),
				path,
				fixture,
			)
			encoder := json.NewEncoder(cmd.OutOrStdout())
			encoder.SetIndent("", "  ")
			if err := encoder.Encode(report); err != nil {
				return err
			}
			if !report.Passed && !allowFailures {
				return fmt.Errorf(
					"investigation evaluation failed: %d of %d checks passed",
					report.Summary.PassedChecks,
					report.Summary.Checks,
				)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(
		&allowFailures,
		"allow-failures",
		false,
		"return success while preserving failed checks in JSON",
	)
	return cmd
}

type runtime struct {
	cfg       config.Config
	root      string
	store     storepkg.OperationalStore
	embedder  model.Embedder
	generator model.Generator
	models    model.Catalog
	agent     model.AgentModel
}

func openRuntime(ctx context.Context) (*runtime, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	cfg, root, err := config.Load(cwd)
	if err != nil {
		return nil, err
	}
	db, err := storesqlite.Open(config.DatabasePath(root, cfg))
	if err != nil {
		return nil, err
	}
	if err := db.Migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	if cfg.Models.Embedding.Provider != "openai" {
		db.Close()
		return nil, fmt.Errorf(
			"embedding provider %q is not supported yet",
			cfg.Models.Embedding.Provider,
		)
	}
	if cfg.Models.Answer.Provider != "openai" {
		db.Close()
		return nil, fmt.Errorf(
			"answer provider %q is not supported yet",
			cfg.Models.Answer.Provider,
		)
	}
	openAIProvider, err := cfg.Provider("openai")
	if err != nil {
		db.Close()
		return nil, err
	}
	openAI := model.NewOpenAI(
		openAIProvider.URL,
		os.Getenv(openAIProvider.APIKeyEnvironmentVariable),
		cfg.Models.Embedding.Model,
		cfg.Models.Answer.Model,
	)
	var agent model.AgentModel
	agentProvider, agentProviderErr := cfg.Provider(cfg.Models.Agent.Provider)
	if agentProviderErr == nil {
		agent, _ = model.NewAgent(
			cfg.Models.Agent.Provider,
			agentProvider.URL,
			os.Getenv(agentProvider.APIKeyEnvironmentVariable),
			cfg.Models.Agent.Model,
		)
	}
	return &runtime{
		cfg:       cfg,
		root:      root,
		store:     db,
		embedder:  openAI,
		generator: openAI,
		models:    openAI,
		agent:     agent,
	}, nil
}

func (r *runtime) close() { _ = r.store.Close() }

func newInvestigationCommand() *cobra.Command {
	var title string
	var sessionID string
	var incidentID string
	var outputJSON bool
	var recordOnly bool
	var interactive bool
	var once bool
	cmd := &cobra.Command{
		Use:   "inv [symptom...]",
		Short: "Chat through an investigation from a symptom, error, or log dump",
		Long: `Start or resume an evidence-grounded investigation.

Input may be a short symptom, an exact error, a pasted alert, or UTF-8 text
piped through stdin. A terminal opens an interactive chat by default; --once,
--json, and piped input retain non-interactive behavior. Agent tools are
read-only. Use "inv resolve" separately when you decide to create an incident
or remediation issue.`,
		Example: `  opslens inv "payment connection refused"
  opslens inv --incident incident-123 "checkout errors increased"
  opslens inv -s latest
  opslens inv --once "payment connection refused"
  kubectl logs deployment/checkout | opslens inv
  opslens inv --record-only < error.log`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if interactive && (once || outputJSON || recordOnly) {
				return errors.New("--interactive cannot be combined with --once, --json, or --record-only")
			}
			if strings.TrimSpace(sessionID) != "" && strings.TrimSpace(incidentID) != "" {
				return errors.New("--incident cannot be used when resuming a session")
			}
			initialText := strings.TrimSpace(strings.Join(args, " "))
			useTUI := interactive ||
				(!once && !outputJSON && !recordOnly && investigationTerminal(cmd))
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			if !recordOnly && !useTUI {
				if err := validateInvestigationAgent(r); err != nil {
					return err
				}
			}
			if strings.TrimSpace(sessionID) != "" {
				if cmd.Flags().Changed("title") {
					return errors.New("--title cannot be used when resuming a session")
				}
				sessionID, err = resolveInvestigationSessionID(
					cmd.Context(),
					r,
					sessionID,
				)
				if err != nil {
					return err
				}
			}
			if useTUI {
				backend, err := newInvestigationChatBackend(cmd.Context(), r, incidentID)
				if err != nil {
					return err
				}
				chat, err := investigationtui.Run(
					cmd.Context(),
					backend,
					investigationtui.Config{
						SessionID:   sessionID,
						InitialText: initialText,
						Title:       title,
						Input:       cmd.InOrStdin(),
						Output:      cmd.OutOrStdout(),
					},
				)
				if err != nil {
					return err
				}
				if chat.Resolution != nil {
					for _, warning := range chat.Resolution.Warnings {
						fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", warning)
					}
					writeInvestigationResolution(cmd, *chat.Resolution)
					return nil
				}
				if chat.SessionID != "" {
					fmt.Fprintf(
						cmd.OutOrStdout(),
						"Investigation session %s saved.\nResume: opslens inv -s %s\nResolve: opslens inv resolve %s --as incident\n",
						chat.SessionID,
						chat.SessionID,
						chat.SessionID,
					)
				}
				return nil
			}
			raw := initialText
			if raw == "" {
				input, err := io.ReadAll(io.LimitReader(
					cmd.InOrStdin(),
					investigation.MaxIntakeBytes+1,
				))
				if err != nil {
					return fmt.Errorf("read investigation input: %w", err)
				}
				if len(input) > investigation.MaxIntakeBytes {
					return fmt.Errorf("investigation input exceeds 256 KiB")
				}
				raw = string(input)
			}
			if recordOnly {
				result, err := recordInvestigationInput(
					cmd.Context(),
					r,
					sessionID,
					incidentID,
					raw,
					title,
				)
				if err != nil {
					return err
				}
				if outputJSON {
					encoder := json.NewEncoder(cmd.OutOrStdout())
					encoder.SetIndent("", "  ")
					return encoder.Encode(result)
				}
				printInvestigationInput(cmd, result, nil)
				return nil
			}
			conversation, err := newInvestigationConversation(
				cmd.Context(),
				r,
				incidentID,
			)
			if err != nil {
				return err
			}
			turn, err := conversation.Submit(
				cmd.Context(),
				sessionID,
				raw,
				title,
				investigationEventSink(cmd, outputJSON),
			)
			if err != nil {
				if turn.Session.ID == "" {
					return err
				}
				return fmt.Errorf(
					"investigation session %s agent failed: %w; the redacted intake is saved—run `opslens doctor`, then retry with `opslens inv -s %s \"Continue the investigation\"`",
					turn.Session.ID,
					err,
					turn.Session.ID,
				)
			}
			commandResult := struct {
				investigation.SessionInputResult
				Run *investigation.RunResult `json:"run,omitempty"`
			}{
				SessionInputResult: turn.SessionInputResult,
				Run:                &turn.Run,
			}
			if outputJSON {
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(commandResult)
			}
			printInvestigationInput(cmd, turn.SessionInputResult, commandResult.Run)
			return nil
		},
	}
	cmd.Flags().StringVar(&title, "title", "", "override the session title")
	cmd.Flags().StringVarP(
		&sessionID,
		"session",
		"s",
		"",
		"resume an active investigation session",
	)
	cmd.Flags().StringVar(
		&incidentID,
		"incident",
		"",
		"attach a new investigation session to an existing active incident",
	)
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	cmd.Flags().BoolVar(&interactive, "interactive", false, "force the interactive investigation chat")
	cmd.Flags().BoolVar(&once, "once", false, "run one agent turn and exit")
	cmd.Flags().BoolVar(
		&recordOnly,
		"record-only",
		false,
		"record the investigation intake without running the agent",
	)
	cmd.AddCommand(hiddenCommands(
		newInvestigationListCommand(),
		newInvestigationShowCommand(),
	)...)
	cmd.AddCommand(newInvestigationResolveCommand())
	return cmd
}

func newInvestigationConversation(
	ctx context.Context,
	r *runtime,
	incidentID string,
) (*investigation.Conversation, error) {
	tools, err := newInvestigationTools(ctx, r)
	if err != nil {
		return nil, err
	}
	return investigation.NewConversation(
		r.store,
		r.agent,
		tools,
		investigation.ConversationConfig{
			WorkspaceID: r.cfg.Catalog.WorkspaceID,
			ProjectID:   r.cfg.Catalog.ProjectID,
			Provider:    r.cfg.Models.Agent.Provider,
			Model:       r.cfg.Models.Agent.Model,
			IncidentID:  strings.TrimSpace(incidentID),
			Runner: investigation.RunnerConfig{
				Now:         time.Now,
				NewRecordID: newRecordID,
			},
		},
	), nil
}

func recordInvestigationInput(
	ctx context.Context,
	r *runtime,
	sessionID string,
	incidentID string,
	raw string,
	title string,
) (investigation.SessionInputResult, error) {
	if strings.TrimSpace(sessionID) == "" {
		return investigation.NewSessionStartService(
			r.store,
			investigation.SessionStartConfig{
				WorkspaceID: r.cfg.Catalog.WorkspaceID,
				ProjectID:   r.cfg.Catalog.ProjectID,
				Provider:    r.cfg.Models.Agent.Provider,
				Model:       r.cfg.Models.Agent.Model,
				IncidentID:  strings.TrimSpace(incidentID),
				Now:         time.Now,
				NewRecordID: newRecordID,
			},
		).Start(ctx, raw, title)
	}
	return investigation.NewSessionFollowUpService(
		r.store,
		investigation.SessionFollowUpConfig{
			WorkspaceID: r.cfg.Catalog.WorkspaceID,
			ProjectID:   r.cfg.Catalog.ProjectID,
			Provider:    r.cfg.Models.Agent.Provider,
			Model:       r.cfg.Models.Agent.Model,
			Now:         time.Now,
			NewRecordID: newRecordID,
		},
	).Append(ctx, sessionID, raw)
}

func printInvestigationInput(
	cmd *cobra.Command,
	result investigation.SessionInputResult,
	run *investigation.RunResult,
) {
	fmt.Fprintf(cmd.OutOrStdout(), "Investigation session: %s\n", result.Session.ID)
	fmt.Fprintf(cmd.OutOrStdout(), "Status: %s\n", result.Session.Status)
	fmt.Fprintf(cmd.OutOrStdout(), "Title: %s\n", result.Session.Title)
	if result.Session.IncidentID != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "Incident: %s\n", result.Session.IncidentID)
	}
	if result.Intake.Redactions > 0 {
		fmt.Fprintf(
			cmd.OutOrStdout(),
			"Input: recorded with %d secret redaction(s)\n",
			result.Intake.Redactions,
		)
	} else {
		fmt.Fprintln(cmd.OutOrStdout(), "Input: recorded")
	}
	if run == nil {
		fmt.Fprintln(cmd.OutOrStdout(), "Agent: skipped (--record-only)")
	} else {
		fmt.Fprintf(
			cmd.OutOrStdout(),
			"Agent: %d turn(s), %d tool call(s)\n\n%s\n",
			run.Turns,
			run.ToolCalls,
			run.Text,
		)
	}
	printInvestigationNextSteps(cmd, result.Session.ID)
}

func investigationTerminal(cmd *cobra.Command) bool {
	return terminalFile(cmd.InOrStdin()) && terminalFile(cmd.OutOrStdout())
}

func investigationEventSink(
	cmd *cobra.Command,
	outputJSON bool,
) investigation.AgentEventSink {
	if outputJSON {
		return nil
	}
	return func(event investigation.AgentEvent) {
		switch event.Type {
		case investigation.AgentEventTurnStarted:
			fmt.Fprintf(
				cmd.ErrOrStderr(),
				"Investigating (turn %d/%d)...\n",
				event.Turn,
				event.MaxTurns,
			)
		case investigation.AgentEventFinalSynthesis:
			fmt.Fprintf(
				cmd.ErrOrStderr(),
				"Synthesizing findings (turn %d/%d)...\n",
				event.Turn,
				event.MaxTurns,
			)
		case investigation.AgentEventToolStarted:
			fmt.Fprintf(cmd.ErrOrStderr(), "Running %s...\n", event.ToolName)
		case investigation.AgentEventToolFinished:
			fmt.Fprintf(
				cmd.ErrOrStderr(),
				"Finished %s (%s).\n",
				event.ToolName,
				event.Status,
			)
		case investigation.AgentEventAnswerCompleted:
			fmt.Fprintln(cmd.ErrOrStderr(), "Investigation complete.")
		}
	}
}

func printInvestigationNextSteps(cmd *cobra.Command, sessionID string) {
	fmt.Fprintln(cmd.OutOrStdout(), "\nNext:")
	fmt.Fprintf(
		cmd.OutOrStdout(),
		"  opslens inv -s %s \"What remains unproven?\"\n",
		sessionID,
	)
	fmt.Fprintf(cmd.OutOrStdout(), "  opslens inv show %s\n", sessionID)
	fmt.Fprintf(
		cmd.OutOrStdout(),
		"  opslens inv resolve %s --as incident  # or session, bug, task, follow-up, problem\n",
		sessionID,
	)
}

func validateInvestigationAgent(r *runtime) error {
	if r.agent == nil {
		return fmt.Errorf(
			"investigation agent provider %q is not supported; use openai, anthropic, claude-code, or codex, or add --record-only to save the intake without a model",
			r.cfg.Models.Agent.Provider,
		)
	}
	if model.IsSubprocessProvider(r.cfg.Models.Agent.Provider) {
		return nil
	}
	provider, err := r.cfg.Provider(r.cfg.Models.Agent.Provider)
	if err != nil {
		return err
	}
	if strings.TrimSpace(os.Getenv(provider.APIKeyEnvironmentVariable)) == "" {
		return fmt.Errorf(
			"investigation requires %s for %s/%s; export %s and run `opslens doctor`, or add --record-only to save the intake without calling a model",
			provider.APIKeyEnvironmentVariable,
			r.cfg.Models.Agent.Provider,
			r.cfg.Models.Agent.Model,
			provider.APIKeyEnvironmentVariable,
		)
	}
	return nil
}

func newInvestigationListCommand() *cobra.Command {
	var statusName string
	var limit int
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List investigation sessions",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			status := domain.InvestigationSessionStatus(statusName)
			if status != "" && !status.Valid() {
				return fmt.Errorf(
					"invalid investigation status %q; expected active or completed",
					statusName,
				)
			}
			if limit < 1 || limit > 1000 {
				return errors.New("--limit must be between 1 and 1000")
			}
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			sessions, err := r.store.InvestigationSessions(
				cmd.Context(),
				domain.InvestigationSessionFilter{
					WorkspaceID: r.cfg.Catalog.WorkspaceID,
					ProjectID:   r.cfg.Catalog.ProjectID,
					Status:      status,
					Limit:       limit,
				},
			)
			if err != nil {
				return err
			}
			if sessions == nil {
				sessions = []domain.InvestigationSession{}
			}
			if outputJSON {
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(sessions)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Investigations (%d):\n", len(sessions))
			for _, session := range sessions {
				incident := ""
				if session.IncidentID != "" {
					incident = "  incident=" + session.IncidentID
				}
				fmt.Fprintf(
					cmd.OutOrStdout(),
					"- %s  %s  %s%s  updated=%s\n",
					session.ID,
					session.Status,
					session.Title,
					incident,
					session.UpdatedAt.Format(time.RFC3339Nano),
				)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(
		&statusName,
		"status",
		"",
		"filter by status: active or completed",
	)
	cmd.Flags().IntVarP(&limit, "limit", "n", 20, "maximum sessions to return")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

type investigationDetail struct {
	Session        domain.InvestigationSession         `json:"session"`
	Messages       []domain.InvestigationMessage       `json:"messages"`
	ToolExecutions []domain.InvestigationToolExecution `json:"toolExecutions"`
	Outcomes       []domain.InvestigationOutcome       `json:"outcomes"`
	Incidents      []domain.Incident                   `json:"incidents"`
	Issues         []domain.RemediationIssue           `json:"issues"`
}

func newInvestigationShowCommand() *cobra.Command {
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "show <session-id|latest>",
		Short: "Show an investigation trajectory and recorded outcomes",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			sessionID, err := resolveInvestigationSessionID(
				cmd.Context(),
				r,
				args[0],
			)
			if err != nil {
				return err
			}
			session, found, err := r.store.InvestigationSession(
				cmd.Context(),
				r.cfg.Catalog.WorkspaceID,
				r.cfg.Catalog.ProjectID,
				sessionID,
			)
			if err != nil {
				return err
			}
			if !found {
				return fmt.Errorf("investigation session %q was not found", sessionID)
			}
			messages, err := r.store.InvestigationMessages(
				cmd.Context(),
				session.WorkspaceID,
				session.ProjectID,
				session.ID,
			)
			if err != nil {
				return err
			}
			if messages == nil {
				messages = []domain.InvestigationMessage{}
			}
			executions, err := r.store.InvestigationToolExecutions(
				cmd.Context(),
				session.WorkspaceID,
				session.ProjectID,
				session.ID,
			)
			if err != nil {
				return err
			}
			if executions == nil {
				executions = []domain.InvestigationToolExecution{}
			}
			outcomes, err := r.store.InvestigationOutcomes(
				cmd.Context(),
				session.WorkspaceID,
				session.ProjectID,
				session.ID,
			)
			if err != nil {
				return err
			}
			if outcomes == nil {
				outcomes = []domain.InvestigationOutcome{}
			}
			detail := investigationDetail{
				Session:        session,
				Messages:       messages,
				ToolExecutions: executions,
				Outcomes:       outcomes,
				Incidents:      []domain.Incident{},
				Issues:         []domain.RemediationIssue{},
			}
			incidentIDs := map[string]struct{}{}
			if session.IncidentID != "" {
				incident, found, err := r.store.Incident(
					cmd.Context(),
					session.WorkspaceID,
					session.ProjectID,
					session.IncidentID,
				)
				if err != nil {
					return err
				}
				if !found {
					return fmt.Errorf(
						"linked incident %q was not found",
						session.IncidentID,
					)
				}
				detail.Incidents = append(detail.Incidents, incident)
				incidentIDs[incident.ID] = struct{}{}
			}
			for _, outcome := range outcomes {
				switch outcome.Kind {
				case domain.InvestigationOutcomeIncident:
					if _, exists := incidentIDs[outcome.OutcomeID]; exists {
						continue
					}
					incident, found, err := r.store.Incident(
						cmd.Context(),
						session.WorkspaceID,
						session.ProjectID,
						outcome.OutcomeID,
					)
					if err != nil {
						return err
					}
					if !found {
						return fmt.Errorf(
							"investigation outcome incident %q was not found",
							outcome.OutcomeID,
						)
					}
					detail.Incidents = append(detail.Incidents, incident)
					incidentIDs[incident.ID] = struct{}{}
				case domain.InvestigationOutcomeRemediationIssue:
					issue, found, err := r.store.RemediationIssue(
						cmd.Context(),
						session.WorkspaceID,
						session.ProjectID,
						outcome.OutcomeID,
					)
					if err != nil {
						return err
					}
					if !found {
						return fmt.Errorf(
							"investigation outcome issue %q was not found",
							outcome.OutcomeID,
						)
					}
					detail.Issues = append(detail.Issues, issue)
				}
			}
			if outputJSON {
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(detail)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Investigation: %s\n", session.ID)
			fmt.Fprintf(cmd.OutOrStdout(), "Status: %s\n", session.Status)
			fmt.Fprintf(cmd.OutOrStdout(), "Title: %s\n", session.Title)
			if session.IncidentID != "" {
				fmt.Fprintf(cmd.OutOrStdout(), "Incident: %s\n", session.IncidentID)
			}
			fmt.Fprintf(
				cmd.OutOrStdout(),
				"Model: %s/%s\nMessages: %d\nTool executions: %d\nOutcomes: %d\n",
				session.Provider,
				session.Model,
				len(messages),
				len(executions),
				len(outcomes),
			)
			for _, message := range messages {
				fmt.Fprintf(
					cmd.OutOrStdout(),
					"[%d] %s: %s\n",
					message.Sequence,
					message.Role,
					sessionMessageSummary(message),
				)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func newInvestigationResolveCommand() *cobra.Command {
	var choices []string
	var title string
	var summary string
	var incidentID string
	var issueID string
	var startValue string
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "resolve <session-id>",
		Short: "Complete an investigation and explicitly record selected outcomes",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			sessionOnly, recordIncident, issueKind, err := parseResolutionChoices(choices)
			if err != nil {
				return err
			}
			var incidentStart *time.Time
			if strings.TrimSpace(startValue) != "" {
				value, err := parseTelemetryTime("--start", startValue)
				if err != nil {
					return err
				}
				incidentStart = &value
			}
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			sessionID, err := resolveInvestigationSessionID(
				cmd.Context(),
				r,
				args[0],
			)
			if err != nil {
				return err
			}
			result, err := newInvestigationResolutionService(r).Resolve(
				cmd.Context(),
				investigation.ResolutionRequest{
					SessionID:      sessionID,
					SessionOnly:    sessionOnly,
					RecordIncident: recordIncident,
					IssueKind:      issueKind,
					Title:          title,
					Summary:        summary,
					IncidentID:     incidentID,
					IssueID:        issueID,
					IncidentStart:  incidentStart,
				},
			)
			if err != nil {
				return err
			}
			for _, warning := range result.Warnings {
				fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", warning)
			}
			if outputJSON {
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(result)
			}
			writeInvestigationResolution(cmd, result)
			return nil
		},
	}
	cmd.Flags().StringSliceVar(
		&choices,
		"as",
		nil,
		"record as session, incident, bug, task, follow-up, or problem; repeat for incident plus issue",
	)
	cmd.Flags().StringVar(&title, "title", "", "outcome title; defaults to the session title")
	cmd.Flags().StringVar(
		&summary,
		"summary",
		"",
		"incident summary or issue description; defaults to the latest finding",
	)
	cmd.Flags().StringVar(
		&incidentID,
		"incident-id",
		"",
		"attach an existing incident ID or create that ID; linked session incident is reused when omitted",
	)
	cmd.Flags().StringVar(&issueID, "issue-id", "", "remediation issue ID; generated when omitted")
	cmd.Flags().StringVar(
		&startValue,
		"start",
		"",
		"RFC3339 incident start; defaults to the session creation time",
	)
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func writeInvestigationResolution(
	cmd *cobra.Command,
	result investigation.ResolutionResult,
) {
	fmt.Fprintf(
		cmd.OutOrStdout(),
		"Investigation session: %s\nStatus: %s\n",
		result.Session.ID,
		result.Session.Status,
	)
	if result.Incident != nil {
		fmt.Fprintf(
			cmd.OutOrStdout(),
			"Incident: %s  %s\n",
			result.Incident.ID,
			result.Incident.Title,
		)
	}
	if result.Issue != nil {
		fmt.Fprintf(
			cmd.OutOrStdout(),
			"Remediation issue: %s  %s  %s\n",
			result.Issue.ID,
			result.Issue.Kind,
			result.Issue.Title,
		)
	}
	if result.Incident == nil && result.Issue == nil {
		fmt.Fprintln(cmd.OutOrStdout(), "Outcome: session only")
	}
}

func resolveInvestigationSessionID(
	ctx context.Context,
	r *runtime,
	value string,
) (string, error) {
	value = strings.TrimSpace(value)
	if !strings.EqualFold(value, "latest") {
		return value, nil
	}
	sessions, err := r.store.InvestigationSessions(
		ctx,
		domain.InvestigationSessionFilter{
			WorkspaceID: r.cfg.Catalog.WorkspaceID,
			ProjectID:   r.cfg.Catalog.ProjectID,
			Status:      domain.InvestigationSessionActive,
			Limit:       1,
		},
	)
	if err != nil {
		return "", err
	}
	if len(sessions) == 0 {
		return "", errors.New("no active investigation session was found")
	}
	return sessions[0].ID, nil
}

func sessionMessageSummary(message domain.InvestigationMessage) string {
	var parts []string
	for _, content := range message.Content {
		switch content.Type {
		case domain.SessionContentText:
			parts = append(parts, strings.TrimSpace(content.Text))
		case domain.SessionContentToolCall:
			parts = append(parts, "call "+content.ToolName)
		case domain.SessionContentToolResult:
			if content.Error != "" {
				parts = append(parts, "tool error: "+content.Error)
			} else {
				parts = append(parts, "tool result "+content.ToolCallID)
			}
		}
	}
	summary := strings.Join(parts, " | ")
	summary = strings.Join(strings.Fields(summary), " ")
	const maxSummaryRunes = 240
	runes := []rune(summary)
	if len(runes) > maxSummaryRunes {
		summary = string(runes[:maxSummaryRunes]) + "..."
	}
	return summary
}

func parseResolutionChoices(
	choices []string,
) (bool, bool, domain.RemediationIssueKind, error) {
	if len(choices) == 0 {
		return false, false, "", errors.New(
			"--as is required: session, incident, bug, task, follow-up, or problem",
		)
	}
	var sessionOnly bool
	var recordIncident bool
	var issueKind domain.RemediationIssueKind
	seen := make(map[string]struct{})
	for _, choice := range choices {
		choice = strings.ToLower(strings.TrimSpace(choice))
		if choice == "follow-up" {
			choice = string(domain.RemediationIssueFollowUp)
		}
		if _, exists := seen[choice]; exists {
			continue
		}
		seen[choice] = struct{}{}
		switch choice {
		case "session":
			sessionOnly = true
		case "incident":
			recordIncident = true
		case string(domain.RemediationIssueBug),
			string(domain.RemediationIssueTask),
			string(domain.RemediationIssueFollowUp),
			string(domain.RemediationIssueProblem):
			if issueKind != "" {
				return false, false, "", errors.New(
					"choose at most one remediation issue kind",
				)
			}
			issueKind = domain.RemediationIssueKind(choice)
		default:
			return false, false, "", fmt.Errorf(
				"invalid --as value %q; expected session, incident, bug, task, follow-up, or problem",
				choice,
			)
		}
	}
	if sessionOnly && (recordIncident || issueKind != "") {
		return false, false, "", errors.New(
			"--as session cannot be combined with an incident or remediation issue",
		)
	}
	return sessionOnly, recordIncident, issueKind, nil
}

func newInitCommand() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "init [directory]",
		Short: "Initialize OpsLens in a project",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			abs, err := filepath.Abs(dir)
			if err != nil {
				return err
			}
			cfg, err := config.WriteDefault(abs, force)
			if err != nil {
				return err
			}
			db, err := storesqlite.Open(config.DatabasePath(abs, cfg))
			if err != nil {
				return err
			}
			defer db.Close()
			if err := db.Migrate(cmd.Context()); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Initialized OpsLens in %s\n", abs)
			fmt.Fprintf(cmd.OutOrStdout(), "Config: %s\n", config.ConfigPath(abs))
			fmt.Fprintf(cmd.OutOrStdout(), "Database: %s\n", config.DatabasePath(abs, cfg))
			provider, err := cfg.Provider(cfg.Models.Agent.Provider)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "\nNext:")
			fmt.Fprintf(cmd.OutOrStdout(), "  cd %s\n", shellQuote(abs))
			fmt.Fprintf(
				cmd.OutOrStdout(),
				"  export %s=\"your-api-key\"\n",
				provider.APIKeyEnvironmentVariable,
			)
			fmt.Fprintln(
				cmd.OutOrStdout(),
				"  opslens ingest runbooks --dry-run  # replace runbooks with your docs path",
			)
			fmt.Fprintln(cmd.OutOrStdout(), "  opslens ingest runbooks")
			fmt.Fprintln(cmd.OutOrStdout(), "  opslens")
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "replace an existing config")
	return cmd
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
}

func newDoctorCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check configuration, storage, and model connectivity",
		RunE: func(cmd *cobra.Command, _ []string) error {
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			stats, err := r.store.Stats(cmd.Context())
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "ok  config    %s\n", config.ConfigPath(r.root))
			fmt.Fprintf(cmd.OutOrStdout(), "ok  sqlite    %s (%d documents, %d chunks)\n", config.DatabasePath(r.root, r.cfg), stats.Documents, stats.Chunks)
			provider, err := r.cfg.Provider(r.cfg.Models.Answer.Provider)
			if err != nil {
				return err
			}
			if strings.TrimSpace(os.Getenv(provider.APIKeyEnvironmentVariable)) == "" {
				fmt.Fprintf(cmd.OutOrStdout(), "warn %-9s %s is not set\n", r.cfg.Models.Answer.Provider, provider.APIKeyEnvironmentVariable)
				fmt.Fprintln(cmd.OutOrStdout(), "     lexical search is ready; embeddings and ask require the OpenAI API")
				return nil
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), 3*time.Second)
			defer cancel()
			models, err := r.models.Models(ctx)
			if err != nil {
				fmt.Fprintf(cmd.OutOrStdout(), "warn openai    %v\n", err)
				fmt.Fprintln(cmd.OutOrStdout(), "     lexical search is ready; embeddings and ask require the OpenAI API")
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "ok  %-9s %s (%d accessible models)\n", r.cfg.Models.Answer.Provider, provider.URL, len(models))
			printModelStatus(cmd, "embedding", r.cfg.Models.Embedding.Model, models)
			printModelStatus(cmd, "answer", r.cfg.Models.Answer.Model, models)
			return nil
		},
	}
}

func newIngestCommand() *cobra.Command {
	var noEmbeddings bool
	var batchSize int
	var dryRun bool
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "ingest [path]",
		Short: "Incrementally index project documents and source files",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			source := r.root
			if len(args) == 1 {
				source = args[0]
				if !filepath.IsAbs(source) {
					source = filepath.Join(r.root, source)
				}
			}
			options := ingest.Options{
				ProjectRoot: r.root, Source: source,
				MaxFileBytes: r.cfg.Ingestion.MaxFileBytes,
				ChunkChars:   r.cfg.Ingestion.ChunkChars,
				OverlapLines: r.cfg.Ingestion.OverlapLines,
				ExcludeDirs:  r.cfg.Ingestion.ExcludeDirs,
				BatchSize:    batchSize,
				WorkspaceID:  r.cfg.Catalog.WorkspaceID,
				ProjectID:    r.cfg.Catalog.ProjectID,
			}
			if dryRun {
				selection, err := ingest.Select(cmd.Context(), r.store, options)
				if err != nil {
					return err
				}
				if outputJSON {
					encoder := json.NewEncoder(cmd.OutOrStdout())
					encoder.SetIndent("", "  ")
					return encoder.Encode(selection)
				}
				printIngestSelection(cmd, selection)
				return nil
			}
			var embedder ingest.Embedder
			if !noEmbeddings {
				embedder = r.embedder
			}
			options.Embedder = embedder
			report, err := ingest.Run(cmd.Context(), r.store, options)
			if err != nil {
				if !noEmbeddings {
					return fmt.Errorf("%w (use --no-embeddings for lexical-only ingestion)", err)
				}
				return err
			}
			if outputJSON {
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(report)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Scanned %d files: %d indexed, %d unchanged, %d chunks\n", report.Scanned, report.Indexed, report.Unchanged, report.Chunks)
			if report.Skipped > 0 {
				fmt.Fprintf(
					cmd.OutOrStdout(),
					"Skipped %d files: %d sensitive, %d ignored, %d oversized, %d unsupported\n",
					report.Skipped,
					report.Sensitive,
					report.Ignored,
					report.Oversized,
					report.Unsupported,
				)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&noEmbeddings, "no-embeddings", false, "index FTS5 only without calling the embedding model")
	cmd.Flags().IntVar(&batchSize, "batch-size", 16, "embedding request batch size")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show file selection decisions without indexing or calling a model")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func printIngestSelection(cmd *cobra.Command, selection ingest.Selection) {
	for _, file := range selection.Files {
		fmt.Fprintf(cmd.OutOrStdout(), "%-11s %s", file.Status, file.Path)
		if file.Reason != "" {
			fmt.Fprintf(cmd.OutOrStdout(), " (%s)", file.Reason)
		}
		fmt.Fprintln(cmd.OutOrStdout())
	}
	report := selection.Report
	fmt.Fprintf(
		cmd.OutOrStdout(),
		"Would ingest %d files; %d unchanged; %d skipped (%d sensitive, %d ignored, %d oversized, %d unsupported)\n",
		report.Scanned-report.Unchanged,
		report.Unchanged,
		report.Skipped,
		report.Sensitive,
		report.Ignored,
		report.Oversized,
		report.Unsupported,
	)
}

func newSearchCommand() *cobra.Command {
	var mode string
	var limit int
	var outputJSON bool
	var full bool
	var serviceKey string
	var incidentID string
	var evidenceKind string
	cmd := &cobra.Command{
		Use:   "search <query>",
		Short: "Search indexed evidence",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			service, err := newRetrievalService(
				r,
				serviceKey,
				incidentID,
				evidenceKind,
			)
			if err != nil {
				return err
			}
			results, err := service.Search(cmd.Context(), args[0], mode, limit)
			var warning *retrieval.VectorWarning
			if errors.As(err, &warning) {
				fmt.Fprintf(cmd.ErrOrStderr(), "warning: %v; using lexical results\n", warning)
			} else if err != nil {
				return err
			}
			if outputJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(results)
			}
			printResults(cmd, results, full)
			return nil
		},
	}
	cmd.Flags().StringVar(&mode, "mode", "hybrid", "retrieval mode: lexical, vector, or hybrid")
	cmd.Flags().IntVarP(&limit, "limit", "n", 8, "maximum number of results")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	cmd.Flags().BoolVar(&full, "full", false, "print complete chunk contents")
	cmd.Flags().StringVar(&serviceKey, "service", "", "filter projected evidence by service key")
	cmd.Flags().StringVar(&incidentID, "incident", "", "filter projected evidence by incident ID")
	cmd.Flags().StringVar(
		&evidenceKind,
		"evidence-kind",
		"",
		"filter evidence: document, service, signal, query, incident, observation, or remediation_issue",
	)
	return cmd
}

func newAskCommand() *cobra.Command {
	var limit int
	var mode string
	var serviceKey string
	var incidentID string
	var evidenceKind string
	cmd := &cobra.Command{
		Use:   "ask <question>",
		Short: "Answer from retrieved evidence with citations",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			var results []domain.SearchResult
			var answer string
			var warning *retrieval.VectorWarning
			if incidentID != "" && evidenceKind == "" && serviceKey == "" {
				documents := retrieval.New(
					r.store,
					r.embedder,
					r.cfg.Retrieval.LexicalWeight,
					r.cfg.Retrieval.VectorWeight,
					r.cfg.Retrieval.Candidates,
				)
				assembler := investigation.New(
					r.store,
					r.store,
					documents,
					r.cfg.Catalog.WorkspaceID,
					r.cfg.Catalog.ProjectID,
				)
				service := investigation.NewAnswerService(
					assembler,
					r.store,
					r.generator,
					investigation.AnswerServiceConfig{
						WorkspaceID:     r.cfg.Catalog.WorkspaceID,
						ProjectID:       r.cfg.Catalog.ProjectID,
						Provider:        r.cfg.Models.Answer.Provider,
						Model:           r.cfg.Models.Answer.Model,
						MaxContextBytes: investigation.DefaultMaxAnswerContextBytes,
						Now:             time.Now,
						NewRecordID:     newRecordID,
					},
				)
				outcome, answerErr := service.Answer(
					cmd.Context(),
					investigation.AnswerRequest{
						IncidentID:    incidentID,
						Question:      args[0],
						RetrievalMode: mode,
						EvidenceLimit: limit,
					},
				)
				if answerErr != nil {
					return answerErr
				}
				results = outcome.Evidence
				answer = outcome.Record.Answer
				if outcome.Warning != nil && errors.As(outcome.Warning, &warning) {
					fmt.Fprintf(
						cmd.ErrOrStderr(),
						"warning: %v; answering with lexical static context\n",
						warning,
					)
				}
			} else {
				service, serviceErr := newRetrievalService(
					r,
					serviceKey,
					incidentID,
					evidenceKind,
				)
				if serviceErr != nil {
					return serviceErr
				}
				results, err = service.Search(cmd.Context(), args[0], mode, limit)
				if errors.As(err, &warning) {
					fmt.Fprintf(cmd.ErrOrStderr(), "warning: %v; answering from lexical results\n", warning)
				} else if err != nil {
					return err
				}
				if len(results) == 0 {
					return fmt.Errorf("no relevant evidence found; ingest documents, build the catalog, or capture telemetry first")
				}
				answer, err = r.generator.Generate(
					cmd.Context(),
					investigation.AnswerSystemPrompt,
					investigation.AnswerPrompt(args[0], results),
				)
				if err != nil {
					return err
				}
			}
			fmt.Fprintln(cmd.OutOrStdout(), answer)
			fmt.Fprintln(cmd.OutOrStdout(), "\nSources:")
			for i, result := range results {
				fmt.Fprintf(cmd.OutOrStdout(), "[%d] %s\n", i+1, sourceLabel(result))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&mode, "mode", "hybrid", "retrieval mode: lexical, vector, or hybrid")
	cmd.Flags().IntVarP(&limit, "limit", "n", 6, "maximum evidence chunks")
	cmd.Flags().StringVar(&serviceKey, "service", "", "filter projected evidence by service key")
	cmd.Flags().StringVar(&incidentID, "incident", "", "filter projected evidence by incident ID")
	cmd.Flags().StringVar(
		&evidenceKind,
		"evidence-kind",
		"",
		"filter evidence: document, service, signal, query, incident, observation, or remediation_issue",
	)
	return cmd
}

func newRetrievalService(
	r *runtime,
	serviceKey string,
	incidentID string,
	kindName string,
) (*retrieval.Service, error) {
	service := retrieval.New(
		r.store,
		r.embedder,
		r.cfg.Retrieval.LexicalWeight,
		r.cfg.Retrieval.VectorWeight,
		r.cfg.Retrieval.Candidates,
	)
	kind := domain.EvidenceKind(kindName)
	if kind == domain.EvidenceKindDocument {
		if serviceKey != "" || incidentID != "" {
			return nil, errors.New("document evidence cannot be filtered by service or incident")
		}
		return service, nil
	}
	if kind != "" && !kind.Valid() {
		return nil, fmt.Errorf(
			"invalid evidence kind %q; expected document, service, signal, query, incident, observation, or remediation_issue",
			kindName,
		)
	}
	includeDocuments := kind == "" && serviceKey == "" && incidentID == ""
	return service.WithEvidence(
		r.store,
		domain.EvidenceFilter{
			WorkspaceID: r.cfg.Catalog.WorkspaceID,
			ProjectID:   r.cfg.Catalog.ProjectID,
			ServiceKey:  serviceKey,
			IncidentID:  incidentID,
			Kind:        kind,
		},
		includeDocuments,
	), nil
}

func newStatsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "stats",
		Short: "Show local index statistics",
		RunE: func(cmd *cobra.Command, _ []string) error {
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			stats, err := r.store.Stats(cmd.Context())
			if err != nil {
				return err
			}
			fmt.Fprintf(
				cmd.OutOrStdout(),
				"Documents: %d\nChunks: %d\nEmbedded chunks: %d\nSearch evidence: %d\n",
				stats.Documents,
				stats.Chunks,
				stats.EmbeddedChunks,
				stats.SearchEvidence,
			)
			return nil
		},
	}
}

func newCatalogCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "catalog",
		Short: "Build and inspect the service, telemetry, and query catalog",
	}
	cmd.AddCommand(
		newCatalogBuildCommand(),
		newCatalogImportPrometheusCommand(),
		newCatalogListCommand(),
	)
	return cmd
}

type catalogBuildReport struct {
	WorkspaceID string `json:"workspaceId"`
	ProjectID   string `json:"projectId"`
	SourcePath  string `json:"sourcePath"`
	ContentHash string `json:"contentHash"`
	Services    int    `json:"services"`
	Signals     int    `json:"signals"`
	Queries     int    `json:"queries"`
}

func newCatalogBuildCommand() *cobra.Command {
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "build [manifest]",
		Short: "Reconcile the checked-in service manifest into the catalog",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()

			manifestPath := config.CatalogManifestPath(r.root, r.cfg)
			if len(args) == 1 {
				manifestPath = args[0]
			}
			snapshot, err := catalogpkg.LoadManifest(catalogpkg.LoadOptions{
				ProjectRoot:  r.root,
				ManifestPath: manifestPath,
				WorkspaceID:  r.cfg.Catalog.WorkspaceID,
				ProjectID:    r.cfg.Catalog.ProjectID,
				CapturedAt:   time.Now(),
			})
			if err != nil {
				return err
			}
			if err := persistCatalogSnapshot(cmd.Context(), r, snapshot); err != nil {
				return err
			}
			report := catalogBuildReport{
				WorkspaceID: snapshot.WorkspaceID,
				ProjectID:   snapshot.ProjectID,
				SourcePath:  snapshot.SourcePath,
				ContentHash: snapshot.ContentHash,
				Services:    len(snapshot.Services),
				Signals:     len(snapshot.Signals),
				Queries:     len(snapshot.Queries),
			}
			if outputJSON {
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(report)
			}
			fmt.Fprintf(
				cmd.OutOrStdout(),
				"Cataloged %d %s, %d %s, and %d %s from %s (%s/%s)\n",
				report.Services,
				plural(report.Services, "service", "services"),
				report.Signals,
				plural(report.Signals, "signal", "signals"),
				report.Queries,
				plural(report.Queries, "query", "queries"),
				report.SourcePath,
				report.WorkspaceID,
				report.ProjectID,
			)
			return nil
		},
	}
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func newCatalogImportPrometheusCommand() *cobra.Command {
	var serviceKey string
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "import-prometheus <rules.yml>",
		Short: "Import checked-in Prometheus alerting and recording rules",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(serviceKey) == "" {
				return errors.New("--service is required")
			}
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			snapshot, err := catalogprometheus.LoadRules(catalogprometheus.LoadOptions{
				ProjectRoot: r.root,
				Path:        args[0],
				WorkspaceID: r.cfg.Catalog.WorkspaceID,
				ProjectID:   r.cfg.Catalog.ProjectID,
				ServiceKey:  serviceKey,
				CapturedAt:  time.Now(),
			})
			if err != nil {
				return err
			}
			if err := persistCatalogSnapshot(cmd.Context(), r, snapshot); err != nil {
				return err
			}
			report := catalogBuildReport{
				WorkspaceID: snapshot.WorkspaceID,
				ProjectID:   snapshot.ProjectID,
				SourcePath:  snapshot.SourcePath,
				ContentHash: snapshot.ContentHash,
				Services:    len(snapshot.Services),
				Signals:     len(snapshot.Signals),
				Queries:     len(snapshot.Queries),
			}
			if outputJSON {
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(report)
			}
			fmt.Fprintf(
				cmd.OutOrStdout(),
				"Imported %d Prometheus rules and %d queries from %s for %s\n",
				report.Signals,
				report.Queries,
				report.SourcePath,
				serviceKey,
			)
			return nil
		},
	}
	cmd.Flags().StringVar(&serviceKey, "service", "", "service key associated with these rules")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func persistCatalogSnapshot(
	ctx context.Context,
	r *runtime,
	snapshot domain.CatalogSnapshot,
) error {
	if err := r.store.ReconcileCatalogSource(ctx, snapshot); err != nil {
		return err
	}
	return r.store.ReplaceEvidenceProjection(ctx, evidencepkg.Catalog(snapshot))
}

type catalogListOutput struct {
	WorkspaceID string                    `json:"workspaceId"`
	ProjectID   string                    `json:"projectId"`
	Services    []domain.Service          `json:"services"`
	Signals     []domain.SignalDefinition `json:"signals"`
	Queries     []domain.QueryDefinition  `json:"queries"`
}

func newCatalogListCommand() *cobra.Command {
	var outputJSON bool
	var serviceKey string
	var kindName string
	var languageName string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List cataloged services, telemetry signals, and queries",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()

			kind := domain.SignalKind(kindName)
			if kind != "" && !kind.Valid() {
				return fmt.Errorf("invalid signal kind %q; expected log, metric, span, or alert", kindName)
			}
			language := domain.QueryLanguage(languageName)
			if language != "" && !language.Valid() {
				return fmt.Errorf(
					"invalid query language %q; expected promql, logql, traceql, or jaeger",
					languageName,
				)
			}
			filter := domain.CatalogFilter{
				WorkspaceID: r.cfg.Catalog.WorkspaceID,
				ProjectID:   r.cfg.Catalog.ProjectID,
				ServiceKey:  serviceKey,
				Kind:        kind,
			}
			services, err := r.store.Services(cmd.Context(), filter)
			if err != nil {
				return err
			}
			signals, err := r.store.SignalDefinitions(cmd.Context(), filter)
			if err != nil {
				return err
			}
			queries, err := r.store.QueryDefinitions(cmd.Context(), domain.QueryFilter{
				WorkspaceID: filter.WorkspaceID,
				ProjectID:   filter.ProjectID,
				ServiceKey:  filter.ServiceKey,
				Language:    language,
			})
			if err != nil {
				return err
			}
			if services == nil {
				services = []domain.Service{}
			}
			if signals == nil {
				signals = []domain.SignalDefinition{}
			}
			if queries == nil {
				queries = []domain.QueryDefinition{}
			}
			output := catalogListOutput{
				WorkspaceID: filter.WorkspaceID,
				ProjectID:   filter.ProjectID,
				Services:    services,
				Signals:     signals,
				Queries:     queries,
			}
			if outputJSON {
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(output)
			}

			fmt.Fprintf(cmd.OutOrStdout(), "Catalog: %s/%s\n", output.WorkspaceID, output.ProjectID)
			fmt.Fprintf(cmd.OutOrStdout(), "Services (%d):\n", len(output.Services))
			for _, service := range output.Services {
				name := service.DisplayName
				if name == "" {
					name = service.Name
				}
				fmt.Fprintf(
					cmd.OutOrStdout(),
					"- %s  %s  (%s:%d-%d)\n",
					service.Key,
					name,
					service.Source.Path,
					service.Source.StartLine,
					service.Source.EndLine,
				)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Signals (%d):\n", len(output.Signals))
			for _, signal := range output.Signals {
				fmt.Fprintf(
					cmd.OutOrStdout(),
					"- %s  %s  service=%s  (%s:%d-%d)\n",
					signal.Kind,
					signal.Name,
					signal.ServiceKey,
					signal.Source.Path,
					signal.Source.StartLine,
					signal.Source.EndLine,
				)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Queries (%d):\n", len(output.Queries))
			for _, query := range output.Queries {
				fmt.Fprintf(
					cmd.OutOrStdout(),
					"- %s  %s  service=%s  (%s:%d-%d)\n",
					query.Language,
					query.Name,
					query.ServiceKey,
					query.Source.Path,
					query.Source.StartLine,
					query.Source.EndLine,
				)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	cmd.Flags().StringVar(&serviceKey, "service", "", "filter by service key")
	cmd.Flags().StringVar(&kindName, "kind", "", "filter signals by kind: log, metric, span, or alert")
	cmd.Flags().StringVar(
		&languageName,
		"language",
		"",
		"filter queries by language: promql, logql, traceql, or jaeger",
	)
	return cmd
}

func plural(count int, singular, plural string) string {
	if count == 1 {
		return singular
	}
	return plural
}

func newIncidentCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "incident",
		Short: "Manage incident lifecycles and their bounded observations",
	}
	cmd.AddCommand(
		newIncidentCreateCommand(),
		newIncidentListCommand(),
		newIncidentShowCommand(),
		newIncidentUpdateCommand(),
		newIncidentStatusCommand(),
		newIncidentHypothesisCommand(),
		newIncidentNoteCommand(),
		newIncidentCloseCommand(),
	)
	return cmd
}

func newIssueCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "issue",
		Short: "Inspect remediation issues recorded from investigations",
	}
	cmd.AddCommand(newIssueListCommand(), newIssueShowCommand())
	cmd.AddCommand(newIssueUpdateCommand(), newIssueCloseCommand())
	return cmd
}

func newIssueListCommand() *cobra.Command {
	var kindName string
	var statusName string
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List remediation issues in the configured workspace and project",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if kindName == "follow-up" {
				kindName = string(domain.RemediationIssueFollowUp)
			}
			kind := domain.RemediationIssueKind(kindName)
			if kind != "" && !kind.Valid() {
				return fmt.Errorf(
					"invalid issue kind %q; expected bug, task, follow-up, or problem",
					kindName,
				)
			}
			status := domain.RemediationIssueStatus(statusName)
			if status != "" && !status.Valid() {
				return fmt.Errorf(
					"invalid issue status %q; expected open or closed",
					statusName,
				)
			}
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			issues, err := r.store.RemediationIssues(
				cmd.Context(),
				domain.RemediationIssueFilter{
					WorkspaceID: r.cfg.Catalog.WorkspaceID,
					ProjectID:   r.cfg.Catalog.ProjectID,
					Kind:        kind,
					Status:      status,
				},
			)
			if err != nil {
				return err
			}
			if issues == nil {
				issues = []domain.RemediationIssue{}
			}
			if outputJSON {
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(issues)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Remediation issues (%d):\n", len(issues))
			for _, issue := range issues {
				fmt.Fprintf(
					cmd.OutOrStdout(),
					"- %s  %s  %s  %s\n",
					issue.ID,
					issue.Status,
					issue.Kind,
					issue.Title,
				)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(
		&kindName,
		"kind",
		"",
		"filter by kind: bug, task, follow-up, or problem",
	)
	cmd.Flags().StringVar(&statusName, "status", "", "filter by status: open or closed")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func newIssueShowCommand() *cobra.Command {
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "show <issue-id>",
		Short: "Show a remediation issue",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			issue, found, err := r.store.RemediationIssue(
				cmd.Context(),
				r.cfg.Catalog.WorkspaceID,
				r.cfg.Catalog.ProjectID,
				args[0],
			)
			if err != nil {
				return err
			}
			if !found {
				return fmt.Errorf("remediation issue %q was not found", args[0])
			}
			sessions, err := r.store.InvestigationSessionsForOutcome(
				cmd.Context(),
				issue.WorkspaceID,
				issue.ProjectID,
				domain.InvestigationOutcomeRemediationIssue,
				issue.ID,
			)
			if err != nil {
				return err
			}
			if sessions == nil {
				sessions = []domain.InvestigationSession{}
			}
			if outputJSON {
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(issueDetail{
					RemediationIssue: issue,
					Investigations:   sessions,
				})
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Issue: %s\n", issue.ID)
			fmt.Fprintf(cmd.OutOrStdout(), "Kind: %s\n", issue.Kind)
			fmt.Fprintf(cmd.OutOrStdout(), "Status: %s\n", issue.Status)
			fmt.Fprintf(cmd.OutOrStdout(), "Title: %s\n", issue.Title)
			if issue.Description != "" {
				fmt.Fprintf(cmd.OutOrStdout(), "Description: %s\n", issue.Description)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Investigations (%d):\n", len(sessions))
			for _, session := range sessions {
				fmt.Fprintf(
					cmd.OutOrStdout(),
					"- %s  %s  %s  updated=%s\n",
					session.ID,
					session.Status,
					session.Title,
					session.UpdatedAt.Format(time.RFC3339Nano),
				)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

type issueDetail struct {
	domain.RemediationIssue
	Investigations []domain.InvestigationSession `json:"investigations"`
}

func newIssueUpdateCommand() *cobra.Command {
	var kindName string
	var title string
	var description string
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "update <issue-id>",
		Short: "Update an open remediation issue",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var kind *domain.RemediationIssueKind
			if cmd.Flags().Changed("kind") {
				value, err := parseRemediationIssueKind(kindName)
				if err != nil {
					return err
				}
				kind = &value
			}
			var titleValue *string
			if cmd.Flags().Changed("title") {
				titleValue = &title
			}
			var descriptionValue *string
			if cmd.Flags().Changed("description") {
				descriptionValue = &description
			}
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			service := remediationpkg.NewService(
				r.store,
				remediationpkg.Config{
					WorkspaceID: r.cfg.Catalog.WorkspaceID,
					ProjectID:   r.cfg.Catalog.ProjectID,
					Now:         time.Now,
				},
			)
			result, err := service.Update(
				cmd.Context(),
				remediationpkg.UpdateRequest{
					ID:          args[0],
					Kind:        kind,
					Title:       titleValue,
					Description: descriptionValue,
				},
			)
			if err != nil {
				return err
			}
			return writeRemediationResult(cmd, result, outputJSON)
		},
	}
	cmd.Flags().StringVar(
		&kindName,
		"kind",
		"",
		"new kind: bug, task, follow-up, or problem",
	)
	cmd.Flags().StringVar(&title, "title", "", "new issue title")
	cmd.Flags().StringVar(
		&description,
		"description",
		"",
		"new issue description; may be empty",
	)
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func newIssueCloseCommand() *cobra.Command {
	var description string
	var endValue string
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "close <issue-id>",
		Short: "Close an open remediation issue",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var descriptionValue *string
			if cmd.Flags().Changed("description") {
				descriptionValue = &description
			}
			var closedAt *time.Time
			if strings.TrimSpace(endValue) != "" {
				value, err := parseTelemetryTime("--end", endValue)
				if err != nil {
					return err
				}
				closedAt = &value
			}
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			service := remediationpkg.NewService(
				r.store,
				remediationpkg.Config{
					WorkspaceID: r.cfg.Catalog.WorkspaceID,
					ProjectID:   r.cfg.Catalog.ProjectID,
					Now:         time.Now,
				},
			)
			result, err := service.Close(
				cmd.Context(),
				remediationpkg.CloseRequest{
					ID:          args[0],
					Description: descriptionValue,
					ClosedAt:    closedAt,
				},
			)
			if err != nil {
				return err
			}
			return writeRemediationResult(cmd, result, outputJSON)
		},
	}
	cmd.Flags().StringVar(
		&description,
		"description",
		"",
		"replace the issue description when closing",
	)
	cmd.Flags().StringVar(&endValue, "end", "", "RFC3339 close time; defaults to now")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func parseRemediationIssueKind(value string) (domain.RemediationIssueKind, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "follow-up" {
		value = string(domain.RemediationIssueFollowUp)
	}
	kind := domain.RemediationIssueKind(value)
	if !kind.Valid() {
		return "", fmt.Errorf(
			"invalid issue kind %q; expected bug, task, follow-up, or problem",
			value,
		)
	}
	return kind, nil
}

func writeRemediationResult(
	cmd *cobra.Command,
	result remediationpkg.Result,
	outputJSON bool,
) error {
	for _, warning := range result.Warnings {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", warning)
	}
	if outputJSON {
		encoder := json.NewEncoder(cmd.OutOrStdout())
		encoder.SetIndent("", "  ")
		return encoder.Encode(result)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Issue: %s\n", result.Issue.ID)
	fmt.Fprintf(cmd.OutOrStdout(), "Kind: %s\n", result.Issue.Kind)
	fmt.Fprintf(cmd.OutOrStdout(), "Status: %s\n", result.Issue.Status)
	fmt.Fprintf(cmd.OutOrStdout(), "Title: %s\n", result.Issue.Title)
	if result.Issue.Description != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "Description: %s\n", result.Issue.Description)
	}
	return nil
}

func newIncidentCreateCommand() *cobra.Command {
	var id string
	var summary string
	var severityName string
	var services []string
	var startValue string
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "create <title>",
		Short: "Create an investigating incident",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			startedAt := time.Now().UTC()
			var err error
			if strings.TrimSpace(startValue) != "" {
				startedAt, err = parseTelemetryTime("--start", startValue)
				if err != nil {
					return err
				}
			}
			if strings.TrimSpace(id) == "" {
				id, err = newIncidentID(startedAt)
				if err != nil {
					return err
				}
			}
			severity, err := parseIncidentSeverity(severityName)
			if err != nil {
				return err
			}
			affectedServices, err := incidentpkg.NormalizeAffectedServices(services)
			if err != nil {
				return err
			}
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			incident := domain.Incident{
				ID:               id,
				WorkspaceID:      r.cfg.Catalog.WorkspaceID,
				ProjectID:        r.cfg.Catalog.ProjectID,
				Status:           domain.IncidentStatusInvestigating,
				Severity:         severity,
				Title:            args[0],
				Summary:          summary,
				AffectedServices: affectedServices,
				StartedAt:        startedAt.UTC(),
				UpdatedAt:        startedAt.UTC(),
				StatusChangedAt:  startedAt.UTC(),
			}
			if err := r.store.CreateIncident(cmd.Context(), incident); err != nil {
				return err
			}
			if err := r.store.ReplaceEvidenceProjection(
				cmd.Context(),
				evidencepkg.Incident(incident),
			); err != nil {
				return err
			}
			return writeIncident(cmd, incident, outputJSON)
		},
	}
	cmd.Flags().StringVar(&id, "id", "", "incident ID; generated when omitted")
	cmd.Flags().StringVar(&summary, "summary", "", "initial incident summary")
	cmd.Flags().StringVar(
		&severityName,
		"severity",
		"",
		"severity: critical, high, medium, or low",
	)
	cmd.Flags().StringSliceVar(
		&services,
		"service",
		nil,
		"affected service reference; repeat to add more",
	)
	cmd.Flags().StringVar(&startValue, "start", "", "RFC3339 incident start; defaults to now")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func newIncidentListCommand() *cobra.Command {
	var statusName string
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List incidents in the configured workspace and project",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			status := domain.IncidentStatus(strings.ToLower(strings.TrimSpace(statusName)))
			if status != "" && !status.Valid() {
				return fmt.Errorf("invalid incident status %q", statusName)
			}
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			incidents, err := r.store.Incidents(cmd.Context(), domain.IncidentFilter{
				WorkspaceID: r.cfg.Catalog.WorkspaceID,
				ProjectID:   r.cfg.Catalog.ProjectID,
				Status:      status,
			})
			if err != nil {
				return err
			}
			if incidents == nil {
				incidents = []domain.Incident{}
			}
			if outputJSON {
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(incidents)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Incidents (%d):\n", len(incidents))
			for _, incident := range incidents {
				severity := ""
				if incident.Severity != "" {
					severity = "  severity=" + string(incident.Severity)
				}
				fmt.Fprintf(
					cmd.OutOrStdout(),
					"- %s  %s%s  %s  started=%s\n",
					incident.ID,
					incident.Status,
					severity,
					incident.Title,
					incident.StartedAt.Format(time.RFC3339Nano),
				)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&statusName, "status", "", "filter by lifecycle status")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func newIncidentUpdateCommand() *cobra.Command {
	var title string
	var summary string
	var severityName string
	var services []string
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "update <incident-id>",
		Short: "Update mutable fields on a non-terminal incident",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var titleValue *string
			if cmd.Flags().Changed("title") {
				titleValue = &title
			}
			var summaryValue *string
			if cmd.Flags().Changed("summary") {
				summaryValue = &summary
			}
			var severityValue *domain.IncidentSeverity
			if cmd.Flags().Changed("severity") {
				value, err := parseIncidentSeverity(severityName)
				if err != nil {
					return err
				}
				severityValue = &value
			}
			var serviceValues *[]string
			if cmd.Flags().Changed("service") {
				serviceValues = &services
			}
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			service := incidentpkg.NewService(
				r.store,
				incidentpkg.Config{
					WorkspaceID: r.cfg.Catalog.WorkspaceID,
					ProjectID:   r.cfg.Catalog.ProjectID,
					Now:         time.Now,
				},
			)
			result, err := service.Update(
				cmd.Context(),
				incidentpkg.UpdateRequest{
					ID:               args[0],
					Title:            titleValue,
					Summary:          summaryValue,
					Severity:         severityValue,
					AffectedServices: serviceValues,
				},
			)
			if err != nil {
				return err
			}
			return writeIncidentResult(cmd, result, outputJSON)
		},
	}
	cmd.Flags().StringVar(&title, "title", "", "new incident title")
	cmd.Flags().StringVar(&summary, "summary", "", "new incident summary; may be empty")
	cmd.Flags().StringVar(
		&severityName,
		"severity",
		"",
		"new severity: critical, high, medium, low, or empty",
	)
	cmd.Flags().StringSliceVar(
		&services,
		"service",
		nil,
		"replacement affected service reference; repeat to add more",
	)
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func newIncidentStatusCommand() *cobra.Command {
	var atValue string
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "status <incident-id> <status>",
		Short: "Transition an incident to another lifecycle status",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			status := domain.IncidentStatus(strings.ToLower(strings.TrimSpace(args[1])))
			if !status.Valid() {
				return fmt.Errorf("invalid incident status %q", args[1])
			}
			var changedAt *time.Time
			if strings.TrimSpace(atValue) != "" {
				value, err := parseTelemetryTime("--at", atValue)
				if err != nil {
					return err
				}
				changedAt = &value
			}
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			service := incidentpkg.NewService(
				r.store,
				incidentpkg.Config{
					WorkspaceID: r.cfg.Catalog.WorkspaceID,
					ProjectID:   r.cfg.Catalog.ProjectID,
					Now:         time.Now,
				},
			)
			result, err := service.Transition(cmd.Context(), incidentpkg.TransitionRequest{
				ID:     args[0],
				Status: status,
				At:     changedAt,
			})
			if err != nil {
				return err
			}
			return writeIncidentResult(cmd, result, outputJSON)
		},
	}
	cmd.Flags().StringVar(&atValue, "at", "", "RFC3339 transition time; defaults to now")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func newIncidentHypothesisCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "hypothesis",
		Short: "Record and assess evidence-backed incident hypotheses",
	}
	cmd.AddCommand(
		newIncidentHypothesisAddCommand(),
		newIncidentHypothesisListCommand(),
		newIncidentHypothesisUpdateCommand(),
	)
	return cmd
}

func newIncidentHypothesisAddCommand() *cobra.Command {
	var statusName string
	var rationale string
	var confidence float64
	var supporting []string
	var contradicting []string
	var authorTypeName string
	var author string
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "add <incident-id> <claim>",
		Short: "Add a structured hypothesis to a non-terminal incident",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			status, err := parseHypothesisStatus(statusName)
			if err != nil {
				return err
			}
			authorType, err := parseHypothesisAuthorType(authorTypeName)
			if err != nil {
				return err
			}
			supportingEvidence, err := parseHypothesisEvidence(supporting)
			if err != nil {
				return fmt.Errorf("parse --support: %w", err)
			}
			contradictingEvidence, err := parseHypothesisEvidence(contradicting)
			if err != nil {
				return fmt.Errorf("parse --contradict: %w", err)
			}
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			service := incidentpkg.NewService(r.store, incidentpkg.Config{
				WorkspaceID: r.cfg.Catalog.WorkspaceID,
				ProjectID:   r.cfg.Catalog.ProjectID,
				Now:         time.Now,
				NewRecordID: newRecordID,
			})
			result, err := service.CreateHypothesis(
				cmd.Context(),
				incidentpkg.CreateHypothesisRequest{
					IncidentID:            args[0],
					Status:                status,
					Claim:                 args[1],
					Rationale:             rationale,
					Confidence:            confidence,
					SupportingEvidence:    supportingEvidence,
					ContradictingEvidence: contradictingEvidence,
					AuthorType:            authorType,
					Author:                author,
				},
			)
			if err != nil {
				return err
			}
			return writeHypothesisResult(cmd, result, outputJSON)
		},
	}
	cmd.Flags().StringVar(&statusName, "status", string(domain.HypothesisStatusCandidate), "candidate, validated, invalidated, or inconclusive")
	cmd.Flags().StringVar(&rationale, "rationale", "", "assessment rationale")
	cmd.Flags().Float64Var(&confidence, "confidence", 0.5, "confidence from 0 to 1")
	cmd.Flags().StringSliceVar(&supporting, "support", nil, "supporting evidence as kind=evidence-id; repeat to add more")
	cmd.Flags().StringSliceVar(&contradicting, "contradict", nil, "contradicting evidence as kind=evidence-id; repeat to add more")
	cmd.Flags().StringVar(&authorTypeName, "author-type", string(domain.HypothesisAuthorOperator), "operator, agent, or system")
	cmd.Flags().StringVar(&author, "author", "", "optional author identifier")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func newIncidentHypothesisListCommand() *cobra.Command {
	var statusName string
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "list <incident-id>",
		Short: "List current hypotheses for an incident",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var status domain.HypothesisStatus
			var err error
			if strings.TrimSpace(statusName) != "" {
				status, err = parseHypothesisStatus(statusName)
				if err != nil {
					return err
				}
			}
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			hypotheses, err := r.store.IncidentHypotheses(
				cmd.Context(),
				domain.IncidentHypothesisFilter{
					WorkspaceID: r.cfg.Catalog.WorkspaceID,
					ProjectID:   r.cfg.Catalog.ProjectID,
					IncidentID:  args[0],
					Status:      status,
				},
			)
			if err != nil {
				return err
			}
			if hypotheses == nil {
				hypotheses = []domain.IncidentHypothesis{}
			}
			if outputJSON {
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(hypotheses)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Hypotheses (%d):\n", len(hypotheses))
			for _, hypothesis := range hypotheses {
				fmt.Fprintf(
					cmd.OutOrStdout(),
					"- %s  %s  confidence=%.2f  v%d  %s\n",
					hypothesis.ID,
					hypothesis.Status,
					hypothesis.Confidence,
					hypothesis.Version,
					hypothesis.Claim,
				)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&statusName, "status", "", "filter by hypothesis status")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func newIncidentHypothesisUpdateCommand() *cobra.Command {
	var statusName string
	var claim string
	var rationale string
	var confidence float64
	var supporting []string
	var contradicting []string
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "update <incident-id> <hypothesis-id>",
		Short: "Revise or assess an incident hypothesis",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			var status *domain.HypothesisStatus
			if cmd.Flags().Changed("status") {
				value, err := parseHypothesisStatus(statusName)
				if err != nil {
					return err
				}
				status = &value
			}
			var claimValue, rationaleValue *string
			if cmd.Flags().Changed("claim") {
				claimValue = &claim
			}
			if cmd.Flags().Changed("rationale") {
				rationaleValue = &rationale
			}
			var confidenceValue *float64
			if cmd.Flags().Changed("confidence") {
				confidenceValue = &confidence
			}
			var supportingEvidence, contradictingEvidence *[]domain.EvidenceReference
			if cmd.Flags().Changed("support") {
				value, err := parseHypothesisEvidence(supporting)
				if err != nil {
					return fmt.Errorf("parse --support: %w", err)
				}
				supportingEvidence = &value
			}
			if cmd.Flags().Changed("contradict") {
				value, err := parseHypothesisEvidence(contradicting)
				if err != nil {
					return fmt.Errorf("parse --contradict: %w", err)
				}
				contradictingEvidence = &value
			}
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			service := incidentpkg.NewService(r.store, incidentpkg.Config{
				WorkspaceID: r.cfg.Catalog.WorkspaceID,
				ProjectID:   r.cfg.Catalog.ProjectID,
				Now:         time.Now,
			})
			result, err := service.UpdateHypothesis(
				cmd.Context(),
				incidentpkg.UpdateHypothesisRequest{
					IncidentID:            args[0],
					ID:                    args[1],
					Status:                status,
					Claim:                 claimValue,
					Rationale:             rationaleValue,
					Confidence:            confidenceValue,
					SupportingEvidence:    supportingEvidence,
					ContradictingEvidence: contradictingEvidence,
				},
			)
			if err != nil {
				return err
			}
			return writeHypothesisResult(cmd, result, outputJSON)
		},
	}
	cmd.Flags().StringVar(&statusName, "status", "", "candidate, validated, invalidated, or inconclusive")
	cmd.Flags().StringVar(&claim, "claim", "", "replacement claim")
	cmd.Flags().StringVar(&rationale, "rationale", "", "replacement assessment rationale")
	cmd.Flags().Float64Var(&confidence, "confidence", 0, "replacement confidence from 0 to 1")
	cmd.Flags().StringSliceVar(&supporting, "support", nil, "replacement supporting evidence as kind=evidence-id")
	cmd.Flags().StringSliceVar(&contradicting, "contradict", nil, "replacement contradicting evidence as kind=evidence-id")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func newIncidentNoteCommand() *cobra.Command {
	var kindName string
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "note <incident-id> [text...]",
		Short: "Append an immutable timestamped note to a non-terminal incident",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			body := strings.TrimSpace(strings.Join(args[1:], " "))
			if body == "" {
				if terminalFile(cmd.InOrStdin()) {
					return errors.New("incident note body is required as an argument or stdin")
				}
				input, err := io.ReadAll(io.LimitReader(
					cmd.InOrStdin(),
					incidentpkg.MaxNoteBytes+1,
				))
				if err != nil {
					return fmt.Errorf("read incident note: %w", err)
				}
				if len(input) > incidentpkg.MaxNoteBytes {
					return errors.New("incident note body exceeds 64 KiB")
				}
				body = string(input)
			}
			kind, err := parseIncidentNoteKind(kindName)
			if err != nil {
				return err
			}
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			service := incidentpkg.NewService(
				r.store,
				incidentpkg.Config{
					WorkspaceID: r.cfg.Catalog.WorkspaceID,
					ProjectID:   r.cfg.Catalog.ProjectID,
					Now:         time.Now,
					NewRecordID: newRecordID,
				},
			)
			result, err := service.AddNote(
				cmd.Context(),
				incidentpkg.NoteRequest{
					IncidentID: args[0],
					Kind:       kind,
					Body:       body,
				},
			)
			if err != nil {
				return err
			}
			return writeIncidentNoteResult(cmd, result, outputJSON)
		},
	}
	cmd.Flags().StringVar(
		&kindName,
		"kind",
		string(domain.IncidentNoteObservation),
		"note kind: observation, decision, mitigation, or action",
	)
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

type incidentDetail struct {
	Incident       domain.Incident               `json:"incident"`
	Events         []domain.IncidentEvent        `json:"events"`
	Hypotheses     []domain.IncidentHypothesis   `json:"hypotheses"`
	Notes          []domain.IncidentNote         `json:"notes"`
	Investigations []domain.InvestigationSession `json:"investigations"`
	Observations   []domain.ObservationWindow    `json:"observations"`
	Answers        []domain.IncidentAnswer       `json:"answers"`
}

func newIncidentShowCommand() *cobra.Command {
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "show <incident-id>",
		Short: "Show an incident and its bounded observations",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			incident, found, err := r.store.Incident(
				cmd.Context(),
				r.cfg.Catalog.WorkspaceID,
				r.cfg.Catalog.ProjectID,
				args[0],
			)
			if err != nil {
				return err
			}
			if !found {
				return fmt.Errorf("incident %q was not found", args[0])
			}
			events, err := r.store.IncidentEvents(
				cmd.Context(),
				domain.IncidentEventFilter{
					WorkspaceID: incident.WorkspaceID,
					ProjectID:   incident.ProjectID,
					IncidentID:  incident.ID,
				},
			)
			if err != nil {
				return err
			}
			if events == nil {
				events = []domain.IncidentEvent{}
			}
			hypotheses, err := r.store.IncidentHypotheses(
				cmd.Context(),
				domain.IncidentHypothesisFilter{
					WorkspaceID: incident.WorkspaceID,
					ProjectID:   incident.ProjectID,
					IncidentID:  incident.ID,
				},
			)
			if err != nil {
				return err
			}
			if hypotheses == nil {
				hypotheses = []domain.IncidentHypothesis{}
			}
			notes, err := r.store.IncidentNotes(
				cmd.Context(),
				incident.WorkspaceID,
				incident.ProjectID,
				incident.ID,
			)
			if err != nil {
				return err
			}
			if notes == nil {
				notes = []domain.IncidentNote{}
			}
			observations, err := r.store.ObservationWindows(
				cmd.Context(),
				domain.ObservationFilter{
					WorkspaceID: incident.WorkspaceID,
					ProjectID:   incident.ProjectID,
					IncidentID:  incident.ID,
				},
			)
			if err != nil {
				return err
			}
			if observations == nil {
				observations = []domain.ObservationWindow{}
			}
			answers, err := r.store.IncidentAnswers(
				cmd.Context(),
				domain.IncidentAnswerFilter{
					WorkspaceID: incident.WorkspaceID,
					ProjectID:   incident.ProjectID,
					IncidentID:  incident.ID,
				},
			)
			if err != nil {
				return err
			}
			if answers == nil {
				answers = []domain.IncidentAnswer{}
			}
			sessions, err := r.store.InvestigationSessions(
				cmd.Context(),
				domain.InvestigationSessionFilter{
					WorkspaceID: incident.WorkspaceID,
					ProjectID:   incident.ProjectID,
					IncidentID:  incident.ID,
				},
			)
			if err != nil {
				return err
			}
			if sessions == nil {
				sessions = []domain.InvestigationSession{}
			}
			outcomeSessions, err := r.store.InvestigationSessionsForOutcome(
				cmd.Context(),
				incident.WorkspaceID,
				incident.ProjectID,
				domain.InvestigationOutcomeIncident,
				incident.ID,
			)
			if err != nil {
				return err
			}
			sessions = mergeInvestigationSessions(sessions, outcomeSessions)
			if outputJSON {
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(incidentDetail{
					Incident:       incident,
					Events:         events,
					Hypotheses:     hypotheses,
					Notes:          notes,
					Investigations: sessions,
					Observations:   observations,
					Answers:        answers,
				})
			}
			if err := writeIncident(cmd, incident, false); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Events (%d):\n", len(events))
			for _, event := range events {
				fmt.Fprintf(
					cmd.OutOrStdout(),
					"- %d  %s  %s  %s\n",
					event.Sequence,
					event.OccurredAt.Format(time.RFC3339Nano),
					event.Type,
					strings.TrimSpace(string(event.Payload)),
				)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Hypotheses (%d):\n", len(hypotheses))
			for _, hypothesis := range hypotheses {
				fmt.Fprintf(
					cmd.OutOrStdout(),
					"- %s  %s  confidence=%.2f  v%d  %s\n",
					hypothesis.ID,
					hypothesis.Status,
					hypothesis.Confidence,
					hypothesis.Version,
					hypothesis.Claim,
				)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Notes (%d):\n", len(notes))
			for _, note := range notes {
				fmt.Fprintf(
					cmd.OutOrStdout(),
					"- %s  %s  %s  %s\n",
					note.CreatedAt.Format(time.RFC3339Nano),
					note.Kind,
					note.ID,
					note.Body,
				)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Investigations (%d):\n", len(sessions))
			for _, session := range sessions {
				fmt.Fprintf(
					cmd.OutOrStdout(),
					"- %s  %s  %s  updated=%s\n",
					session.ID,
					session.Status,
					session.Title,
					session.UpdatedAt.Format(time.RFC3339Nano),
				)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Observations (%d):\n", len(observations))
			for _, observation := range observations {
				fmt.Fprintf(
					cmd.OutOrStdout(),
					"- %s  provider=%s  service=%s  window=%s..%s\n",
					observation.ID,
					observation.Provider,
					observation.ServiceKey,
					observation.StartTime.Format(time.RFC3339Nano),
					observation.EndTime.Format(time.RFC3339Nano),
				)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Answers (%d):\n", len(answers))
			for _, answer := range answers {
				fmt.Fprintf(
					cmd.OutOrStdout(),
					"- %s  created=%s  evidence=%d  observations=%d\n",
					answer.ID,
					answer.CreatedAt.Format(time.RFC3339Nano),
					len(answer.Evidence),
					len(answer.ObservationIDs),
				)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func mergeInvestigationSessions(
	first []domain.InvestigationSession,
	second []domain.InvestigationSession,
) []domain.InvestigationSession {
	seen := make(map[string]struct{}, len(first)+len(second))
	merged := make([]domain.InvestigationSession, 0, len(first)+len(second))
	for _, sessions := range [][]domain.InvestigationSession{first, second} {
		for _, session := range sessions {
			if _, exists := seen[session.ID]; exists {
				continue
			}
			seen[session.ID] = struct{}{}
			merged = append(merged, session)
		}
	}
	return merged
}

func newIncidentCloseCommand() *cobra.Command {
	var summary string
	var endValue string
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "close <incident-id>",
		Short: "Close a resolved or post-incident incident",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			closedAt := time.Now().UTC()
			var err error
			if strings.TrimSpace(endValue) != "" {
				closedAt, err = parseTelemetryTime("--end", endValue)
				if err != nil {
					return err
				}
			}
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			incident, err := r.store.CloseIncident(
				cmd.Context(),
				r.cfg.Catalog.WorkspaceID,
				r.cfg.Catalog.ProjectID,
				args[0],
				summary,
				closedAt.UTC(),
			)
			if err != nil {
				return err
			}
			notes, err := r.store.IncidentNotes(
				cmd.Context(),
				incident.WorkspaceID,
				incident.ProjectID,
				incident.ID,
			)
			if err != nil {
				return err
			}
			if err := r.store.ReplaceEvidenceProjection(
				cmd.Context(),
				evidencepkg.Incident(incident, notes...),
			); err != nil {
				return err
			}
			return writeIncident(cmd, incident, outputJSON)
		},
	}
	cmd.Flags().StringVar(&summary, "summary", "", "final summary; preserves the current summary when omitted")
	cmd.Flags().StringVar(&endValue, "end", "", "RFC3339 close time; defaults to now")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func writeIncident(cmd *cobra.Command, incident domain.Incident, outputJSON bool) error {
	if outputJSON {
		encoder := json.NewEncoder(cmd.OutOrStdout())
		encoder.SetIndent("", "  ")
		return encoder.Encode(incident)
	}
	fmt.Fprintf(
		cmd.OutOrStdout(),
		"Incident: %s\nStatus: %s\nTitle: %s\nStarted: %s\n",
		incident.ID,
		incident.Status,
		incident.Title,
		incident.StartedAt.Format(time.RFC3339Nano),
	)
	fmt.Fprintf(cmd.OutOrStdout(), "Status changed: %s\n", incident.StatusChangedAt.Format(time.RFC3339Nano))
	if incident.Severity != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "Severity: %s\n", incident.Severity)
	}
	if len(incident.AffectedServices) > 0 {
		fmt.Fprintf(
			cmd.OutOrStdout(),
			"Affected services: %s\n",
			strings.Join(incident.AffectedServices, ", "),
		)
	}
	if incident.ClosedAt != nil {
		fmt.Fprintf(cmd.OutOrStdout(), "Closed: %s\n", incident.ClosedAt.Format(time.RFC3339Nano))
	}
	if incident.Summary != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "Summary: %s\n", incident.Summary)
	}
	return nil
}

func writeIncidentResult(
	cmd *cobra.Command,
	result incidentpkg.Result,
	outputJSON bool,
) error {
	for _, warning := range result.Warnings {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", warning)
	}
	if outputJSON {
		encoder := json.NewEncoder(cmd.OutOrStdout())
		encoder.SetIndent("", "  ")
		return encoder.Encode(result)
	}
	return writeIncident(cmd, result.Incident, false)
}

func writeIncidentNoteResult(
	cmd *cobra.Command,
	result incidentpkg.NoteResult,
	outputJSON bool,
) error {
	for _, warning := range result.Warnings {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", warning)
	}
	if outputJSON {
		encoder := json.NewEncoder(cmd.OutOrStdout())
		encoder.SetIndent("", "  ")
		return encoder.Encode(result)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Incident: %s\n", result.Incident.ID)
	fmt.Fprintf(cmd.OutOrStdout(), "Note: %s\n", result.Note.ID)
	fmt.Fprintf(cmd.OutOrStdout(), "Kind: %s\n", result.Note.Kind)
	fmt.Fprintf(
		cmd.OutOrStdout(),
		"Created: %s\n",
		result.Note.CreatedAt.Format(time.RFC3339Nano),
	)
	fmt.Fprintf(cmd.OutOrStdout(), "Body: %s\n", result.Note.Body)
	return nil
}

func parseIncidentSeverity(value string) (domain.IncidentSeverity, error) {
	severity := domain.IncidentSeverity(strings.ToLower(strings.TrimSpace(value)))
	if severity != "" && !severity.Valid() {
		return "", fmt.Errorf(
			"invalid incident severity %q; expected critical, high, medium, low, or empty",
			value,
		)
	}
	return severity, nil
}

func parseIncidentNoteKind(value string) (domain.IncidentNoteKind, error) {
	kind := domain.IncidentNoteKind(strings.ToLower(strings.TrimSpace(value)))
	if !kind.Valid() {
		return "", fmt.Errorf(
			"invalid incident note kind %q; expected observation, decision, mitigation, or action",
			value,
		)
	}
	return kind, nil
}

func parseHypothesisStatus(value string) (domain.HypothesisStatus, error) {
	status := domain.HypothesisStatus(strings.ToLower(strings.TrimSpace(value)))
	if !status.Valid() {
		return "", fmt.Errorf(
			"invalid hypothesis status %q; expected candidate, validated, invalidated, or inconclusive",
			value,
		)
	}
	return status, nil
}

func parseHypothesisAuthorType(value string) (domain.HypothesisAuthorType, error) {
	authorType := domain.HypothesisAuthorType(strings.ToLower(strings.TrimSpace(value)))
	if !authorType.Valid() {
		return "", fmt.Errorf(
			"invalid hypothesis author type %q; expected operator, agent, or system",
			value,
		)
	}
	return authorType, nil
}

func parseHypothesisEvidence(values []string) ([]domain.EvidenceReference, error) {
	references := make([]domain.EvidenceReference, 0, len(values))
	for _, value := range values {
		kindName, evidenceID, found := strings.Cut(value, "=")
		kind := domain.EvidenceKind(strings.ToLower(strings.TrimSpace(kindName)))
		evidenceID = strings.TrimSpace(evidenceID)
		if !found || evidenceID == "" ||
			(kind != domain.EvidenceKindDocument && !kind.Valid()) {
			return nil, fmt.Errorf(
				"invalid evidence reference %q; expected kind=evidence-id",
				value,
			)
		}
		references = append(references, domain.EvidenceReference{
			EvidenceID: evidenceID,
			Kind:       kind,
		})
	}
	return references, nil
}

func writeHypothesisResult(
	cmd *cobra.Command,
	result incidentpkg.HypothesisResult,
	outputJSON bool,
) error {
	if outputJSON {
		encoder := json.NewEncoder(cmd.OutOrStdout())
		encoder.SetIndent("", "  ")
		return encoder.Encode(result)
	}
	hypothesis := result.Hypothesis
	fmt.Fprintf(cmd.OutOrStdout(), "Hypothesis: %s\n", hypothesis.ID)
	fmt.Fprintf(cmd.OutOrStdout(), "Incident: %s\n", hypothesis.IncidentID)
	fmt.Fprintf(cmd.OutOrStdout(), "Version: %d\n", hypothesis.Version)
	fmt.Fprintf(cmd.OutOrStdout(), "Status: %s\n", hypothesis.Status)
	fmt.Fprintf(cmd.OutOrStdout(), "Confidence: %.2f\n", hypothesis.Confidence)
	fmt.Fprintf(cmd.OutOrStdout(), "Claim: %s\n", hypothesis.Claim)
	if hypothesis.Rationale != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "Rationale: %s\n", hypothesis.Rationale)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Supporting evidence: %d\n", len(hypothesis.SupportingEvidence))
	fmt.Fprintf(cmd.OutOrStdout(), "Contradicting evidence: %d\n", len(hypothesis.ContradictingEvidence))
	return nil
}

func newIncidentID(startedAt time.Time) (string, error) {
	return newRecordID("incident", startedAt)
}

func newRecordID(prefix string, createdAt time.Time) (string, error) {
	random := make([]byte, 4)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("generate %s ID: %w", prefix, err)
	}
	return prefix + "-" +
		createdAt.UTC().Format("20060102T150405Z") +
		"-" + hex.EncodeToString(random), nil
}

func newTelemetryCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "telemetry",
		Short: "Capture and inspect bounded telemetry evidence",
	}
	cmd.AddCommand(
		newTelemetryJaegerCommand(),
		newTelemetryLokiCommand(),
		newTelemetryPrometheusCommand(),
		newTelemetryReplayCommand(),
		newTelemetryShowCommand(),
		newTelemetryTempoCommand(),
	)
	return cmd
}

func newTelemetryReplayCommand() *cobra.Command {
	var serviceKey string
	var startValue string
	var endValue string
	var incidentID string
	var observationID string
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "replay <jsonl>",
		Short: "Aggregate a bounded JSONL telemetry fixture into an observation",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(serviceKey) == "" {
				return errors.New("--service is required")
			}
			start, err := parseTelemetryTime("--start", startValue)
			if err != nil {
				return err
			}
			end, err := parseTelemetryTime("--end", endValue)
			if err != nil {
				return err
			}

			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()

			source := telemetryjsonl.New(r.root, args[0])
			observation, err := source.CaptureWindow(
				cmd.Context(),
				telemetry.TimeWindow{Start: start, End: end},
				telemetry.Filter{ServiceKey: serviceKey},
			)
			if err != nil {
				return err
			}
			observation, err = persistObservation(
				cmd.Context(),
				r,
				observation,
				incidentID,
				observationID,
			)
			if err != nil {
				return err
			}

			return writeStoredObservation(cmd, observation, outputJSON)
		},
	}
	cmd.Flags().StringVar(&serviceKey, "service", "", "service key to capture")
	cmd.Flags().StringVar(&startValue, "start", "", "inclusive RFC3339 window start")
	cmd.Flags().StringVar(&endValue, "end", "", "inclusive RFC3339 window end")
	cmd.Flags().StringVar(&incidentID, "incident", "", "optional incident ID")
	cmd.Flags().StringVar(&observationID, "id", "", "override the deterministic observation ID")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write the stored observation as JSON")
	return cmd
}

func newTelemetryPrometheusCommand() *cobra.Command {
	var queryName string
	var serviceKey string
	var startValue string
	var endValue string
	var stepValue string
	var incidentID string
	var observationID string
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "query-prometheus",
		Short: "Capture a cataloged PromQL query over a bounded time window",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(queryName) == "" {
				return errors.New("--query is required")
			}
			if strings.TrimSpace(serviceKey) == "" {
				return errors.New("--service is required")
			}
			start, err := parseTelemetryTime("--start", startValue)
			if err != nil {
				return err
			}
			end, err := parseTelemetryTime("--end", endValue)
			if err != nil {
				return err
			}
			step, err := time.ParseDuration(stepValue)
			if err != nil {
				return fmt.Errorf("parse --step as a duration: %w", err)
			}

			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			observation, err := newLiveQueryService(r).Prometheus(
				cmd.Context(),
				telemetryquery.LiveQueryRequest{
					QueryName:  queryName,
					ServiceKey: serviceKey,
					Window:     telemetry.TimeWindow{Start: start, End: end},
					Step:       step,
				},
			)
			if err != nil {
				return err
			}
			observation, err = persistObservation(
				cmd.Context(),
				r,
				observation,
				incidentID,
				observationID,
			)
			if err != nil {
				return err
			}
			return writeStoredObservation(cmd, observation, outputJSON)
		},
	}
	cmd.Flags().StringVar(&queryName, "query", "", "exact cataloged PromQL query name or ID")
	cmd.Flags().StringVar(&serviceKey, "service", "", "service key to capture")
	cmd.Flags().StringVar(&startValue, "start", "", "inclusive RFC3339 window start")
	cmd.Flags().StringVar(&endValue, "end", "", "inclusive RFC3339 window end")
	cmd.Flags().StringVar(&stepValue, "step", "30s", "Prometheus range-query resolution")
	cmd.Flags().StringVar(&incidentID, "incident", "", "optional incident ID")
	cmd.Flags().StringVar(&observationID, "id", "", "override the deterministic observation ID")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write the stored observation as JSON")
	return cmd
}

func newTelemetryLokiCommand() *cobra.Command {
	var queryName string
	var serviceKey string
	var startValue string
	var endValue string
	var limit int
	var incidentID string
	var observationID string
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "query-loki",
		Short: "Capture a cataloged LogQL query over a bounded time window",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(queryName) == "" {
				return errors.New("--query is required")
			}
			if strings.TrimSpace(serviceKey) == "" {
				return errors.New("--service is required")
			}
			start, err := parseTelemetryTime("--start", startValue)
			if err != nil {
				return err
			}
			end, err := parseTelemetryTime("--end", endValue)
			if err != nil {
				return err
			}
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			observation, err := newLiveQueryService(r).Loki(
				cmd.Context(),
				telemetryquery.LiveQueryRequest{
					QueryName:  queryName,
					ServiceKey: serviceKey,
					Window:     telemetry.TimeWindow{Start: start, End: end},
					Limit:      limit,
				},
			)
			if err != nil {
				return err
			}
			observation, err = persistObservation(
				cmd.Context(),
				r,
				observation,
				incidentID,
				observationID,
			)
			if err != nil {
				return err
			}
			return writeStoredObservation(cmd, observation, outputJSON)
		},
	}
	cmd.Flags().StringVar(&queryName, "query", "", "exact cataloged LogQL query name or ID")
	cmd.Flags().StringVar(&serviceKey, "service", "", "service key to capture")
	cmd.Flags().StringVar(&startValue, "start", "", "inclusive RFC3339 window start")
	cmd.Flags().StringVar(&endValue, "end", "", "inclusive RFC3339 window end")
	cmd.Flags().IntVar(&limit, "limit", 1000, "maximum Loki log entries to return")
	cmd.Flags().StringVar(&incidentID, "incident", "", "optional incident ID")
	cmd.Flags().StringVar(&observationID, "id", "", "override the deterministic observation ID")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write the stored observation as JSON")
	return cmd
}

func newTelemetryTempoCommand() *cobra.Command {
	return newTelemetryTraceCommand(
		"query-tempo",
		"Capture a cataloged TraceQL query over a bounded time window",
		"exact cataloged TraceQL query name or ID",
		func(
			ctx context.Context,
			service *telemetryquery.LiveQueryService,
			request telemetryquery.LiveQueryRequest,
		) (domain.ObservationWindow, error) {
			return service.Tempo(ctx, request)
		},
	)
}

func newTelemetryJaegerCommand() *cobra.Command {
	return newTelemetryTraceCommand(
		"query-jaeger",
		"Capture a cataloged Jaeger trace query over a bounded time window",
		"exact cataloged Jaeger query name or ID",
		func(
			ctx context.Context,
			service *telemetryquery.LiveQueryService,
			request telemetryquery.LiveQueryRequest,
		) (domain.ObservationWindow, error) {
			return service.Jaeger(ctx, request)
		},
	)
}

func newTelemetryTraceCommand(
	use string,
	short string,
	queryUsage string,
	run func(
		context.Context,
		*telemetryquery.LiveQueryService,
		telemetryquery.LiveQueryRequest,
	) (domain.ObservationWindow, error),
) *cobra.Command {
	var queryName string
	var serviceKey string
	var startValue string
	var endValue string
	var limit int
	var incidentID string
	var observationID string
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(queryName) == "" {
				return errors.New("--query is required")
			}
			if strings.TrimSpace(serviceKey) == "" {
				return errors.New("--service is required")
			}
			start, err := parseTelemetryTime("--start", startValue)
			if err != nil {
				return err
			}
			end, err := parseTelemetryTime("--end", endValue)
			if err != nil {
				return err
			}
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			observation, err := run(
				cmd.Context(),
				newLiveQueryService(r),
				telemetryquery.LiveQueryRequest{
					QueryName:  queryName,
					ServiceKey: serviceKey,
					Window:     telemetry.TimeWindow{Start: start, End: end},
					Limit:      limit,
				},
			)
			if err != nil {
				return err
			}
			observation, err = persistObservation(
				cmd.Context(),
				r,
				observation,
				incidentID,
				observationID,
			)
			if err != nil {
				return err
			}
			return writeStoredObservation(cmd, observation, outputJSON)
		},
	}
	cmd.Flags().StringVar(&queryName, "query", "", queryUsage)
	cmd.Flags().StringVar(&serviceKey, "service", "", "service key to capture")
	cmd.Flags().StringVar(&startValue, "start", "", "inclusive RFC3339 window start")
	cmd.Flags().StringVar(&endValue, "end", "", "inclusive RFC3339 window end")
	cmd.Flags().IntVar(&limit, "limit", 50, "maximum compact trace references to return")
	cmd.Flags().StringVar(&incidentID, "incident", "", "optional incident ID")
	cmd.Flags().StringVar(&observationID, "id", "", "override the deterministic observation ID")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write the stored observation as JSON")
	return cmd
}

func newLiveQueryService(r *runtime) *telemetryquery.LiveQueryService {
	prometheusConfig := r.cfg.Observability.Prometheus
	lokiConfig := r.cfg.Observability.Loki
	tempoConfig := r.cfg.Observability.Tempo
	jaegerConfig := r.cfg.Observability.Jaeger
	return telemetryquery.NewLiveQueryService(
		r.store,
		telemetryquery.LiveQueryConfig{
			WorkspaceID:     r.cfg.Catalog.WorkspaceID,
			ProjectID:       r.cfg.Catalog.ProjectID,
			PrometheusURL:   prometheusConfig.URL,
			PrometheusToken: os.Getenv(prometheusConfig.BearerTokenEnvironmentVariable),
			LokiURL:         lokiConfig.URL,
			LokiAuth: telemetryloki.Authentication{
				BearerToken: os.Getenv(lokiConfig.BearerTokenEnvironmentVariable),
				TenantID:    os.Getenv(lokiConfig.TenantIDEnvironmentVariable),
				Username:    os.Getenv(lokiConfig.UsernameEnvironmentVariable),
				Password:    os.Getenv(lokiConfig.PasswordEnvironmentVariable),
			},
			TempoURL: tempoConfig.URL,
			TempoAuth: telemetrytempo.Authentication{
				BearerToken: os.Getenv(tempoConfig.BearerTokenEnvironmentVariable),
				TenantID:    os.Getenv(tempoConfig.TenantIDEnvironmentVariable),
			},
			JaegerURL:   jaegerConfig.URL,
			JaegerToken: os.Getenv(jaegerConfig.BearerTokenEnvironmentVariable),
		},
	)
}

func persistObservation(
	ctx context.Context,
	r *runtime,
	observation domain.ObservationWindow,
	incidentID string,
	observationID string,
) (domain.ObservationWindow, error) {
	observation.WorkspaceID = r.cfg.Catalog.WorkspaceID
	observation.ProjectID = r.cfg.Catalog.ProjectID
	observation.IncidentID = incidentID
	if incidentID != "" {
		incident, found, err := r.store.Incident(
			ctx,
			observation.WorkspaceID,
			observation.ProjectID,
			incidentID,
		)
		if err != nil {
			return domain.ObservationWindow{}, err
		}
		if !found {
			return domain.ObservationWindow{}, fmt.Errorf(
				"incident %q was not found; create it before capture",
				incidentID,
			)
		}
		if !incident.Status.Active() {
			return domain.ObservationWindow{}, fmt.Errorf(
				"incident %q is %s; telemetry can only be attached to active incidents",
				incidentID,
				incident.Status,
			)
		}
	}
	if strings.TrimSpace(observationID) != "" {
		observation.ID = observationID
	}
	definitions, err := r.store.SignalDefinitions(ctx, domain.CatalogFilter{
		WorkspaceID: observation.WorkspaceID,
		ProjectID:   observation.ProjectID,
		ServiceKey:  observation.ServiceKey,
	})
	if err != nil {
		return domain.ObservationWindow{}, err
	}
	telemetry.AlignCatalog(&observation, definitions)
	if err := r.store.PutObservationWindow(ctx, observation); err != nil {
		return domain.ObservationWindow{}, err
	}
	if err := r.store.ReplaceEvidenceProjection(
		ctx,
		evidencepkg.Observation(observation),
	); err != nil {
		return domain.ObservationWindow{}, err
	}
	return observation, nil
}

func writeStoredObservation(
	cmd *cobra.Command,
	observation domain.ObservationWindow,
	outputJSON bool,
) error {
	if outputJSON {
		encoder := json.NewEncoder(cmd.OutOrStdout())
		encoder.SetIndent("", "  ")
		return encoder.Encode(observation)
	}
	fmt.Fprintf(
		cmd.OutOrStdout(),
		"Stored observation %s for %s (%s to %s)\n%s\n",
		observation.ID,
		observation.ServiceKey,
		observation.StartTime.Format(time.RFC3339Nano),
		observation.EndTime.Format(time.RFC3339Nano),
		observation.Summary,
	)
	if len(observation.UnmatchedSignals) > 0 {
		fmt.Fprintf(
			cmd.OutOrStdout(),
			"Unmatched catalog signals: %s\n",
			strings.Join(observation.UnmatchedSignals, ", "),
		)
	}
	return nil
}

func newTelemetryShowCommand() *cobra.Command {
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "show <observation-id>",
		Short: "Show a stored bounded telemetry observation",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()

			observation, found, err := r.store.ObservationWindow(
				cmd.Context(),
				r.cfg.Catalog.WorkspaceID,
				r.cfg.Catalog.ProjectID,
				args[0],
			)
			if err != nil {
				return err
			}
			if !found {
				return fmt.Errorf("observation %q was not found in %s/%s", args[0], r.cfg.Catalog.WorkspaceID, r.cfg.Catalog.ProjectID)
			}
			if outputJSON {
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(observation)
			}
			fmt.Fprintf(
				cmd.OutOrStdout(),
				"Observation: %s\nService: %s\nProvider: %s\nWindow: %s to %s\n%s\n",
				observation.ID,
				observation.ServiceKey,
				observation.Provider,
				observation.StartTime.Format(time.RFC3339Nano),
				observation.EndTime.Format(time.RFC3339Nano),
				observation.Summary,
			)
			fmt.Fprintf(
				cmd.OutOrStdout(),
				"Evidence: %d representative logs, %d metric series, %d trace references\n",
				len(observation.RepresentativeLogs),
				len(observation.MetricSummaries),
				len(observation.TraceReferences),
			)
			if len(observation.UnmatchedSignals) > 0 {
				fmt.Fprintf(
					cmd.OutOrStdout(),
					"Unmatched catalog signals: %s\n",
					strings.Join(observation.UnmatchedSignals, ", "),
				)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func parseTelemetryTime(flagName, value string) (time.Time, error) {
	if strings.TrimSpace(value) == "" {
		return time.Time{}, fmt.Errorf("%s is required", flagName)
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse %s as RFC3339: %w", flagName, err)
	}
	return parsed, nil
}

func printModelStatus(cmd *cobra.Command, purpose, configured string, available []string) {
	for _, candidate := range available {
		if candidate == configured {
			fmt.Fprintf(cmd.OutOrStdout(), "ok  %-9s %s\n", purpose, configured)
			return
		}
	}
	fmt.Fprintf(cmd.OutOrStdout(), "warn %-9s %s is not accessible\n", purpose, configured)
}

func printResults(cmd *cobra.Command, results []domain.SearchResult, full bool) {
	if len(results) == 0 {
		fmt.Fprintln(cmd.OutOrStdout(), "No results.")
		return
	}
	for i, result := range results {
		fmt.Fprintf(cmd.OutOrStdout(), "%d. ", i+1)
		if result.EvidenceKind != "" {
			fmt.Fprintf(cmd.OutOrStdout(), "[%s] ", result.EvidenceKind)
		}
		fmt.Fprintf(cmd.OutOrStdout(), "%s  score=%.6f", sourceLabel(result), result.Score)
		if result.LexicalRank > 0 || result.VectorRank > 0 {
			fmt.Fprintf(cmd.OutOrStdout(), "  lexical=%d vector=%d", result.LexicalRank, result.VectorRank)
		}
		fmt.Fprintln(cmd.OutOrStdout())
		text := result.Content
		if !full && len(text) > 360 {
			text = text[:360] + "..."
		}
		fmt.Fprintln(cmd.OutOrStdout(), indent(text, "   "))
	}
}

func sourceLabel(result domain.SearchResult) string {
	if result.Path != "" && result.StartLine > 0 {
		return fmt.Sprintf("%s:%d-%d", result.Path, result.StartLine, result.EndLine)
	}
	if result.SourceURL != "" {
		return result.SourceURL
	}
	if result.Path != "" {
		return result.Path
	}
	return result.ChunkID
}

func indent(value, prefix string) string {
	return prefix + strings.ReplaceAll(value, "\n", "\n"+prefix)
}
