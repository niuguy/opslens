package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultUsesProviderNeutralModelsWithoutStoringKeys(t *testing.T) {
	root := t.TempDir()
	cfg := Default(root)
	if cfg.Version != CurrentConfigVersion {
		t.Fatalf("config version = %d", cfg.Version)
	}
	openAI := cfg.Providers["openai"]
	if openAI.URL != "https://api.openai.com/v1" {
		t.Fatalf("OpenAI URL = %q", openAI.URL)
	}
	if openAI.APIKeyEnvironmentVariable != "OPENAI_API_KEY" {
		t.Fatalf("API key environment variable = %q", openAI.APIKeyEnvironmentVariable)
	}
	if cfg.Providers["anthropic"].APIKeyEnvironmentVariable != "ANTHROPIC_API_KEY" {
		t.Fatalf("unexpected Anthropic provider: %+v", cfg.Providers["anthropic"])
	}
	if cfg.Models.Embedding.Provider != "openai" ||
		cfg.Models.Embedding.Model != "text-embedding-3-small" ||
		cfg.Models.Answer.Model == "" ||
		cfg.Models.Agent.Model == "" {
		t.Fatalf("unexpected model selections: %+v", cfg.Models)
	}
	if cfg.Catalog.Manifest != "opslens.catalog.json" ||
		cfg.Catalog.WorkspaceID != "local" ||
		cfg.Catalog.ProjectID != filepath.Base(root) {
		t.Fatalf("unexpected catalog defaults: %+v", cfg.Catalog)
	}
	if cfg.Plugins.MaxExternalTools != 16 || len(cfg.Plugins.Enabled) != 0 {
		t.Fatalf("unexpected plugin defaults: %+v", cfg.Plugins)
	}
	if cfg.Observability.Prometheus.URL != "http://localhost:9090" ||
		cfg.Observability.Prometheus.BearerTokenEnvironmentVariable !=
			"PROMETHEUS_BEARER_TOKEN" {
		t.Fatalf("unexpected Prometheus defaults: %+v", cfg.Observability.Prometheus)
	}
	if cfg.Observability.Loki.URL != "http://localhost:3100" ||
		cfg.Observability.Loki.BearerTokenEnvironmentVariable != "LOKI_BEARER_TOKEN" ||
		cfg.Observability.Loki.TenantIDEnvironmentVariable != "LOKI_TENANT_ID" ||
		cfg.Observability.Loki.UsernameEnvironmentVariable != "LOKI_USERNAME" ||
		cfg.Observability.Loki.PasswordEnvironmentVariable != "LOKI_PASSWORD" {
		t.Fatalf("unexpected Loki defaults: %+v", cfg.Observability.Loki)
	}
	if cfg.Observability.Tempo.URL != "http://localhost:3200" ||
		cfg.Observability.Tempo.BearerTokenEnvironmentVariable !=
			"TEMPO_BEARER_TOKEN" ||
		cfg.Observability.Tempo.TenantIDEnvironmentVariable != "TEMPO_TENANT_ID" {
		t.Fatalf("unexpected Tempo defaults: %+v", cfg.Observability.Tempo)
	}
	if cfg.Observability.Jaeger.URL != "http://localhost:16686" ||
		cfg.Observability.Jaeger.BearerTokenEnvironmentVariable !=
			"JAEGER_BEARER_TOKEN" {
		t.Fatalf("unexpected Jaeger defaults: %+v", cfg.Observability.Jaeger)
	}
	encoded, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	if _, hasLegacyOpenAI := fields["openai"]; hasLegacyOpenAI {
		t.Fatalf("new config contains legacy openai section: %s", encoded)
	}
	var providers map[string]map[string]json.RawMessage
	if err := json.Unmarshal(fields["providers"], &providers); err != nil {
		t.Fatal(err)
	}
	for name, providerFields := range providers {
		if _, storesKey := providerFields["apiKey"]; storesKey {
			t.Fatalf("provider %q stores an API key: %s", name, encoded)
		}
	}
	var observabilityFields map[string]json.RawMessage
	if err := json.Unmarshal(fields["observability"], &observabilityFields); err != nil {
		t.Fatal(err)
	}
	var prometheusFields map[string]json.RawMessage
	if err := json.Unmarshal(observabilityFields["prometheus"], &prometheusFields); err != nil {
		t.Fatal(err)
	}
	if _, storesToken := prometheusFields["bearerToken"]; storesToken {
		t.Fatalf("config stores a Prometheus bearer token: %s", encoded)
	}
	var lokiFields map[string]json.RawMessage
	if err := json.Unmarshal(observabilityFields["loki"], &lokiFields); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"bearerToken", "username", "password", "tenantId"} {
		if _, storesSecret := lokiFields[secret]; storesSecret {
			t.Fatalf("config stores Loki secret %q: %s", secret, encoded)
		}
	}
	for _, provider := range []string{"tempo", "jaeger"} {
		var providerFields map[string]json.RawMessage
		if err := json.Unmarshal(observabilityFields[provider], &providerFields); err != nil {
			t.Fatal(err)
		}
		if _, storesToken := providerFields["bearerToken"]; storesToken {
			t.Fatalf("config stores a %s bearer token: %s", provider, encoded)
		}
	}
}

func TestSavePersistsFocusedPluginEnablement(t *testing.T) {
	root := t.TempDir()
	cfg, err := WriteDefault(root, false)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Plugins.Enabled = []string{"aws", "datadog"}
	if err := Save(root, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, _, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Plugins.Enabled) != 2 ||
		loaded.Plugins.Enabled[0] != "aws" ||
		loaded.Plugins.Enabled[1] != "datadog" {
		t.Fatalf("plugin enablement was not saved: %+v", loaded.Plugins)
	}
	info, err := os.Stat(ConfigPath(root))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config permissions = %o", info.Mode().Perm())
	}
}

func TestLoadMigratesLegacyOpenAIConfiguration(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, directoryName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data := `{
  "project": {"name": "legacy", "root": "."},
  "storage": {"driver": "sqlite", "path": ".opslens/opslens.db"},
  "openai": {
    "url": "http://openai.test/v1",
    "apiKeyEnvironmentVariable": "TEST_OPENAI_KEY",
    "embeddingModel": "legacy-embedding",
    "responseModel": "legacy-response"
  }
}`
	if err := os.WriteFile(ConfigPath(root), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Version != CurrentConfigVersion || cfg.LegacyOpenAI != nil {
		t.Fatalf("legacy config was not upgraded in memory: %+v", cfg)
	}
	openAI := cfg.Providers["openai"]
	if openAI.URL != "http://openai.test/v1" ||
		openAI.APIKeyEnvironmentVariable != "TEST_OPENAI_KEY" {
		t.Fatalf("legacy OpenAI provider not migrated: %+v", openAI)
	}
	if cfg.Models.Embedding != (ModelSelection{Provider: "openai", Model: "legacy-embedding"}) ||
		cfg.Models.Answer != (ModelSelection{Provider: "openai", Model: "legacy-response"}) ||
		cfg.Models.Agent != (ModelSelection{Provider: "openai", Model: "legacy-response"}) {
		t.Fatalf("legacy OpenAI models not migrated: %+v", cfg.Models)
	}
	if cfg.Catalog.Manifest != "opslens.catalog.json" ||
		cfg.Catalog.WorkspaceID != "local" ||
		cfg.Catalog.ProjectID != filepath.Base(root) {
		t.Fatalf("catalog defaults not applied: %+v", cfg.Catalog)
	}
	if cfg.Observability.Prometheus.URL != "http://localhost:9090" ||
		cfg.Observability.Prometheus.BearerTokenEnvironmentVariable !=
			"PROMETHEUS_BEARER_TOKEN" {
		t.Fatalf("Prometheus defaults not applied: %+v", cfg.Observability.Prometheus)
	}
	if cfg.Observability.Loki.URL != "http://localhost:3100" ||
		cfg.Observability.Loki.BearerTokenEnvironmentVariable != "LOKI_BEARER_TOKEN" ||
		cfg.Observability.Loki.TenantIDEnvironmentVariable != "LOKI_TENANT_ID" ||
		cfg.Observability.Loki.UsernameEnvironmentVariable != "LOKI_USERNAME" ||
		cfg.Observability.Loki.PasswordEnvironmentVariable != "LOKI_PASSWORD" {
		t.Fatalf("Loki defaults not applied: %+v", cfg.Observability.Loki)
	}
}

func TestLoadRejectsUnknownFutureConfigVersion(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, directoryName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data := `{
  "version": 99,
  "project": {"name": "future", "root": "."},
  "storage": {"driver": "sqlite", "path": ".opslens/opslens.db"}
}`
	if err := os.WriteFile(ConfigPath(root), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(root); err == nil {
		t.Fatal("expected unsupported config version error")
	}
}
