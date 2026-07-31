# Architecture

## MVP flow

```text
Files and source code
        ↓
Non-overridable safety rules + .opslensignore selection
        ↓
Deterministic line-aware chunking
        ↓
Configured provider batch embeddings
        ↓
SQLite documents + chunks
        ├── FTS5 lexical index
        └── float32 vector BLOBs
                    ↓
       Lexical and cosine retrieval
                    ↓
        Reciprocal-rank fusion
                    ↓
Configured answer model + citations
```

Exact vector search currently scans embedded chunks in Go. This keeps the first
binary CGo-free and is appropriate for a local MVP. Measure before replacing it;
`sqlite-vec` or SQLite Vec1 can be added behind the `VectorIndex` boundary when
corpora make the exact scan too slow.

## Boundaries

- `internal/ingest` owns file discovery, non-overridable sensitive-file
  exclusions, `.opslensignore` matching, dry-run decisions, hashing, and chunk
  creation. The CLI and future storage adapters consume its decisions rather
  than reimplementing selection policy.
- `internal/model` owns provider-neutral embedding, generation, and agent-turn
  contracts. Provider wire formats remain inside adapters.
- `internal/store` defines small document, catalog, observation, and search
  capabilities.
- `internal/store/sqlite` implements the MVP backend.
- `internal/retrieval` owns retrieval modes and rank fusion.
- `internal/cli` only translates commands into application calls.

The domain package contains backend-neutral records. No CLI command constructs
SQL directly.

## Structured investigation playbooks

OpsLens playbooks are checked-in YAML source, not database-authored procedures:

```text
*.opslens-playbook.yaml
        ├── strict v1alpha1 validation
        ├── searchable document chunks with path/line citations
        └── embedded telemetry queries
                    ↓
          source-scoped QueryDefinition projection
                    ↓
       catalog-first read-only investigation tools
```

`internal/playbook` owns parsing and semantic validation independently of the
CLI, storage, and model. Unknown fields are rejected. The format separates
triggers, requested evidence, investigation steps, advisory mitigations,
escalation, and completion criteria. Every mitigation must declare risk,
validation, rollback, and `requiresApproval: true`.

The agent treats a playbook as a diagnostic plan rather than proof. It must
corroborate a playbook-guided hypothesis with current or historical evidence,
and it cannot execute mitigations. The YAML and its Git history remain
authoritative; SQLite stores rebuildable chunks and query projections. A future
MongoDB store can persist the same parsed metadata and projections without
changing the format or agent contract.

## Service and telemetry context

OpsLens first builds a static catalog of services and operational signals from
explicit project manifests, checked-in observability configuration, queries, and
conservative source extraction:

```text
Git/source/configuration
        ↓
Service + signal + query definitions with source references
        ↓
Source-scoped catalog reconciliation
        ↓
SQLite locally / MongoDB when shared
```

The implemented inputs are a strict, versioned `opslens.catalog.json` manifest,
checked-in Prometheus alerting/recording rule files, and telemetry queries
embedded in validated OpsLens playbooks. Workspace and project scope come from
local configuration so checked-in sources remain portable.
`catalog build` converts the manifest into deterministic backend-neutral
identities. `catalog import-prometheus` extracts one signal and one PromQL query
definition per rule while preserving its YAML line range. Reprocessing either
source reconciles only records attributed to that source. `catalog list` always
queries within the configured scope.

PromQL, LogQL, TraceQL, and structured Jaeger searches are stored in
backend-neutral `QueryDefinition` records. This makes query provenance searchable
without coupling catalog storage to any HTTP adapter.

Live providers remain separate:

```text
Prometheus / Loki / Tempo / Jaeger / JSONL replay
        ↓ bounded provider query
ObservationWindow
  ├── provider, query, filters, and time range
  ├── representative log fingerprints
  ├── metric summaries
  └── trace references
        ↓
Incident evidence and retrieval
```

Telemetry adapters produce backend-neutral `ObservationWindow` values and never
call a database directly. Continuous raw telemetry remains in the observability
backend. Durable stores receive compact observations and source links; only a
short-retention demo/replay fallback may hold raw events.

The deterministic offline adapter is JSONL replay:

```text
JSONL log / metric / span events
        ↓ strict streaming validation
explicit service + inclusive time window
        ↓
deduplicate logs / aggregate metric series / retain trace links
        ↓
align kind + signal name with the static catalog
        ↓
SQLite observation_windows
```

Raw JSONL lines are never inserted into documents, chunks, FTS, or vectors.
Replaying the same file, service, and window produces the same default
observation ID, making fixture-driven evaluation idempotent.

The first HTTP adapter executes a cataloged PromQL definition:

```text
QueryDefinition(promql)
        ↓ exact name/ID + service + start/end + step
POST Prometheus /api/v1/query_range
        ↓ bounded matrix response
per-series min/max/average/p50/p95/last/count
        ↓
SQLite observation_windows + searchable compact projection
```

The adapter enforces window, point, series, sample, and response-size limits
before persisting anything. It owns HTTP authentication and response decoding
but never calls storage. The CLI adds workspace/project/incident scope, aligns
captured metric names to the catalog, persists the `ObservationWindow`, and
rebuilds its search projection. Exact PromQL and endpoint provenance are retained;
raw samples are discarded after aggregation.

The Loki adapter follows the same boundary for log evidence:

```text
QueryDefinition(logql)
        ↓ exact name/ID + service + start/end + entry limit
GET Loki /loki/api/v1/query_range
        ↓ bounded streams response
fingerprint duplicate lines + retain representative groups/counts
        ↓
SQLite observation_windows + searchable compact projection
```

It accepts bearer or basic authentication and an optional `X-Scope-OrgID`
tenant, all read from environment variables named in configuration. Stream
labels and structured metadata are retained only on representative records.
Raw returned streams disappear after grouping. LogQL metric matrices are rejected
until they can share an explicit metric-summary path rather than being confused
with log evidence.

Tempo and Jaeger follow the same boundary for trace evidence:

```text
QueryDefinition(traceql or jaeger)
        ↓ exact name/ID + service + start/end + trace limit
GET Tempo /api/search or POST Jaeger /api/v3/trace-summaries
        ↓ bounded trace summaries
trace/span IDs + root operation + compact provider link
        ↓
optional observation_windows persistence
```

Tempo accepts exact checked-in TraceQL. Jaeger catalog entries use a strict JSON
object containing `serviceName`, optional `operationName`, and optional string
attributes, which the adapter maps to the stable v3 trace-summary request.
Neither adapter downloads or persists full traces or spans. Agent calls use the
same application service with a one-hour window and 50-reference limit; an
explicit CLI capture is required to create durable observation evidence.

## Searchable evidence projection

Catalog and observation records remain authoritative typed data. Each successful
write also replaces a rebuildable lexical projection:

```text
services + signal_definitions ─┐
query_definitions ──────────────┤
incident_records + notes ───────┼─→ search_evidence + FTS5
observation_windows ────────────┘          │
                                           ↓
                       workspace/project/service/incident/kind filters
                                           ↓
                       document + operational retrieval fusion
```

Projection ownership is explicit: one catalog source owns its service, signal,
and query search records, and one observation owns its compact evidence record.
Replacing an owner removes its prior FTS entries, so catalog pruning also removes
stale search results. The projection carries the same tenant, service, incident,
kind, source path/URL, and content hash fields intended for MongoDB
`search_documents`.

Operational evidence is lexical-only initially. Unfiltered hybrid retrieval
merges it with document lexical results before fusing document vectors. Embedding
operational projections is deferred until provider/model/dimension metadata and
re-embedding controls exist.

## Incident investigation assembly

An unrestricted `ask --incident <id>` does not perform a single
incident-filtered search. Static runbooks and catalog definitions intentionally
have no incident ID, so that approach would exclude them. Instead OpsLens builds
two layers:

```text
incident lifecycle + every compact observation
                    │
                    ├── guaranteed investigation evidence
                    │
question ───────────┴── relevant project documents + catalog evidence
                                            │
                                            ↓
                               configured answer provider
                                            │
                                            ↓
                         incident answer + exact evidence references
```

The stored answer records provider, model, retrieval mode, evidence
kind/ID/source, and the observation IDs supplied to the model. This makes answer provenance
inspectable through `incident show --json` and gives SQLite and MongoDB the same
conformance boundary. Raw provider responses remain outside both the prompt
provenance record and durable storage.

Before generation, the answer service renders the complete request and enforces
a 256 KiB context ceiling across instructions, question, guaranteed incident
evidence, and selected static evidence. An oversized context fails before any
model call or provenance write. This check belongs above storage, so SQLite and
future MongoDB assemblies have the same provider boundary.

## Terminal presentation boundary

Cobra commands continue to produce plain human-readable bodies or explicit JSON.
At the executable boundary, terminal detection selects a shared Bubble Tea
presenter for human output. The presenter buffers only stdout, then renders a
compact inline result with the same Lip Gloss theme used by the investigation
chat. Terminal errors are rendered through the same component without being
printed a second time by `main`.

The full-window investigation chat bypasses this outer presenter and owns its
Bubble Tea program directly. Redirected stdout, JSON, deterministic evaluation,
and shell completion bypass presentation entirely. This keeps command
application logic independent of terminal state and preserves stable output for
automation. The UI layer does not access storage, providers, or domain services,
so a future MongoDB backend or remote API does not alter the presentation
contract.

## Agent-driven investigation

The interactive path is optimized for incident pressure and is exposed as
`opslens inv`, accepting a symptom, error text, log dump, or stdin without
requiring an incident ID. It is session-first: evidence gathering can begin
immediately without deciding what durable operational record the result will
become. When an incident already exists, `inv --incident <id>` stores an
explicit session association after validating that the scoped incident is open.
The runner adds its current title, summary, and status to the model instructions
as operator-supplied context, not root-cause evidence.

```text
symptom / error / log dump / alert / follow-up
                         ↓
             intake normalization + redaction
                         ↓
             Bubble Tea conversation loop
               ├── user follow-up / reopen
               ├── cancel current run
               └── explicit exit
                         ↓
             investigation session context
               ├── current alert and user input
               ├── optional existing incident association
               ├── service/signal/query catalog
               ├── similar historical incidents
               └── attached records, if selected
                         ↓
              provider-neutral agent runner
               ├── retrieve knowledge/history
               ├── query bounded Loki windows
               ├── query bounded metric windows
               ├── search bounded Tempo/Jaeger traces
               ├── inspect observations
               └── draft possible outcome records
                         ↓
            cited findings + tool trajectory
                         ↓
                 user disposition
               ├── session only
               ├── attach/create incident
               ├── create remediation issue
               └── both incident and issue
```

The runner depends on `model.AgentModel`, not OpenAI- or Anthropic-specific
request types. Its messages, tool definitions, calls, results, stop reasons, and
usage are backend-neutral. Provider adapters may retain an opaque continuation
token as an optimization, but the durable message history remains portable so a
session can change providers.

`Conversation` owns the outer user loop: it atomically starts or appends a
redacted user message, then invokes one bounded autonomous runner cycle. The
Bubble Tea UI and one-shot/JSON CLI paths call the same controller, so terminal
presentation cannot bypass persistence, bounds, or tool policy.

Each user message is also the stable reasoning-run identity. Before an
autonomous cycle, the runner loads only that run's durable tool audit and
canonicalizes each tool name plus JSON arguments. It rejects an identical call
even when a provider supplies a new call ID or changes whitespace or object-key
order. A later user follow-up receives a new run ID and may intentionally repeat
a retrieval or refresh telemetry. Failed duplicates remain visible to the model
and in the audit. On the final allowed inner turn, the runner disables tools and
requires the strongest grounded synthesis, including what remains unproven.

An optional provider-neutral event sink reports turn starts, final synthesis,
tool starts and finishes, and answer completion. The TUI consumes these events
asynchronously; one-shot human mode renders them to stderr, while JSON remains
quiet. These are transient presentation signals. Durable messages and tool
executions remain authoritative, which lets a future shared service expose SSE
or another transport without changing model or storage contracts.

Tools are registered independently of models and declare input schemas, bounds,
side-effect level, and authorization policy. Retrieval and bounded telemetry
queries are read-only. The agent may propose a record type and draft its
essential fields, but the user selects the disposition, issue kind, and target
system. Creating or updating an incident or remediation issue requires explicit
confirmation. Telemetry adapters continue to return `ObservationWindow` values
and never write storage directly. The shared live-query application service
selects an exact checked-in query by service/name or ID, validates the explicit
window, invokes the provider, scopes the result, and aligns it to the catalog.
Agent queries impose a one-hour maximum, fixed provider limits, and compact
results. The result is durably audited in the session tool execution but is not
automatically inserted into `observation_windows`; promotion to reusable incident
evidence remains an explicit user workflow.

Incident management retains a small mutable header—title, summary, optional
fixed severity, and free-form affected-service references—plus append-only typed
notes for observations, decisions, mitigations, and actions. Notes and their
incident timestamp update are committed atomically. The application service
then rebuilds one incident-owned lexical projection containing the current
header and chronological notes. Closing an incident preserves those notes in
the projection. Mutable header changes are not an event-sourced audit log;
operators use notes for facts and decisions that must remain immutable.

Investigation sessions are therefore not children of incidents. A session can
link to zero or more typed outcomes. Incidents retain the operational timeline
and impact; remediation issues retain work to be fixed, such as a bug, task,
follow-up, or problem record. Shared evidence references connect both without
collapsing them into one polymorphic source-of-truth record. External issue
trackers can later be represented by provider, external ID, and URL while a
small local issue record preserves the draft and provenance.

SQLite schema changes are applied through numbered `schema_migrations`.
Configuration is independently versioned. Model roles (`embedding`, `answer`,
and `agent`) select a provider and model, while provider entries contain endpoint
and credential-environment metadata. Legacy unversioned OpenAI configuration is
upgraded in memory.

## Investigation trajectory evaluation

The first evaluation layer is a deterministic, provider-neutral conformance
suite:

```text
versioned golden scenario
  ├── symptom
  ├── scripted provider-neutral turns
  ├── deterministic read-only tool results
  └── expected tools, bounds, evidence, and answer constraints
                         ↓
              production investigation runner
                         ↓
                  stable JSON checks
```

It validates the runner and audit path, tool ordering and success, exact bounded
live-query arguments, evidence-backed citations, unsupported-claim exclusions,
user-controlled disposition, and trajectory limits. Fixtures deliberately do
not contact OpenAI or any telemetry provider, so CI results are reproducible. A
future live-model mode can reuse the expectation schema while reporting
model/provider metadata and variance separately.

The source fixture remains authoritative in Git. SQLite does not persist these
ephemeral conformance runs. In a shared deployment, MongoDB may store selected
report summaries in `evaluations` for cross-version comparison, but the golden
fixture and expected behavior remain source-controlled.

## Phase two: MongoDB

Add `internal/store/mongodb` implementing the same narrow store capabilities as
SQLite:

```text
DocumentHash
ReplaceDocument
DeleteDocument
ReconcileCatalogSource
Services
SignalDefinitions
QueryDefinitions
CreateIncident
Incident
Incidents
CloseIncident
PutObservationWindow
ObservationWindow
ObservationWindows
PutIncidentAnswer
IncidentAnswers
ReplaceEvidenceProjection
LexicalEvidenceSearch
LexicalSearch
VectorSearch
Stats
```

Use typed collections for projects, services, signal definitions, query
definitions, documents, chunks, incidents, incident answers, observation
windows, remediation issues, investigation sessions, session messages, tool
executions, investigation outcome links, and evaluations. Maintain a rebuildable
`search_documents` projection
for unified lexical and semantic retrieval. Every shared record and search query
is scoped by workspace and project; tenant filters are applied before ranking.

Live agent queries preserve the same boundary in MongoDB. The provider adapter
still queries Prometheus, Loki, Tempo, or Jaeger directly, while MongoDB stores
the bounded arguments and compact result in `tool_executions`. Only an explicit
promotion creates an `observation_windows` record and its `search_documents`
projection.
This avoids turning the shared database into a duplicate telemetry backend while
keeping the investigation reproducible for collaborators.

Duplicate prevention uses tenant-, session-, and `run_id`-scoped durable
`tool_executions` records in MongoDB. It does not require a process-local cache
if another worker continues the same autonomous run, while a new user turn can
legitimately repeat a query. Transient progress events may be relayed by an API
worker, but they are not a second source of truth and need no durable collection.

The first MongoDB adapter should use normal collections for durable operational
records, MongoDB Search for lexical retrieval, and MongoDB Vector Search for
semantic retrieval. Keep reciprocal-rank fusion in Go initially for SQLite parity.
A later capability-gated adapter can push fusion and reranking into MongoDB where
the deployment supports those stages.

An optional time-series collection with TTL may hold bounded replay/demo events.
It must not become a mirror of production telemetry or a prerequisite for
incident summarization.

Backend selection will be configured as:

```json
{
  "storage": {
    "driver": "mongodb",
    "database": "opslens",
    "uriEnvironmentVariable": "MONGODB_URI"
  }
}
```

SQLite remains the standalone default. MongoDB is intended for shared indexes,
multi-user deployments, higher write concurrency, and larger vector corpora.

## Next vertical slice

The bounded runner, first-turn and durable follow-up `opslens inv` execution,
read-only runbook/catalog/history/stored-observation tools, bounded cataloged
Prometheus/Loki/Tempo/Jaeger tools, and explicitly authorized disposition into
session-only, incident, or typed remediation outcomes are implemented.
SQLite commits outcome records, links, and session completion atomically.
MongoDB maps the same resolution boundary to a transaction over the
`investigation_sessions`, `incidents`, `remediation_issues`, and
`investigation_outcomes` collections. Scoped session list/show and the
latest-active selector are also implemented.

Remediation issue update/close is implemented with transactional outcome-kind
synchronization and rebuildable search projection refresh.

Deterministic golden-trajectory evaluation is also implemented with stable JSON,
CI failure exits, and no model or observability network dependency.

1. Add incident capture orchestration for a small catalog-selected log, metric,
   and trace evidence bundle with explicit persistence.
2. Add an optional live-model evaluation mode after the corpus expands.
3. Keep the Anthropic adapter deferred until another provider is required.
4. Add explicitly authorized external issue export when a target adapter is
   selected.
