package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const directoryName = ".opslens"

type Config struct {
	Project       ProjectConfig       `json:"project"`
	Storage       StorageConfig       `json:"storage"`
	OpenAI        OpenAIConfig        `json:"openai"`
	Catalog       CatalogConfig       `json:"catalog"`
	Observability ObservabilityConfig `json:"observability"`
	Ingestion     IngestionConfig     `json:"ingestion"`
	Retrieval     RetrievalConfig     `json:"retrieval"`
}

type ProjectConfig struct {
	Name string `json:"name"`
	Root string `json:"root"`
}

type StorageConfig struct {
	Driver string `json:"driver"`
	Path   string `json:"path"`
}

type OpenAIConfig struct {
	URL                       string `json:"url"`
	APIKeyEnvironmentVariable string `json:"apiKeyEnvironmentVariable"`
	EmbeddingModel            string `json:"embeddingModel"`
	ResponseModel             string `json:"responseModel"`
}

type CatalogConfig struct {
	Manifest    string `json:"manifest"`
	WorkspaceID string `json:"workspaceId"`
	ProjectID   string `json:"projectId"`
}

type ObservabilityConfig struct {
	Prometheus PrometheusConfig `json:"prometheus"`
	Loki       LokiConfig       `json:"loki"`
}

type PrometheusConfig struct {
	URL                            string `json:"url"`
	BearerTokenEnvironmentVariable string `json:"bearerTokenEnvironmentVariable"`
}

type LokiConfig struct {
	URL                            string `json:"url"`
	BearerTokenEnvironmentVariable string `json:"bearerTokenEnvironmentVariable"`
	TenantIDEnvironmentVariable    string `json:"tenantIdEnvironmentVariable"`
	UsernameEnvironmentVariable    string `json:"usernameEnvironmentVariable"`
	PasswordEnvironmentVariable    string `json:"passwordEnvironmentVariable"`
}

type IngestionConfig struct {
	MaxFileBytes int64    `json:"maxFileBytes"`
	ChunkChars   int      `json:"chunkChars"`
	OverlapLines int      `json:"overlapLines"`
	ExcludeDirs  []string `json:"excludeDirs"`
}

type RetrievalConfig struct {
	LexicalWeight float64 `json:"lexicalWeight"`
	VectorWeight  float64 `json:"vectorWeight"`
	Candidates    int     `json:"candidates"`
	Limit         int     `json:"limit"`
}

func Default(root string) Config {
	return Config{
		Project: ProjectConfig{Name: filepath.Base(root), Root: "."},
		Storage: StorageConfig{Driver: "sqlite", Path: filepath.Join(directoryName, "opslens.db")},
		OpenAI: OpenAIConfig{
			URL:                       "https://api.openai.com/v1",
			APIKeyEnvironmentVariable: "OPENAI_API_KEY",
			EmbeddingModel:            "text-embedding-3-small",
			ResponseModel:             "gpt-5.6-terra",
		},
		Catalog: CatalogConfig{
			Manifest:    "opslens.catalog.json",
			WorkspaceID: "local",
			ProjectID:   filepath.Base(root),
		},
		Observability: ObservabilityConfig{
			Prometheus: PrometheusConfig{
				URL:                            "http://localhost:9090",
				BearerTokenEnvironmentVariable: "PROMETHEUS_BEARER_TOKEN",
			},
			Loki: LokiConfig{
				URL:                            "http://localhost:3100",
				BearerTokenEnvironmentVariable: "LOKI_BEARER_TOKEN",
				TenantIDEnvironmentVariable:    "LOKI_TENANT_ID",
				UsernameEnvironmentVariable:    "LOKI_USERNAME",
				PasswordEnvironmentVariable:    "LOKI_PASSWORD",
			},
		},
		Ingestion: IngestionConfig{
			MaxFileBytes: 512 * 1024,
			ChunkChars:   3000,
			OverlapLines: 6,
			ExcludeDirs: []string{
				".git", ".opslens", "node_modules", "vendor", "dist", "build", "target", "coverage", ".next",
			},
		},
		Retrieval: RetrievalConfig{LexicalWeight: 0.4, VectorWeight: 0.6, Candidates: 40, Limit: 8},
	}
}

func ConfigPath(root string) string {
	return filepath.Join(root, directoryName, "config.json")
}

func Load(start string) (Config, string, error) {
	root, err := FindRoot(start)
	if err != nil {
		return Config{}, "", err
	}
	data, err := os.ReadFile(ConfigPath(root))
	if err != nil {
		return Config{}, "", err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, "", fmt.Errorf("decode config: %w", err)
	}
	openAIDefaults := Default(root).OpenAI
	if cfg.OpenAI.URL == "" {
		cfg.OpenAI.URL = openAIDefaults.URL
	}
	if cfg.OpenAI.APIKeyEnvironmentVariable == "" {
		cfg.OpenAI.APIKeyEnvironmentVariable = openAIDefaults.APIKeyEnvironmentVariable
	}
	if cfg.OpenAI.EmbeddingModel == "" {
		cfg.OpenAI.EmbeddingModel = openAIDefaults.EmbeddingModel
	}
	if cfg.OpenAI.ResponseModel == "" {
		cfg.OpenAI.ResponseModel = openAIDefaults.ResponseModel
	}
	catalogDefaults := Default(root).Catalog
	if cfg.Catalog.Manifest == "" {
		cfg.Catalog.Manifest = catalogDefaults.Manifest
	}
	if cfg.Catalog.WorkspaceID == "" {
		cfg.Catalog.WorkspaceID = catalogDefaults.WorkspaceID
	}
	if cfg.Catalog.ProjectID == "" {
		cfg.Catalog.ProjectID = catalogDefaults.ProjectID
	}
	prometheusDefaults := Default(root).Observability.Prometheus
	if cfg.Observability.Prometheus.URL == "" {
		cfg.Observability.Prometheus.URL = prometheusDefaults.URL
	}
	if cfg.Observability.Prometheus.BearerTokenEnvironmentVariable == "" {
		cfg.Observability.Prometheus.BearerTokenEnvironmentVariable =
			prometheusDefaults.BearerTokenEnvironmentVariable
	}
	lokiDefaults := Default(root).Observability.Loki
	if cfg.Observability.Loki.URL == "" {
		cfg.Observability.Loki.URL = lokiDefaults.URL
	}
	if cfg.Observability.Loki.BearerTokenEnvironmentVariable == "" {
		cfg.Observability.Loki.BearerTokenEnvironmentVariable =
			lokiDefaults.BearerTokenEnvironmentVariable
	}
	if cfg.Observability.Loki.TenantIDEnvironmentVariable == "" {
		cfg.Observability.Loki.TenantIDEnvironmentVariable =
			lokiDefaults.TenantIDEnvironmentVariable
	}
	if cfg.Observability.Loki.UsernameEnvironmentVariable == "" {
		cfg.Observability.Loki.UsernameEnvironmentVariable =
			lokiDefaults.UsernameEnvironmentVariable
	}
	if cfg.Observability.Loki.PasswordEnvironmentVariable == "" {
		cfg.Observability.Loki.PasswordEnvironmentVariable =
			lokiDefaults.PasswordEnvironmentVariable
	}
	if cfg.Storage.Driver != "sqlite" {
		return Config{}, "", fmt.Errorf("unsupported storage driver %q", cfg.Storage.Driver)
	}
	return cfg, root, nil
}

func FindRoot(start string) (string, error) {
	abs, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err == nil && !info.IsDir() {
		abs = filepath.Dir(abs)
	}
	for {
		if _, err := os.Stat(ConfigPath(abs)); err == nil {
			return abs, nil
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			break
		}
		abs = parent
	}
	return "", errors.New("no .opslens/config.json found; run `opslens init`")
}

func WriteDefault(root string, force bool) (Config, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return Config{}, err
	}
	dir := filepath.Join(abs, directoryName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Config{}, err
	}
	path := ConfigPath(abs)
	if !force {
		if _, err := os.Stat(path); err == nil {
			return Config{}, fmt.Errorf("%s already exists", path)
		}
	}
	cfg := Default(abs)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return Config{}, err
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func DatabasePath(root string, cfg Config) string {
	if filepath.IsAbs(cfg.Storage.Path) {
		return cfg.Storage.Path
	}
	return filepath.Join(root, cfg.Storage.Path)
}

func CatalogManifestPath(root string, cfg Config) string {
	if filepath.IsAbs(cfg.Catalog.Manifest) {
		return cfg.Catalog.Manifest
	}
	return filepath.Join(root, cfg.Catalog.Manifest)
}
