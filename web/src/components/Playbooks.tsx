import type { Playbook } from "../types";
import { Badge, EmptyState, SectionHeader } from "./Common";

export default function Playbooks({ playbooks }: { playbooks: Playbook[] }) {
  return (
    <div className="page">
      <SectionHeader
        eyebrow="Reviewed guidance"
        title="Playbooks"
        detail="Versioned diagnostic guidance discovered in the project. Playbooks guide investigations but do not prove findings."
      />
      {playbooks.length === 0 ? (
        <EmptyState>No <code>*.opslens-playbook.yaml</code> files were found.</EmptyState>
      ) : (
        <div className="playbook-list">
          {playbooks.map((playbook) => (
            <article className="playbook-card" key={playbook.metadata.id}>
              <div className="playbook-main">
                <div className="playbook-heading">
                  <div>
                    <span className="eyebrow">{playbook.metadata.id}</span>
                    <h2>{playbook.metadata.title}</h2>
                  </div>
                  <Badge>v{playbook.metadata.version}</Badge>
                </div>
                <p>{playbook.metadata.description || "No description provided."}</p>
                <div className="tag-list">
                  {(playbook.spec.services ?? []).map((service) => <span key={service}>{service}</span>)}
                  {(playbook.metadata.tags ?? []).map((tag) => <span key={tag}>#{tag}</span>)}
                </div>
                <dl className="playbook-meta">
                  <div><dt>Owners</dt><dd>{playbook.metadata.owners.join(", ")}</dd></div>
                  <div><dt>Reviewed</dt><dd>{playbook.metadata.lastReviewed}</dd></div>
                  <div><dt>Source</dt><dd><code>{playbook.sourcePath}</code></dd></div>
                </dl>
              </div>
              <div className="playbook-counts">
                <div><strong>{playbook.spec.investigation.length}</strong><span>steps</span></div>
                <div><strong>{playbook.spec.evidence?.length ?? 0}</strong><span>evidence requests</span></div>
                <div><strong>{playbook.spec.mitigations?.length ?? 0}</strong><span>mitigations</span></div>
              </div>
            </article>
          ))}
        </div>
      )}
    </div>
  );
}
