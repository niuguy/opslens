package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/niuguy/opslens/internal/config"
	pluginpkg "github.com/niuguy/opslens/internal/plugin"
	"github.com/spf13/cobra"
)

func newPluginCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "plugin",
		Short: "Manage trusted external investigation plugins",
		Long: `Manage local MCP-stdio plugins used by investigations.

Registering a plugin trusts the current manifest and executable checksums.
Enabling it is a separate project-local decision. Plugins execute with the
operator's OS permissions; manifest limits are not an OS sandbox.`,
	}
	cmd.AddCommand(
		newPluginValidateCommand(),
		newPluginAddCommand(),
		newPluginListCommand(),
		newPluginInspectCommand(),
		newPluginDoctorCommand(),
		newPluginEnableCommand(),
		newPluginDisableCommand(),
	)
	return cmd
}

func newPluginValidateCommand() *cobra.Command {
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "validate <manifest>",
		Short: "Validate a plugin manifest without executing it",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			manifest, err := pluginpkg.LoadManifest(args[0])
			if err != nil {
				return err
			}
			if outputJSON {
				return writePluginJSON(cmd, manifest)
			}
			fmt.Fprintf(
				cmd.OutOrStdout(),
				"valid  %s  %s@%s  tools=%d\n",
				manifest.Path(),
				manifest.Metadata.Name,
				manifest.Metadata.Version,
				len(manifest.Spec.Tools.Allow),
			)
			return nil
		},
	}
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func newPluginAddCommand() *cobra.Command {
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "add <manifest>",
		Short: "Trust a local plugin manifest and executable",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openPluginStore()
			if err != nil {
				return err
			}
			registration, err := store.Add(args[0], time.Now())
			if err != nil {
				return err
			}
			if outputJSON {
				return writePluginJSON(cmd, registration)
			}
			fmt.Fprintf(
				cmd.OutOrStdout(),
				"Trusted plugin %s@%s\nManifest: %s\nExecutable: %s\nRegistry: %s\n",
				registration.Name,
				registration.Version,
				registration.ManifestPath,
				registration.ExecutablePath,
				store.Path(),
			)
			fmt.Fprintf(
				cmd.OutOrStdout(),
				"Next: opslens plugin doctor %s\n      opslens plugin enable %s\n",
				registration.Name,
				registration.Name,
			)
			return nil
		},
	}
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func newPluginListCommand() *cobra.Command {
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List trusted plugins and project enablement",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, err := openPluginStore()
			if err != nil {
				return err
			}
			enabled := currentEnabledPlugins()
			type item struct {
				pluginpkg.Registration
				Enabled bool `json:"enabled"`
			}
			items := make([]item, 0, len(store.Plugins))
			for _, name := range store.Names() {
				items = append(items, item{
					Registration: store.Plugins[name],
					Enabled:      enabled[name],
				})
			}
			if outputJSON {
				return writePluginJSON(cmd, items)
			}
			if len(items) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No trusted plugins.")
				return nil
			}
			for _, entry := range items {
				status := "disabled"
				if entry.Enabled {
					status = "enabled"
				}
				fmt.Fprintf(
					cmd.OutOrStdout(),
					"%-20s %-12s %s\n",
					entry.Name+"@"+entry.Version,
					status,
					entry.ManifestPath,
				)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func newPluginInspectCommand() *cobra.Command {
	var all bool
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "inspect [plugin...]",
		Short: "Inspect one or more trusted plugins without executing them",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openPluginStore()
			if err != nil {
				return err
			}
			names, err := selectedPluginNames(store, args, all)
			if err != nil {
				return err
			}
			type detail struct {
				Manifest     pluginpkg.Manifest     `json:"manifest"`
				Registration pluginpkg.Registration `json:"registration"`
				Enabled      bool                   `json:"enabled"`
			}
			enabled := currentEnabledPlugins()
			details := make([]detail, 0, len(names))
			for _, name := range names {
				installed, err := store.Verify(name)
				if err != nil {
					return err
				}
				details = append(details, detail{
					Manifest:     installed.Manifest,
					Registration: installed.Registration,
					Enabled:      enabled[name],
				})
			}
			if outputJSON {
				return writePluginJSON(cmd, details)
			}
			for index, entry := range details {
				if index > 0 {
					fmt.Fprintln(cmd.OutOrStdout())
				}
				status := "disabled"
				if entry.Enabled {
					status = "enabled"
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%s@%s (%s)\n", entry.Manifest.Metadata.Name, entry.Manifest.Metadata.Version, status)
				fmt.Fprintf(cmd.OutOrStdout(), "  manifest: %s\n", entry.Registration.ManifestPath)
				fmt.Fprintf(cmd.OutOrStdout(), "  executable: %s\n", entry.Registration.ExecutablePath)
				fmt.Fprintf(cmd.OutOrStdout(), "  tools: %s\n", strings.Join(entry.Manifest.Spec.Tools.Allow, ", "))
				fmt.Fprintf(cmd.OutOrStdout(), "  capabilities: %s\n", strings.Join(entry.Manifest.Spec.Capabilities, ", "))
				fmt.Fprintf(cmd.OutOrStdout(), "  environment: %s\n", strings.Join(entry.Manifest.Spec.Permissions.Environment, ", "))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "inspect every trusted plugin")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func newPluginDoctorCommand() *cobra.Command {
	var all bool
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "doctor [plugin...]",
		Short: "Start plugins and validate their MCP tools",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openPluginStore()
			if err != nil {
				return err
			}
			names, err := selectedPluginNames(store, args, all)
			if err != nil {
				return err
			}
			type result struct {
				Name  string   `json:"name"`
				Tools []string `json:"tools"`
			}
			results := make([]result, 0, len(names))
			for _, name := range names {
				installed, err := store.Verify(name)
				if err != nil {
					return err
				}
				tools, err := pluginpkg.NewProvider(installed).Tools(cmd.Context())
				if err != nil {
					return fmt.Errorf("plugin %s: %w", name, err)
				}
				toolNames := make([]string, 0, len(tools))
				for _, tool := range tools {
					toolNames = append(toolNames, tool.Definition().Name)
				}
				results = append(results, result{Name: name, Tools: toolNames})
			}
			if outputJSON {
				return writePluginJSON(cmd, results)
			}
			for _, result := range results {
				fmt.Fprintf(cmd.OutOrStdout(), "ok  %-20s %s\n", result.Name, strings.Join(result.Tools, ", "))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "check every trusted plugin")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	return cmd
}

func newPluginEnableCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "enable <plugin...>",
		Short: "Enable trusted plugins for the current project",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openPluginStore()
			if err != nil {
				return err
			}
			for _, name := range args {
				if _, err := store.Verify(name); err != nil {
					return err
				}
			}
			cfg, root, err := config.Load(".")
			if err != nil {
				return err
			}
			cfg.Plugins.Enabled = mergePluginNames(cfg.Plugins.Enabled, args)
			if err := store.SetProjectEnabled(root, cfg.Plugins.Enabled); err != nil {
				return err
			}
			if err := config.Save(root, cfg); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Enabled plugins: %s\n", strings.Join(cfg.Plugins.Enabled, ", "))
			return nil
		},
	}
}

func newPluginDisableCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "disable <plugin...>",
		Short: "Disable plugins for the current project",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, root, err := config.Load(".")
			if err != nil {
				return err
			}
			remove := make(map[string]struct{}, len(args))
			for _, name := range args {
				remove[name] = struct{}{}
			}
			var enabled []string
			for _, name := range cfg.Plugins.Enabled {
				if _, found := remove[name]; !found {
					enabled = append(enabled, name)
				}
			}
			cfg.Plugins.Enabled = enabled
			store, err := openPluginStore()
			if err != nil {
				return err
			}
			if err := store.SetProjectEnabled(root, enabled); err != nil {
				return err
			}
			if err := config.Save(root, cfg); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Enabled plugins: %s\n", strings.Join(enabled, ", "))
			return nil
		},
	}
}

func openPluginStore() (*pluginpkg.Store, error) {
	path, err := pluginpkg.DefaultRegistryPath()
	if err != nil {
		return nil, err
	}
	return pluginpkg.OpenStore(path)
}

func selectedPluginNames(
	store *pluginpkg.Store,
	args []string,
	all bool,
) ([]string, error) {
	if all && len(args) > 0 {
		return nil, errors.New("plugin names cannot be combined with --all")
	}
	if all {
		args = store.Names()
	}
	if len(args) == 0 {
		return nil, errors.New("provide at least one plugin name or use --all")
	}
	seen := make(map[string]struct{}, len(args))
	var result []string
	for _, name := range args {
		if _, duplicate := seen[name]; duplicate {
			continue
		}
		seen[name] = struct{}{}
		result = append(result, name)
	}
	sort.Strings(result)
	return result, nil
}

func currentEnabledPlugins() map[string]bool {
	result := make(map[string]bool)
	cwd, err := os.Getwd()
	if err != nil {
		return result
	}
	cfg, root, err := config.Load(cwd)
	if err != nil {
		return result
	}
	store, err := openPluginStore()
	if err != nil {
		return result
	}
	for _, name := range cfg.Plugins.Enabled {
		result[name] = store.ProjectAllows(root, name)
	}
	return result
}

func mergePluginNames(existing, additions []string) []string {
	set := make(map[string]struct{}, len(existing)+len(additions))
	for _, name := range existing {
		set[name] = struct{}{}
	}
	for _, name := range additions {
		set[name] = struct{}{}
	}
	result := make([]string, 0, len(set))
	for name := range set {
		result = append(result, name)
	}
	sort.Strings(result)
	return result
}

func writePluginJSON(cmd *cobra.Command, value any) error {
	encoder := json.NewEncoder(cmd.OutOrStdout())
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
