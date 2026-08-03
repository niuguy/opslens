package playbook

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/niuguy/opslens/internal/domain"
	"gopkg.in/yaml.v3"
)

const (
	APIVersion   = "opslens.playbook/v1alpha1"
	Kind         = "InvestigationPlaybook"
	MaxFileBytes = 256 * 1024
)

var identifierPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)

var ignoredDiscoveryDirectories = map[string]struct{}{
	".git":         {},
	".opslens":     {},
	"build":        {},
	"coverage":     {},
	"dist":         {},
	"node_modules": {},
	"target":       {},
	"vendor":       {},
}

type Playbook struct {
	APIVersion string   `json:"apiVersion" yaml:"apiVersion"`
	Kind       string   `json:"kind" yaml:"kind"`
	Metadata   Metadata `json:"metadata" yaml:"metadata"`
	Spec       Spec     `json:"spec" yaml:"spec"`

	SourcePath string `json:"sourcePath,omitempty" yaml:"-"`
}

type Metadata struct {
	ID           string      `json:"id" yaml:"id"`
	Title        string      `json:"title" yaml:"title"`
	Version      string      `json:"version" yaml:"version"`
	Description  string      `json:"description,omitempty" yaml:"description,omitempty"`
	Owners       []string    `json:"owners" yaml:"owners"`
	Tags         []string    `json:"tags,omitempty" yaml:"tags,omitempty"`
	LastReviewed string      `json:"lastReviewed" yaml:"lastReviewed"`
	Sources      []SourceRef `json:"sources,omitempty" yaml:"sources,omitempty"`
}

type SourceRef struct {
	Title   string `json:"title" yaml:"title"`
	URL     string `json:"url" yaml:"url"`
	License string `json:"license,omitempty" yaml:"license,omitempty"`
}

type Spec struct {
	Services      []string            `json:"services,omitempty" yaml:"services,omitempty"`
	Triggers      Triggers            `json:"triggers" yaml:"triggers"`
	Prerequisites []string            `json:"prerequisites,omitempty" yaml:"prerequisites,omitempty"`
	Evidence      []EvidenceRequest   `json:"evidence,omitempty" yaml:"evidence,omitempty"`
	Investigation []InvestigationStep `json:"investigation" yaml:"investigation"`
	Mitigations   []Mitigation        `json:"mitigations,omitempty" yaml:"mitigations,omitempty"`
	Escalation    []string            `json:"escalation,omitempty" yaml:"escalation,omitempty"`
	Completion    []string            `json:"completion,omitempty" yaml:"completion,omitempty"`
}

type Triggers struct {
	Alerts   []string `json:"alerts,omitempty" yaml:"alerts,omitempty"`
	Errors   []string `json:"errors,omitempty" yaml:"errors,omitempty"`
	Symptoms []string `json:"symptoms,omitempty" yaml:"symptoms,omitempty"`
}

type EvidenceKind string

const (
	EvidenceLog      EvidenceKind = "log"
	EvidenceMetric   EvidenceKind = "metric"
	EvidenceTrace    EvidenceKind = "trace"
	EvidenceDocument EvidenceKind = "document"
	EvidenceHistory  EvidenceKind = "history"
	EvidenceManual   EvidenceKind = "manual"
)

func (kind EvidenceKind) valid() bool {
	switch kind {
	case EvidenceLog, EvidenceMetric, EvidenceTrace, EvidenceDocument,
		EvidenceHistory, EvidenceManual:
		return true
	default:
		return false
	}
}

type EvidenceRequest struct {
	ID          string       `json:"id" yaml:"id"`
	Kind        EvidenceKind `json:"kind" yaml:"kind"`
	Service     string       `json:"service,omitempty" yaml:"service,omitempty"`
	Purpose     string       `json:"purpose" yaml:"purpose"`
	Query       *Query       `json:"query,omitempty" yaml:"query,omitempty"`
	Supports    []string     `json:"supports,omitempty" yaml:"supports,omitempty"`
	Contradicts []string     `json:"contradicts,omitempty" yaml:"contradicts,omitempty"`
}

type Query struct {
	Language   domain.QueryLanguage `json:"language" yaml:"language"`
	Provider   string               `json:"provider,omitempty" yaml:"provider,omitempty"`
	Expression string               `json:"expression" yaml:"expression"`
}

type InvestigationStep struct {
	ID           string   `json:"id" yaml:"id"`
	Instruction  string   `json:"instruction" yaml:"instruction"`
	EvidenceRefs []string `json:"evidenceRefs,omitempty" yaml:"evidenceRefs,omitempty"`
}

type Mitigation struct {
	ID               string   `json:"id" yaml:"id"`
	Action           string   `json:"action" yaml:"action"`
	Risk             string   `json:"risk" yaml:"risk"`
	RequiresApproval *bool    `json:"requiresApproval" yaml:"requiresApproval"`
	Validation       []string `json:"validation" yaml:"validation"`
	Rollback         []string `json:"rollback" yaml:"rollback"`
}

type ValidationResult struct {
	Path      string `json:"path"`
	ID        string `json:"id"`
	Title     string `json:"title"`
	Version   string `json:"version"`
	Queries   int    `json:"queries"`
	Validated bool   `json:"validated"`
}

func IsPath(path string) bool {
	name := strings.ToLower(filepath.Base(path))
	return strings.HasSuffix(name, ".opslens-playbook.yaml") ||
		strings.HasSuffix(name, ".opslens-playbook.yml")
}

func LoadFile(projectRoot, path string) (Playbook, []byte, error) {
	root, absolute, relative, err := resolvePath(projectRoot, path)
	if err != nil {
		return Playbook{}, nil, err
	}
	_ = root
	info, err := os.Stat(absolute)
	if err != nil {
		return Playbook{}, nil, fmt.Errorf("stat playbook %q: %w", relative, err)
	}
	if info.IsDir() {
		return Playbook{}, nil, fmt.Errorf("playbook %q is a directory", relative)
	}
	if info.Size() > MaxFileBytes {
		return Playbook{}, nil, fmt.Errorf(
			"playbook %q exceeds the %d-byte limit",
			relative,
			MaxFileBytes,
		)
	}
	data, err := os.ReadFile(absolute)
	if err != nil {
		return Playbook{}, nil, fmt.Errorf("read playbook %q: %w", relative, err)
	}
	result, err := Parse(data)
	if err != nil {
		return Playbook{}, nil, fmt.Errorf("validate playbook %q: %w", relative, err)
	}
	result.SourcePath = relative
	return result, data, nil
}

func Parse(data []byte) (Playbook, error) {
	if len(data) == 0 {
		return Playbook{}, errors.New("playbook is empty")
	}
	if len(data) > MaxFileBytes {
		return Playbook{}, fmt.Errorf("playbook exceeds the %d-byte limit", MaxFileBytes)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	var result Playbook
	if err := decoder.Decode(&result); err != nil {
		return Playbook{}, fmt.Errorf("decode YAML: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return Playbook{}, errors.New("multiple YAML documents are not allowed")
		}
		return Playbook{}, fmt.Errorf("decode trailing YAML: %w", err)
	}
	if err := Validate(result); err != nil {
		return Playbook{}, err
	}
	return result, nil
}

func Discover(projectRoot, path string) ([]Playbook, error) {
	_, absolute, _, err := resolvePath(projectRoot, path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		if !IsPath(absolute) {
			return nil, fmt.Errorf(
				"playbook file must end in .opslens-playbook.yaml or .opslens-playbook.yml",
			)
		}
		result, _, err := LoadFile(projectRoot, absolute)
		if err != nil {
			return nil, err
		}
		return []Playbook{result}, nil
	}
	var results []Playbook
	err = filepath.WalkDir(absolute, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() && current != absolute {
			if _, ignored := ignoredDiscoveryDirectories[entry.Name()]; ignored {
				return filepath.SkipDir
			}
		}
		if entry.IsDir() || !IsPath(entry.Name()) {
			return nil
		}
		result, _, err := LoadFile(projectRoot, current)
		if err != nil {
			return err
		}
		results = append(results, result)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(results, func(i, j int) bool {
		return results[i].SourcePath < results[j].SourcePath
	})
	ids := make(map[string]string, len(results))
	for _, result := range results {
		if previous, exists := ids[result.Metadata.ID]; exists {
			return nil, fmt.Errorf(
				"duplicate playbook ID %q in %s and %s",
				result.Metadata.ID,
				previous,
				result.SourcePath,
			)
		}
		ids[result.Metadata.ID] = result.SourcePath
	}
	return results, nil
}

func Validate(playbook Playbook) error {
	if playbook.APIVersion != APIVersion {
		return fmt.Errorf(
			"unsupported apiVersion %q; expected %q",
			playbook.APIVersion,
			APIVersion,
		)
	}
	if playbook.Kind != Kind {
		return fmt.Errorf("unsupported kind %q; expected %q", playbook.Kind, Kind)
	}
	if err := validateIdentifier("metadata.id", playbook.Metadata.ID); err != nil {
		return err
	}
	for field, value := range map[string]string{
		"metadata.title":        playbook.Metadata.Title,
		"metadata.version":      playbook.Metadata.Version,
		"metadata.lastReviewed": playbook.Metadata.LastReviewed,
	} {
		if strings.TrimSpace(value) == "" || value != strings.TrimSpace(value) {
			return fmt.Errorf("%s must be a non-empty trimmed string", field)
		}
	}
	if _, err := time.Parse("2006-01-02", playbook.Metadata.LastReviewed); err != nil {
		return errors.New("metadata.lastReviewed must use YYYY-MM-DD")
	}
	if err := validateUniqueStrings("metadata.owners", playbook.Metadata.Owners, true); err != nil {
		return err
	}
	if err := validateUniqueStrings("metadata.tags", playbook.Metadata.Tags, false); err != nil {
		return err
	}
	for index, source := range playbook.Metadata.Sources {
		prefix := fmt.Sprintf("metadata.sources[%d]", index)
		if strings.TrimSpace(source.Title) == "" ||
			source.Title != strings.TrimSpace(source.Title) {
			return fmt.Errorf("%s.title must be a non-empty trimmed string", prefix)
		}
		parsedURL, err := url.ParseRequestURI(source.URL)
		if err != nil || !parsedURL.IsAbs() {
			return fmt.Errorf("%s.url must be an absolute URI", prefix)
		}
		if source.License != strings.TrimSpace(source.License) {
			return fmt.Errorf("%s.license must be trimmed", prefix)
		}
	}
	if err := validateUniqueStrings("spec.services", playbook.Spec.Services, false); err != nil {
		return err
	}
	for index, service := range playbook.Spec.Services {
		if strings.Count(service, "/") != 1 {
			return fmt.Errorf(
				"spec.services[%d] must use namespace/name syntax",
				index,
			)
		}
		parts := strings.Split(service, "/")
		if parts[0] == "" || parts[1] == "" {
			return fmt.Errorf("spec.services[%d] must use namespace/name syntax", index)
		}
	}
	triggerCount := len(playbook.Spec.Triggers.Alerts) +
		len(playbook.Spec.Triggers.Errors) +
		len(playbook.Spec.Triggers.Symptoms)
	if triggerCount == 0 {
		return errors.New("spec.triggers requires at least one alert, error, or symptom")
	}
	for name, values := range map[string][]string{
		"spec.triggers.alerts":   playbook.Spec.Triggers.Alerts,
		"spec.triggers.errors":   playbook.Spec.Triggers.Errors,
		"spec.triggers.symptoms": playbook.Spec.Triggers.Symptoms,
		"spec.prerequisites":     playbook.Spec.Prerequisites,
		"spec.escalation":        playbook.Spec.Escalation,
		"spec.completion":        playbook.Spec.Completion,
	} {
		if err := validateUniqueStrings(name, values, false); err != nil {
			return err
		}
	}
	evidenceIDs := make(map[string]struct{}, len(playbook.Spec.Evidence))
	for index, evidence := range playbook.Spec.Evidence {
		prefix := fmt.Sprintf("spec.evidence[%d]", index)
		if err := validateIdentifier(prefix+".id", evidence.ID); err != nil {
			return err
		}
		if _, exists := evidenceIDs[evidence.ID]; exists {
			return fmt.Errorf("duplicate evidence ID %q", evidence.ID)
		}
		evidenceIDs[evidence.ID] = struct{}{}
		if !evidence.Kind.valid() {
			return fmt.Errorf("%s.kind %q is invalid", prefix, evidence.Kind)
		}
		if strings.TrimSpace(evidence.Purpose) == "" {
			return fmt.Errorf("%s.purpose is required", prefix)
		}
		if evidence.Service != "" &&
			!contains(playbook.Spec.Services, evidence.Service) {
			return fmt.Errorf(
				"%s.service %q is not declared in spec.services",
				prefix,
				evidence.Service,
			)
		}
		if err := validateEvidenceQuery(prefix, evidence); err != nil {
			return err
		}
		if err := validateUniqueStrings(prefix+".supports", evidence.Supports, false); err != nil {
			return err
		}
		if err := validateUniqueStrings(prefix+".contradicts", evidence.Contradicts, false); err != nil {
			return err
		}
	}
	if len(playbook.Spec.Investigation) == 0 {
		return errors.New("spec.investigation requires at least one step")
	}
	stepIDs := make(map[string]struct{}, len(playbook.Spec.Investigation))
	for index, step := range playbook.Spec.Investigation {
		prefix := fmt.Sprintf("spec.investigation[%d]", index)
		if err := validateIdentifier(prefix+".id", step.ID); err != nil {
			return err
		}
		if _, exists := stepIDs[step.ID]; exists {
			return fmt.Errorf("duplicate investigation step ID %q", step.ID)
		}
		stepIDs[step.ID] = struct{}{}
		if strings.TrimSpace(step.Instruction) == "" {
			return fmt.Errorf("%s.instruction is required", prefix)
		}
		if err := validateUniqueStrings(prefix+".evidenceRefs", step.EvidenceRefs, false); err != nil {
			return err
		}
		for _, reference := range step.EvidenceRefs {
			if _, exists := evidenceIDs[reference]; !exists {
				return fmt.Errorf("%s references unknown evidence %q", prefix, reference)
			}
		}
	}
	mitigationIDs := make(map[string]struct{}, len(playbook.Spec.Mitigations))
	for index, mitigation := range playbook.Spec.Mitigations {
		prefix := fmt.Sprintf("spec.mitigations[%d]", index)
		if err := validateIdentifier(prefix+".id", mitigation.ID); err != nil {
			return err
		}
		if _, exists := mitigationIDs[mitigation.ID]; exists {
			return fmt.Errorf("duplicate mitigation ID %q", mitigation.ID)
		}
		mitigationIDs[mitigation.ID] = struct{}{}
		if strings.TrimSpace(mitigation.Action) == "" ||
			strings.TrimSpace(mitigation.Risk) == "" {
			return fmt.Errorf("%s.action and risk are required", prefix)
		}
		if mitigation.RequiresApproval == nil || !*mitigation.RequiresApproval {
			return fmt.Errorf("%s.requiresApproval must be true", prefix)
		}
		if err := validateUniqueStrings(prefix+".validation", mitigation.Validation, true); err != nil {
			return err
		}
		if err := validateUniqueStrings(prefix+".rollback", mitigation.Rollback, true); err != nil {
			return err
		}
	}
	return nil
}

func CatalogSnapshot(
	playbook Playbook,
	data []byte,
	workspaceID string,
	projectID string,
	updatedAt time.Time,
) (domain.CatalogSnapshot, error) {
	if err := Validate(playbook); err != nil {
		return domain.CatalogSnapshot{}, err
	}
	if strings.TrimSpace(workspaceID) == "" || strings.TrimSpace(projectID) == "" {
		return domain.CatalogSnapshot{}, errors.New("playbook workspace and project are required")
	}
	if strings.TrimSpace(playbook.SourcePath) == "" {
		return domain.CatalogSnapshot{}, errors.New("playbook source path is required")
	}
	if updatedAt.IsZero() {
		updatedAt = time.Now()
	}
	source := domain.SourceRef{
		Path:      playbook.SourcePath,
		StartLine: 1,
		EndLine:   lineCount(data),
	}
	snapshot := domain.CatalogSnapshot{
		WorkspaceID: workspaceID,
		ProjectID:   projectID,
		SourcePath:  playbook.SourcePath,
		ContentHash: hashBytes(data),
		CapturedAt:  updatedAt.UTC(),
	}
	for _, request := range playbook.Spec.Evidence {
		if request.Query == nil {
			continue
		}
		snapshot.Queries = append(snapshot.Queries, domain.QueryDefinition{
			ID: stableID(
				"playbook-query",
				workspaceID,
				projectID,
				playbook.Metadata.ID,
				request.ID,
			),
			WorkspaceID: workspaceID,
			ProjectID:   projectID,
			ServiceKey:  request.Service,
			Name:        request.ID,
			Language:    request.Query.Language,
			Provider:    queryProvider(*request.Query),
			Purpose:     request.Purpose,
			Query:       request.Query.Expression,
			Description: "OpsLens playbook " + playbook.Metadata.ID,
			Source:      source,
			ContentHash: hashValue(request),
			UpdatedAt:   updatedAt.UTC(),
		})
	}
	return snapshot, nil
}

func validationResult(playbook Playbook) ValidationResult {
	queries := 0
	for _, evidence := range playbook.Spec.Evidence {
		if evidence.Query != nil {
			queries++
		}
	}
	return ValidationResult{
		Path:      playbook.SourcePath,
		ID:        playbook.Metadata.ID,
		Title:     playbook.Metadata.Title,
		Version:   playbook.Metadata.Version,
		Queries:   queries,
		Validated: true,
	}
}

func ValidationResults(playbooks []Playbook) []ValidationResult {
	results := make([]ValidationResult, len(playbooks))
	for index, playbook := range playbooks {
		results[index] = validationResult(playbook)
	}
	return results
}

func validateEvidenceQuery(prefix string, evidence EvidenceRequest) error {
	if evidence.Query == nil {
		if evidence.Kind == EvidenceLog ||
			evidence.Kind == EvidenceMetric ||
			evidence.Kind == EvidenceTrace {
			return fmt.Errorf("%s.query is required for %s evidence", prefix, evidence.Kind)
		}
		return nil
	}
	if strings.TrimSpace(evidence.Service) == "" {
		return fmt.Errorf("%s.service is required when query is present", prefix)
	}
	if strings.TrimSpace(evidence.Query.Expression) == "" {
		return fmt.Errorf("%s.query.expression is required", prefix)
	}
	if !evidence.Query.Language.Valid() {
		return fmt.Errorf(
			"%s.query.language %q is invalid",
			prefix,
			evidence.Query.Language,
		)
	}
	valid := false
	switch evidence.Kind {
	case EvidenceLog:
		valid = evidence.Query.Language == domain.QueryLanguageLogQL
	case EvidenceMetric:
		valid = evidence.Query.Language == domain.QueryLanguagePromQL
	case EvidenceTrace:
		valid = evidence.Query.Language == domain.QueryLanguageTraceQL ||
			evidence.Query.Language == domain.QueryLanguageJaeger
	default:
		return fmt.Errorf("%s.query is only allowed for log, metric, or trace evidence", prefix)
	}
	if !valid {
		return fmt.Errorf(
			"%s kind %q is incompatible with query language %q",
			prefix,
			evidence.Kind,
			evidence.Query.Language,
		)
	}
	return nil
}

func validateIdentifier(field, value string) error {
	if !identifierPattern.MatchString(value) {
		return fmt.Errorf(
			"%s must match %s",
			field,
			identifierPattern.String(),
		)
	}
	return nil
}

func validateUniqueStrings(field string, values []string, required bool) error {
	if required && len(values) == 0 {
		return fmt.Errorf("%s requires at least one value", field)
	}
	seen := make(map[string]struct{}, len(values))
	for index, value := range values {
		if strings.TrimSpace(value) == "" || value != strings.TrimSpace(value) {
			return fmt.Errorf("%s[%d] must be a non-empty trimmed string", field, index)
		}
		if _, exists := seen[value]; exists {
			return fmt.Errorf("%s contains duplicate value %q", field, value)
		}
		seen[value] = struct{}{}
	}
	return nil
}

func resolvePath(projectRoot, path string) (string, string, string, error) {
	if strings.TrimSpace(projectRoot) == "" {
		return "", "", "", errors.New("project root is required")
	}
	root, err := filepath.Abs(projectRoot)
	if err != nil {
		return "", "", "", err
	}
	if strings.TrimSpace(path) == "" {
		path = root
	} else if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", "", "", err
	}
	relative, err := filepath.Rel(root, absolute)
	if err != nil {
		return "", "", "", err
	}
	if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", "", "", errors.New("playbook path must be inside the project root")
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve project root: %w", err)
	}
	resolvedPath, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve playbook path: %w", err)
	}
	resolvedRelative, err := filepath.Rel(resolvedRoot, resolvedPath)
	if err != nil {
		return "", "", "", err
	}
	if resolvedRelative == ".." ||
		strings.HasPrefix(resolvedRelative, ".."+string(filepath.Separator)) {
		return "", "", "", errors.New(
			"playbook path resolves outside the project root",
		)
	}
	return root, absolute, filepath.ToSlash(relative), nil
}

func queryProvider(query Query) string {
	if strings.TrimSpace(query.Provider) != "" {
		return strings.TrimSpace(query.Provider)
	}
	switch query.Language {
	case domain.QueryLanguagePromQL:
		return "prometheus"
	case domain.QueryLanguageLogQL:
		return "loki"
	case domain.QueryLanguageTraceQL:
		return "tempo"
	case domain.QueryLanguageJaeger:
		return "jaeger"
	default:
		return ""
	}
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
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
	encoded, _ := yaml.Marshal(value)
	return hashBytes(encoded)
}

func lineCount(data []byte) int {
	lines := bytes.Count(data, []byte{'\n'})
	if len(data) == 0 || data[len(data)-1] != '\n' {
		lines++
	}
	return max(lines, 1)
}
