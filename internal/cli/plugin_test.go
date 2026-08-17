package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/niuguy/opslens/internal/config"
	"github.com/niuguy/opslens/internal/mcp"
)

func TestCLIPluginLifecycleAndMultiInspect(t *testing.T) {
	project := t.TempDir()
	registry := filepath.Join(t.TempDir(), "plugins.json")
	t.Setenv("OPSLENS_PLUGIN_REGISTRY", registry)
	t.Setenv("GO_WANT_CLI_PLUGIN_HELPER", "1")
	runCLICommand(t, "init", project)
	chdirForTest(t, project)

	manifestOne := writeCLIPluginManifest(t, project, "cli-test")
	manifestTwo := writeCLIPluginManifest(t, project, "cli-test-two")
	if output := runCLICommand(t, "plugin", "validate", manifestOne); !strings.Contains(output, "valid") {
		t.Fatalf("unexpected validate output: %s", output)
	}
	runCLICommand(t, "plugin", "add", manifestOne)
	runCLICommand(t, "plugin", "add", manifestTwo)

	inspect := runCLICommand(
		t,
		"plugin", "inspect", "cli-test", "cli-test-two",
	)
	if !strings.Contains(inspect, "cli-test@1.0.0") ||
		!strings.Contains(inspect, "cli-test-two@1.0.0") {
		t.Fatalf("multi-plugin inspect omitted details:\n%s", inspect)
	}
	doctor := runCLICommand(t, "plugin", "doctor", "--all")
	if !strings.Contains(doctor, "cli_test__inspect") ||
		!strings.Contains(doctor, "cli_test_two__inspect") {
		t.Fatalf("unexpected doctor output:\n%s", doctor)
	}

	runCLICommand(t, "plugin", "enable", "cli-test", "cli-test-two")
	cfg, root, err := config.Load(project)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Plugins.Enabled) != 2 {
		t.Fatalf("plugins not enabled: %+v", cfg.Plugins)
	}
	r, err := openRuntime(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	tools, err := newInvestigationTools(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool)
	for _, tool := range tools {
		seen[tool.Definition().Name] = true
	}
	if !seen["cli_test__inspect"] || !seen["cli_test_two__inspect"] {
		t.Fatalf("enabled plugin tools were not registered: %+v", seen)
	}

	runCLICommand(t, "plugin", "disable", "cli-test-two")
	cfg, _, err = config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Plugins.Enabled) != 1 || cfg.Plugins.Enabled[0] != "cli-test" {
		t.Fatalf("plugin was not disabled: %+v", cfg.Plugins.Enabled)
	}
}

func TestProjectConfigCannotEnablePluginWithoutUserGrant(t *testing.T) {
	project := t.TempDir()
	registry := filepath.Join(t.TempDir(), "plugins.json")
	t.Setenv("OPSLENS_PLUGIN_REGISTRY", registry)
	t.Setenv("GO_WANT_CLI_PLUGIN_HELPER", "1")
	runCLICommand(t, "init", project)
	chdirForTest(t, project)
	manifest := writeCLIPluginManifest(t, project, "ungranted")
	runCLICommand(t, "plugin", "add", manifest)

	cfg, root, err := config.Load(project)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Plugins.Enabled = []string{"ungranted"}
	if err := config.Save(root, cfg); err != nil {
		t.Fatal(err)
	}
	r, err := openRuntime(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	if _, err := newInvestigationTools(t.Context(), r); err == nil ||
		!strings.Contains(err.Error(), "no user-level grant") {
		t.Fatalf("expected project grant rejection, got %v", err)
	}
}

func TestCLIPluginHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_CLI_PLUGIN_HELPER") != "1" {
		return
	}
	server := mcp.NewServer("cli-helper", "1.0.0", []mcp.Tool{
		{
			Name:        "inspect",
			Description: "Inspect CLI plugin test evidence.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
			ReadOnly:    true,
			Execute: func(context.Context, json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{"status":"ok"}`), nil
			},
		},
	})
	if err := server.Serve(context.Background(), os.Stdin, os.Stdout, os.Stderr); err != nil {
		os.Exit(2)
	}
	os.Exit(0)
}

func writeCLIPluginManifest(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name+".plugin.json")
	command, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{
		"apiVersion": "opslens.dev/v1alpha1",
		"kind":       "Plugin",
		"metadata": map[string]string{
			"name": name, "version": "1.0.0",
		},
		"spec": map[string]any{
			"transport": map[string]any{
				"type":    "mcp-stdio",
				"command": command,
				"args":    []string{"-test.run=TestCLIPluginHelperProcess", "--"},
			},
			"permissions": map[string]any{
				"sideEffects": []string{"read"},
				"environment": []string{"GO_WANT_CLI_PLUGIN_HELPER"},
			},
			"tools": map[string]any{"allow": []string{"inspect"}},
			"limits": map[string]int{
				"startupTimeoutSeconds": 3,
				"callTimeoutSeconds":    5,
				"maxOutputBytes":        65536,
			},
		},
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
