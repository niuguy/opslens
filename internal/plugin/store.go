package plugin

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const registryVersion = 1

type Registration struct {
	Name             string    `json:"name"`
	Version          string    `json:"version"`
	ManifestPath     string    `json:"manifestPath"`
	ManifestSHA256   string    `json:"manifestSha256"`
	ExecutablePath   string    `json:"executablePath"`
	ExecutableSHA256 string    `json:"executableSha256"`
	AddedAt          time.Time `json:"addedAt"`
}

type Store struct {
	path     string
	Version  int                     `json:"version"`
	Plugins  map[string]Registration `json:"plugins"`
	Projects map[string][]string     `json:"projects,omitempty"`
}

type InstalledPlugin struct {
	Manifest     Manifest
	Registration Registration
}

func DefaultRegistryPath() (string, error) {
	if override := strings.TrimSpace(os.Getenv("OPSLENS_PLUGIN_REGISTRY")); override != "" {
		return filepath.Abs(override)
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "opslens", "plugins.json"), nil
}

func OpenStore(path string) (*Store, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	store := &Store{
		path:     abs,
		Version:  registryVersion,
		Plugins:  make(map[string]Registration),
		Projects: make(map[string][]string),
	}
	data, err := os.ReadFile(abs)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, store); err != nil {
		return nil, fmt.Errorf("decode plugin registry: %w", err)
	}
	store.path = abs
	if store.Version != registryVersion {
		return nil, fmt.Errorf("unsupported plugin registry version %d", store.Version)
	}
	if store.Plugins == nil {
		store.Plugins = make(map[string]Registration)
	}
	if store.Projects == nil {
		store.Projects = make(map[string][]string)
	}
	return store, nil
}

func (s *Store) Path() string { return s.path }

func (s *Store) Add(manifestPath string, now time.Time) (Registration, error) {
	manifest, err := LoadManifest(manifestPath)
	if err != nil {
		return Registration{}, err
	}
	executable, err := resolveExecutable(manifest)
	if err != nil {
		return Registration{}, err
	}
	manifestHash, err := fileSHA256(manifest.Path())
	if err != nil {
		return Registration{}, err
	}
	executableHash, err := fileSHA256(executable)
	if err != nil {
		return Registration{}, err
	}
	registration := Registration{
		Name:             manifest.Metadata.Name,
		Version:          manifest.Metadata.Version,
		ManifestPath:     manifest.Path(),
		ManifestSHA256:   manifestHash,
		ExecutablePath:   executable,
		ExecutableSHA256: executableHash,
		AddedAt:          now.UTC(),
	}
	s.Plugins[registration.Name] = registration
	if err := s.save(); err != nil {
		return Registration{}, err
	}
	return registration, nil
}

func (s *Store) Names() []string {
	names := make([]string, 0, len(s.Plugins))
	for name := range s.Plugins {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (s *Store) SetProjectEnabled(projectRoot string, names []string) error {
	root, err := filepath.Abs(projectRoot)
	if err != nil {
		return err
	}
	unique := make(map[string]struct{}, len(names))
	for _, name := range names {
		if _, found := s.Plugins[name]; !found {
			return fmt.Errorf("plugin %q is not trusted", name)
		}
		unique[name] = struct{}{}
	}
	enabled := make([]string, 0, len(unique))
	for name := range unique {
		enabled = append(enabled, name)
	}
	sort.Strings(enabled)
	if len(enabled) == 0 {
		delete(s.Projects, filepath.Clean(root))
	} else {
		s.Projects[filepath.Clean(root)] = enabled
	}
	return s.save()
}

func (s *Store) ProjectAllows(projectRoot, name string) bool {
	root, err := filepath.Abs(projectRoot)
	if err != nil {
		return false
	}
	for _, enabled := range s.Projects[filepath.Clean(root)] {
		if enabled == name {
			return true
		}
	}
	return false
}

func (s *Store) Verify(name string) (InstalledPlugin, error) {
	registration, found := s.Plugins[name]
	if !found {
		return InstalledPlugin{}, fmt.Errorf(
			"plugin %q is not trusted; register it with `opslens plugin add <manifest>`",
			name,
		)
	}
	manifestHash, err := fileSHA256(registration.ManifestPath)
	if err != nil {
		return InstalledPlugin{}, fmt.Errorf("verify plugin %q manifest: %w", name, err)
	}
	if manifestHash != registration.ManifestSHA256 {
		return InstalledPlugin{}, fmt.Errorf(
			"plugin %q manifest changed after it was trusted; review it and run `opslens plugin add %s` again",
			name,
			registration.ManifestPath,
		)
	}
	manifest, err := LoadManifest(registration.ManifestPath)
	if err != nil {
		return InstalledPlugin{}, err
	}
	if manifest.Metadata.Name != registration.Name ||
		manifest.Metadata.Version != registration.Version {
		return InstalledPlugin{}, fmt.Errorf("plugin %q identity does not match its trusted registration", name)
	}
	executable, err := resolveExecutable(manifest)
	if err != nil {
		return InstalledPlugin{}, err
	}
	if executable != registration.ExecutablePath {
		return InstalledPlugin{}, fmt.Errorf("plugin %q executable path changed after it was trusted", name)
	}
	executableHash, err := fileSHA256(executable)
	if err != nil {
		return InstalledPlugin{}, fmt.Errorf("verify plugin %q executable: %w", name, err)
	}
	if executableHash != registration.ExecutableSHA256 {
		return InstalledPlugin{}, fmt.Errorf(
			"plugin %q executable changed after it was trusted; review it and register the manifest again",
			name,
		)
	}
	return InstalledPlugin{Manifest: manifest, Registration: registration}, nil
}

func resolveExecutable(manifest Manifest) (string, error) {
	command := manifest.Spec.Transport.Command
	var resolved string
	var err error
	if filepath.IsAbs(command) {
		resolved = filepath.Clean(command)
	} else if strings.ContainsAny(command, `/\`) {
		resolved, err = filepath.Abs(filepath.Join(filepath.Dir(manifest.Path()), command))
	} else {
		resolved, err = exec.LookPath(command)
	}
	if err != nil {
		return "", fmt.Errorf("resolve plugin executable %q: %w", command, err)
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("inspect plugin executable: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("plugin executable must be a regular file")
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		return "", errors.New("plugin executable is not executable")
	}
	return resolved, nil
}

func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func (s *Store) save() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	temporary, err := os.CreateTemp(filepath.Dir(s.path), ".plugins-*.json")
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
	if err := os.Rename(temporaryPath, s.path); err != nil {
		return err
	}
	removeTemporary = false
	return nil
}
