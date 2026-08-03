import { useEffect, useState } from "react";
import { getInvestigation } from "../api";
import type { InvestigationDetail, InvestigationSession } from "../types";
import { Badge, EmptyState, SectionHeader, formatDate } from "./Common";

interface InvestigationsProps {
  sessions: InvestigationSession[];
  selectedId: string | null;
  onSelect: (id: string | null) => void;
}

function formatPayload(value: unknown): string {
  if (value === undefined || value === null) return "";
  if (typeof value === "string") return value;
  return JSON.stringify(value, null, 2);
}

export default function Investigations({ sessions, selectedId, onSelect }: InvestigationsProps) {
  const [detail, setDetail] = useState<InvestigationDetail | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (selectedId === null) {
      setDetail(null);
      setError(null);
      return;
    }
    const controller = new AbortController();
    setLoading(true);
    setError(null);
    getInvestigation(selectedId, controller.signal)
      .then(setDetail)
      .catch((reason: unknown) => {
        if (!controller.signal.aborted) {
          setError(reason instanceof Error ? reason.message : "Unable to load investigation");
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [selectedId]);

  return (
    <div className="page">
      <SectionHeader
        eyebrow="Durable history"
        title="Investigations"
        detail="Review conversations, evidence-tool activity, and the outcomes chosen by an operator."
      />
      <div className={selectedId === null ? "split-layout" : "split-layout detail-open"}>
        <section className="panel list-panel">
          {sessions.length === 0 ? (
            <EmptyState>Start an investigation with <code>opslens</code> to create history.</EmptyState>
          ) : (
            <div className="record-list">
              {sessions.map((session) => (
                <button
                  className={selectedId === session.id ? "record-row selected" : "record-row"}
                  key={session.id}
                  onClick={() => onSelect(session.id)}
                  type="button"
                >
                  <div>
                    <strong>{session.title || "Untitled investigation"}</strong>
                    <span>{formatDate(session.updatedAt)} · {session.model || "record only"}</span>
                  </div>
                  <Badge tone={session.status}>{session.status}</Badge>
                </button>
              ))}
            </div>
          )}
        </section>

        {selectedId === null ? null : (
          <aside className="panel detail-panel" aria-live="polite">
            <button className="close-button" onClick={() => onSelect(null)} type="button" aria-label="Close investigation detail">
              ×
            </button>
            {loading ? <div className="loading-block">Loading investigation…</div> : null}
            {error === null ? null : <div className="error-block">{error}</div>}
            {!loading && error === null && detail !== null ? (
              <InvestigationTrajectory detail={detail} />
            ) : null}
          </aside>
        )}
      </div>
    </div>
  );
}

function InvestigationTrajectory({ detail }: { detail: InvestigationDetail }) {
  return (
    <div>
      <span className="eyebrow">Investigation</span>
      <h2>{detail.session.title || "Untitled investigation"}</h2>
      <div className="detail-meta">
        <Badge tone={detail.session.status}>{detail.session.status}</Badge>
        <code>{detail.session.id}</code>
      </div>

      <div className="timeline">
        {detail.messages.map((message) => (
          <article className={`message ${message.role}`} key={message.id}>
            <header>
              <strong>{message.role}</strong>
              <time>{formatDate(message.createdAt)}</time>
            </header>
            {message.content.map((content, index) => (
              <div className="message-content" key={`${message.id}-${index}`}>
                {content.text ? <p>{content.text}</p> : null}
                {content.toolName ? <Badge tone="tool">{content.toolName}</Badge> : null}
                {content.payload ? <pre>{formatPayload(content.payload)}</pre> : null}
                {content.error ? <p className="inline-error">{content.error}</p> : null}
              </div>
            ))}
          </article>
        ))}
      </div>

      {detail.toolExecutions.length === 0 ? null : (
        <section className="detail-section">
          <h3>Audited tool executions</h3>
          {detail.toolExecutions.map((execution) => (
            <details key={execution.id}>
              <summary>
                <span>{execution.toolName}</span>
                <Badge tone={execution.status}>{execution.status}</Badge>
              </summary>
              <h4>Arguments</h4>
              <pre>{formatPayload(execution.arguments)}</pre>
              {execution.result ? <><h4>Result</h4><pre>{formatPayload(execution.result)}</pre></> : null}
              {execution.error ? <p className="inline-error">{execution.error}</p> : null}
            </details>
          ))}
        </section>
      )}

      {detail.outcomes.length === 0 ? null : (
        <section className="detail-section">
          <h3>Recorded outcomes</h3>
          {detail.outcomes.map((outcome) => (
            <div className="outcome" key={`${outcome.kind}-${outcome.outcomeId}`}>
              <Badge>{outcome.kind.replaceAll("_", " ")}</Badge>
              <span>{outcome.outcomeId}</span>
            </div>
          ))}
        </section>
      )}
    </div>
  );
}
