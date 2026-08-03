import type { Snapshot } from "../types";
import { Badge, EmptyState, SectionHeader } from "./Common";

export default function Catalog({ catalog }: { catalog: Snapshot["catalog"] }) {
  return (
    <div className="page">
      <SectionHeader
        eyebrow="Operational vocabulary"
        title="Service catalog"
        detail="Source-attributed services, signals, and governed telemetry queries available to investigations."
      />

      <div className="catalog-columns">
        <section className="panel">
          <div className="panel-heading"><h2>Services</h2><Badge>{catalog.services.length}</Badge></div>
          {catalog.services.length === 0 ? <EmptyState>No services cataloged.</EmptyState> : (
            <div className="stack-list">
              {catalog.services.map((service) => (
                <article key={service.id}>
                  <strong>{service.displayName || service.name}</strong>
                  <code>{service.key}</code>
                  <small>{service.source.path}</small>
                </article>
              ))}
            </div>
          )}
        </section>

        <section className="panel">
          <div className="panel-heading"><h2>Signals</h2><Badge>{catalog.signals.length}</Badge></div>
          {catalog.signals.length === 0 ? <EmptyState>No signals cataloged.</EmptyState> : (
            <div className="stack-list">
              {catalog.signals.map((signal) => (
                <article key={signal.id}>
                  <div><strong>{signal.name}</strong><Badge tone={signal.kind}>{signal.kind}</Badge></div>
                  <code>{signal.serviceKey || "global"}</code>
                  {signal.description ? <small>{signal.description}</small> : null}
                </article>
              ))}
            </div>
          )}
        </section>
      </div>

      <section className="panel query-panel">
        <div className="panel-heading"><h2>Governed queries</h2><Badge>{catalog.queries.length}</Badge></div>
        {catalog.queries.length === 0 ? <EmptyState>No telemetry queries cataloged.</EmptyState> : (
          <div className="query-list">
            {catalog.queries.map((query) => (
              <article key={query.id}>
                <div className="query-title">
                  <div><strong>{query.name}</strong><span>{query.purpose || "No purpose recorded"}</span></div>
                  <Badge tone={query.language}>{query.language}</Badge>
                </div>
                <pre>{query.query}</pre>
                <code>{query.serviceKey || "global"}</code>
              </article>
            ))}
          </div>
        )}
      </section>
    </div>
  );
}
