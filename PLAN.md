# OpsLens Continuation Plan

Last updated: 2026-07-27

This file is the handoff context for continuing OpsLens in a new Codex task or a
fresh development session. Start by reading `README.md`, this file, and
`docs/architecture.md`.

## Product objective

OpsLens is a language-independent, local-first operational knowledge and incident
assistant. It should ingest selected project documentation and source code,
retrieve relevant evidence with lexical and semantic search, and produce cited,
grounded answers. Later phases add bounded live-telemetry queries, controlled
failure scenarios, evaluation, and an optional shared MongoDB backend.

The distribution goal is a single Go CLI binary. SQLite is the default embedded
store; MongoDB is a phase-two backend for shared and larger deployments.

## Current MVP state

Implemented and verified:

- One CGo-free Go binary using Go 1.25.
- Cobra command tree.
- Project initialization into `.opslens/`.
- Numbered SQLite schema migrations with adoption of existing unversioned
  databases.
- SQLite FTS5 lexical search.
- Exact cosine vector search over float32 BLOBs in Go.
- Reciprocal-rank fusion for hybrid retrieval.
- OpenAI `/v1/embeddings` integration with batched ingestion.
- OpenAI Responses API integration with evidence-only prompting and citations.
- API-key loading from `OPENAI_API_KEY` without storing credentials in config.
- Deterministic line-aware chunking with source line references.
- Content-hash-based incremental ingestion.
- Supported documentation, configuration, infrastructure, and source-code files.
- Default exclusion of dependency, build, generated, and OpsLens directories.
- Sample checkout/payment project.
- Unit, SQLite integration, fake-OpenAI, and sample smoke tests.
- In-process CLI integration and built-binary end-to-end OpenAI workflow tests.
- Strict, versioned `opslens.catalog.json` service, signal, and
  PromQL/LogQL/TraceQL/Jaeger query manifests.
- Deterministic catalog identities and source-scoped atomic reconciliation.
- Scoped `catalog build` and `catalog list` commands with JSON output and filters.
- Checked-in Prometheus alerting/recording rule import with rule-level YAML source
  ranges and source-scoped pruning.
- Typed query-definition storage plus rebuildable, searchable query evidence.
- Bounded Prometheus `/api/v1/query_range` capture using cataloged PromQL,
  explicit service/time/step selection, bearer-token environment variables, and
  compact per-series statistics.
- Bounded Loki `/loki/api/v1/query_range` log capture using cataloged LogQL,
  bearer/basic authentication, optional tenant headers, and compact
  representative fingerprint groups.
- Bounded Tempo `/api/search` and stable Jaeger `/api/v3/trace-summaries`
  searches using cataloged definitions, environment-variable authentication,
  and compact trace references without persisted spans.
- Streaming, bounded JSONL log/metric/span replay into compact observation
  windows.
- Catalog alignment that reports captured signals without static definitions.
- `telemetry replay` and `telemetry show` commands with deterministic fake-data
  integration and built-binary E2E coverage.
- Rebuildable, tenant-scoped FTS5 projections for services, signal definitions,
  and compact observations.
- `search` and `ask` filters for service, incident, and evidence kind, with
  observation-grounded built-binary answer coverage.
- Workspace/project-scoped incident create, list, show, and close workflows.
- Open-incident validation for telemetry attachment, incident-to-observation
  listing, and rebuildable searchable incident lifecycle evidence.
- Incident-scoped answer assembly that guarantees lifecycle and every attached
  observation, then adds relevant catalog and runbook evidence.
- Durable incident-answer provenance recording the model, retrieval mode, exact
  evidence references, and observation IDs supplied to the answer provider.
- Versioned, provider-neutral model configuration with independent embedding,
  answer, and agent roles, OpenAI and Anthropic provider entries, and in-memory
  migration of legacy OpenAI configuration.
- Provider-neutral embedding, generation, and multi-turn agent/tool contracts.
  OpenAI remains the implemented embedding, answer, and agent adapter.
- Reusable incident-answer application service owning evidence assembly, model
  generation, and exact provenance persistence; Cobra only handles command I/O.
- Neutral investigation-session persistence with provider-independent messages,
  audited tool executions, explicit authorization/side-effect state, and typed
  links to zero or more incident or remediation-issue outcomes.
- `opslens inv [symptom...]` and stdin intake with UTF-8/256 KiB bounds, common
  secret redaction, derived titles, and atomic session/initial-message creation.
- OpenAI Responses `AgentModel` adapter with strict function tools, multiple-call
  parsing, token usage, `store: false`, and opaque encrypted-reasoning
  continuation for stateless tool loops.
- Bounded investigation runner with six-turn/twelve-tool-call defaults, durable
  provider-neutral assistant/tool messages, token accounting, 64 KiB tool-result
  limits, a 512 KiB serialized-history ceiling, and audited execution state.
- Read-only runbook, catalog, and incident/observation history tools with bounded
  lexical results.
- Read-only investigation tools for checked-in PromQL, LogQL, TraceQL, and
  Jaeger definitions plus exact stored-observation inspection. Agent live
  queries require an explicit service and RFC3339 window of at most one hour,
  reuse the same provider application service as the telemetry CLI, and return
  compact results without automatically attaching or persisting an observation.
- Strict tool schemas, fixed 30-second Prometheus resolution, 1,000-entry Loki
  and 50-reference trace limits, 60 KiB result compaction, durable execution
  audits, fake-provider integration coverage, and built-binary Loki/Tempo agent
  E2E coverage.
- Versioned `eval/investigations.json` golden trajectories covering catalog-first
  Loki and Prometheus investigations plus insufficient evidence. The
  provider-neutral evaluator replays them through the production runner and
  scores tool order/success, query bounds, required evidence and citations,
  unsupported claims, disposition restraint, and trajectory limits.
- `opslens eval investigation [fixture]` emits stable JSON and fails the command
  when checks fail; `--allow-failures` preserves a zero exit for report
  inspection. Unit, CLI integration, and built-binary E2E coverage require no
  API key or observability backend.
- Opt-in built-binary investigation E2E coverage against a real OpenAI model and
  a local Grafana-proxied Loki datasource. It verifies seeded evidence,
  catalog-first live querying, durable follow-up context, empty results, audited
  tool bounds, and non-promotion of live results.
- `opslens inv` first-turn execution through the agent runner, plus
  `--record-only` for redacted offline intake. Fake-OpenAI integration and
  built-binary E2E tests cover the two-turn tool loop and durable trajectory.
- `opslens inv -s <session-id> [follow-up...]` resumes an active session using
  its complete provider-neutral history. Follow-ups are redacted and atomically
  assigned the next message sequence; provider/model mismatches and completed
  sessions are rejected. Integration and built-binary E2E tests cover a fresh
  history-search tool turn after resume.
- Explicit `opslens inv resolve <session-id> --as ...` disposition with
  session-only, incident, or typed `bug`/`task`/`follow_up`/`problem` remediation
  outcomes. Repeated `--as` records an incident plus one issue.
- One SQLite transaction creates selected source-of-truth outcomes, links them to
  the investigation, and completes the active session. Conflicts roll back the
  entire disposition; the agent has no write tool.
- Durable remediation-issue storage, list/show commands, rebuildable lexical
  projections, and history-tool inclusion. Integration and built-binary E2E
  coverage proves incident-plus-bug disposition and retrieval.
- Scoped `opslens inv list` and complete `opslens inv show` trajectory
  inspection, including provider-neutral messages, audited tools, typed outcome
  links, and resolved incident/issue records.
- The `latest` selector resolves the most recently updated active session for
  follow-up, show, and disposition commands. Storage enforces scope, status,
  deterministic update ordering, and bounded list limits.
- Explicit remediation `issue update` and `issue close` lifecycles. Only open
  issues can change; creation time is immutable, update/close times cannot move
  backwards, and closed issues reject further mutation.
- Issue-kind changes synchronize denormalized investigation outcome links in the
  same SQLite transaction. Every lifecycle change refreshes the rebuildable
  remediation search projection; integration and built-binary E2E tests verify
  closed/status/kind retrieval.
- Backend-neutral `store.Store` interface for the future MongoDB adapter.

Current commands:

```text
opslens init [directory]
opslens doctor
opslens ingest [path]
opslens search <query>
opslens ask <question>
opslens inv [symptom...]
opslens inv list
opslens inv show <session-id|latest>
opslens inv resolve <session-id> --as <outcome>
opslens stats
opslens catalog build [manifest]
opslens catalog import-prometheus <rules.yml> --service <key>
opslens catalog list
opslens incident create <title>
opslens incident list
opslens incident show <incident-id>
opslens incident close <incident-id>
opslens issue list
opslens issue show <issue-id>
opslens issue update <issue-id>
opslens issue close <issue-id>
opslens eval investigation [fixture]
opslens telemetry query-prometheus --query <name-or-id> --service <key> --start <time> --end <time>
opslens telemetry query-loki --query <name-or-id> --service <key> --start <time> --end <time>
opslens telemetry query-tempo --query <name-or-id> --service <key> --start <time> --end <time>
opslens telemetry query-jaeger --query <name-or-id> --service <key> --start <time> --end <time>
opslens telemetry replay <jsonl> --service <key> --start <time> --end <time>
opslens telemetry show <observation-id>
```

## Verification baseline

Run these before and after material changes:

```bash
cd /Users/feng/work/tinker/opslens
gofmt -w $(find . -name '*.go')
go vet ./...
go test ./...
make test-integration
make test-e2e
make eval-investigation
make verify-demo
CGO_ENABLED=0 go build -trimpath -o /tmp/opslens ./cmd/opslens
```

At handoff, all commands passed. The smoke test performs:

```text
build binary
  → initialize clean sample project
  → reconcile the service/signal/query manifest
  → import checked-in Prometheus alerting and recording rules
  → verify query definitions are searchable
  → replay a bounded JSONL telemetry fixture
  → ingest five supported files without embeddings
  → verify document/chunk counts
  → run FTS5 search
  → assert the payment-unreachable runbook is returned
```

Live OpenAI answer generation and the multi-turn investigation tool loop were
exercised on 2026-07-26 with the configured API credential. The agent completed
three turns, called `search_catalog` and `search_runbooks`, and both audited
executions succeeded. A later real-API invocation resumed the same durable
session, appended its user message at sequence 6, completed three more turns,
and successfully audited fresh `search_runbooks` and `search_history` calls.
That existing database was later migrated through schema version 4 and resolved
locally into an incident plus `problem` remediation issue; the completed session
and both outcome links were verified together. That issue was subsequently
updated to `task` and closed through the CLI, with its synchronized outcome link
verified in the existing database.
Live OpenAI plus Loki access through a Grafana datasource proxy was exercised on
2026-07-27 against the local Docker stack. The test seeded two uniquely labeled
failure logs, completed a catalog-first `query_loki` investigation, resumed the
durable session, handled an empty-result query without reusing evidence, and
confirmed live tool results were not inserted into `observation_windows`.

Live Prometheus, Tempo, and Jaeger access have not been exercised. Their HTTP
integration remains covered by deterministic fake transports, while the offline
smoke test deliberately uses `--no-embeddings` and JSONL replay. A session with
those observability endpoints should run the remaining live acceptance tests:

```bash
export OPENAI_API_KEY="your-api-key"
make build

tmp_project=$(mktemp -d)
cp -R examples/demo/. "$tmp_project/"
./dist/opslens init "$tmp_project"
cd "$tmp_project"
/Users/feng/work/tinker/opslens/dist/opslens ingest
/Users/feng/work/tinker/opslens/dist/opslens search "checkout cannot reach payment"
/Users/feng/work/tinker/opslens/dist/opslens ask "What should the operator inspect first?"
/Users/feng/work/tinker/opslens/dist/opslens inv \
  "checkout reports payment connection refused; what should I inspect first?"
/Users/feng/work/tinker/opslens/dist/opslens telemetry query-prometheus \
  --query checkout_payment_failures_total \
  --service shop/checkout \
  --start 2026-07-26T09:00:00Z \
  --end 2026-07-26T09:10:00Z \
  --step 30s
/Users/feng/work/tinker/opslens/dist/opslens telemetry query-loki \
  --query payment_request_failed \
  --service shop/checkout \
  --start 2026-07-26T09:00:00Z \
  --end 2026-07-26T09:10:00Z \
  --limit 1000
/Users/feng/work/tinker/opslens/dist/opslens telemetry query-tempo \
  --query failed_payment_traces \
  --service shop/payment \
  --start 2026-07-26T09:00:00Z \
  --end 2026-07-26T09:10:00Z \
  --limit 50
/Users/feng/work/tinker/opslens/dist/opslens telemetry query-jaeger \
  --query failed_payment_summaries \
  --service shop/payment \
  --start 2026-07-26T09:00:00Z \
  --end 2026-07-26T09:10:00Z \
  --limit 50
```

Expected answer: identify payment-service reachability or
`PAYMENT_SERVICE_ADDR`, cite the runbook/README, and avoid unsupported causes.

## Important architectural decisions

1. SQLite remains the standalone default.
2. Raw logs and continuous telemetry must not be copied into the durable vector
   index. Query an observability backend for a bounded window, then persist only a
   summary, representative errors, metric statistics, and source links.
3. Source files remain authoritative in Git. SQLite stores selected searchable
   chunks with path, hash, and line ranges.
4. Lexical search is important for exact errors, identifiers, symbols, routes,
   configuration keys, and environment variables.
5. Vector search is important for intent and conceptual questions.
6. Rank fusion belongs in `internal/retrieval`, not the CLI.
7. Model APIs belong in `internal/model`; storage must not call models directly.
8. Keep provider and storage interfaces small so SQLite, MongoDB, OpenAI, and
   future providers can be replaced independently.
9. Exact vector scanning is acceptable for the MVP. Benchmark before introducing
   `sqlite-vec` or SQLite Vec1.
10. Any future scenario command execution must use explicit argument arrays,
    never shell interpolation, and require deliberate user authorization.

## Code map

```text
cmd/opslens/main.go                 process entry point and version
internal/cli/root.go                Cobra commands and output
internal/config/config.go           config discovery and defaults
internal/catalog/manifest.go        strict service/signal manifest conversion
internal/domain/types.go            backend-neutral records
internal/domain/telemetry.go        service catalog and observation records
internal/domain/investigation.go    answer provenance and evidence references
internal/domain/remediation.go      typed issues and investigation resolution
internal/chunk/chunk.go              deterministic chunking
internal/ingest/ingest.go            file discovery and incremental ingestion
internal/investigation/              evidence assembly, agent runner, and tools
internal/remediation/service.go      issue update/close application lifecycle
internal/model/openai.go             embeddings and Responses HTTP client
internal/model/openai_agent.go       OpenAI provider-neutral agent adapter
internal/retrieval/retrieval.go      retrieval modes and rank fusion
internal/store/store.go              backend contract
internal/store/sqlite/sqlite.go      SQLite, FTS5, and exact vector implementation
internal/store/sqlite/operational.go catalog reconciliation and observations
internal/store/sqlite/investigation.go incident answer persistence
internal/store/sqlite/remediation.go issue persistence and atomic disposition
internal/store/sqlite/evidence.go    scoped operational evidence FTS projection
internal/evidence/project.go         operational search rendering
internal/evaluation/investigation.go deterministic trajectory replay and scoring
internal/telemetry/source.go         provider contract and catalog alignment
internal/telemetry/jsonl/source.go   bounded JSONL replay and aggregation
internal/telemetry/tempo/source.go   bounded TraceQL trace-summary search
internal/telemetry/jaeger/source.go  bounded stable-v3 trace-summary search
internal/telemetry/query/service.go  reusable cataloged live-query orchestration
eval/investigations.json             versioned golden investigation trajectories
examples/demo/                       checkout/payment sample project
scripts/verify-demo.sh               deterministic end-to-end smoke test
docs/architecture.md                 architecture and MongoDB boundary
```

## Known MVP gaps

- Deleted or renamed source files are not pruned from the index.
- `.gitignore` and `.opslensignore` are not parsed; only configured directory
  exclusions and supported extensions are applied.
- Code is chunked by line size rather than language-aware symbols.
- Exact vector search is O(number of embedded chunks × dimensions).
- Changing the configured embedding model does not automatically invalidate and
  rebuild existing embeddings.
- `doctor` checks the API key, OpenAI connectivity, and whether the exact
  configured models are accessible.
- Investigation trajectory evaluation is deterministic and scripted; it does not
  yet run the same expectations against a live model. Retrieval Recall@5/MRR and
  citation-quality evaluation remain separate gaps.
- No multi-provider incident capture orchestration, lab controller, or scenario
  runner yet.
- Operational evidence projections are lexical-only; embedding provider/model/
  dimension metadata and re-embedding are not implemented yet.
- Incident assembly has no explicit prompt-size/token budget yet; a large number
  of compact observations can produce an oversized model request.
- Stored observations can be fetched by ID and listed by incident, service, or
  provider, but not yet by arbitrary time range.
- Manifest citations currently reference the complete manifest line range rather
  than the individual service or signal object.
- Investigation sessions cannot be deleted or archived independently of their
  completed status, and long-term retention policy is not defined yet.
- Remediation issues cannot be reopened or exported to an external issue tracker
  yet.
- Long sessions are rejected at the 512 KiB serialized-history ceiling; no
  evidence-aware conversation summarization or compaction exists yet.
- Investigation live tools do not query traces yet, and an agent result remains
  session evidence until a user explicitly promotes it into an observation or
  selected incident/issue outcome.
- The Anthropic agent adapter is intentionally deferred; OpenAI remains the only
  implemented model provider while the runner and durable trajectory stay
  provider-neutral.
- No release automation or signed cross-platform artifacts.
- The module path is currently `github.com/feng/opslens`; confirm it before public
  release.

## Recommended next release: v0.2 retrieval hardening

Keep the next release narrow. Complete these in order:

### 1. Index reconciliation

- Add an ingestion run ID or a `seen` set.
- Add `opslens ingest --prune`.
- Delete indexed documents inside the selected source scope that no longer exist.
- Treat renames as delete plus insert unless content-hash identity is intentionally
  introduced.
- Add integration tests proving FTS and vectors disappear after pruning.

### 2. Ignore rules and selection visibility

- Parse `.opslensignore` with gitignore-style patterns.
- Prefer `git ls-files` when inside a Git repository so ignored/untracked policy
  can be explicit.
- Add `opslens ingest --dry-run` showing include, exclude, unchanged, and oversized
  decisions.
- Never ingest `.env`, private keys, credentials, database files, binaries, or
  files with detected secrets by default.

### 3. Embedding lifecycle

- Store embedding provider, model, dimension, and version in database metadata.
- Refuse vector search across incompatible dimensions/models.
- Add `opslens ingest --reembed`.
- Batch embeddings without losing the entire ingestion run on one bad file.
- Add progress reporting and cancellation handling.

### 4. Retrieval evaluation

- Add `eval/questions.json` for the demo project.
- Include exact-error, vague-symptom, action, historical, negative, and
  insufficient-evidence questions.
- Implement `opslens eval run` producing JSON.
- Measure Recall@5, reciprocal rank, citation coverage, latency, and unsupported
  claims.
- Compare lexical, vector, and hybrid strategies with the same corpus.

### 5. Vector performance decision

- Add a benchmark that generates 1k, 10k, and 50k vectors at realistic dimensions.
- Record p50/p95 search latency and database size.
- Keep exact Go search if it meets the local CLI target.
- Otherwise add a `VectorIndex` adapter backed by pinned `sqlite-vec`; do not leak
  extension-specific types into domain or CLI packages.

v0.2 acceptance criteria:

```text
fresh sample ingest passes
second ingest does no embedding work
modified file replaces old FTS/vector entries
deleted file is removed with --prune
live OpenAI hybrid search passes
ask produces citations that map to existing path/line ranges
evaluation JSON is stable enough for CI thresholds
```

## Next vertical slice: service and telemetry context

Build a static telemetry catalog before connecting live observability systems.
The catalog explains which operational signals the codebase intends to emit;
bounded live queries later attach incident-time observations to those definitions.
This keeps the implementation language-independent and makes offline fixtures,
SQLite, and a future shared MongoDB backend use the same domain records.

### Identity and domain records

- Scope every record with `workspace_id` and `project_id`.
- Identify a service by a stable `service_key`, initially
  `<service.namespace>/<service.name>`.
- Retain source path and line ranges for every definition extracted from code or
  configuration.
- Treat source files as authoritative. Reprocessing one source atomically replaces
  its previous catalog records, so renamed or removed signals disappear.
- Preserve unresolved signals instead of guessing a service; surface them for
  review and allow later reconciliation.

Initial backend-neutral records:

```go
type Service struct {
    ID, WorkspaceID, ProjectID, Key, Namespace, Name string
    DisplayName, SourcePath, ContentHash              string
}

type SignalDefinition struct {
    ID, WorkspaceID, ProjectID, ServiceKey string
    Kind, Name, Description, Unit          string
    Template, Instrument, Severity         string
    AttributeKeys                          []string
    Source                                 SourceRef
}

type QueryDefinition struct {
    ID, WorkspaceID, ProjectID, ServiceKey string
    Name, Language, Provider, Purpose      string
    Query, Description                     string
    Source                                 SourceRef
}

type ObservationWindow struct {
    ID, WorkspaceID, ProjectID, IncidentID string
    ServiceKey, Provider, Summary           string
    StartTime, EndTime, CapturedAt          time.Time
    SourceQuery, SourceURL                  string
    RepresentativeLogs                     []LogObservation
    MetricSummaries                        []MetricSummary
    TraceReferences                        []TraceReference
}
```

Signal kinds begin with `log`, `metric`, `span`, and `alert`. Definitions describe
instrumentation; observations contain bounded evidence captured during an
investigation.

### Static catalog inputs

Start with explicit and deterministic inputs, then add language-aware extractors:

1. An OpsLens project/service manifest.
2. Prometheus rules and alert definitions.
3. OpenTelemetry Collector and service configuration.
4. Dashboard and checked-in PromQL/LogQL query definitions.
5. Conservative source-code extraction for known logging, metric, and tracing
   APIs, always retaining confidence and source references.

Never infer a production fact solely from a source-code match. The catalog should
distinguish explicit configuration from heuristic extraction.

### Live telemetry boundary

```go
type TelemetrySource interface {
    CaptureWindow(
        context.Context,
        TimeWindow,
        TelemetryFilter,
    ) (ObservationWindow, error)
}

type FaultController interface {
    Enable(context.Context, Scenario) error
    Disable(context.Context, Scenario) error
}
```

Initial telemetry sources:

- JSONL files/stdin for deterministic replay and tests.
- Docker logs for the sample environment.
- Prometheus range queries for selected metrics.
- Loki queries for bounded log windows.
- OTLP-compatible traces or an existing Jaeger/Tempo API.

Adapters query external systems and return normalized domain objects. They must
not call SQLite or MongoDB directly.

### Persistence and retrieval policy

- Keep continuous raw events in the existing observability backend.
- Persist the provider, exact source query, time window, filters, source URL, and
  capture time so evidence is reproducible.
- Group errors by fingerprint and keep only representative log records.
- Persist metric statistics rather than every sample.
- Persist trace identifiers and source links rather than full trace payloads.
- Vector-index durable summaries, catalog descriptions, postmortems, and
  representative evidence; do not vector-index continuous raw telemetry.
- If raw fallback storage is required for a demo or replay, isolate it in an
  ephemeral table or collection with short retention and no durable search index.
- Retrieve exact log templates, metric names, label keys, and identifiers
  lexically; use vector search for symptoms, intent, and related concepts.

### Incremental delivery plan

1. Add backend-neutral catalog and observation records plus small store
   capabilities.
2. Implement atomic catalog-source reconciliation and observation-window
   persistence in SQLite.
3. Add a service manifest and catalog command with JSON output.
4. Extract checked-in Prometheus rules and explicit query definitions.
5. Add static signal retrieval with source citations.
6. Add JSONL replay and an incident-capture integration/E2E fixture.
7. Add bounded Prometheus and Loki adapters.
8. Join live observations to catalog definitions by project, service key, signal
   identity, labels, and source references.
9. Add incident workflows and evaluate answers against hidden scenario truth.

Initial commands:

```text
opslens catalog build
opslens catalog list
opslens incident create
opslens incident capture --since 10m
opslens incident close
opslens incident list
opslens telemetry query
```

Acceptance criteria:

```text
reprocessing one source prunes its removed service, signal, and query definitions
catalog records retain valid source path and line ranges
observation windows preserve provider, query, filters, and bounded timestamps
representative logs and metric summaries round-trip through SQLite
raw production telemetry is not copied into the durable vector index
the same domain fixtures can exercise SQLite and MongoDB store conformance tests
incident answers cite both signal definitions and captured observations
```

Implementation started on 2026-07-26:

- Added backend-neutral service, signal-definition, source-reference, and bounded
  observation-window records.
- Split catalog and observation persistence into small store capabilities while
  preserving the existing document/search `Store` contract.
- Added SQLite tables and atomic source-scoped catalog reconciliation.
- Added SQLite compact observation-window persistence for representative logs,
  metric summaries, trace references, query provenance, and expiration metadata.
- Added integration coverage for pruning, scope isolation, atomic rejection of
  invalid replacements, bounded windows, and full observation round trips.
- Added a strict, versioned service manifest with deterministic IDs, portable
  workspace/project configuration, and whole-file source citations.
- Added `catalog build` and `catalog list`, including JSON output, service/kind
  filters, atomic pruning, demo coverage, and built-binary E2E coverage.
- Added a storage-independent `TelemetrySource` contract and deterministic JSONL
  adapter requiring an explicit service and bounded RFC3339 time window.
- Added log fingerprint grouping, metric min/max/average/p50/p95/last summaries,
  trace-reference deduplication, and catalog alignment by signal kind/name.
- Added `telemetry replay` and `telemetry show`; only compact observations are
  persisted, and tests prove raw replay does not enter documents or vectors.
- Added rebuildable search projections for services, signal definitions, and
  compact observations, with atomic owner-based FTS pruning.
- Integrated projected lexical evidence into unfiltered hybrid retrieval and
  added scoped `--service`, `--incident`, and `--evidence-kind` search/ask
  filters.
- Added catalog-manifest citations, observation citations/query provenance,
  tenant isolation tests, projection pruning tests, and observation-grounded
  built-binary answer coverage.
- Added backend-neutral PromQL/LogQL query definitions to manifests, SQLite
  catalog reconciliation, scoped listing, and the searchable evidence projection.
- Added strict checked-in Prometheus alerting/recording rule extraction. Each
  rule produces a signal plus a PromQL query with its YAML line range; re-import
  prunes removed typed and FTS records.
- Added `catalog import-prometheus`, `catalog list --language`, query evidence
  filters, a demo rule file, and integration/E2E reconciliation coverage.
- Added a storage-independent Prometheus HTTP adapter for cataloged PromQL range
  queries. It enforces a 24-hour window plus point/series/sample/body limits,
  aggregates matrix float samples, preserves exact query provenance, and rejects
  native histograms until a compact representation is designed.
- Added `telemetry query-prometheus`, environment-variable bearer auth, catalog
  alignment, compact observation persistence/search projection, fake-server
  integration tests, and built-binary E2E coverage.
- Added a storage-independent Loki range-query adapter for cataloged
  log-producing LogQL. It enforces window/query/stream/entry/body limits, groups
  duplicate lines by fingerprint, retains representative labels and structured
  metadata, and records when the result limit may hide additional matches.
- Added `telemetry query-loki`, bearer or basic authentication, optional
  `X-Scope-OrgID`, catalog alignment, compact observation persistence/search,
  fake-server integration tests, and built-binary E2E coverage.
- Added storage-independent Tempo and Jaeger trace-search adapters. Tempo uses
  checked-in TraceQL with `GET /api/search`; Jaeger uses a strict checked-in JSON
  query mapped to the stable `POST /api/v3/trace-summaries` API. Both enforce
  bounded windows/results/bodies and return only compact trace references.
- Added `telemetry query-tempo` and `telemetry query-jaeger`, environment-variable
  authentication, catalog alignment, optional explicit persistence, read-only
  `query_tempo`/`query_jaeger` investigation tools, fake-server integration
  coverage, and built-binary E2E coverage.
- Added backend-neutral incident lifecycle records plus scoped SQLite create,
  retrieve, list, and close operations.
- Added `incident create`, `incident list`, `incident show`, and `incident close`.
  Incident detail resolves all attached observations, and captures can attach
  only to an existing open incident.
- Added rebuildable searchable incident evidence and integration/E2E coverage
  for create, replay/capture, show, close, status filtering, retrieval, scope
  isolation, and rejection of post-close telemetry.
- Added incident investigation assembly for unrestricted `ask --incident`.
  Lifecycle and all compact observations are guaranteed context, while relevant
  runbooks and service-scoped catalog definitions fill the requested evidence
  limit.
- Added backend-neutral incident-answer and evidence-reference records, scoped
  SQLite persistence, and `incident show` answer history. Integration and
  built-binary E2E tests prove exact observation/document/catalog provenance.
- Moved incident evidence assembly, answer generation, and provenance persistence
  behind a reusable application service with deterministic unit coverage,
  including vector-fallback warning behavior.

The agent now has registered read-only catalog/history/runbook,
stored-observation, bounded Loki, Prometheus/alert-query, Tempo, and Jaeger
tools. Live
tool results are stored in the audited session trajectory but are not
automatically promoted into `observation_windows` or attached to an incident.
Deterministic trajectory evaluation is now implemented as a versioned golden
corpus replayed through the production runner. It scores tool choice, bounded
query arguments, evidence use, unsupported claims, disposition restraint, and
runner limits without contacting a model or observability backend. This is a
conformance baseline, not a live-model quality claim. The next executable step is
incident capture orchestration that coordinates a small catalog-selected set of
logs, metrics, and traces into one explicitly persisted evidence bundle. The
Anthropic adapter is explicitly deferred.
External issue tracker export remains a separate explicitly authorized adapter;
local disposition never silently contacts a third-party system.

## Controlled incident lab

Use the OpenTelemetry Astronomy Shop only after the telemetry interfaces work on
the small sample project.

Planned command:

```bash
opslens lab run payment-unreachable --duration 5m --evaluate
```

Required state machine:

```text
check prerequisites
  → start/wait for healthy demo
  → collect baseline
  → enable reversible fault
  → run load
  → capture bounded telemetry
  → create incident evidence
  → retrieve and answer blind symptom questions
  → evaluate against hidden ground truth
  → disable fault in guaranteed cleanup
  → verify system is healthy
```

Start with three scenarios:

1. Payment service unreachable.
2. Recommendation-service cache/memory failure.
3. Kafka lag/queue problems.

## MongoDB phase two

Do not begin until SQLite retrieval and evaluation are stable enough to provide a
meaningful comparison. MongoDB is the shared catalog, operational-knowledge, and
incident-evidence store; it is not the primary log, metric, or trace backend.

### Collection model

Use typed source-of-truth collections:

```text
projects                 workspace and repository configuration
services                 canonical service identities and ownership
signal_definitions       log, metric, span, and alert definitions
documents / chunks       existing documentation and code evidence
query_definitions        checked-in PromQL, LogQL, trace, and dashboard queries
incidents                 incident lifecycle and conclusions
remediation_issues        bugs, tasks, follow-ups, or external issue references
incident_answers          generated answers and exact evidence provenance
observation_windows       bounded, compact evidence captured from live sources
evaluations               retrieval and answer-quality results
investigation_sessions    neutral investigation scope, state, and provider/model
session_messages          provider-neutral user/assistant/tool content
tool_executions           arguments, bounds, authorization, results, and latency
investigation_outcomes    typed links from a session to incidents and/or issues
search_documents          rebuildable projection for unified lexical/vector search
telemetry_events_ephemeral  optional short-TTL replay or fallback data
```

Keep authoritative records typed instead of creating one polymorphic evidence
collection. Build `search_documents` as a derived projection containing common
scope, kind, service, source reference, searchable text, and embedding fields.
This permits one retrieval pipeline without losing validation or lifecycle rules
for the underlying records.

Every shared record and every search index entry must include `workspace_id` and
`project_id`. Apply tenant, visibility, project, service, evidence-kind, incident,
and time-window filters inside lexical and vector queries before ranking. Begin
with shared collections; isolate unusually large or high-write tenants only when
measurements justify it.

### MongoDB implementation outline

1. Split the current broad store contract into small knowledge, catalog, incident,
   and search capabilities without making telemetry adapters storage-aware.
2. Build backend-neutral store conformance fixtures and run them against SQLite.
3. Extend storage config with a tagged SQLite/MongoDB union.
4. Add `internal/store/mongodb` implementing document, catalog reconciliation,
   observation-window, incident, and statistics capabilities.
5. Create unique indexes for stable record identities and compound scope indexes
   beginning with `workspace_id` and `project_id`.
6. Maintain the derived `search_documents` projection transactionally or with an
   explicit, retryable indexing job.
7. Implement lexical retrieval with MongoDB Search and semantic retrieval with
   MongoDB Vector Search, including mandatory tenant prefilters.
8. Initially keep reciprocal-rank fusion in Go to preserve identical behaviour
   across backends.
9. Add native `$rankFusion` and reranking only as capability-gated strategies
   where the selected deployment supports them.
10. Run the same evaluation corpus against SQLite and MongoDB and compare recall,
    citation accuracy, ingestion time, freshness, p95 latency, storage, tenant
    isolation, and operational complexity.

An optional `telemetry_events_ephemeral` collection may use MongoDB time-series
storage and TTL retention for bounded replay/demo data. Do not depend on change
streams for that collection; incident completion and summarization remain
explicit workflows. Durable `observation_windows` store summaries and references,
not an unbounded copy of raw events.

MongoDB must remain optional. The standalone SQLite binary should continue to
work without Docker or a server.

## Packaging roadmap

- Add build-time version, commit, and date through `-ldflags`.
- Add GoReleaser for macOS/Linux/Windows and amd64/arm64.
- Produce checksums and SBOMs.
- Keep the default build CGo-free until a measured vector-index requirement
  justifies native extensions.
- Do not bundle model files in the executable. Use the configured OpenAI API
  models.
- Do not store credentials in config; reference environment-variable names.

## Resume checklist

When opening a new task:

1. Confirm `/Users/feng/work/tinker/opslens` is the active writable workspace.
2. Read `README.md`, `PLAN.md`, and `docs/architecture.md`.
3. Run the verification baseline.
4. Check `git status` before editing; preserve unrelated user changes.
5. Continue with multi-provider incident capture orchestration; keep v0.2
   retrieval hardening as a parallel prerequisite before production use.
6. Re-run the demo smoke test as soon as the first change is executable.
7. Keep the final answer explicit about what was verified with the real OpenAI
   API versus fakes.

Suggested continuation prompt:

> Continue OpsLens from PLAN.md. Add explicit incident capture orchestration for
> a small catalog-selected bundle of logs, metrics, and trace references. Keep
> raw telemetry external, persist only compact observations and source links,
> run integration/E2E tests early, and preserve identical SQLite/MongoDB domain
> and store boundaries.
