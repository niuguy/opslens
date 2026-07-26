# OpsLens

OpsLens is a local-first CLI that turns project documentation and selected source
files into searchable operational evidence. The MVP ships as one Go binary and
stores its index in a project-local SQLite database.

The first release uses:

- SQLite for documents, chunks, incidents, and telemetry summaries.
- SQLite FTS5 for lexical search.
- Exact cosine vector search in Go for small and medium local indexes.
- Reciprocal-rank fusion for hybrid search.
- OpenAI embeddings and Responses APIs for optional semantic search and cited
  answers.

The storage and retrieval interfaces are intentionally separated so a MongoDB
backend can be added in phase two without changing the CLI or ingestion model.

## Status

This is an MVP. It supports a complete local document RAG path and bounded
Prometheus range-query capture, but it does not yet query Loki/traces or run
fault-injection scenarios. Its checked-in service, telemetry-signal, and
PromQL/LogQL query catalog provides the static context joined to incident-time
observations.

## Build

Go 1.25 or later is required.

```bash
make build
./dist/opslens --help
```

The current implementation uses the CGo-free `modernc.org/sqlite` driver, so the
resulting executable does not require a system SQLite installation.

## Quick start

Initialize OpsLens inside an existing project:

```bash
cd /path/to/project
/path/to/opslens init
```

For a lexical-only first run:

```bash
opslens ingest --no-embeddings
opslens search --mode lexical "payment connection refused"
opslens stats
```

For hybrid retrieval and answers, provide an OpenAI API key:

```bash
export OPENAI_API_KEY="your-api-key"
opslens doctor
opslens ingest
opslens search "payment service unreachable"
opslens ask "What should I inspect when checkout cannot reach payment?"
```

Configuration is written to `.opslens/config.json`. The database defaults to
`.opslens/opslens.db`; add `.opslens/` to the project's `.gitignore`.
The configuration stores only the API-key environment-variable name. OpsLens
does not write the key to disk.

## Service, signal, and query catalog

Add `opslens.catalog.json` to the project root:

```json
{
  "version": 1,
  "services": [
    {
      "namespace": "shop",
      "name": "payment",
      "displayName": "Payment",
      "signals": [
        {
          "kind": "metric",
          "name": "payment_request_failures_total",
          "instrument": "counter",
          "unit": "requests",
          "attributes": ["method", "status"]
        },
        {
          "kind": "log",
          "name": "payment_connection_refused",
          "template": "payment connection refused: {error}",
          "severity": "ERROR"
        }
      ],
      "queries": [
        {
          "name": "payment failure rate",
          "language": "promql",
          "provider": "prometheus",
          "purpose": "incident",
          "query": "sum(rate(payment_request_failures_total[5m]))"
        },
        {
          "name": "payment connection errors",
          "language": "logql",
          "provider": "loki",
          "purpose": "incident",
          "query": "{service_name=\"payment\"} |= \"connection refused\""
        }
      ]
    }
  ]
}
```

Build and inspect the catalog without calling OpenAI:

```bash
opslens catalog build
opslens catalog list
opslens catalog list --kind metric --json
opslens catalog list --language promql --json
opslens catalog list --service shop/payment
```

The parser rejects unknown fields, unsupported versions, duplicate definitions,
invalid signal kinds or query languages, and manifests outside the project root.
Rebuilding replaces records attributed to that manifest, including pruning
removed signals and queries.

Checked-in Prometheus alerting and recording rules can be imported directly.
Each rule becomes both a signal definition and a PromQL query definition with
its YAML line range:

```bash
opslens catalog import-prometheus observability/payment.rules.yml \
  --service shop/payment
```

Re-importing the same rule file reconciles only that source, so rules removed
from the file also disappear from the typed catalog and lexical projection.
LogQL queries are currently declared explicitly in `opslens.catalog.json`;
connecting Loki to execute them is a later adapter step.

Workspace and project scope are configured in `.opslens/config.json`; the
checked-in manifest remains portable:

```json
{
  "catalog": {
    "manifest": "opslens.catalog.json",
    "workspaceId": "local",
    "projectId": "checkout"
  }
}
```

Configure the Prometheus-compatible HTTP endpoint without storing its bearer
token:

```json
{
  "observability": {
    "prometheus": {
      "url": "http://localhost:9090",
      "bearerTokenEnvironmentVariable": "PROMETHEUS_BEARER_TOKEN"
    }
  }
}
```

## Bounded Prometheus telemetry

Execute one cataloged PromQL definition over an explicit inclusive time window:

```bash
export PROMETHEUS_BEARER_TOKEN="optional-token"
opslens telemetry query-prometheus \
  --query "payment failure rate" \
  --service shop/payment \
  --start 2026-07-26T09:00:00Z \
  --end 2026-07-26T09:10:00Z \
  --step 30s \
  --incident incident-123
```

The command posts a range query to `/api/v1/query_range`, accepts matrix float
samples, and stores per-series min/max/average/p50/p95/last/count summaries.
It preserves the exact PromQL, endpoint, query-definition ID, service, step, and
time window. Raw response samples are not copied into SQLite or the search
index.

Capture is deliberately bounded to 24 hours, 10,000 requested points per series,
200 returned series, 100,000 samples, and an 8 MiB response. Native histogram
samples are rejected with an explicit error until their compact representation
is designed. Query names that are ambiguous can be replaced with the exact
query-definition ID shown by `catalog list --json`.

## Bounded JSONL telemetry replay

JSONL replay provides deterministic incident evidence without a live
observability backend. Each line is one `log`, `metric`, or `span` event:

```json
{"timestamp":"2026-07-26T09:00:01Z","serviceKey":"shop/payment","kind":"log","name":"payment_connection_refused","severity":"ERROR","body":"payment connection refused"}
{"timestamp":"2026-07-26T09:00:02Z","serviceKey":"shop/payment","kind":"metric","name":"payment_request_failures_total","value":12,"unit":"requests","labels":{"status":"unavailable"}}
{"timestamp":"2026-07-26T09:00:03Z","serviceKey":"shop/payment","kind":"span","name":"payment.process","traceId":"abc123","url":"https://traces.example/abc123"}
```

Capture an explicit inclusive time window:

```bash
opslens telemetry replay incident.jsonl \
  --service shop/payment \
  --start 2026-07-26T09:00:00Z \
  --end 2026-07-26T09:10:00Z \
  --incident incident-123
opslens telemetry show <observation-id> --json
```

Replay streams and validates the source, filters the requested service/window,
groups repeated logs by fingerprint, aggregates metric series, deduplicates
trace references, and reports signals missing from the static catalog. Only the
compact `ObservationWindow` is stored. The JSONL source is not copied into the
document or vector index.

## Searching operational evidence

Catalog commands create rebuildable search records for services, signal
definitions, and query definitions. `telemetry replay` does the same for the
compact observation, never for its raw JSONL events.

```bash
opslens search --mode lexical \
  --evidence-kind signal \
  --service shop/payment \
  "payment_request_failures_total"

opslens search --mode lexical \
  --evidence-kind query \
  --service shop/payment \
  "payment failure rate"

opslens search --mode lexical \
  --evidence-kind observation \
  --incident incident-123 \
  "connection refused"

opslens ask --mode lexical \
  --evidence-kind observation \
  --incident incident-123 \
  "What failure evidence was captured?"
```

Projected evidence is always filtered by the configured workspace and project.
Optional `--service`, `--incident`, and `--evidence-kind` filters are applied
inside storage queries. Catalog results cite the manifest; observation results
cite the stored observation and retain the provider query and source URL in
their content.

Operational projections are lexical-only in this slice. Unfiltered hybrid search
combines their lexical matches with document lexical/vector retrieval. Filtered
operational hybrid search uses lexical results without calling the embedding
API; filtered operational vector search is rejected until projection embeddings
have an explicit lifecycle.

## Verify with the demo project

The repository contains a small checkout/payment sample and a smoke test that
builds a new binary, initializes a clean project, reconciles the manifest,
imports a Prometheus rule file, searches its query evidence, captures the bounded
JSONL fixture, ingests supported project files, and verifies that FTS5 retrieves
the correct runbook.

```bash
make verify-demo
```

This path deliberately uses `--no-embeddings`, so it is deterministic and does
not require an API key. HTTP tests use a fake OpenAI transport, while focused
tests cover vector and hybrid behaviour.

## Commands

```text
opslens init [directory]       Create config, database, and schema
opslens doctor                 Check SQLite, OpenAI credentials, and model access
opslens ingest [path]          Incrementally ingest supported files
opslens search <query>         Run lexical, vector, or hybrid retrieval
opslens ask <question>         Generate a cited answer through the OpenAI API
opslens stats                  Display index size and embedding coverage
opslens catalog build          Reconcile the checked-in service manifest
opslens catalog import-prometheus  Import a checked-in Prometheus rule file
opslens catalog list           List cataloged services, signals, and queries
opslens telemetry query-prometheus  Capture a bounded cataloged PromQL query
opslens telemetry replay       Capture a bounded JSONL observation
opslens telemetry show         Show one stored observation
```

Useful options:

```bash
opslens ingest --no-embeddings
opslens search --mode lexical --json "exact error text"
opslens search --mode vector --limit 10 "semantic description"
opslens search --mode hybrid --full "checkout payment failure"
opslens search --mode lexical --evidence-kind signal --service shop/payment "failures"
opslens search --mode lexical --evidence-kind query --service shop/payment "failure rate"
opslens search --mode lexical --evidence-kind observation --incident incident-123 "errors"
```

## What gets indexed

OpsLens currently accepts common documentation, configuration, infrastructure,
and source-code extensions. It skips large or binary files and excludes common
generated/dependency directories such as `.git`, `node_modules`, `vendor`,
`dist`, `build`, and `target`.

Indexing is content-hash based. Unchanged files do not get re-chunked or
re-embedded. The original source remains authoritative; search results retain the
file and line range needed for citations.

## OpenAI data boundary

The index and source-of-truth files remain local. When embeddings are enabled,
selected chunks are sent to the configured OpenAI embeddings endpoint. The
`ask` command sends the retrieved evidence and question to the OpenAI Responses
API with response storage disabled. Use `--no-embeddings` and lexical search if
the project must remain entirely offline.

## Data policy

Do not ingest continuous raw logs into the durable evidence index. The intended
telemetry design is:

1. Query the existing observability backend for a bounded incident window.
2. Group duplicate errors and select representative traces.
3. Persist a compact telemetry snapshot and source links in SQLite.
4. Vector-index the summary, not every event.
5. Expire any temporary raw events with a short retention period.

## Development

```bash
make check
make test-integration
make test-e2e
make verify-demo
```

The integration suite runs the Cobra commands in-process against SQLite and a
deterministic fake OpenAI HTTP server. The end-to-end suite builds the real
binary and verifies `init`, `doctor`, incremental ingestion, hybrid search, and
cited answers through the same fake API. It also verifies catalog build/list,
Prometheus rule import, query search, bounded Prometheus HTTP capture, and JSONL
replay without making model requests. Neither suite makes billable OpenAI
requests or contacts a real observability backend.

See [docs/architecture.md](docs/architecture.md) for package boundaries and the
MongoDB phase-two plan.
