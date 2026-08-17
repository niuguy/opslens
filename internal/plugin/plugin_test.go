package plugin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/mcp"
)

func TestManifestValidationAndDefaults(t *testing.T) {
	path := writeTestManifest(t, t.TempDir(), os.Args[0], nil)
	manifest, err := LoadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Metadata.Name != "test-plugin" ||
		manifest.Spec.Limits.StartupTimeoutSeconds != 3 ||
		manifest.Spec.Limits.CallTimeoutSeconds != 15 ||
		manifest.Spec.Limits.MaxOutputBytes != 64*1024 {
		t.Fatalf("unexpected manifest defaults: %+v", manifest)
	}
}

func TestManifestRejectsUnknownFieldsAndWriteEffects(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "plugin.json")
	data := validManifestJSON(os.Args[0], nil)
	data = strings.Replace(data, `"version":"1.0.0"`, `"version":"1.0.0","unknown":true`, 1)
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadManifest(path); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("expected unknown field error, got %v", err)
	}
	data = strings.Replace(
		validManifestJSON(os.Args[0], nil),
		`"sideEffects":["read"]`,
		`"sideEffects":["write"]`,
		1,
	)
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadManifest(path); err == nil || !strings.Contains(err.Error(), "read side effect") {
		t.Fatalf("expected side effect error, got %v", err)
	}
}

func TestStorePinsManifestAndExecutableChecksums(t *testing.T) {
	dir := t.TempDir()
	path := writeTestManifest(t, dir, os.Args[0], nil)
	store, err := OpenStore(filepath.Join(dir, "registry.json"))
	if err != nil {
		t.Fatal(err)
	}
	registration, err := store.Add(path, time.Unix(100, 0))
	if err != nil {
		t.Fatal(err)
	}
	if registration.ManifestSHA256 == "" || registration.ExecutableSHA256 == "" {
		t.Fatalf("checksums were not recorded: %+v", registration)
	}
	if _, err := store.Verify("test-plugin"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Verify("test-plugin"); err == nil ||
		!strings.Contains(err.Error(), "manifest changed") {
		t.Fatalf("expected checksum error, got %v", err)
	}
}

func TestProviderDiscoversAndExecutesNamespacedTool(t *testing.T) {
	dir := t.TempDir()
	path := writeTestManifest(
		t,
		dir,
		os.Args[0],
		[]string{"-test.run=TestPluginHelperProcess", "--"},
	)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data = []byte(strings.Replace(
		string(data),
		`"environment":[]`,
		`"environment":["GO_WANT_OPSLENS_PLUGIN_HELPER"]`,
		1,
	))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GO_WANT_OPSLENS_PLUGIN_HELPER", "1")
	store, err := OpenStore(filepath.Join(dir, "registry.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Add(path, time.Now()); err != nil {
		t.Fatal(err)
	}
	installed, err := store.Verify("test-plugin")
	if err != nil {
		t.Fatal(err)
	}
	tools, err := NewProvider(installed).Tools(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 1 || tools[0].Definition().Name != "test_plugin__inspect" {
		t.Fatalf("unexpected tools: %+v", tools)
	}
	output, err := tools[0].Execute(
		t.Context(),
		json.RawMessage(`{"subject":"checkout"}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	if string(output) != `{"status":"ok","subject":"checkout"}` {
		t.Fatalf("unexpected plugin output: %s", output)
	}
}

func TestPluginHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_OPSLENS_PLUGIN_HELPER") != "1" {
		return
	}
	server := mcp.NewServer("test-plugin", "1.0.0", []mcp.Tool{
		{
			Name:        "inspect",
			Description: "Inspect a test subject.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"subject":{"type":"string"}},"required":["subject"],"additionalProperties":false}`),
			ReadOnly:    true,
			Execute: func(_ context.Context, arguments json.RawMessage) (json.RawMessage, error) {
				var input struct {
					Subject string `json:"subject"`
				}
				if err := json.Unmarshal(arguments, &input); err != nil {
					return nil, err
				}
				return json.Marshal(map[string]string{
					"status":  "ok",
					"subject": input.Subject,
				})
			},
		},
	})
	if err := server.Serve(context.Background(), os.Stdin, os.Stdout, os.Stderr); err != nil {
		os.Exit(2)
	}
	os.Exit(0)
}

func writeTestManifest(
	t *testing.T,
	dir string,
	command string,
	args []string,
) string {
	t.Helper()
	path := filepath.Join(dir, "plugin.json")
	if err := os.WriteFile(path, []byte(validManifestJSON(command, args)), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func validManifestJSON(command string, args []string) string {
	encodedCommand, _ := json.Marshal(command)
	encodedArgs, _ := json.Marshal(args)
	if args == nil {
		encodedArgs = []byte("[]")
	}
	return `{
  "apiVersion":"opslens.dev/v1alpha1",
  "kind":"Plugin",
  "metadata":{"name":"test-plugin","version":"1.0.0"},
  "spec":{
    "transport":{"type":"mcp-stdio","command":` + string(encodedCommand) + `,"args":` + string(encodedArgs) + `},
    "permissions":{"sideEffects":["read"],"environment":[]},
    "tools":{"allow":["inspect"]},
    "limits":{}
  }
}`
}
