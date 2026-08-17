package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const (
	directoryName        = ".opslens"
	CurrentConfigVersion = 1
)

type Config struct {
	Version       int                 `json:"version"`
	Project       ProjectConfig       `json:"project"`
	Storage       StorageConfig       `json:"storage"`
	Models        ModelsConfig        `json:"models"`
	Providers     map[string]Provider `json:"providers"`
	Catalog       CatalogConfig       `json:"catalog"`
	Observability ObservabilityConfig `json:"observability"`
	Ingestion     IngestionConfig     `json:"ingestion"`
	Retrieval     RetrievalConfig     `json:"retrieval"`
	Plugins       PluginConfig        `json:"plugins"`
	LegacyOpenAI  *OpenAIConfig       `json:"openai,omitempty"`
}

type PluginConfig struct {
	Enabled          []string `json:"enabled,omitempty"`
	MaxExternalTools int      `json:"maxExternalTools"`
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

type ModelsConfig struct {
	Embedding ModelSelection `json:"embedding"`
	Answer    ModelSelection `json:"answer"`
	Agent     ModelSelection `json:"agent"`
}

type ModelSelection struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

type Provider struct {
	URL                       string `json:"url"`
	APIKeyEnvironmentVariable string `json:"apiKeyEnvironmentVariable"`
}

type CatalogConfig struct {
	Manifest    string `json:"manifest"`
	WorkspaceID string `json:"workspaceId"`
	ProjectID   string `json:"projectId"`
}

type ObservabilityConfig struct {
	Prometheus PrometheusConfig `json:"prometheus"`
	Loki       LokiConfig       `json:"loki"`
	Tempo      TempoConfig      `json:"tempo"`
	Jaeger     JaegerConfig     `json:"jaeger"`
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

type TempoConfig struct {
	URL                            string `json:"url"`
	BearerTokenEnvironmentVariable string `json:"bearerTokenEnvironmentVariable"`
	TenantIDEnvironmentVariable    string `json:"tenantIdEnvironmentVariable"`
}

type JaegerConfig struct {
	URL                            string `json:"url"`
	BearerTokenEnvironmentVariable string `json:"bearerTokenEnvironmentVariable"`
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
		Version: CurrentConfigVersion,
		Project: ProjectConfig{Name: filepath.Base(root), Root: "."},
		Storage: StorageConfig{Driver: "sqlite", Path: filepath.Join(directoryName, "opslens.db")},
		Models: ModelsConfig{
			Embedding: ModelSelection{Provider: "openai", Model: "text-embedding-3-small"},
			Answer:    ModelSelection{Provider: "openai", Model: "gpt-5.6-terra"},
			Agent:     ModelSelection{Provider: "openai", Model: "gpt-5.6-terra"},
		},
		Providers: map[string]Provider{
			"openai": {
				URL:                       "https://api.openai.com/v1",
				APIKeyEnvironmentVariable: "OPENAI_API_KEY",
			},
			"anthropic": {
				URL:                       "https://api.anthropic.com/v1",
				APIKeyEnvironmentVariable: "ANTHROPIC_API_KEY",
			},
			"claude-code": {
				URL:                       "https://api.anthropic.com",
				APIKeyEnvironmentVariable: "ANTHROPIC_API_KEY",
			},
			"codex": {
				URL:                       "https://api.openai.com",
				APIKeyEnvironmentVariable: "CODEX_API_KEY",
			},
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
			Tempo: TempoConfig{
				URL:                            "http://localhost:3200",
				BearerTokenEnvironmentVariable: "TEMPO_BEARER_TOKEN",
				TenantIDEnvironmentVariable:    "TEMPO_TENANT_ID",
			},
			Jaeger: JaegerConfig{
				URL:                            "http://localhost:16686",
				BearerTokenEnvironmentVariable: "JAEGER_BEARER_TOKEN",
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
		Plugins:   PluginConfig{MaxExternalTools: 16},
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
	if cfg.Version < 0 || cfg.Version > CurrentConfigVersion {
		return Config{}, "", fmt.Errorf(
			"unsupported config version %d; this binary supports up to version %d",
			cfg.Version,
			CurrentConfigVersion,
		)
	}
	defaults := Default(root)
	if cfg.Providers == nil {
		cfg.Providers = make(map[string]Provider)
	}
	if cfg.Version == 0 && cfg.LegacyOpenAI != nil {
		migrateLegacyOpenAI(&cfg)
	}
	applyModelDefaults(&cfg, defaults)
	if cfg.Plugins.MaxExternalTools == 0 {
		cfg.Plugins.MaxExternalTools = defaults.Plugins.MaxExternalTools
	}
	cfg.Version = CurrentConfigVersion
	cfg.LegacyOpenAI = nil

	catalogDefaults := defaults.Catalog
	if cfg.Catalog.Manifest == "" {
		cfg.Catalog.Manifest = catalogDefaults.Manifest
	}
	if cfg.Catalog.WorkspaceID == "" {
		cfg.Catalog.WorkspaceID = catalogDefaults.WorkspaceID
	}
	if cfg.Catalog.ProjectID == "" {
		cfg.Catalog.ProjectID = catalogDefaults.ProjectID
	}
	prometheusDefaults := defaults.Observability.Prometheus
	if cfg.Observability.Prometheus.URL == "" {
		cfg.Observability.Prometheus.URL = prometheusDefaults.URL
	}
	if cfg.Observability.Prometheus.BearerTokenEnvironmentVariable == "" {
		cfg.Observability.Prometheus.BearerTokenEnvironmentVariable =
			prometheusDefaults.BearerTokenEnvironmentVariable
	}
	lokiDefaults := defaults.Observability.Loki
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
	tempoDefaults := defaults.Observability.Tempo
	if cfg.Observability.Tempo.URL == "" {
		cfg.Observability.Tempo.URL = tempoDefaults.URL
	}
	if cfg.Observability.Tempo.BearerTokenEnvironmentVariable == "" {
		cfg.Observability.Tempo.BearerTokenEnvironmentVariable =
			tempoDefaults.BearerTokenEnvironmentVariable
	}
	if cfg.Observability.Tempo.TenantIDEnvironmentVariable == "" {
		cfg.Observability.Tempo.TenantIDEnvironmentVariable =
			tempoDefaults.TenantIDEnvironmentVariable
	}
	jaegerDefaults := defaults.Observability.Jaeger
	if cfg.Observability.Jaeger.URL == "" {
		cfg.Observability.Jaeger.URL = jaegerDefaults.URL
	}
	if cfg.Observability.Jaeger.BearerTokenEnvironmentVariable == "" {
		cfg.Observability.Jaeger.BearerTokenEnvironmentVariable =
			jaegerDefaults.BearerTokenEnvironmentVariable
	}
	if err := validate(cfg); err != nil {
		return Config{}, "", err
	}
	return cfg, root, nil
}

func migrateLegacyOpenAI(cfg *Config) {
	legacy := cfg.LegacyOpenAI
	if legacy == nil {
		return
	}
	provider := cfg.Providers["openai"]
	if legacy.URL != "" {
		provider.URL = legacy.URL
	}
	if legacy.APIKeyEnvironmentVariable != "" {
		provider.APIKeyEnvironmentVariable = legacy.APIKeyEnvironmentVariable
	}
	cfg.Providers["openai"] = provider
	if legacy.EmbeddingModel != "" {
		cfg.Models.Embedding = ModelSelection{
			Provider: "openai",
			Model:    legacy.EmbeddingModel,
		}
	}
	if legacy.ResponseModel != "" {
		selection := ModelSelection{Provider: "openai", Model: legacy.ResponseModel}
		cfg.Models.Answer = selection
		cfg.Models.Agent = selection
	}
}

func applyModelDefaults(cfg *Config, defaults Config) {
	for name, fallback := range defaults.Providers {
		provider := cfg.Providers[name]
		if provider.URL == "" {
			provider.URL = fallback.URL
		}
		if provider.APIKeyEnvironmentVariable == "" {
			provider.APIKeyEnvironmentVariable = fallback.APIKeyEnvironmentVariable
		}
		cfg.Providers[name] = provider
	}
	applySelectionDefault(&cfg.Models.Embedding, defaults.Models.Embedding)
	applySelectionDefault(&cfg.Models.Answer, defaults.Models.Answer)
	applySelectionDefault(&cfg.Models.Agent, defaults.Models.Agent)
}

func applySelectionDefault(selection *ModelSelection, fallback ModelSelection) {
	if selection.Provider == "" {
		selection.Provider = fallback.Provider
	}
	if selection.Model == "" {
		selection.Model = fallback.Model
	}
}

func validate(cfg Config) error {
	if cfg.Storage.Driver != "sqlite" {
		return fmt.Errorf("unsupported storage driver %q", cfg.Storage.Driver)
	}
	if cfg.Plugins.MaxExternalTools < 1 || cfg.Plugins.MaxExternalTools > 64 {
		return fmt.Errorf("plugins maxExternalTools must be between 1 and 64")
	}
	seenPlugins := make(map[string]struct{}, len(cfg.Plugins.Enabled))
	for _, name := range cfg.Plugins.Enabled {
		if name == "" {
			return errors.New("enabled plugin name cannot be empty")
		}
		if _, duplicate := seenPlugins[name]; duplicate {
			return fmt.Errorf("enabled plugin %q is listed more than once", name)
		}
		seenPlugins[name] = struct{}{}
	}
	roles := map[string]ModelSelection{
		"embedding": cfg.Models.Embedding,
		"answer":    cfg.Models.Answer,
		"agent":     cfg.Models.Agent,
	}
	for role, selection := range roles {
		if selection.Provider == "" || selection.Model == "" {
			return fmt.Errorf("%s model provider and model are required", role)
		}
		provider, found := cfg.Providers[selection.Provider]
		if !found {
			return fmt.Errorf(
				"%s model references unconfigured provider %q",
				role,
				selection.Provider,
			)
		}
		if provider.URL == "" || provider.APIKeyEnvironmentVariable == "" {
			return fmt.Errorf(
				"provider %q URL and API key environment variable are required",
				selection.Provider,
			)
		}
	}
	return nil
}

func (c Config) Provider(name string) (Provider, error) {
	provider, found := c.Providers[name]
	if !found {
		return Provider{}, fmt.Errorf("model provider %q is not configured", name)
	}
	return provider, nil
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

// Save writes an updated project configuration without changing its location
// or permissions. Callers are responsible for loading and validating the
// configuration before making a focused update.
func Save(root string, cfg Config) error {
	if err := validate(cfg); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	path := ConfigPath(root)
	temporary, err := os.CreateTemp(filepath.Dir(path), ".config-*.json")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	removeTemporary := true
	defer func() {
		_ = temporary.Close()
		if removeTemporary {
			_ = os.Remove(temporaryPath)
		}
	}()
	if err := temporary.Chmod(0o600); err != nil {
		return err
	}
	if _, err := temporary.Write(data); err != nil {
		return err
	}
	if err := temporary.Sync(); err != nil {
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		return err
	}
	removeTemporary = false
	return nil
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
