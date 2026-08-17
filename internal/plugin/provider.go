package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/investigation"
	"github.com/niuguy/opslens/internal/mcp"
	"github.com/niuguy/opslens/internal/model"
)

var exposedToolPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)

type Provider struct {
	installed InstalledPlugin
}

func NewProvider(installed InstalledPlugin) *Provider {
	return &Provider{installed: installed}
}

func (p *Provider) Name() string {
	return "plugin:" + p.installed.Manifest.Metadata.Name
}

func (p *Provider) Tools(ctx context.Context) ([]investigation.AgentTool, error) {
	manifest := p.installed.Manifest
	remoteTools, err := mcp.ListTools(ctx, clientConfig(
		p.installed,
		manifest.StartupTimeout(),
	))
	if err != nil {
		return nil, err
	}
	byName := make(map[string]mcp.RemoteTool, len(remoteTools))
	for _, tool := range remoteTools {
		if _, duplicate := byName[tool.Name]; duplicate {
			return nil, fmt.Errorf("plugin returned duplicate tool %q", tool.Name)
		}
		byName[tool.Name] = tool
	}
	tools := make([]investigation.AgentTool, 0, len(manifest.Spec.Tools.Allow))
	for _, name := range manifest.Spec.Tools.Allow {
		remote, found := byName[name]
		if !found {
			return nil, fmt.Errorf("allowed plugin tool %q was not returned by tools/list", name)
		}
		if err := validateRemoteTool(remote); err != nil {
			return nil, fmt.Errorf("validate plugin tool %q: %w", name, err)
		}
		exposedName := namespaceTool(manifest.Metadata.Name, name)
		if !exposedToolPattern.MatchString(exposedName) {
			return nil, fmt.Errorf("namespaced plugin tool %q is invalid or exceeds 64 characters", exposedName)
		}
		tools = append(tools, &externalTool{
			installed:  installedCopy(p.installed),
			remoteName: name,
			definition: model.ToolDefinition{
				Name: exposedName,
				Description: fmt.Sprintf(
					"[%s plugin] %s",
					manifest.Metadata.Name,
					strings.TrimSpace(remote.Description),
				),
				InputSchema: append(json.RawMessage(nil), remote.InputSchema...),
			},
		})
	}
	return tools, nil
}

func validateRemoteTool(tool mcp.RemoteTool) error {
	if !toolNamePattern.MatchString(tool.Name) {
		return errors.New("tool name does not satisfy the OpsLens plugin contract")
	}
	if strings.TrimSpace(tool.Description) == "" || len(tool.Description) > 2000 {
		return errors.New("tool description is required and must not exceed 2000 bytes")
	}
	if !tool.Annotations.ReadOnlyHint || tool.Annotations.DestructiveHint {
		return errors.New("tool must declare readOnlyHint=true and destructiveHint=false")
	}
	if len(tool.InputSchema) == 0 || !json.Valid(tool.InputSchema) {
		return errors.New("tool inputSchema must be valid JSON")
	}
	var schema struct {
		Type                 string `json:"type"`
		AdditionalProperties *bool  `json:"additionalProperties"`
	}
	if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
		return err
	}
	if schema.Type != "object" {
		return errors.New("tool inputSchema type must be object")
	}
	if schema.AdditionalProperties == nil || *schema.AdditionalProperties {
		return errors.New("tool inputSchema must set additionalProperties to false")
	}
	return nil
}

func namespaceTool(pluginName, toolName string) string {
	return strings.ReplaceAll(pluginName, "-", "_") + "__" + toolName
}

type externalTool struct {
	installed  InstalledPlugin
	remoteName string
	definition model.ToolDefinition
}

func (t *externalTool) Definition() model.ToolDefinition { return t.definition }

func (t *externalTool) SideEffect() domain.ToolSideEffect {
	return domain.ToolSideEffectRead
}

func (t *externalTool) Execute(
	ctx context.Context,
	arguments json.RawMessage,
) (json.RawMessage, error) {
	result, err := mcp.CallTool(
		ctx,
		clientConfig(t.installed, t.installed.Manifest.CallTimeout()),
		t.remoteName,
		arguments,
	)
	if err != nil {
		return nil, err
	}
	if result.IsError {
		return nil, errors.New(callErrorText(result))
	}
	output, err := structuredResult(result)
	if err != nil {
		return nil, err
	}
	if len(output) > t.installed.Manifest.Spec.Limits.MaxOutputBytes {
		return nil, fmt.Errorf(
			"plugin tool result exceeds %d bytes",
			t.installed.Manifest.Spec.Limits.MaxOutputBytes,
		)
	}
	return output, nil
}

func structuredResult(result mcp.CallResult) (json.RawMessage, error) {
	if len(result.StructuredContent) > 0 && string(result.StructuredContent) != "null" {
		if !json.Valid(result.StructuredContent) {
			return nil, errors.New("plugin returned invalid structuredContent JSON")
		}
		return result.StructuredContent, nil
	}
	var texts []string
	for _, content := range result.Content {
		if content.Type == "text" && strings.TrimSpace(content.Text) != "" {
			texts = append(texts, content.Text)
		}
	}
	if len(texts) != 1 || !json.Valid([]byte(texts[0])) {
		return nil, errors.New("plugin must return structuredContent or exactly one JSON text content block")
	}
	return json.RawMessage(texts[0]), nil
}

func callErrorText(result mcp.CallResult) string {
	for _, content := range result.Content {
		if content.Type == "text" && strings.TrimSpace(content.Text) != "" {
			return strings.TrimSpace(content.Text)
		}
	}
	return "plugin tool failed without an error message"
}

func clientConfig(installed InstalledPlugin, timeout time.Duration) mcp.ClientConfig {
	return mcp.ClientConfig{
		Command:         installed.Registration.ExecutablePath,
		Args:            append([]string(nil), installed.Manifest.Spec.Transport.Args...),
		Dir:             installed.Manifest.WorkingDirectory(),
		Env:             filteredEnvironment(installed.Manifest.Spec.Permissions.Environment),
		Timeout:         timeout,
		MaxMessageBytes: installed.Manifest.Spec.Limits.MaxOutputBytes + 128*1024,
	}
}

func filteredEnvironment(requested []string) []string {
	allowed := map[string]struct{}{
		"PATH": {}, "TMPDIR": {}, "TMP": {}, "TEMP": {},
		"LANG": {}, "LC_ALL": {}, "SYSTEMROOT": {},
	}
	for _, name := range requested {
		allowed[name] = struct{}{}
	}
	values := make(map[string]string, len(allowed))
	for _, item := range os.Environ() {
		name, _, found := strings.Cut(item, "=")
		if !found {
			continue
		}
		if _, permitted := allowed[name]; permitted {
			values[name] = item
		}
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	result := make([]string, 0, len(names))
	for _, name := range names {
		result = append(result, values[name])
	}
	return result
}

func installedCopy(installed InstalledPlugin) InstalledPlugin {
	copy := installed
	copy.Manifest.Spec.Transport.Args = append(
		[]string(nil),
		installed.Manifest.Spec.Transport.Args...,
	)
	copy.Manifest.Spec.Permissions.Environment = append(
		[]string(nil),
		installed.Manifest.Spec.Permissions.Environment...,
	)
	return copy
}

func LoadEnabledProviders(
	store *Store,
	projectRoot string,
	enabled []string,
) ([]investigation.ToolProvider, error) {
	providers := make([]investigation.ToolProvider, 0, len(enabled))
	for _, name := range enabled {
		if !store.ProjectAllows(projectRoot, name) {
			return nil, fmt.Errorf(
				"plugin %q is enabled in project config but has no user-level grant for this project; run `opslens plugin enable %s`",
				name,
				name,
			)
		}
		installed, err := store.Verify(name)
		if err != nil {
			return nil, err
		}
		providers = append(providers, NewProvider(installed))
	}
	return providers, nil
}
