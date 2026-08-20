export type SessionStatus = "active" | "completed";

export interface Project {
  name: string;
  workspaceId: string;
  projectId: string;
}

export interface Stats {
  documents: number;
  chunks: number;
  embeddedChunks: number;
  searchEvidence: number;
}

export interface InvestigationSession {
  id: string;
  incidentId?: string;
  status: SessionStatus;
  title?: string;
  provider: string;
  model: string;
  createdAt: string;
  updatedAt: string;
  completedAt?: string;
}

export interface SessionContent {
  type: "text" | "tool_call" | "tool_result";
  text?: string;
  toolCallId?: string;
  toolName?: string;
  payload?: unknown;
  error?: string;
}

export interface InvestigationMessage {
  id: string;
  sequence: number;
  role: "user" | "assistant" | "tool";
  content: SessionContent[];
  createdAt: string;
}

export interface ToolExecution {
  id: string;
  toolName: string;
  status: string;
  arguments: unknown;
  result?: unknown;
  error?: string;
  startedAt: string;
  completedAt?: string;
}

export interface InvestigationOutcome {
  kind: string;
  outcomeId: string;
  issueKind?: string;
  createdAt: string;
}

export interface InvestigationDetail {
  session: InvestigationSession;
  messages: InvestigationMessage[];
  toolExecutions: ToolExecution[];
  outcomes: InvestigationOutcome[];
}

export interface Incident {
  id: string;
  status:
    | "triage"
    | "investigating"
    | "mitigating"
    | "monitoring"
    | "resolved"
    | "post_incident"
    | "closed"
    | "cancelled";
  severity?: string;
  title: string;
  summary?: string;
  affectedServices?: string[];
  startedAt: string;
  updatedAt: string;
  statusChangedAt: string;
  closedAt?: string;
}

export interface Issue {
  id: string;
  kind: string;
  status: "open" | "closed";
  title: string;
  description?: string;
  createdAt: string;
  updatedAt: string;
}

export interface Playbook {
  apiVersion: string;
  kind: string;
  sourcePath: string;
  metadata: {
    id: string;
    title: string;
    version: string;
    description?: string;
    owners: string[];
    tags?: string[];
    lastReviewed: string;
  };
  spec: {
    services?: string[];
    investigation: Array<{ id: string; instruction: string }>;
    evidence?: Array<{ id: string; kind: string; purpose: string }>;
    mitigations?: Array<{ id: string; action: string; risk: string }>;
  };
}

export interface Service {
  id: string;
  key: string;
  name: string;
  displayName?: string;
  source: { path: string; startLine?: number; endLine?: number };
}

export interface Signal {
  id: string;
  serviceKey?: string;
  kind: string;
  name: string;
  description?: string;
}

export interface Query {
  id: string;
  serviceKey?: string;
  name: string;
  language: string;
  provider?: string;
  purpose?: string;
  query: string;
}

export interface Snapshot {
  project: Project;
  stats: Stats;
  investigations: InvestigationSession[];
  incidents: Incident[];
  issues: Issue[];
  playbooks: Playbook[];
  catalog: {
    services: Service[];
    signals: Signal[];
    queries: Query[];
  };
}

export type ViewName =
  | "overview"
  | "investigations"
  | "incidents"
  | "issues"
  | "playbooks"
  | "catalog";
