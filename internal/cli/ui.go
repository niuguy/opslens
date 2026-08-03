package cli

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"

	"github.com/niuguy/opslens/internal/config"
	storesqlite "github.com/niuguy/opslens/internal/store/sqlite"
	"github.com/niuguy/opslens/internal/webui"
	"github.com/spf13/cobra"
)

func newUICommand() *cobra.Command {
	var host string
	var port int
	var noOpen bool
	cmd := &cobra.Command{
		Use:   "ui",
		Short: "Browse investigations and operational context in a local web UI",
		Long: `Open a read-only local web interface for the current OpsLens project.

The UI lists investigation histories, incidents, remediation issues, playbooks,
and catalog context from the same project-local state used by the CLI. It binds
only to a loopback address and does not require a model API key.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if port < 0 || port > 65535 {
				return errors.New("--port must be between 0 and 65535")
			}
			if err := validateUILoopbackHost(host); err != nil {
				return err
			}
			cwd, err := os.Getwd()
			if err != nil {
				return err
			}
			cfg, root, err := config.Load(cwd)
			if err != nil {
				return err
			}
			if cfg.Storage.Driver != "sqlite" {
				return fmt.Errorf("web UI storage driver %q is not supported yet", cfg.Storage.Driver)
			}
			database, err := storesqlite.Open(config.DatabasePath(root, cfg))
			if err != nil {
				return err
			}
			defer database.Close()
			if err := database.Migrate(cmd.Context()); err != nil {
				return err
			}
			server, err := webui.New(webui.Config{
				ProjectName: cfg.Project.Name,
				ProjectRoot: root,
				WorkspaceID: cfg.Catalog.WorkspaceID,
				ProjectID:   cfg.Catalog.ProjectID,
				Store:       database,
			})
			if err != nil {
				return err
			}
			listener, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
			if err != nil {
				return fmt.Errorf("start web UI listener: %w", err)
			}
			defer listener.Close()
			address := listener.Addr().String()
			url := "http://" + address
			fmt.Fprintf(cmd.OutOrStdout(), "OpsLens UI: %s\nPress Ctrl+C to stop.\n", url)
			if !noOpen {
				if err := webui.OpenBrowser(url); err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s; open %s manually\n", err, url)
				}
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			return server.Serve(ctx, listener)
		},
	}
	cmd.Flags().StringVar(&host, "host", "127.0.0.1", "loopback address to bind")
	cmd.Flags().IntVar(&port, "port", 0, "local port; 0 selects an available port")
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "print the URL without opening a browser")
	return cmd
}

func validateUILoopbackHost(host string) error {
	trimmed := strings.TrimSpace(host)
	if strings.EqualFold(trimmed, "localhost") {
		return nil
	}
	ip := net.ParseIP(strings.Trim(trimmed, "[]"))
	if ip == nil || !ip.IsLoopback() {
		return errors.New("--host must be a loopback address such as 127.0.0.1, ::1, or localhost")
	}
	return nil
}
