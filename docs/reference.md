# Advanced OpsLens reference

Start with the [three-command quickstart](../README.md) and
[investigation workflow](investigation.md). This reference covers optional
catalog, telemetry, incident, evaluation, and lower-level command behavior.

OpsLens is a local-first CLI that turns project documentation and selected source
files into searchable operational evidence. The MVP ships as one Go binary and
stores its index in a project-local SQLite database.

The primary workflow is `opslens inv`: give it a symptom, exact error, alert, or
log dump, then investigate and follow up in the same auditable terminal chat.

The first release uses:

- SQLite for documents, chunks, incidents, and telemetry summaries.
- SQLite FTS5 for lexical search.
- Exact cosine vector search in Go for small and medium local indexes.
- Reciprocal-rank fusion for hybrid search.
- Provider-neutral embedding, answer, and future agent model roles. The current
  adapter uses OpenAI embeddings and Responses APIs.

The storage and retrieval interfaces are intentionally separated so a MongoDB
backend can be added in phase two without changing the CLI or ingestion model.

## Status

This is an MVP. It supports a complete local document RAG path, investigation
and incident lifecycles, and preview bounded Prometheus, Loki, Tempo, and Jaeger
queries. Its checked-in service, telemetry-signal, and saved-query catalog
provides static context joined to incident-time observations. Fault-injection
scenarios remain deferred.

## Build

Go 1.25 or later is required.

```bash
make build
./dist/opslens --help
```

The current implementation uses the CGo-free `modernc.org/sqlite` driver, so the
resulting executable does not require a system SQLite installation.

## Terminal presentation

Human-readable commands use a shared Bubble Tea presentation layer and the same
Lip Gloss theme as the investigation chat. Regular commands render an inline
panel that remains in terminal scrollback; `inv` uses the full-window chat only
while the conversation is open. Command failures use the same inline visual
language when stderr is a terminal.

Presentation is selected only at the process boundary. Redirected or piped
stdout, `--json`, shell completion, and deterministic evaluation bypass it and
preserve plain, ANSI-free output. Consequently existing scripts do not need a
color-stripping or terminal-emulation step.

## Quick start

Initialize OpsLens inside an existing project:

```bash
cd /path/to/project
/path/to/opslens init
```

For a lexical-only first run:

```bash
opslens ingest runbooks --dry-run
opslens ingest runbooks --no-embeddings
opslens search --mode lexical "payment connection refused"
opslens stats
```

For hybrid retrieval and answers, provide an OpenAI API key:

```bash
export OPENAI_API_KEY="your-api-key"
opslens doctor
opslens ingest runbooks --dry-run
opslens ingest runbooks
opslens inv "payment service unreachable"
```

Replace `runbooks` with the smallest documentation or source directory that
contains useful operational context. Review the dry-run decisions before the
first ingest. A broad project ingest is supported, but should follow an
`.opslensignore` review:

```bash
opslens ingest . --dry-run
opslens ingest .
```

Configuration is written to `.opslens/config.json`. The database defaults to
`.opslens/opslens.db`; add `.opslens/` to the project's `.gitignore`.
The configuration stores only the API-key environment-variable name. OpsLens
does not write the key to disk.

Model roles are independent from provider connection settings:

```json
{
  "version": 1,
  "models": {
    "embedding": {"provider": "openai", "model": "text-embedding-3-small"},
    "answer": {"provider": "openai", "model": "gpt-5.6-terra"},
    "agent": {"provider": "openai", "model": "gpt-5.6-terra"}
  },
  "providers": {
    "openai": {
      "url": "https://api.openai.com/v1",
      "apiKeyEnvironmentVariable": "OPENAI_API_KEY"
    },
    "anthropic": {
      "url": "https://api.anthropic.com",
      "apiKeyEnvironmentVariable": "ANTHROPIC_API_KEY"
    }
  }
}
```

Existing unversioned `openai` configuration is upgraded in memory when loaded.
OpenAI remains the implemented embedding, answer, and agent adapter. The
separate agent role and provider-neutral turn/tool contracts are the foundation
for other provider adapters. An Anthropic adapter is intentionally deferred.

The investigation command is session-first, not incident-first. After reviewing
its findings, the user will choose whether to keep only the session, attach or
create an incident, create a remediation issue of a selected kind, or record
both. The agent may draft these records but will not choose or create one
without confirmation.

Start from a short symptom, a pasted error, or piped logs:

```bash
opslens inv payment connection refused
kubectl logs deployment/checkout | opslens inv
```

Attach a new session to an existing open incident when one has already been
created:

```bash
opslens inv --incident <incident-id> "payment connection refused"
```

The durable session stores the incident association. Every agent turn includes
the incident's current title, summary, and status as operator-supplied context,
and incident/investigation detail exposes the relationship in both directions.
Missing or closed incidents are rejected. `--incident` cannot be combined with
`--session`.

With terminal input and output, `inv` opens a Bubble Tea chat and remains open
for follow-ups. Piped input, `--once`, and `--json` execute one bounded agent
turn and exit. `--interactive` can force the chat when terminal detection is not
available.

It accepts up to 256 KiB of UTF-8 input, normalizes line endings, redacts common
tokens, passwords, and private keys, and atomically stores an active session
plus its initial user message. A bounded OpenAI Responses loop can then call eight
read-only tools: indexed runbook search, catalog search, historical
incident/observation search, stored-observation inspection, cataloged Prometheus,
Loki, Tempo, and Jaeger queries. It stores provider-neutral assistant/tool
messages and an audited execution record for every tool call before returning
cited findings.

Live agent queries must select an exact checked-in query name or ID, service key,
and RFC3339 window of at most one hour. Prometheus uses a fixed 30-second step;
Loki uses a fixed 1,000-entry cap. The compact result is retained in the audited
tool trajectory but is not automatically stored as an `ObservationWindow` or
attached to an incident. Use the explicit telemetry commands when the result
should become durable incident evidence.

Reopen the same durable chat with:

```bash
opslens inv -s <session-id>
opslens inv -s latest
```

The follow-up is normalized and redacted, atomically appended at the next
message sequence, and sent with the complete provider-neutral history. Active
sessions retain their original provider/model audit identity. The runner rejects
serialized histories larger than 512 KiB rather than sending an unbounded model
request. Turn, tool-call, and output-token limits return recovery-oriented
guidance for a focused follow-up or new summarized session. Use `--record-only`
to retain a redacted initial intake or follow-up without calling a model.

Before recording a model-backed intake, `inv` checks that the configured agent
credential exists and points to `opslens doctor` when it does not. If the
provider or model fails after intake, the redacted session remains active and
the error includes a resume command. Empty evidence searches return next-step
guidance to the agent. Failure of an optional Prometheus, Loki, Tempo, or Jaeger
backend is retained as a failed read-only tool audit so the agent can continue
from local evidence.

Use `opslens inv list` to find recent sessions and `opslens inv show
<session-id>` to inspect the complete provider-neutral message/tool trajectory
and any linked outcomes. Wherever an active session ID is accepted, `latest`
selects the most recently updated active session in the configured workspace and
project.

After reviewing the findings, explicitly complete the session and choose what
becomes durable operational work:

```bash
opslens inv resolve <session-id> --as session
opslens inv resolve <session-id> --as incident
opslens inv resolve <session-id> --as bug
opslens inv resolve <session-id> --as incident --as follow-up
opslens inv resolve <session-id> --as incident --incident-id <existing-id>
```

The command invocation is the authorization boundary; the agent cannot call it.
Incident creation or attachment, remediation-issue creation, outcome links, and
session completion are committed in one transaction. A session linked at intake
reuses that incident automatically when resolved as an incident. An explicit
`--incident-id` attaches an unlinked session when the ID already exists, or
creates that exact ID otherwise. Titles default to the investigation title and
summaries/descriptions default to the latest assistant finding. Remediation
issues are typed as `bug`, `task`, `follow_up`, or `problem`, participate in
history search, and can be inspected with `opslens issue list` and
`opslens issue show`. Open issues can be edited or closed explicitly:

```bash
opslens issue update <issue-id> \
  --kind task \
  --description "Validate and deploy the corrected configuration."
opslens issue close <issue-id> \
  --description "Corrected configuration was deployed."
```

Changing an issue kind also updates its investigation outcome link atomically.
Closing records an immutable close time and refreshes searchable history; closed
issues reject further updates.

## Investigation trajectory evaluation

Run the checked-in deterministic investigation corpus without an API key or live
observability backend:

```bash
opslens eval investigation
opslens eval investigation path/to/fixture.json
```

The versioned fixture scripts provider-neutral agent turns and bounded tool
outputs through the production investigation runner. Stable JSON reports score
tool sequence and execution, Prometheus/Loki argument bounds, required answer
terms, citations grounded in successful tool results, forbidden unsupported
claims, user-controlled disposition, and turn/tool-call limits.

A failed check produces both the JSON report and a non-zero exit for CI. Pass
`--allow-failures` when inspecting a failing report interactively. This is a
golden-trajectory conformance suite; it does not call or measure a live model.

## Structured playbooks

Structured playbooks can provide the diagnostic procedure and selected query
definitions together. Validate them locally before ingestion:

```bash
opslens playbook validate playbooks
opslens playbook validate playbooks/payment-unreachable.opslens-playbook.yaml --json
opslens ingest playbooks
```

Validation requires neither `opslens init` nor an API key. Ingestion indexes the
source YAML and reconciles its embedded telemetry queries into the same scoped
catalog used by live investigation tools. The source format is documented in
[the OpsLens playbook specification](playbook-spec.md).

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
          "name": "payment_request_failures_total",
          "language": "promql",
          "provider": "prometheus",
          "purpose": "incident",
          "query": "sum(rate(payment_request_failures_total[5m]))"
        },
        {
          "name": "payment_connection_refused",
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
LogQL queries are declared explicitly in `opslens.catalog.json`.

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

Configure the Prometheus-compatible and Loki HTTP endpoints without storing
credentials:

```json
{
  "observability": {
    "prometheus": {
      "url": "http://localhost:9090",
      "bearerTokenEnvironmentVariable": "PROMETHEUS_BEARER_TOKEN"
    },
    "loki": {
      "url": "http://localhost:3100",
      "bearerTokenEnvironmentVariable": "LOKI_BEARER_TOKEN",
      "tenantIdEnvironmentVariable": "LOKI_TENANT_ID",
      "usernameEnvironmentVariable": "LOKI_USERNAME",
      "passwordEnvironmentVariable": "LOKI_PASSWORD"
    }
  }
}
```

## Incident investigations

Create an incident before attaching telemetry to it:

```bash
opslens incident create "Checkout cannot reach payment" \
  --id incident-123 \
  --start 2026-07-26T09:00:00Z \
  --summary "Payment requests are failing." \
  --severity high \
  --service shop/checkout \
  --service shop/payment

# Run one or more bounded telemetry captures with --incident incident-123.

opslens incident update incident-123 \
  --severity critical \
  --summary "Checkout cannot reach the payment endpoint."
opslens incident note incident-123 --kind observation \
  "Payment connection refusals confirmed."
opslens incident note incident-123 --kind mitigation < mitigation.txt
opslens incident show incident-123 --json
opslens ask --mode lexical \
  --incident incident-123 \
  "What evidence was captured for this incident?"

opslens incident close incident-123 \
  --end 2026-07-26T09:30:00Z \
  --summary "Payment connectivity recovered."
opslens incident list --status closed
```

Incident IDs are scoped to the configured workspace and project. A capture that
uses `--incident` must reference an existing open incident; closed incidents
reject new observations, updates, and notes. Severity is optional and one of
`critical`, `high`, `medium`, or `low`. Affected services are free-form
references; repeated `--service` flags replace the list without requiring a
catalog entry.

Incident notes accept argument text or stdin, are limited to 64 KiB of UTF-8,
and use one of `observation`, `decision`, `mitigation`, or `action`. They are
append-only and returned chronologically by `incident show`, together with the
lifecycle record, investigations, bounded observations, and recorded answers.

`ask --incident <id>` without an evidence-kind restriction assembles a complete
investigation context: the lifecycle record, every attached compact observation,
and question-relevant runbook and service-catalog evidence. After OpenAI returns,
OpsLens records the answer, model, retrieval mode, exact evidence references,
and observation IDs. This provenance is local in SQLite now and maps directly to
the future shared MongoDB backend. Creating, updating, annotating, and closing
an incident refreshes searchable incident evidence. Notes remain in that
projection after close, while the original observation projections remain
independently citable.

Incident answer assembly has a 256 KiB context ceiling covering instructions,
the question, incident lifecycle, compact observations, and selected static
evidence. OpsLens rejects an oversized request before calling the model or
recording answer provenance, with guidance to reduce `--limit` or narrow the
observation set.

## Bounded Prometheus telemetry

Execute one cataloged PromQL definition over an explicit inclusive time window:

```bash
export PROMETHEUS_BEARER_TOKEN="optional-token"
opslens telemetry query-prometheus \
  --query payment_request_failures_total \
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

## Bounded Loki telemetry

Execute a cataloged log-producing LogQL definition over an inclusive window:

```bash
export LOKI_BEARER_TOKEN="optional-token"
export LOKI_TENANT_ID="optional-tenant"
opslens telemetry query-loki \
  --query payment_connection_refused \
  --service shop/payment \
  --start 2026-07-26T09:00:00Z \
  --end 2026-07-26T09:10:00Z \
  --limit 1000 \
  --incident incident-123
```

The adapter calls `GET /loki/api/v1/query_range` with forward ordering. It
supports bearer authentication or username/password basic authentication, plus
the optional `X-Scope-OrgID` tenant header. All values come from the configured
environment-variable names.

Returned streams are grouped by a deterministic fingerprint of signal name,
severity, body, stream labels, and structured metadata. OpsLens retains at most
50 representative groups and their counts, not the full response. The capture
is limited to 24 hours, 5,000 returned entries, 200 streams, an 8 KiB LogQL
expression, and an 8 MiB response. Reaching the entry limit is recorded in the
summary because additional matches may exist.

The `signal` or `event_name` stream/metadata label links a result to a static log
signal; otherwise the query-definition name is used. Naming a query after its
associated signal therefore provides a portable fallback. Metric-producing
LogQL queries return a matrix and are rejected for now rather than being
interpreted as log lines.

## Bounded trace search

Tempo and Jaeger searches use checked-in catalog definitions and retain compact
trace references rather than copying spans into OpsLens:

```bash
export TEMPO_BEARER_TOKEN="optional-token"
export TEMPO_TENANT_ID="optional-tenant"
opslens telemetry query-tempo \
  --query failed_payment_traces \
  --service shop/payment \
  --start 2026-07-26T09:00:00Z \
  --end 2026-07-26T09:10:00Z \
  --limit 50

export JAEGER_BEARER_TOKEN="optional-token"
opslens telemetry query-jaeger \
  --query failed_payment_summaries \
  --service shop/payment \
  --start 2026-07-26T09:00:00Z \
  --end 2026-07-26T09:10:00Z \
  --limit 50
```

A Tempo query definition contains exact TraceQL. A Jaeger query definition uses
a strict JSON object such as
`{"serviceName":"payment","operationName":"POST /charge","attributes":{"error":"true"}}`.
The adapters call Tempo `GET /api/search` and Jaeger
`POST /api/v3/trace-summaries`, enforce a 24-hour window, return at most 100
references, and bound query and response sizes. Persisted observations contain
only trace/span IDs, root operation names, compact summaries, source queries,
and provider links. Full traces remain in Tempo or Jaeger.

The investigation agent exposes the same providers as `query_tempo` and
`query_jaeger` read-only tools with a stricter one-hour window and 50-reference
limit. Tool results are audited in the session but are not promoted to reusable
incident evidence unless the user explicitly runs a telemetry capture command.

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
definitions, and query definitions. Incident lifecycle and telemetry capture
commands do the same for incident fields, append-only notes, and compact
observations, never for complete provider responses or raw JSONL events.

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
  --incident incident-123 \
  "What failure evidence was captured?"

opslens search --mode lexical \
  --evidence-kind incident \
  --incident incident-123 \
  "connectivity recovered"
```

Projected evidence is always filtered by the configured workspace and project.
Optional `--service`, `--incident`, and `--evidence-kind` filters are applied
inside storage queries. Catalog results cite the manifest; observation results
cite the stored observation and retain the provider query and source URL in
their content. An unrestricted `ask --incident` uses the investigation assembler
described above; explicitly passing `--evidence-kind` retains narrow filtered
retrieval.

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

For an optional real monitoring-path check, the Compose demo builds a synthetic
incident generator, starts pinned Loki, Prometheus, and Grafana services, and
verifies OpsLens can capture their current logs and metrics:

```bash
make demo-up
make demo-status
```

Run `make verify-demo-stack` as an alternative automated check. It is
self-cleaning and removes the demo services and volumes it creates. It does not
call OpenAI; after `make demo-up`, run the real interactive agent separately
with the command printed by the setup script.

## Commands

Bare `opslens` opens the interactive investigation chat on a terminal. Within
the chat, `/help` lists concise session and local-operations commands. Existing
subcommands below remain stable for scripts, JSON output, and advanced usage.

```text
opslens init [directory]       Create config, database, and schema
opslens doctor                 Check SQLite, OpenAI credentials, and model access
opslens playbook validate      Validate structured playbook YAML locally
opslens ingest [path]          Incrementally ingest supported files
opslens search <query>         Run lexical, vector, or hybrid retrieval
opslens ask <question>         Generate a cited answer through the OpenAI API
opslens inv [symptom...]       Open an investigation, optionally with --incident
opslens inv list               List active or completed investigation sessions
opslens inv show               Show messages, tools, and linked outcomes
opslens inv resolve            Complete a session with explicit selected outcomes
opslens stats                  Display index size and embedding coverage
opslens catalog build          Reconcile the checked-in service manifest
opslens catalog import-prometheus  Import a checked-in Prometheus rule file
opslens catalog list           List cataloged services, signals, and queries
opslens incident create        Create an open incident
opslens incident list          List incidents, optionally filtered by status
opslens incident show          Show an incident, notes, investigations, and observations
opslens incident update        Update an open incident's mutable fields
opslens incident note          Append a typed immutable incident note
opslens incident close         Close an incident and update its summary
opslens issue list             List remediation issues recorded from investigations
opslens issue show             Show an issue and its source investigations
opslens issue update           Update an open remediation issue
opslens issue close            Close an open remediation issue
opslens eval investigation     Replay and score golden agent trajectories
opslens telemetry query-prometheus  Capture a bounded cataloged PromQL query
opslens telemetry query-loki    Capture a bounded cataloged LogQL log query
opslens telemetry query-tempo   Capture a bounded cataloged TraceQL trace query
opslens telemetry query-jaeger  Capture a bounded cataloged Jaeger trace query
opslens telemetry replay       Capture a bounded JSONL observation
opslens telemetry show         Show one stored observation
```

Useful options:

```bash
opslens ingest runbooks --dry-run
opslens ingest runbooks --dry-run --json
opslens ingest --no-embeddings
opslens search --mode lexical --json "exact error text"
opslens search --mode vector --limit 10 "semantic description"
opslens search --mode hybrid --full "checkout payment failure"
opslens search --mode lexical --evidence-kind signal --service shop/payment "failures"
opslens search --mode lexical --evidence-kind query --service shop/payment "failure rate"
opslens search --mode lexical --evidence-kind observation --incident incident-123 "errors"
opslens search --mode lexical --evidence-kind incident --incident incident-123 "recovered"
opslens inv --record-only < error.log
opslens inv --once "payment connection refused"
opslens inv -s latest
opslens inv show latest
opslens inv resolve latest --as incident,bug
opslens issue update <issue-id> --kind task
opslens issue close <issue-id>
```

## What gets indexed

OpsLens currently accepts common documentation, configuration, infrastructure,
and source-code extensions. Before reading file contents, it denies common
sensitive paths and file types including `.env*`, credential files, private
keys, databases, binaries, and archives. It also excludes `.git`, `.opslens`,
and configured generated/dependency directories such as `node_modules`,
`vendor`, `dist`, `build`, and `target`. These safety exclusions cannot be
overridden by an ignore negation.

Add a root `.opslensignore` for project-specific exclusions. It supports common
gitignore-style comments, negation, root-anchored and directory patterns,
`*`, `**`, `?`, and character classes:

```gitignore
# Generated operational artifacts
generated/
tmp/**
*.local.md
!runbooks/known-safe.local.md
```

`opslens ingest [path] --dry-run` reports every include, unchanged, ignored,
oversized, unsupported, sensitive, and other excluded decision without changing
the index or calling a model. Add `--json` for automation. The built-in
high-confidence token checks are a safety backstop, not a replacement for a
dedicated secret scanner or a careful dry-run review.

Indexing is content-hash based. Unchanged files do not get re-chunked or
re-embedded. The original source remains authoritative; search results retain the
file and line range needed for citations.

## Model-provider data boundary

The index and source-of-truth files remain local. When embeddings are enabled,
selected chunks are sent to the configured embedding provider. The `ask` command
sends the retrieved evidence and question to the configured answer provider.
The currently implemented OpenAI adapter disables response storage. Use
`--no-embeddings` and lexical search if the project must remain entirely offline.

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
make eval-investigation
make verify-demo
```

The integration suite runs the Cobra commands in-process against SQLite and a
deterministic fake OpenAI HTTP server. The end-to-end suite builds the real
binary and verifies `init`, `doctor`, incremental ingestion, hybrid search, and
cited answers through the same fake API. It also verifies catalog build/list,
Prometheus rule import, query search, bounded Prometheus/Loki/Tempo/Jaeger HTTP
capture, JSONL replay, live-query agent trajectories, and deterministic
trajectory evaluation. Neither suite makes billable OpenAI requests or contacts
a real observability backend.

An additional opt-in test exercises the built investigation command against a
real OpenAI model and a local Grafana-proxied Loki datasource:

```bash
export OPENAI_API_KEY="your-api-key"
make test-e2e-live
```

By default it expects Loki at `http://localhost:3100`, Grafana at
`http://localhost:3000`, and a provisioned Loki datasource with UID
`local-loki`. Override these with `OPSLENS_LIVE_LOKI_URL`,
`OPSLENS_LIVE_GRAFANA_URL`, `OPSLENS_LIVE_GRAFANA_LOKI_UID`, and optionally
`OPSLENS_LIVE_OPENAI_MODEL`.

The test writes uniquely labeled fixture logs to Loki, reads them through
Grafana’s datasource proxy, verifies a catalog-first `query_loki` investigation,
resumes the durable session, tests an empty-result investigation, and confirms
that agent tool results are not automatically promoted into stored observation
evidence. The uniquely labeled fixture logs remain subject to the local Loki
retention policy.

See [architecture.md](architecture.md) for package boundaries and the
MongoDB phase-two plan.
