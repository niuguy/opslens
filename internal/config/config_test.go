package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultUsesOpenAIWithoutStoringAKey(t *testing.T) {
	root := t.TempDir()
	cfg := Default(root)
	if cfg.OpenAI.URL != "https://api.openai.com/v1" {
		t.Fatalf("OpenAI URL = %q", cfg.OpenAI.URL)
	}
	if cfg.OpenAI.APIKeyEnvironmentVariable != "OPENAI_API_KEY" {
		t.Fatalf("API key environment variable = %q", cfg.OpenAI.APIKeyEnvironmentVariable)
	}
	if cfg.OpenAI.EmbeddingModel != "text-embedding-3-small" || cfg.OpenAI.ResponseModel == "" {
		t.Fatalf("unexpected OpenAI models: %+v", cfg.OpenAI)
	}
	if cfg.Catalog.Manifest != "opslens.catalog.json" ||
		cfg.Catalog.WorkspaceID != "local" ||
		cfg.Catalog.ProjectID != filepath.Base(root) {
		t.Fatalf("unexpected catalog defaults: %+v", cfg.Catalog)
	}
	encoded, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	var openAIFields map[string]json.RawMessage
	if err := json.Unmarshal(fields["openai"], &openAIFields); err != nil {
		t.Fatal(err)
	}
	if _, storesKey := openAIFields["apiKey"]; storesKey {
		t.Fatalf("config stores an API key: %s", encoded)
	}
}

func TestLoadFillsMissingOpenAIDefaults(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, directoryName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data := `{
  "project": {"name": "legacy", "root": "."},
  "storage": {"driver": "sqlite", "path": ".opslens/opslens.db"}
}`
	if err := os.WriteFile(ConfigPath(root), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OpenAI.APIKeyEnvironmentVariable != "OPENAI_API_KEY" || cfg.OpenAI.EmbeddingModel == "" || cfg.OpenAI.ResponseModel == "" {
		t.Fatalf("OpenAI defaults not applied: %+v", cfg.OpenAI)
	}
	if cfg.Catalog.Manifest != "opslens.catalog.json" ||
		cfg.Catalog.WorkspaceID != "local" ||
		cfg.Catalog.ProjectID != filepath.Base(root) {
		t.Fatalf("catalog defaults not applied: %+v", cfg.Catalog)
	}
}
