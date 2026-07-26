# Architecture

## MVP flow

```text
Files and source code
        ↓
Deterministic line-aware chunking
        ↓
Optional OpenAI batch embeddings
        ↓
SQLite documents + chunks
        ├── FTS5 lexical index
        └── float32 vector BLOBs
                    ↓
       Lexical and cosine retrieval
                    ↓
        Reciprocal-rank fusion
                    ↓
   OpenAI Responses answer + citations
```

Exact vector search currently scans embedded chunks in Go. This keeps the first
binary CGo-free and is appropriate for a local MVP. Measure before replacing it;
`sqlite-vec` or SQLite Vec1 can be added behind the `VectorIndex` boundary when
corpora make the exact scan too slow.

## Boundaries

- `internal/ingest` owns file discovery, hashing, and chunk creation.
- `internal/model` owns embedding and generation APIs.
- `internal/store` defines small document, catalog, observation, and search
  capabilities.
- `internal/store/sqlite` implements the MVP backend.
- `internal/retrieval` owns retrieval modes and rank fusion.
- `internal/cli` only translates commands into application calls.

The domain package contains backend-neutral records. No CLI command constructs
SQL directly.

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

The implemented inputs are a strict, versioned `opslens.catalog.json` manifest
and checked-in Prometheus alerting/recording rule files. Workspace and project
scope come from local configuration so checked-in sources remain portable.
`catalog build` converts the manifest into deterministic backend-neutral
identities. `catalog import-prometheus` extracts one signal and one PromQL query
definition per rule while preserving its YAML line range. Reprocessing either
source reconciles only records attributed to that source. `catalog list` always
queries within the configured scope.

PromQL and LogQL expressions are stored in backend-neutral `QueryDefinition`
records. This makes the query provenance searchable now without coupling catalog
storage to the later Prometheus and Loki HTTP adapters.

Live providers remain separate:

```text
Prometheus / Loki / Tempo / JSONL replay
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

## Searchable evidence projection

Catalog and observation records remain authoritative typed data. Each successful
write also replaces a rebuildable lexical projection:

```text
services + signal_definitions ─┐
query_definitions ──────────────┤
incident_records ───────────────┼─→ search_evidence + FTS5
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
                                      OpenAI Responses
                                            │
                                            ↓
                         incident answer + exact evidence references
```

The stored answer records model, retrieval mode, evidence kind/ID/source, and
the observation IDs supplied to the model. This makes answer provenance
inspectable through `incident show --json` and gives SQLite and MongoDB the same
conformance boundary. Raw provider responses remain outside both the prompt
provenance record and durable storage.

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
windows, and evaluations. Maintain a rebuildable `search_documents` projection
for unified lexical and semantic retrieval. Every shared record and search query
is scoped by workspace and project; tenant filters are applied before ranking.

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

1. Add a bounded trace-reference adapter for an existing Tempo or Jaeger API.
2. Add incident capture orchestration over selected cataloged queries.
3. Add projection embedding metadata and controlled re-embedding.
4. Add prompt-size budgeting while preserving explicit evidence provenance.
5. Add a scenario runner with reversible command/HTTP fault controls.
6. Evaluate retrieval against hidden scenario ground truth.
