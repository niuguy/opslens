package prometheus

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/niuguy/opslens/internal/domain"
	"gopkg.in/yaml.v3"
)

const maxRuleFileBytes = 4 * 1024 * 1024

type LoadOptions struct {
	ProjectRoot string
	Path        string
	WorkspaceID string
	ProjectID   string
	ServiceKey  string
	CapturedAt  time.Time
}

func LoadRules(options LoadOptions) (domain.CatalogSnapshot, error) {
	if strings.TrimSpace(options.WorkspaceID) == "" ||
		strings.TrimSpace(options.ProjectID) == "" ||
		strings.TrimSpace(options.ServiceKey) == "" {
		return domain.CatalogSnapshot{}, errors.New("rule workspace, project, and service key are required")
	}
	sourcePath, absolutePath, err := resolvePath(options.ProjectRoot, options.Path)
	if err != nil {
		return domain.CatalogSnapshot{}, err
	}
	info, err := os.Stat(absolutePath)
	if err != nil {
		return domain.CatalogSnapshot{}, fmt.Errorf("stat Prometheus rule file: %w", err)
	}
	if info.IsDir() {
		return domain.CatalogSnapshot{}, fmt.Errorf("Prometheus rule source %q is a directory", sourcePath)
	}
	if info.Size() > maxRuleFileBytes {
		return domain.CatalogSnapshot{}, fmt.Errorf("Prometheus rule source %q exceeds %d bytes", sourcePath, maxRuleFileBytes)
	}
	data, err := os.ReadFile(absolutePath)
	if err != nil {
		return domain.CatalogSnapshot{}, fmt.Errorf("read Prometheus rule file: %w", err)
	}
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return domain.CatalogSnapshot{}, fmt.Errorf("decode Prometheus rule file %q: %w", sourcePath, err)
	}
	root, err := documentMapping(&document)
	if err != nil {
		return domain.CatalogSnapshot{}, fmt.Errorf("validate Prometheus rule file %q: %w", sourcePath, err)
	}
	rootFields, err := fields(root, map[string]bool{"groups": true})
	if err != nil {
		return domain.CatalogSnapshot{}, fmt.Errorf("validate Prometheus rule file %q: %w", sourcePath, err)
	}
	groups := rootFields["groups"]
	if groups == nil || groups.Kind != yaml.SequenceNode {
		return domain.CatalogSnapshot{}, fmt.Errorf("validate Prometheus rule file %q: groups must be a sequence", sourcePath)
	}

	capturedAt := options.CapturedAt
	if capturedAt.IsZero() {
		capturedAt = time.Now()
	}
	snapshot := domain.CatalogSnapshot{
		WorkspaceID: options.WorkspaceID,
		ProjectID:   options.ProjectID,
		SourcePath:  sourcePath,
		ContentHash: hash(string(data)),
		CapturedAt:  capturedAt.UTC(),
	}
	groupNames := make(map[string]struct{}, len(groups.Content))
	for groupIndex, groupNode := range groups.Content {
		group, err := fields(groupNode, map[string]bool{
			"name": true, "interval": true, "limit": true, "query_offset": true,
			"labels": true, "rules": true,
		})
		if err != nil {
			return domain.CatalogSnapshot{}, fmt.Errorf("%s group[%d]: %w", sourcePath, groupIndex, err)
		}
		groupName := scalar(group["name"])
		if groupName == "" {
			return domain.CatalogSnapshot{}, fmt.Errorf("%s group[%d]: name is required", sourcePath, groupIndex)
		}
		if _, duplicate := groupNames[groupName]; duplicate {
			return domain.CatalogSnapshot{}, fmt.Errorf("%s group[%d]: duplicate group %q", sourcePath, groupIndex, groupName)
		}
		groupNames[groupName] = struct{}{}
		groupLabels, err := stringMap(group["labels"])
		if err != nil {
			return domain.CatalogSnapshot{}, fmt.Errorf("%s group %q labels: %w", sourcePath, groupName, err)
		}
		rules := group["rules"]
		if rules == nil || rules.Kind != yaml.SequenceNode {
			return domain.CatalogSnapshot{}, fmt.Errorf("%s group %q: rules must be a sequence", sourcePath, groupName)
		}
		for ruleIndex, ruleNode := range rules.Content {
			signal, query, err := parseRule(
				ruleNode,
				options,
				sourcePath,
				info.ModTime().UTC(),
				groupName,
				groupLabels,
			)
			if err != nil {
				return domain.CatalogSnapshot{}, fmt.Errorf(
					"%s group %q rule[%d]: %w",
					sourcePath,
					groupName,
					ruleIndex,
					err,
				)
			}
			snapshot.Signals = append(snapshot.Signals, signal)
			snapshot.Queries = append(snapshot.Queries, query)
		}
	}
	return snapshot, nil
}

func parseRule(
	node *yaml.Node,
	options LoadOptions,
	sourcePath string,
	updatedAt time.Time,
	groupName string,
	groupLabels map[string]string,
) (domain.SignalDefinition, domain.QueryDefinition, error) {
	rule, err := fields(node, map[string]bool{
		"record": true, "alert": true, "expr": true, "for": true,
		"keep_firing_for": true, "labels": true, "annotations": true,
	})
	if err != nil {
		return domain.SignalDefinition{}, domain.QueryDefinition{}, err
	}
	recordName := scalar(rule["record"])
	alertName := scalar(rule["alert"])
	if (recordName == "") == (alertName == "") {
		return domain.SignalDefinition{}, domain.QueryDefinition{}, errors.New("exactly one of record or alert is required")
	}
	expression := scalar(rule["expr"])
	if expression == "" {
		return domain.SignalDefinition{}, domain.QueryDefinition{}, errors.New("expr is required")
	}
	labels := cloneMap(groupLabels)
	ruleLabels, err := stringMap(rule["labels"])
	if err != nil {
		return domain.SignalDefinition{}, domain.QueryDefinition{}, fmt.Errorf("labels: %w", err)
	}
	for key, value := range ruleLabels {
		labels[key] = value
	}
	annotations, err := stringMap(rule["annotations"])
	if err != nil {
		return domain.SignalDefinition{}, domain.QueryDefinition{}, fmt.Errorf("annotations: %w", err)
	}
	attributes := sortedKeys(labels)
	description := strings.TrimSpace(strings.Join(
		nonEmpty(annotations["summary"], annotations["description"]),
		" — ",
	))
	name := recordName
	kind := domain.SignalKindMetric
	purpose := "recording_rule"
	instrument := "recording_rule"
	severity := ""
	if alertName != "" {
		name = alertName
		kind = domain.SignalKindAlert
		purpose = "alert"
		instrument = ""
		severity = labels["severity"]
	}
	source := domain.SourceRef{
		Path:      sourcePath,
		StartLine: node.Line,
		EndLine:   maxLine(node),
	}
	identity := []string{
		options.WorkspaceID, options.ProjectID, options.ServiceKey,
		sourcePath, groupName, purpose, name,
	}
	contentHash := hash(
		strings.Join(identity, "\x00") +
			"\x00" + expression +
			"\x00" + formatMap(labels) +
			"\x00" + description,
	)
	signal := domain.SignalDefinition{
		ID:            stableID("signal", identity...),
		WorkspaceID:   options.WorkspaceID,
		ProjectID:     options.ProjectID,
		ServiceKey:    options.ServiceKey,
		Kind:          kind,
		Name:          name,
		Description:   description,
		Instrument:    instrument,
		Severity:      severity,
		AttributeKeys: attributes,
		Confidence:    "explicit",
		Source:        source,
		ContentHash:   contentHash,
		UpdatedAt:     updatedAt,
	}
	query := domain.QueryDefinition{
		ID:          stableID("query", identity...),
		WorkspaceID: options.WorkspaceID,
		ProjectID:   options.ProjectID,
		ServiceKey:  options.ServiceKey,
		Name:        name,
		Language:    domain.QueryLanguagePromQL,
		Provider:    "prometheus",
		Purpose:     purpose,
		Query:       expression,
		Description: description,
		Source:      source,
		ContentHash: contentHash,
		UpdatedAt:   updatedAt,
	}
	return signal, query, nil
}

func documentMapping(document *yaml.Node) (*yaml.Node, error) {
	if document.Kind != yaml.DocumentNode || len(document.Content) != 1 {
		return nil, errors.New("expected one YAML document")
	}
	root := document.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("root must be a mapping")
	}
	return root, nil
}

func fields(node *yaml.Node, allowed map[string]bool) (map[string]*yaml.Node, error) {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil, errors.New("expected a mapping")
	}
	result := make(map[string]*yaml.Node, len(node.Content)/2)
	for index := 0; index < len(node.Content); index += 2 {
		key := node.Content[index].Value
		if !allowed[key] {
			return nil, fmt.Errorf("unknown field %q at line %d", key, node.Content[index].Line)
		}
		if _, duplicate := result[key]; duplicate {
			return nil, fmt.Errorf("duplicate field %q at line %d", key, node.Content[index].Line)
		}
		result[key] = node.Content[index+1]
	}
	return result, nil
}

func scalar(node *yaml.Node) string {
	if node == nil || node.Kind != yaml.ScalarNode {
		return ""
	}
	return strings.TrimSpace(node.Value)
}

func stringMap(node *yaml.Node) (map[string]string, error) {
	if node == nil {
		return map[string]string{}, nil
	}
	if node.Kind != yaml.MappingNode {
		return nil, errors.New("expected a mapping")
	}
	values := make(map[string]string, len(node.Content)/2)
	for index := 0; index < len(node.Content); index += 2 {
		key := scalar(node.Content[index])
		value := scalar(node.Content[index+1])
		if key == "" {
			return nil, fmt.Errorf("empty key at line %d", node.Content[index].Line)
		}
		if _, duplicate := values[key]; duplicate {
			return nil, fmt.Errorf("duplicate key %q at line %d", key, node.Content[index].Line)
		}
		values[key] = value
	}
	return values, nil
}

func maxLine(node *yaml.Node) int {
	maximum := node.Line
	if node.Kind == yaml.ScalarNode {
		maximum += strings.Count(node.Value, "\n")
	}
	for _, child := range node.Content {
		if line := maxLine(child); line > maximum {
			maximum = line
		}
	}
	return maximum
}

func resolvePath(projectRoot, source string) (string, string, error) {
	if strings.TrimSpace(projectRoot) == "" || strings.TrimSpace(source) == "" {
		return "", "", errors.New("project root and Prometheus rule file are required")
	}
	root, err := filepath.Abs(projectRoot)
	if err != nil {
		return "", "", fmt.Errorf("resolve project root: %w", err)
	}
	absolute := source
	if !filepath.IsAbs(absolute) {
		absolute = filepath.Join(root, absolute)
	}
	absolute, err = filepath.Abs(absolute)
	if err != nil {
		return "", "", fmt.Errorf("resolve Prometheus rule file: %w", err)
	}
	relative, err := filepath.Rel(root, absolute)
	if err != nil {
		return "", "", fmt.Errorf("resolve Prometheus rule source path: %w", err)
	}
	if outside(relative) {
		return "", "", errors.New("Prometheus rule file must be inside the project root")
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", "", fmt.Errorf("resolve project root symlinks: %w", err)
	}
	resolvedPath, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", "", fmt.Errorf("resolve Prometheus rule file symlinks: %w", err)
	}
	resolvedRelative, err := filepath.Rel(resolvedRoot, resolvedPath)
	if err != nil {
		return "", "", fmt.Errorf("resolve Prometheus rule file real path: %w", err)
	}
	if outside(resolvedRelative) {
		return "", "", errors.New("Prometheus rule file must be inside the project root")
	}
	return filepath.ToSlash(relative), absolute, nil
}

func outside(relative string) bool {
	return relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func stableID(prefix string, parts ...string) string {
	hasher := sha256.New()
	for _, part := range parts {
		_, _ = hasher.Write([]byte(part))
		_, _ = hasher.Write([]byte{0})
	}
	return prefix + ":" + hex.EncodeToString(hasher.Sum(nil)[:12])
}

func hash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func cloneMap(values map[string]string) map[string]string {
	cloned := make(map[string]string, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}

func sortedKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func formatMap(values map[string]string) string {
	keys := sortedKeys(values)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+values[key])
	}
	return strings.Join(parts, ",")
}

func nonEmpty(values ...string) []string {
	var result []string
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			result = append(result, strings.TrimSpace(value))
		}
	}
	return result
}
