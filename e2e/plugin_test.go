package e2e_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/investigation"
	"github.com/niuguy/opslens/internal/testutil"
)

func TestOpsLensBinaryExternalPluginInvestigation(t *testing.T) {
	repoRoot := repositoryRoot(t)
	buildDirectory := t.TempDir()
	opslensBinary := filepath.Join(buildDirectory, "opslens")
	pluginBinary := filepath.Join(buildDirectory, "opslens-plugin-example")
	buildE2EBinary(t, repoRoot, opslensBinary, "./cmd/opslens")
	buildE2EBinary(t, repoRoot, pluginBinary, "./examples/plugins/example")

	fakeOpenAI := testutil.NewOpenAIServer()
	defer fakeOpenAI.Close()
	project := createE2EProject(t)
	registryPath := filepath.Join(t.TempDir(), "plugins.json")
	environment := environmentWith("OPENAI_API_KEY", testutil.TestAPIKey)
	environment = replaceEnvironment(
		environment,
		"OPSLENS_PLUGIN_REGISTRY",
		registryPath,
	)
	runBinary(t, opslensBinary, repoRoot, environment, "init", project)
	configureE2EProviders(t, project, fakeOpenAI.URL(), "", "")

	manifestPath := writeE2EPluginManifest(t, t.TempDir(), pluginBinary)
	validateOutput := runBinary(
		t,
		opslensBinary,
		project,
		environment,
		"plugin", "validate", manifestPath,
	)
	if !strings.Contains(validateOutput, "example@0.1.0") {
		t.Fatalf("unexpected plugin validation output:\n%s", validateOutput)
	}
	runBinary(t, opslensBinary, project, environment, "plugin", "add", manifestPath)
	doctorOutput := runBinary(
		t,
		opslensBinary,
		project,
		environment,
		"plugin", "doctor", "example",
	)
	if !strings.Contains(doctorOutput, "example__inspect_example") {
		t.Fatalf("plugin doctor did not discover namespaced tool:\n%s", doctorOutput)
	}
	runBinary(t, opslensBinary, project, environment, "plugin", "enable", "example")
	inspectOutput := runBinary(
		t,
		opslensBinary,
		project,
		environment,
		"plugin", "inspect", "example",
	)
	if !strings.Contains(inspectOutput, "example@0.1.0 (enabled)") {
		t.Fatalf("plugin inspect did not show project enablement:\n%s", inspectOutput)
	}

	mcpOutput := runBinaryWithInput(
		t,
		opslensBinary,
		project,
		environment,
		strings.Join([]string{
			`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
			`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		}, "\n")+"\n",
		"mcp",
	)
	if !strings.Contains(mcpOutput, `"name":"example__inspect_example"`) ||
		!strings.Contains(mcpOutput, `"readOnlyHint":true`) {
		t.Fatalf("OpsLens MCP bridge omitted plugin tool:\n%s", mcpOutput)
	}

	investigationJSON := runBinary(
		t,
		opslensBinary,
		project,
		environment,
		"inv", "--json",
		"exercise external plugin e2e for checkout; use the example plugin and report its observed evidence",
	)
	var result struct {
		Session domain.InvestigationSession `json:"session"`
		Run     investigation.RunResult     `json:"run"`
	}
	if err := json.Unmarshal([]byte(investigationJSON), &result); err != nil {
		t.Fatalf("decode plugin investigation: %v\n%s", err, investigationJSON)
	}
	if result.Run.StopReason != "complete" ||
		result.Run.ToolCalls != 1 ||
		!strings.Contains(result.Run.Text, testutil.TestPluginAnswer) {
		t.Fatalf("unexpected plugin investigation: %+v", result)
	}

	detailJSON := runBinary(
		t,
		opslensBinary,
		project,
		environment,
		"inv", "show", result.Session.ID, "--json",
	)
	var detail struct {
		ToolExecutions []domain.InvestigationToolExecution `json:"toolExecutions"`
	}
	if err := json.Unmarshal([]byte(detailJSON), &detail); err != nil {
		t.Fatalf("decode plugin investigation detail: %v\n%s", err, detailJSON)
	}
	if len(detail.ToolExecutions) != 1 {
		t.Fatalf("plugin execution was not audited: %+v", detail.ToolExecutions)
	}
	execution := detail.ToolExecutions[0]
	var pluginArguments struct {
		Subject string `json:"subject"`
	}
	if err := json.Unmarshal(execution.Arguments, &pluginArguments); err != nil {
		t.Fatalf("decode plugin arguments: %v", err)
	}
	var pluginResult struct {
		Summary string `json:"summary"`
		Source  struct {
			Provider string `json:"provider"`
		} `json:"source"`
	}
	if err := json.Unmarshal(execution.Result, &pluginResult); err != nil {
		t.Fatalf("decode plugin result: %v", err)
	}
	if execution.ToolName != "example__inspect_example" ||
		execution.Status != domain.ToolExecutionSucceeded ||
		execution.SideEffect != domain.ToolSideEffectRead ||
		pluginArguments.Subject != "checkout" ||
		pluginResult.Summary != "Example plugin inspected checkout" ||
		pluginResult.Source.Provider != "example" {
		t.Fatalf("unexpected audited plugin execution: %+v", execution)
	}

	exportJSON := runBinary(
		t,
		opslensBinary,
		project,
		environment,
		"export", result.Session.ID, "--json",
	)
	if !strings.Contains(exportJSON, "example__inspect_example") ||
		!strings.Contains(exportJSON, "Example plugin inspected checkout") {
		t.Fatalf("plugin evidence was omitted from export:\n%s", exportJSON)
	}
}

func buildE2EBinary(t *testing.T, repoRoot, output, packagePath string) {
	t.Helper()
	build := exec.Command("go", "build", "-trimpath", "-o", output, packagePath)
	build.Dir = repoRoot
	if combined, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", packagePath, err, combined)
	}
}

func writeE2EPluginManifest(t *testing.T, directory, executable string) string {
	t.Helper()
	manifest := map[string]any{
		"apiVersion": "opslens.dev/v1alpha1",
		"kind":       "Plugin",
		"metadata": map[string]string{
			"name": "example", "version": "0.1.0",
		},
		"spec": map[string]any{
			"transport": map[string]string{
				"type": "mcp-stdio", "command": executable,
			},
			"permissions": map[string]any{
				"sideEffects": []string{"read"},
				"environment": []string{},
			},
			"tools":        map[string]any{"allow": []string{"inspect_example"}},
			"capabilities": []string{"example.inspect"},
			"limits": map[string]int{
				"startupTimeoutSeconds": 3,
				"callTimeoutSeconds":    15,
				"maxOutputBytes":        65536,
			},
		},
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "plugin.json")
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func replaceEnvironment(environment []string, name, value string) []string {
	prefix := name + "="
	result := make([]string, 0, len(environment)+1)
	for _, entry := range environment {
		if !strings.HasPrefix(entry, prefix) {
			result = append(result, entry)
		}
	}
	return append(result, prefix+value)
}
