package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/niuguy/opslens/internal/domain"
)

const (
	OwnerKindCatalogSource = "catalog_source"
	OwnerKindIncident      = "incident"
	OwnerKindObservation   = "observation"
	OwnerKindRemediation   = "remediation_issue"
)

func Results(projection domain.EvidenceProjection) []domain.SearchResult {
	results := make([]domain.SearchResult, 0, len(projection.Documents))
	for _, document := range projection.Documents {
		results = append(results, domain.SearchResult{
			ChunkID:      document.ID,
			DocumentID:   document.OwnerID,
			EvidenceKind: document.Kind,
			ServiceKey:   document.ServiceKey,
			IncidentID:   document.IncidentID,
			Path:         document.Path,
			SourceURL:    document.SourceURL,
			StartLine:    document.StartLine,
			EndLine:      document.EndLine,
			Content:      document.Content,
		})
	}
	return results
}

func Catalog(snapshot domain.CatalogSnapshot) domain.EvidenceProjection {
	projection := domain.EvidenceProjection{
		WorkspaceID: snapshot.WorkspaceID,
		ProjectID:   snapshot.ProjectID,
		OwnerKind:   OwnerKindCatalogSource,
		OwnerID:     snapshot.SourcePath,
		Documents: make(
			[]domain.SearchEvidence,
			0,
			len(snapshot.Services)+len(snapshot.Signals)+len(snapshot.Queries),
		),
	}
	for _, service := range snapshot.Services {
		title := "Service " + service.Key
		var content strings.Builder
		fmt.Fprintf(&content, "Service: %s\n", service.Key)
		fmt.Fprintf(&content, "Namespace: %s\n", service.Namespace)
		fmt.Fprintf(&content, "Name: %s\n", service.Name)
		if service.DisplayName != "" {
			fmt.Fprintf(&content, "Display name: %s\n", service.DisplayName)
		}
		projection.Documents = append(projection.Documents, domain.SearchEvidence{
			ID:          "evidence:" + service.ID,
			WorkspaceID: service.WorkspaceID,
			ProjectID:   service.ProjectID,
			OwnerKind:   OwnerKindCatalogSource,
			OwnerID:     snapshot.SourcePath,
			Kind:        domain.EvidenceKindService,
			ServiceKey:  service.Key,
			Title:       title,
			Content:     content.String(),
			Path:        service.Source.Path,
			StartLine:   service.Source.StartLine,
			EndLine:     service.Source.EndLine,
			ContentHash: hash(title + "\x00" + content.String()),
			UpdatedAt:   service.UpdatedAt,
		})
	}
	for _, signal := range snapshot.Signals {
		title := fmt.Sprintf("%s signal %s", signal.Kind, signal.Name)
		var content strings.Builder
		fmt.Fprintf(&content, "Signal: %s\n", signal.Name)
		fmt.Fprintf(&content, "Kind: %s\n", signal.Kind)
		fmt.Fprintf(&content, "Service: %s\n", signal.ServiceKey)
		if signal.Description != "" {
			fmt.Fprintf(&content, "Description: %s\n", signal.Description)
		}
		if signal.Template != "" {
			fmt.Fprintf(&content, "Template: %s\n", signal.Template)
		}
		if signal.Instrument != "" {
			fmt.Fprintf(&content, "Instrument: %s\n", signal.Instrument)
		}
		if signal.Unit != "" {
			fmt.Fprintf(&content, "Unit: %s\n", signal.Unit)
		}
		if signal.Severity != "" {
			fmt.Fprintf(&content, "Severity: %s\n", signal.Severity)
		}
		if len(signal.AttributeKeys) > 0 {
			fmt.Fprintf(&content, "Attributes: %s\n", strings.Join(signal.AttributeKeys, ", "))
		}
		if signal.SchemaURL != "" {
			fmt.Fprintf(&content, "Schema: %s\n", signal.SchemaURL)
		}
		fmt.Fprintf(&content, "Confidence: %s\n", signal.Confidence)
		projection.Documents = append(projection.Documents, domain.SearchEvidence{
			ID:          "evidence:" + signal.ID,
			WorkspaceID: signal.WorkspaceID,
			ProjectID:   signal.ProjectID,
			OwnerKind:   OwnerKindCatalogSource,
			OwnerID:     snapshot.SourcePath,
			Kind:        domain.EvidenceKindSignal,
			ServiceKey:  signal.ServiceKey,
			Title:       title,
			Content:     content.String(),
			Path:        signal.Source.Path,
			StartLine:   signal.Source.StartLine,
			EndLine:     signal.Source.EndLine,
			ContentHash: hash(title + "\x00" + content.String()),
			UpdatedAt:   signal.UpdatedAt,
		})
	}
	for _, query := range snapshot.Queries {
		title := fmt.Sprintf("%s query %s", query.Language, query.Name)
		var content strings.Builder
		fmt.Fprintf(&content, "Query: %s\n", query.Name)
		fmt.Fprintf(&content, "Language: %s\n", query.Language)
		fmt.Fprintf(&content, "Service: %s\n", query.ServiceKey)
		if query.Provider != "" {
			fmt.Fprintf(&content, "Provider: %s\n", query.Provider)
		}
		if query.Purpose != "" {
			fmt.Fprintf(&content, "Purpose: %s\n", query.Purpose)
		}
		if query.Description != "" {
			fmt.Fprintf(&content, "Description: %s\n", query.Description)
		}
		fmt.Fprintf(&content, "Expression: %s\n", query.Query)
		projection.Documents = append(projection.Documents, domain.SearchEvidence{
			ID:          "evidence:" + query.ID,
			WorkspaceID: query.WorkspaceID,
			ProjectID:   query.ProjectID,
			OwnerKind:   OwnerKindCatalogSource,
			OwnerID:     snapshot.SourcePath,
			Kind:        domain.EvidenceKindQuery,
			ServiceKey:  query.ServiceKey,
			Title:       title,
			Content:     content.String(),
			Path:        query.Source.Path,
			StartLine:   query.Source.StartLine,
			EndLine:     query.Source.EndLine,
			ContentHash: hash(title + "\x00" + content.String()),
			UpdatedAt:   query.UpdatedAt,
		})
	}
	return projection
}

func Incident(
	incident domain.Incident,
	notes ...domain.IncidentNote,
) domain.EvidenceProjection {
	title := "Incident " + incident.ID + ": " + incident.Title
	var content strings.Builder
	fmt.Fprintf(&content, "Incident: %s\n", incident.ID)
	fmt.Fprintf(&content, "Status: %s\n", incident.Status)
	if incident.Severity != "" {
		fmt.Fprintf(&content, "Severity: %s\n", incident.Severity)
	}
	fmt.Fprintf(&content, "Title: %s\n", incident.Title)
	for _, service := range incident.AffectedServices {
		fmt.Fprintf(&content, "Affected service: %s\n", service)
	}
	fmt.Fprintf(
		&content,
		"Started: %s\n",
		incident.StartedAt.UTC().Format(time.RFC3339Nano),
	)
	if incident.ClosedAt != nil {
		fmt.Fprintf(
			&content,
			"Closed: %s\n",
			incident.ClosedAt.UTC().Format(time.RFC3339Nano),
		)
	}
	if incident.Summary != "" {
		fmt.Fprintf(&content, "Summary: %s\n", incident.Summary)
	}
	updatedAt := incident.UpdatedAt
	for _, note := range notes {
		fmt.Fprintf(
			&content,
			"Note %s [%s]: %s\n",
			note.CreatedAt.UTC().Format(time.RFC3339Nano),
			note.Kind,
			note.Body,
		)
		if note.CreatedAt.After(updatedAt) {
			updatedAt = note.CreatedAt
		}
	}
	document := domain.SearchEvidence{
		ID:          "evidence:incident:" + incident.ID,
		WorkspaceID: incident.WorkspaceID,
		ProjectID:   incident.ProjectID,
		OwnerKind:   OwnerKindIncident,
		OwnerID:     incident.ID,
		Kind:        domain.EvidenceKindIncident,
		IncidentID:  incident.ID,
		Title:       title,
		Content:     content.String(),
		Path:        "incident:" + incident.ID,
		ContentHash: hash(title + "\x00" + content.String()),
		UpdatedAt:   updatedAt,
	}
	return domain.EvidenceProjection{
		WorkspaceID: incident.WorkspaceID,
		ProjectID:   incident.ProjectID,
		OwnerKind:   OwnerKindIncident,
		OwnerID:     incident.ID,
		Documents:   []domain.SearchEvidence{document},
	}
}

func RemediationIssue(issue domain.RemediationIssue) domain.EvidenceProjection {
	title := fmt.Sprintf("%s %s: %s", issue.Kind, issue.ID, issue.Title)
	var content strings.Builder
	fmt.Fprintf(&content, "Remediation issue: %s\n", issue.ID)
	fmt.Fprintf(&content, "Kind: %s\n", issue.Kind)
	fmt.Fprintf(&content, "Status: %s\n", issue.Status)
	fmt.Fprintf(&content, "Title: %s\n", issue.Title)
	if issue.Description != "" {
		fmt.Fprintf(&content, "Description: %s\n", issue.Description)
	}
	document := domain.SearchEvidence{
		ID:          "evidence:remediation:" + issue.ID,
		WorkspaceID: issue.WorkspaceID,
		ProjectID:   issue.ProjectID,
		OwnerKind:   OwnerKindRemediation,
		OwnerID:     issue.ID,
		Kind:        domain.EvidenceKindRemediation,
		Title:       title,
		Content:     content.String(),
		Path:        "remediation:" + issue.ID,
		ContentHash: hash(title + "\x00" + content.String()),
		UpdatedAt:   issue.UpdatedAt,
	}
	return domain.EvidenceProjection{
		WorkspaceID: issue.WorkspaceID,
		ProjectID:   issue.ProjectID,
		OwnerKind:   OwnerKindRemediation,
		OwnerID:     issue.ID,
		Documents:   []domain.SearchEvidence{document},
	}
}

func Observation(window domain.ObservationWindow) domain.EvidenceProjection {
	title := "Telemetry observation " + window.ID
	var content strings.Builder
	fmt.Fprintf(&content, "Observation: %s\n", window.ID)
	fmt.Fprintf(&content, "Provider: %s\n", window.Provider)
	fmt.Fprintf(&content, "Service: %s\n", window.ServiceKey)
	if window.IncidentID != "" {
		fmt.Fprintf(&content, "Incident: %s\n", window.IncidentID)
	}
	fmt.Fprintf(
		&content,
		"Window: %s to %s\n",
		window.StartTime.UTC().Format(time.RFC3339Nano),
		window.EndTime.UTC().Format(time.RFC3339Nano),
	)
	fmt.Fprintf(&content, "Summary: %s\n", window.Summary)
	if window.SourceQuery != "" {
		fmt.Fprintf(&content, "Source query: %s\n", window.SourceQuery)
	}
	for _, log := range window.RepresentativeLogs {
		fmt.Fprintf(
			&content,
			"Log %s severity=%s count=%d fingerprint=%s: %s",
			log.Name,
			log.Severity,
			log.Count,
			log.Fingerprint,
			log.Body,
		)
		if attributes := formatMap(log.Attributes); attributes != "" {
			fmt.Fprintf(&content, " attributes=%s", attributes)
		}
		content.WriteByte('\n')
	}
	for _, metric := range window.MetricSummaries {
		fmt.Fprintf(
			&content,
			"Metric %s unit=%s min=%g max=%g average=%g p50=%g p95=%g last=%g samples=%d",
			metric.Name,
			metric.Unit,
			metric.Minimum,
			metric.Maximum,
			metric.Average,
			metric.P50,
			metric.P95,
			metric.Last,
			metric.SampleCount,
		)
		if labels := formatMap(metric.Labels); labels != "" {
			fmt.Fprintf(&content, " labels=%s", labels)
		}
		content.WriteByte('\n')
	}
	for _, trace := range window.TraceReferences {
		fmt.Fprintf(
			&content,
			"Trace %s trace_id=%s span_id=%s summary=%s url=%s\n",
			trace.Name,
			trace.TraceID,
			trace.SpanID,
			trace.Summary,
			trace.URL,
		)
	}
	if len(window.UnmatchedSignals) > 0 {
		fmt.Fprintf(&content, "Unmatched signals: %s\n", strings.Join(window.UnmatchedSignals, ", "))
	}
	document := domain.SearchEvidence{
		ID:          "evidence:observation:" + window.ID,
		WorkspaceID: window.WorkspaceID,
		ProjectID:   window.ProjectID,
		OwnerKind:   OwnerKindObservation,
		OwnerID:     window.ID,
		Kind:        domain.EvidenceKindObservation,
		ServiceKey:  window.ServiceKey,
		IncidentID:  window.IncidentID,
		Title:       title,
		Content:     content.String(),
		Path:        "observation:" + window.ID,
		SourceURL:   window.SourceURL,
		ContentHash: hash(title + "\x00" + content.String()),
		UpdatedAt:   window.CapturedAt,
	}
	return domain.EvidenceProjection{
		WorkspaceID: window.WorkspaceID,
		ProjectID:   window.ProjectID,
		OwnerKind:   OwnerKindObservation,
		OwnerID:     window.ID,
		Documents:   []domain.SearchEvidence{document},
	}
}

func formatMap(values map[string]string) string {
	if len(values) == 0 {
		return ""
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+values[key])
	}
	return strings.Join(parts, ",")
}

func hash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
