package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	APIVersion = "opslens.dev/v1alpha1"
	Kind       = "Plugin"
)

var (
	pluginNamePattern  = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`)
	toolNamePattern    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,40}$`)
	environmentPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

type Manifest struct {
	APIVersion string        `json:"apiVersion"`
	Kind       string        `json:"kind"`
	Metadata   Metadata      `json:"metadata"`
	Spec       Specification `json:"spec"`
	path       string
}

type Metadata struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description,omitempty"`
}

type Specification struct {
	Transport    Transport     `json:"transport"`
	Permissions  Permissions   `json:"permissions"`
	Tools        ToolSelection `json:"tools"`
	Capabilities []string      `json:"capabilities,omitempty"`
	Limits       Limits        `json:"limits"`
}

type Transport struct {
	Type             string   `json:"type"`
	Command          string   `json:"command"`
	Args             []string `json:"args,omitempty"`
	WorkingDirectory string   `json:"workingDirectory,omitempty"`
}

type Permissions struct {
	SideEffects []string `json:"sideEffects"`
	Environment []string `json:"environment,omitempty"`
}

type ToolSelection struct {
	Allow []string `json:"allow"`
}

type Limits struct {
	StartupTimeoutSeconds int `json:"startupTimeoutSeconds"`
	CallTimeoutSeconds    int `json:"callTimeoutSeconds"`
	MaxOutputBytes        int `json:"maxOutputBytes"`
}

func LoadManifest(path string) (Manifest, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return Manifest{}, err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return Manifest{}, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var manifest Manifest
	if err := decoder.Decode(&manifest); err != nil {
		return Manifest{}, fmt.Errorf("decode plugin manifest: %w", err)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return Manifest{}, err
	}
	manifest.path = abs
	applyManifestDefaults(&manifest)
	if err := manifest.Validate(); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err == io.EOF {
		return nil
	} else if err != nil {
		return fmt.Errorf("decode trailing plugin manifest data: %w", err)
	}
	return errors.New("plugin manifest contains more than one JSON value")
}

func applyManifestDefaults(manifest *Manifest) {
	if manifest.Spec.Limits.StartupTimeoutSeconds == 0 {
		manifest.Spec.Limits.StartupTimeoutSeconds = 3
	}
	if manifest.Spec.Limits.CallTimeoutSeconds == 0 {
		manifest.Spec.Limits.CallTimeoutSeconds = 15
	}
	if manifest.Spec.Limits.MaxOutputBytes == 0 {
		manifest.Spec.Limits.MaxOutputBytes = 64 * 1024
	}
}

func (m Manifest) Validate() error {
	if m.APIVersion != APIVersion {
		return fmt.Errorf("plugin apiVersion must be %q", APIVersion)
	}
	if m.Kind != Kind {
		return fmt.Errorf("plugin kind must be %q", Kind)
	}
	if !pluginNamePattern.MatchString(m.Metadata.Name) {
		return errors.New("plugin metadata.name must start with a lowercase letter and contain at most 31 lowercase letters, digits, or hyphens")
	}
	if strings.TrimSpace(m.Metadata.Version) == "" || len(m.Metadata.Version) > 64 {
		return errors.New("plugin metadata.version is required and must not exceed 64 bytes")
	}
	if len(m.Metadata.Description) > 500 {
		return errors.New("plugin metadata.description exceeds 500 bytes")
	}
	if m.Spec.Transport.Type != "mcp-stdio" {
		return errors.New("plugin transport.type must be \"mcp-stdio\"")
	}
	if strings.TrimSpace(m.Spec.Transport.Command) == "" {
		return errors.New("plugin transport.command is required")
	}
	if len(m.Spec.Transport.Args) > 32 {
		return errors.New("plugin transport.args exceeds 32 entries")
	}
	if len(m.Spec.Permissions.SideEffects) != 1 ||
		m.Spec.Permissions.SideEffects[0] != "read" {
		return errors.New("v1alpha1 plugins must declare exactly one read side effect")
	}
	if len(m.Spec.Tools.Allow) == 0 {
		return errors.New("plugin tools.allow must explicitly select at least one tool")
	}
	if len(m.Spec.Tools.Allow) > 32 {
		return errors.New("plugin tools.allow exceeds 32 tools")
	}
	if err := validateUnique("allowed tool", m.Spec.Tools.Allow, func(value string) bool {
		return toolNamePattern.MatchString(value)
	}); err != nil {
		return err
	}
	if len(m.Spec.Permissions.Environment) > 32 {
		return errors.New("plugin permissions.environment exceeds 32 entries")
	}
	if err := validateUnique("environment variable", m.Spec.Permissions.Environment, func(value string) bool {
		return environmentPattern.MatchString(value)
	}); err != nil {
		return err
	}
	if err := validateUnique("capability", m.Spec.Capabilities, func(value string) bool {
		return strings.TrimSpace(value) == value && value != "" && len(value) <= 100
	}); err != nil {
		return err
	}
	if m.Spec.Limits.StartupTimeoutSeconds < 1 || m.Spec.Limits.StartupTimeoutSeconds > 30 {
		return errors.New("plugin startupTimeoutSeconds must be between 1 and 30")
	}
	if m.Spec.Limits.CallTimeoutSeconds < 1 || m.Spec.Limits.CallTimeoutSeconds > 60 {
		return errors.New("plugin callTimeoutSeconds must be between 1 and 60")
	}
	if m.Spec.Limits.MaxOutputBytes < 1024 || m.Spec.Limits.MaxOutputBytes > 64*1024 {
		return errors.New("plugin maxOutputBytes must be between 1024 and 65536")
	}
	return nil
}

func validateUnique(
	kind string,
	values []string,
	valid func(string) bool,
) error {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if !valid(value) {
			return fmt.Errorf("invalid %s %q", kind, value)
		}
		if _, duplicate := seen[value]; duplicate {
			return fmt.Errorf("duplicate %s %q", kind, value)
		}
		seen[value] = struct{}{}
	}
	return nil
}

func (m Manifest) Path() string { return m.path }

func (m Manifest) WorkingDirectory() string {
	dir := m.Spec.Transport.WorkingDirectory
	if dir == "" {
		return filepath.Dir(m.path)
	}
	if filepath.IsAbs(dir) {
		return filepath.Clean(dir)
	}
	return filepath.Join(filepath.Dir(m.path), dir)
}

func (m Manifest) StartupTimeout() time.Duration {
	return time.Duration(m.Spec.Limits.StartupTimeoutSeconds) * time.Second
}

func (m Manifest) CallTimeout() time.Duration {
	return time.Duration(m.Spec.Limits.CallTimeoutSeconds) * time.Second
}
