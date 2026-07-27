package catalog

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/niuguy/opslens/internal/domain"
)

const (
	ManifestVersion  = 1
	maxManifestBytes = 1024 * 1024
)

type Manifest struct {
	Version  int               `json:"version"`
	Services []ManifestService `json:"services"`
}

type ManifestService struct {
	Namespace   string           `json:"namespace"`
	Name        string           `json:"name"`
	DisplayName string           `json:"displayName,omitempty"`
	Signals     []ManifestSignal `json:"signals,omitempty"`
	Queries     []ManifestQuery  `json:"queries,omitempty"`
}

type ManifestQuery struct {
	Name        string               `json:"name"`
	Language    domain.QueryLanguage `json:"language"`
	Provider    string               `json:"provider,omitempty"`
	Purpose     string               `json:"purpose,omitempty"`
	Query       string               `json:"query"`
	Description string               `json:"description,omitempty"`
}

type ManifestSignal struct {
	Kind          domain.SignalKind `json:"kind"`
	Name          string            `json:"name"`
	Description   string            `json:"description,omitempty"`
	Template      string            `json:"template,omitempty"`
	Instrument    string            `json:"instrument,omitempty"`
	Unit          string            `json:"unit,omitempty"`
	Severity      string            `json:"severity,omitempty"`
	AttributeKeys []string          `json:"attributes,omitempty"`
	SchemaURL     string            `json:"schemaUrl,omitempty"`
}

type LoadOptions struct {
	ProjectRoot  string
	ManifestPath string
	WorkspaceID  string
	ProjectID    string
	CapturedAt   time.Time
}

// LoadManifest validates a checked-in service manifest and converts it to the
// same backend-neutral snapshot consumed by SQLite and a future MongoDB store.
func LoadManifest(options LoadOptions) (domain.CatalogSnapshot, error) {
	if strings.TrimSpace(options.WorkspaceID) == "" || strings.TrimSpace(options.ProjectID) == "" {
		return domain.CatalogSnapshot{}, errors.New("catalog workspace and project are required")
	}
	sourcePath, absolutePath, err := resolveManifestPath(options.ProjectRoot, options.ManifestPath)
	if err != nil {
		return domain.CatalogSnapshot{}, err
	}

	info, err := os.Stat(absolutePath)
	if err != nil {
		return domain.CatalogSnapshot{}, fmt.Errorf("stat catalog manifest: %w", err)
	}
	if info.IsDir() {
		return domain.CatalogSnapshot{}, fmt.Errorf("catalog manifest %q is a directory", sourcePath)
	}
	if info.Size() > maxManifestBytes {
		return domain.CatalogSnapshot{}, fmt.Errorf("catalog manifest %q exceeds %d bytes", sourcePath, maxManifestBytes)
	}
	data, err := os.ReadFile(absolutePath)
	if err != nil {
		return domain.CatalogSnapshot{}, fmt.Errorf("read catalog manifest: %w", err)
	}

	var manifest Manifest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return domain.CatalogSnapshot{}, fmt.Errorf("decode catalog manifest %q: %w", sourcePath, err)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return domain.CatalogSnapshot{}, fmt.Errorf("decode catalog manifest %q: %w", sourcePath, err)
	}
	if err := validateManifest(manifest); err != nil {
		return domain.CatalogSnapshot{}, fmt.Errorf("validate catalog manifest %q: %w", sourcePath, err)
	}

	capturedAt := options.CapturedAt
	if capturedAt.IsZero() {
		capturedAt = time.Now()
	}
	sourceHash := hashBytes(data)
	source := domain.SourceRef{
		Path:      sourcePath,
		StartLine: 1,
		EndLine:   sourceLineCount(data),
	}
	snapshot := domain.CatalogSnapshot{
		WorkspaceID: options.WorkspaceID,
		ProjectID:   options.ProjectID,
		SourcePath:  sourcePath,
		ContentHash: sourceHash,
		CapturedAt:  capturedAt.UTC(),
	}
	for _, manifestService := range manifest.Services {
		serviceKey := manifestService.Namespace + "/" + manifestService.Name
		service := domain.Service{
			ID:          stableID("service", options.WorkspaceID, options.ProjectID, serviceKey),
			WorkspaceID: options.WorkspaceID,
			ProjectID:   options.ProjectID,
			Key:         serviceKey,
			Namespace:   manifestService.Namespace,
			Name:        manifestService.Name,
			DisplayName: manifestService.DisplayName,
			Source:      source,
			ContentHash: hashValue(manifestService),
			UpdatedAt:   info.ModTime().UTC(),
		}
		snapshot.Services = append(snapshot.Services, service)

		for _, manifestSignal := range manifestService.Signals {
			attributeKeys := append([]string(nil), manifestSignal.AttributeKeys...)
			sort.Strings(attributeKeys)
			signalForHash := manifestSignal
			signalForHash.AttributeKeys = attributeKeys
			snapshot.Signals = append(snapshot.Signals, domain.SignalDefinition{
				ID: stableID(
					"signal",
					options.WorkspaceID,
					options.ProjectID,
					serviceKey,
					string(manifestSignal.Kind),
					manifestSignal.Name,
				),
				WorkspaceID:   options.WorkspaceID,
				ProjectID:     options.ProjectID,
				ServiceKey:    serviceKey,
				Kind:          manifestSignal.Kind,
				Name:          manifestSignal.Name,
				Description:   manifestSignal.Description,
				Template:      manifestSignal.Template,
				Instrument:    manifestSignal.Instrument,
				Unit:          manifestSignal.Unit,
				Severity:      manifestSignal.Severity,
				AttributeKeys: attributeKeys,
				SchemaURL:     manifestSignal.SchemaURL,
				Confidence:    "explicit",
				Source:        source,
				ContentHash:   hashValue(signalForHash),
				UpdatedAt:     info.ModTime().UTC(),
			})
		}
		for _, manifestQuery := range manifestService.Queries {
			snapshot.Queries = append(snapshot.Queries, domain.QueryDefinition{
				ID: stableID(
					"query",
					options.WorkspaceID,
					options.ProjectID,
					serviceKey,
					string(manifestQuery.Language),
					manifestQuery.Name,
				),
				WorkspaceID: options.WorkspaceID,
				ProjectID:   options.ProjectID,
				ServiceKey:  serviceKey,
				Name:        manifestQuery.Name,
				Language:    manifestQuery.Language,
				Provider:    manifestQuery.Provider,
				Purpose:     manifestQuery.Purpose,
				Query:       manifestQuery.Query,
				Description: manifestQuery.Description,
				Source:      source,
				ContentHash: hashValue(manifestQuery),
				UpdatedAt:   info.ModTime().UTC(),
			})
		}
	}
	return snapshot, nil
}

func resolveManifestPath(projectRoot, manifestPath string) (string, string, error) {
	if strings.TrimSpace(projectRoot) == "" || strings.TrimSpace(manifestPath) == "" {
		return "", "", errors.New("project root and catalog manifest path are required")
	}
	root, err := filepath.Abs(projectRoot)
	if err != nil {
		return "", "", fmt.Errorf("resolve project root: %w", err)
	}
	absolutePath := manifestPath
	if !filepath.IsAbs(absolutePath) {
		absolutePath = filepath.Join(root, absolutePath)
	}
	absolutePath, err = filepath.Abs(absolutePath)
	if err != nil {
		return "", "", fmt.Errorf("resolve catalog manifest: %w", err)
	}
	relativePath, err := filepath.Rel(root, absolutePath)
	if err != nil {
		return "", "", fmt.Errorf("resolve catalog manifest source path: %w", err)
	}
	if relativePath == ".." || strings.HasPrefix(relativePath, ".."+string(filepath.Separator)) {
		return "", "", errors.New("catalog manifest must be inside the project root")
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", "", fmt.Errorf("resolve project root symlinks: %w", err)
	}
	resolvedPath, err := filepath.EvalSymlinks(absolutePath)
	if err != nil {
		return "", "", fmt.Errorf("resolve catalog manifest symlinks: %w", err)
	}
	resolvedRelativePath, err := filepath.Rel(resolvedRoot, resolvedPath)
	if err != nil {
		return "", "", fmt.Errorf("resolve catalog manifest real path: %w", err)
	}
	if resolvedRelativePath == ".." ||
		strings.HasPrefix(resolvedRelativePath, ".."+string(filepath.Separator)) {
		return "", "", errors.New("catalog manifest must be inside the project root")
	}
	return filepath.ToSlash(relativePath), absolutePath, nil
}

func validateManifest(manifest Manifest) error {
	if manifest.Version != ManifestVersion {
		return fmt.Errorf("unsupported version %d; expected %d", manifest.Version, ManifestVersion)
	}
	serviceKeys := make(map[string]struct{}, len(manifest.Services))
	for serviceIndex, service := range manifest.Services {
		namespace := strings.TrimSpace(service.Namespace)
		name := strings.TrimSpace(service.Name)
		if namespace == "" || name == "" {
			return fmt.Errorf("services[%d] requires namespace and name", serviceIndex)
		}
		if namespace != service.Namespace ||
			name != service.Name ||
			strings.Contains(service.Namespace, "/") ||
			strings.Contains(service.Name, "/") {
			return fmt.Errorf("services[%d] namespace and name must be trimmed path segments", serviceIndex)
		}
		serviceKey := service.Namespace + "/" + service.Name
		if _, exists := serviceKeys[serviceKey]; exists {
			return fmt.Errorf("duplicate service %q", serviceKey)
		}
		serviceKeys[serviceKey] = struct{}{}

		signalKeys := make(map[string]struct{}, len(service.Signals))
		for signalIndex, signal := range service.Signals {
			if !signal.Kind.Valid() {
				return fmt.Errorf(
					"service %q signals[%d] has invalid kind %q",
					serviceKey,
					signalIndex,
					signal.Kind,
				)
			}
			if strings.TrimSpace(signal.Name) == "" {
				return fmt.Errorf("service %q signals[%d] requires a name", serviceKey, signalIndex)
			}
			signalKey := string(signal.Kind) + "/" + signal.Name
			if _, exists := signalKeys[signalKey]; exists {
				return fmt.Errorf("service %q has duplicate signal %q", serviceKey, signalKey)
			}
			signalKeys[signalKey] = struct{}{}

			attributes := make(map[string]struct{}, len(signal.AttributeKeys))
			for _, attribute := range signal.AttributeKeys {
				if strings.TrimSpace(attribute) == "" || strings.TrimSpace(attribute) != attribute {
					return fmt.Errorf("service %q signal %q has an invalid attribute name", serviceKey, signalKey)
				}
				if _, exists := attributes[attribute]; exists {
					return fmt.Errorf(
						"service %q signal %q has duplicate attribute %q",
						serviceKey,
						signalKey,
						attribute,
					)
				}
				attributes[attribute] = struct{}{}
			}
		}
		queryKeys := make(map[string]struct{}, len(service.Queries))
		for queryIndex, query := range service.Queries {
			if strings.TrimSpace(query.Name) == "" || strings.TrimSpace(query.Query) == "" {
				return fmt.Errorf("service %q queries[%d] requires name and query", serviceKey, queryIndex)
			}
			if !query.Language.Valid() {
				return fmt.Errorf(
					"service %q queries[%d] has invalid language %q",
					serviceKey,
					queryIndex,
					query.Language,
				)
			}
			queryKey := string(query.Language) + "/" + query.Name
			if _, exists := queryKeys[queryKey]; exists {
				return fmt.Errorf("service %q has duplicate query %q", serviceKey, queryKey)
			}
			queryKeys[queryKey] = struct{}{}
		}
	}
	return nil
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("multiple JSON values are not allowed")
		}
		return err
	}
	return nil
}

func sourceLineCount(data []byte) int {
	lines := bytes.Count(data, []byte{'\n'})
	if len(data) == 0 || data[len(data)-1] != '\n' {
		lines++
	}
	if lines == 0 {
		return 1
	}
	return lines
}

func stableID(prefix string, parts ...string) string {
	hasher := sha256.New()
	for _, part := range parts {
		_, _ = hasher.Write([]byte(part))
		_, _ = hasher.Write([]byte{0})
	}
	return prefix + ":" + hex.EncodeToString(hasher.Sum(nil)[:12])
}

func hashBytes(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}

func hashValue(value any) string {
	encoded, _ := json.Marshal(value)
	return hashBytes(encoded)
}
