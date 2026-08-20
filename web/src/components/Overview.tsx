import type { Snapshot, ViewName } from "../types";
import { Badge, EmptyState, SectionHeader, formatDate } from "./Common";

interface OverviewProps {
  snapshot: Snapshot;
  onNavigate: (view: ViewName) => void;
  onSelectInvestigation: (id: string) => void;
}

export default function Overview({
  snapshot,
  onNavigate,
  onSelectInvestigation,
}: OverviewProps) {
  const activeSessions = snapshot.investigations.filter(
    (session) => session.status === "active",
  ).length;
  const activeIncidents = snapshot.incidents.filter(
    (incident) => ["triage", "investigating", "mitigating", "monitoring"].includes(incident.status),
  ).length;
  const openIssues = snapshot.issues.filter((issue) => issue.status === "open").length;
  const recentSessions = snapshot.investigations.slice(0, 5);

  const metrics = [
    { label: "Active investigations", value: activeSessions, view: "investigations" as const },
    { label: "Active incidents", value: activeIncidents, view: "incidents" as const },
    { label: "Open issues", value: openIssues, view: "issues" as const },
    { label: "Reviewed playbooks", value: snapshot.playbooks.length, view: "playbooks" as const },
  ];

  return (
    <div className="page">
      <SectionHeader
        eyebrow="Operational workspace"
        title={snapshot.project.name}
        detail="A local, read-only view of the evidence and decisions preserved by OpsLens."
      />

      <section className="metric-grid" aria-label="Workspace summary">
        {metrics.map((metric) => (
          <button
            className="metric-card"
            key={metric.label}
            onClick={() => onNavigate(metric.view)}
            type="button"
          >
            <span>{metric.label}</span>
            <strong>{metric.value}</strong>
            <small>View details →</small>
          </button>
        ))}
      </section>

      <div className="overview-grid">
        <section className="panel">
          <div className="panel-heading">
            <div>
              <span className="eyebrow">Recent activity</span>
              <h2>Investigation history</h2>
            </div>
            <button className="text-button" onClick={() => onNavigate("investigations")} type="button">
              View all
            </button>
          </div>
          {recentSessions.length === 0 ? (
            <EmptyState>No investigations have been recorded yet.</EmptyState>
          ) : (
            <div className="record-list">
              {recentSessions.map((session) => (
                <button
                  className="record-row"
                  key={session.id}
                  onClick={() => onSelectInvestigation(session.id)}
                  type="button"
                >
                  <div>
                    <strong>{session.title || "Untitled investigation"}</strong>
                    <span>{formatDate(session.updatedAt)}</span>
                  </div>
                  <Badge tone={session.status}>{session.status}</Badge>
                </button>
              ))}
            </div>
          )}
        </section>

        <section className="panel evidence-panel">
          <span className="eyebrow">Indexed evidence</span>
          <h2>Retrieval coverage</h2>
          <dl className="definition-grid">
            <div>
              <dt>Documents</dt>
              <dd>{snapshot.stats.documents}</dd>
            </div>
            <div>
              <dt>Chunks</dt>
              <dd>{snapshot.stats.chunks}</dd>
            </div>
            <div>
              <dt>Embeddings</dt>
              <dd>{snapshot.stats.embeddedChunks}</dd>
            </div>
            <div>
              <dt>Operational evidence</dt>
              <dd>{snapshot.stats.searchEvidence}</dd>
            </div>
          </dl>
          <div className="catalog-summary">
            <span>{snapshot.catalog.services.length} services</span>
            <span>{snapshot.catalog.signals.length} signals</span>
            <span>{snapshot.catalog.queries.length} governed queries</span>
          </div>
        </section>
      </div>
    </div>
  );
}
