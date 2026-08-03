import type { Incident, Issue } from "../types";
import { Badge, EmptyState, SectionHeader, formatDate } from "./Common";

export function Incidents({ incidents }: { incidents: Incident[] }) {
  return (
    <div className="page">
      <SectionHeader
        eyebrow="Operator decisions"
        title="Incidents"
        detail="Incidents explicitly recorded from investigation sessions or the CLI."
      />
      {incidents.length === 0 ? (
        <EmptyState>No incidents have been recorded.</EmptyState>
      ) : (
        <div className="card-grid">
          {incidents.map((incident) => (
            <article className="record-card" key={incident.id}>
              <header>
                <Badge tone={incident.status}>{incident.status}</Badge>
                {incident.severity ? <Badge tone={incident.severity}>{incident.severity}</Badge> : null}
              </header>
              <h2>{incident.title}</h2>
              <p>{incident.summary || "No summary recorded."}</p>
              {incident.affectedServices?.length ? (
                <div className="tag-list">
                  {incident.affectedServices.map((service) => <span key={service}>{service}</span>)}
                </div>
              ) : null}
              <footer>
                <code>{incident.id}</code>
                <time>{formatDate(incident.updatedAt)}</time>
              </footer>
            </article>
          ))}
        </div>
      )}
    </div>
  );
}

export function Issues({ issues }: { issues: Issue[] }) {
  return (
    <div className="page">
      <SectionHeader
        eyebrow="Follow-up work"
        title="Remediation issues"
        detail="Bugs, tasks, problems, and follow-ups deliberately preserved from investigations."
      />
      {issues.length === 0 ? (
        <EmptyState>No remediation issues have been recorded.</EmptyState>
      ) : (
        <div className="card-grid">
          {issues.map((issue) => (
            <article className="record-card" key={issue.id}>
              <header>
                <Badge tone={issue.status}>{issue.status}</Badge>
                <Badge>{issue.kind.replaceAll("_", " ")}</Badge>
              </header>
              <h2>{issue.title}</h2>
              <p>{issue.description || "No description recorded."}</p>
              <footer>
                <code>{issue.id}</code>
                <time>{formatDate(issue.updatedAt)}</time>
              </footer>
            </article>
          ))}
        </div>
      )}
    </div>
  );
}
