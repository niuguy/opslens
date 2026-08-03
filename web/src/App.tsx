import { useEffect, useState } from "react";
import { getSnapshot } from "./api";
import Catalog from "./components/Catalog";
import Investigations from "./components/Investigations";
import Overview from "./components/Overview";
import Playbooks from "./components/Playbooks";
import { Incidents, Issues } from "./components/Records";
import Sidebar from "./components/Sidebar";
import type { Snapshot, ViewName } from "./types";

export default function App() {
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null);
  const [view, setView] = useState<ViewName>("overview");
  const [selectedInvestigation, setSelectedInvestigation] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    getSnapshot(controller.signal)
      .then(setSnapshot)
      .catch((reason: unknown) => {
        if (!controller.signal.aborted) {
          setError(reason instanceof Error ? reason.message : "Unable to load OpsLens data");
        }
      });
    return () => controller.abort();
  }, []);

  function selectInvestigation(id: string | null) {
    setSelectedInvestigation(id);
    if (id !== null) setView("investigations");
  }

  if (error !== null) {
    return (
      <main className="boot-state">
        <span className="brand-mark">OL</span>
        <h1>Unable to open this workspace</h1>
        <p>{error}</p>
      </main>
    );
  }

  if (snapshot === null) {
    return (
      <main className="boot-state" aria-live="polite">
        <span className="brand-mark pulse">OL</span>
        <p>Loading local operational context…</p>
      </main>
    );
  }

  return (
    <div className="app-shell">
      <Sidebar snapshot={snapshot} view={view} onChange={setView} />
      <main className="content">
        {view === "overview" ? (
          <Overview snapshot={snapshot} onNavigate={setView} onSelectInvestigation={selectInvestigation} />
        ) : null}
        {view === "investigations" ? (
          <Investigations sessions={snapshot.investigations} selectedId={selectedInvestigation} onSelect={selectInvestigation} />
        ) : null}
        {view === "incidents" ? <Incidents incidents={snapshot.incidents} /> : null}
        {view === "issues" ? <Issues issues={snapshot.issues} /> : null}
        {view === "playbooks" ? <Playbooks playbooks={snapshot.playbooks} /> : null}
        {view === "catalog" ? <Catalog catalog={snapshot.catalog} /> : null}
      </main>
    </div>
  );
}
