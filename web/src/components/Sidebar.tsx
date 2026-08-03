import type { Snapshot, ViewName } from "../types";

interface SidebarProps {
  snapshot: Snapshot;
  view: ViewName;
  onChange: (view: ViewName) => void;
}

const navigation: Array<{
  id: ViewName;
  label: string;
  count?: (snapshot: Snapshot) => number;
}> = [
  { id: "overview", label: "Overview" },
  {
    id: "investigations",
    label: "Investigations",
    count: (snapshot) => snapshot.investigations.length,
  },
  {
    id: "incidents",
    label: "Incidents",
    count: (snapshot) => snapshot.incidents.length,
  },
  { id: "issues", label: "Issues", count: (snapshot) => snapshot.issues.length },
  {
    id: "playbooks",
    label: "Playbooks",
    count: (snapshot) => snapshot.playbooks.length,
  },
  {
    id: "catalog",
    label: "Catalog",
    count: (snapshot) => snapshot.catalog.services.length,
  },
];

export default function Sidebar({ snapshot, view, onChange }: SidebarProps) {
  return (
    <aside className="sidebar">
      <div className="brand">
        <span className="brand-mark" aria-hidden="true">
          OL
        </span>
        <div>
          <strong>OpsLens</strong>
          <span>Local workspace</span>
        </div>
      </div>

      <nav aria-label="Workspace sections">
        {navigation.map((item) => {
          const count = item.count?.(snapshot);
          return (
            <button
              className={view === item.id ? "nav-item active" : "nav-item"}
              key={item.id}
              onClick={() => onChange(item.id)}
              type="button"
            >
              <span>{item.label}</span>
              {count === undefined ? null : <span className="nav-count">{count}</span>}
            </button>
          );
        })}
      </nav>

      <div className="sidebar-project">
        <span className="eyebrow">Project</span>
        <strong>{snapshot.project.name}</strong>
        <code>{snapshot.project.projectId}</code>
      </div>
    </aside>
  );
}
