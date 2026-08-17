package e2e_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpsLensBinaryAWSCLIPlugin(t *testing.T) {
	repoRoot := repositoryRoot(t)
	buildDirectory := t.TempDir()
	opslensBinary := filepath.Join(buildDirectory, "opslens")
	pluginBinary := filepath.Join(buildDirectory, "opslens-plugin-aws")
	fakeAWSBinary := filepath.Join(buildDirectory, "aws")
	buildE2EBinary(t, repoRoot, opslensBinary, "./cmd/opslens")
	buildE2EBinary(t, repoRoot, pluginBinary, "./examples/plugins/aws")
	buildE2EBinary(t, repoRoot, fakeAWSBinary, "./e2e/testdata/fakeaws")

	project := createE2EProject(t)
	registryPath := filepath.Join(t.TempDir(), "plugins.json")
	environment := replaceEnvironment(os.Environ(), "OPSLENS_PLUGIN_REGISTRY", registryPath)
	environment = replaceEnvironment(
		environment,
		"PATH",
		buildDirectory+string(os.PathListSeparator)+os.Getenv("PATH"),
	)
	runBinary(t, opslensBinary, repoRoot, environment, "init", project)

	manifestPath := writeE2EAWSManifest(t, t.TempDir(), pluginBinary)
	validateOutput := runBinary(
		t, opslensBinary, project, environment, "plugin", "validate", manifestPath,
	)
	if !strings.Contains(validateOutput, "aws@0.1.0") {
		t.Fatalf("unexpected AWS plugin validation output:\n%s", validateOutput)
	}
	runBinary(t, opslensBinary, project, environment, "plugin", "add", manifestPath)
	doctorOutput := runBinary(
		t, opslensBinary, project, environment, "plugin", "doctor", "aws",
	)
	for _, toolName := range []string{
		"aws__get_caller_identity",
		"aws__describe_instances",
		"aws__filter_log_events",
		"aws__get_metric_statistics",
	} {
		if !strings.Contains(doctorOutput, toolName) {
			t.Fatalf("AWS plugin doctor omitted %s:\n%s", toolName, doctorOutput)
		}
	}
	runBinary(t, opslensBinary, project, environment, "plugin", "enable", "aws")

	mcpOutput := runBinaryWithInput(
		t,
		opslensBinary,
		project,
		environment,
		strings.Join([]string{
			`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
			`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
			`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"aws__get_caller_identity","arguments":{"region":"eu-west-1"}}}`,
			`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"aws__filter_log_events","arguments":{"region":"eu-west-1","logGroupName":"/aws/lambda/checkout","startTime":"2026-08-17T09:00:00Z","endTime":"2026-08-17T10:00:00Z","filterPattern":"timeout","limit":10}}}`,
		}, "\n")+"\n",
		"mcp",
	)
	for _, expected := range []string{
		`"name":"aws__get_caller_identity"`,
		`"name":"aws__filter_log_events"`,
		`"readOnlyHint":true`,
		`"Account":"123456789012"`,
		`"message":"checkout dependency timeout"`,
		`"provider":"aws"`,
	} {
		if !strings.Contains(mcpOutput, expected) {
			t.Fatalf("AWS plugin E2E output omitted %s:\n%s", expected, mcpOutput)
		}
	}
}

func writeE2EAWSManifest(t *testing.T, directory, executable string) string {
	t.Helper()
	manifest := map[string]any{
		"apiVersion": "opslens.dev/v1alpha1",
		"kind":       "Plugin",
		"metadata": map[string]string{
			"name": "aws", "version": "0.1.0",
		},
		"spec": map[string]any{
			"transport": map[string]string{
				"type": "mcp-stdio", "command": executable,
			},
			"permissions": map[string]any{
				"sideEffects": []string{"read"},
				"environment": []string{"HOME"},
			},
			"tools": map[string]any{"allow": []string{
				"get_caller_identity", "describe_instances",
				"filter_log_events", "get_metric_statistics",
			}},
			"capabilities": []string{
				"aws.identity", "aws.ec2.read",
				"aws.cloudwatch.logs.read", "aws.cloudwatch.metrics.read",
			},
			"limits": map[string]int{
				"startupTimeoutSeconds": 5,
				"callTimeoutSeconds":    20,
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
