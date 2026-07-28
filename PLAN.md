# OpsLens Continuation Plan

Last updated: 2026-07-28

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
- Non-overridable denial of common environment, credential, private-key,
  database, binary, archive, and high-confidence secret-bearing files.
- Root `.opslensignore` selection with common gitignore-style patterns, plus
  human-readable and JSON `ingest --dry-run` decisions that make sensitive,
  ignored, unchanged, oversized, invalid, and unsupported files visible without
  writing the index or calling a model.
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
- Terminal `opslens inv` opens a Bubble Tea v2 investigation chat with a
  scrollable durable transcript, multiline input, visible read-only tool
  lifecycle, cancellation of the active reasoning run, follow-ups in the same
  window, and explicit exit. `--once`, `--json`, and piped input retain stable
  non-interactive behavior.
- Human-readable terminal commands share an inline Bubble Tea presenter and Lip
  Gloss theme with the chat. JSON, redirected output, deterministic evaluation,
  and shell completion bypass presentation and remain ANSI-free; application
  commands continue to emit backend-neutral plain bodies.
- A reusable conversation controller owns start/resume plus one bounded ReAct
  cycle, so the TUI, human one-shot output, and JSON automation share identical
  persistence, model, tool, and authorization boundaries.
- OpenAI Responses `AgentModel` adapter with strict function tools, multiple-call
  parsing, token usage, `store: false`, and opaque encrypted-reasoning
  continuation for stateless tool loops.
- Bounded investigation runner with six-turn/twelve-tool-call defaults, durable
  provider-neutral assistant/tool messages, token accounting, 64 KiB tool-result
  limits, a 512 KiB serialized-history ceiling, and audited execution state. The
  last turn disables tools and requires a grounded final synthesis.
- Canonical duplicate tool calls are rejected within one durable reasoning run,
  so retries cannot repeat a query under a new call ID or reordered JSON
  arguments. Each user follow-up gets a new run ID and may deliberately refresh
  retrieval or telemetry.
- Provider-neutral runner events expose turns, final synthesis, tool lifecycle,
  and completion. Human CLI output renders concise progress to stderr while JSON
  output remains machine-stable and quiet.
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
- Root and `inv` help lead with the time-critical investigation workflow.
  Model-backed intake preflights credentials before creating a session; later
  provider/model failures retain the redacted session and return doctor/resume
  commands.
- Empty local evidence searches return actionable guidance inside the tool
  result. Optional telemetry failures remain failed read-only tool audits, and
  exhausted tool-call, output-token, and history bounds explain how to continue
  safely. A provider that ignores the final no-tools instruction fails clearly
  instead of silently extending the loop.
- Incident answer generation enforces a 256 KiB rendered-context ceiling before
  the model call or provenance write.
- Built-binary E2E coverage verifies stdin log intake and redaction, cited
  findings, durable follow-up and audit display, session-only and incident
  outcomes, every remediation issue kind, combined outcomes, credential/model
  failures, and unavailable optional telemetry.
- The public README now centers on the three-command `init` → `ingest` → `inv`
  path. Focused investigation and data-boundary guides document follow-up,
  audits, outcomes, local-only modes, exact OpenAI request content, and v0.1
  support limits; catalog and telemetry details live in an optional advanced
  reference.
- Human `init` and successful `inv` output print safe, copyable next commands.
  JSON output remains stable and contains no presentation-only guidance.
- Build-time version, commit, and RFC3339 date metadata are injected through
  linker flags; `opslens --version` reports all three.
- Repository-owned release packaging validates semantic version, source commit,
  build date, explicit public module identity, README, license, and an empty
  output directory. It creates deterministic macOS/Linux tarballs and Windows
  zip files for amd64/arm64 plus sorted SHA-256 checksums.
- GitHub CI definitions cover formatting, vet, all tests, deterministic
  investigation evaluation, demo verification, native CGo-free build, and all
  six cross-compilation targets. A tag workflow repeats verification and
  publishes release assets only after module and license checks pass.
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
opslens ingest [path] [--dry-run] [--json]
opslens search <query>
opslens ask <question>
opslens inv [symptom...] [--interactive|--once|--json]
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

## Release target: v0.1.0

### Product promise

OpsLens v0.1 is a local investigation assistant for one project and one operator.
It turns selected project knowledge plus a pasted symptom, error, alert, or log
dump into a grounded investigation, preserves follow-up context, audits every
read-only tool call, and lets the operator explicitly choose whether the result
remains a session or becomes an incident or remediation issue.

The release topology is deliberately small:

```text
one CGo-free opslens binary
  + project-local .opslens/config.json and SQLite
  + OpenAI API for embeddings and investigation reasoning
  + selected local project files as authoritative knowledge
```

No hosted OpsLens service, Docker, MongoDB, Grafana, or telemetry backend is
required for the v0.1 product promise.

### Primary v0.1 command surface

The onboarding and compatibility promise should focus on:

```text
opslens init [directory]
opslens doctor
opslens ingest [selected-path]
opslens search <query>
opslens stats
opslens inv [symptom...]
opslens inv -s <session-id|latest> [follow-up...]
opslens inv list
opslens inv show <session-id|latest>
opslens inv resolve <session-id|latest> --as <outcome>
opslens incident list|show|close
opslens issue list|show|update|close
```

`ask`, catalog, telemetry, and deterministic evaluation may remain in the
binary, but they are advanced or preview capabilities rather than prerequisites
for adopting v0.1. Their presence must not make the first-run documentation more
complex.

The public quickstart should require only an API key and three commands:

```bash
export OPENAI_API_KEY="your-api-key"
opslens init .
opslens ingest <safe-docs-or-runbooks-path>
opslens inv "paste the symptom or exact error here"
```

Follow-up, audit, and disposition should then be discoverable without restarting:

```bash
opslens inv -s latest "What remains unproven?"
opslens inv show latest
opslens inv resolve latest --as incident
```

### Required work before tagging v0.1.0

Complete these release milestones in order.

#### 1. Safe and predictable ingestion

- [x] Deny `.env`, private keys, credential files, databases, binaries, archives,
  and `.opslens/` by default even when the user selects a broad directory.
- [x] Add `.opslensignore` with gitignore-style patterns.
- [x] Add `opslens ingest --dry-run` so users can review included, excluded,
  unchanged, oversized, and sensitive-file decisions.
- [x] Document selected-path ingestion first; do not recommend `opslens ingest .`
  until the safe-selection tests pass.
- [x] Preserve content-hash incremental behavior and verify that a second ingest
  performs no model work.

#### 2. Investigation release hardening

- [x] Treat `opslens inv` as the primary product path in help and documentation.
- [x] Verify fresh intake, stdin/log dumps, redaction, bounded tool use, cited
  findings, durable follow-up, `latest`, audit display, and every supported
  resolution outcome in built-binary E2E tests.
- [x] Keep all agent tools read-only. Incident and issue creation remains an explicit
  `inv resolve` authorization boundary.
- [x] Make missing API keys, inaccessible models, empty indexes, unavailable optional
  telemetry, and exhausted turn/token/history limits produce actionable errors.
- [x] Add an explicit prompt/context budget for incident evidence assembly rather
  than relying only on the serialized-history ceiling.
- [x] Force the final turn to synthesize the strongest grounded answer without
  more tools, including what remains unproven.
- [x] Reject canonical duplicate tool calls within each reasoning run while
  preserving failed attempts in the durable audit and allowing later user turns
  to refresh evidence.
- [x] Show provider-neutral turn/tool progress in human mode without contaminating
  JSON output.
- [x] Make terminal `inv` an iterative chat that stays open for follow-ups and
  cancellation; preserve one-shot, JSON, and piped automation paths.

#### 3. Onboarding, privacy, and support boundaries

- [x] Rewrite the README opening around the three-command investigation quickstart.
- [x] Add a focused investigation guide covering intake, follow-ups, audit, and
  outcomes; move catalog and telemetry setup into optional advanced guides.
- [x] Document exactly what remains local in SQLite and what content is sent to
  OpenAI for embeddings or reasoning.
- [x] State the v0.1 limits clearly: one project/operator, SQLite only, OpenAI only,
  exact local vector scan, no automatic remediation, and no production telemetry
  mirroring.
- [x] Have `init` and successful `inv` output concise next commands for ingestion,
  follow-up, audit, and resolution.

#### 4. Public release packaging

- [x] Release under the MIT License.
- [x] Set the public repository/module path to `github.com/niuguy/opslens`.
  The private GitHub repository is configured as `origin` and `main` is pushed;
  repository visibility remains an explicit decision before a public release.
- [x] Inject version, commit, and build date into the binary and require
  `opslens --version` to report `v0.1.0` for release artifacts.
- [x] Add CI for formatting, vet, unit/integration/E2E tests, deterministic
  investigation evaluation, demo verification, and CGo-free builds.
- [x] Produce macOS, Linux, and Windows artifacts for amd64 and arm64 where Go
  supports the target, plus checksums and concise installation instructions.
  The deterministic packager and installation docs cover all six targets.
- [x] Run one manual real-OpenAI acceptance investigation before tagging; keep
  deterministic fake-provider tests as the CI gate. Real OpenAI investigation
  and follow-up passed on 2026-07-26; OpenAI plus Grafana-proxied Loki passed on
  2026-07-27 as recorded in the verification baseline.

### v0.1.0 acceptance criteria

```text
a downloaded binary runs without Go, CGo, Docker, or a system SQLite install
init creates only the documented project-local OpsLens state
sensitive files are excluded and visible in ingest --dry-run
selected runbooks/docs ingest successfully and a second ingest does no model work
inv accepts a pasted error or stdin and returns evidence-grounded findings
a follow-up resumes the same durable provider-neutral session
inv show exposes messages, tool calls, bounds, results, and outcome links
the agent cannot create records; inv resolve explicitly records selected outcomes
the complete fake-provider release suite passes from a clean checkout
one real-OpenAI investigation acceptance run passes and is reported separately
release archives report v0.1.0 and have published checksums
```

### Explicitly deferred beyond v0.1

- Prometheus, Loki, Tempo, Jaeger, Grafana, and multi-provider incident capture
  as a supported onboarding path. Existing adapters remain preview features.
- MongoDB and shared/multi-user deployments.
- Anthropic and other model-provider adapters.
- Controlled fault scenarios and the OpenTelemetry Astronomy Shop lab.
- Retrieval benchmark-driven vector-index replacement.
- Full Recall@k/MRR/live-model evaluation, external issue export, release
  signing, SBOMs, Homebrew, and other package-manager automation.
- Language-aware source chunking, session archival, and long-session
  summarization.

### Release verdict

The core investigation workflow, safe ingestion, onboarding, license, module
identity, and packaging automation are implemented and well tested. The
repository is currently private and has no release tag or published artifacts;
visibility and the final release-candidate verification remain explicit gates
before a public v0.1.0 release. No hosted deployment is required.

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
After the agent-loop hardening changes, a clean temporary project and freshly
built binary exercised the real OpenAI Responses API again on 2026-07-28 with
`gpt-5.6-terra`. The investigation completed in two turns, executed one
successful `search_runbooks` call, persisted four provider-neutral messages, and
returned a cited answer that separated operator checks from unproven causes.
After the interactive TUI changes, another clean project exercised the real
terminal chat on 2026-07-28. The initial investigation completed five model
turns with four successful local retrieval calls, a DNS follow-up completed in
the same session with two fresh retrieval calls, `/exit` returned cleanly, and
the durable audit showed distinct run IDs for the two user turns.
Embeddings and live telemetry were deliberately excluded from this acceptance
run. The combined Grafana/Loki live test was also attempted but stopped during
preflight because Loki was not listening on `localhost:3100`; it did not contact
OpenAI during that failed attempt.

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
internal/tui/investigation/          Bubble Tea investigation conversation UI
internal/tui/output/                 inline Bubble Tea command presentation
internal/tui/theme/                  shared terminal visual system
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
scripts/release/                      deterministic cross-platform packager
.github/workflows/ci.yml              release verification and cross-build CI
.github/workflows/release.yml         guarded tag publication workflow
docs/architecture.md                 architecture and MongoDB boundary
docs/investigation.md                supported v0.1 investigation workflow
docs/data-boundary.md                exact local and OpenAI request boundaries
docs/reference.md                    optional catalog/telemetry/command reference
docs/releasing.md                    guarded v0.1 release procedure
```

## Known MVP gaps

- Deleted or renamed source files are not pruned from the index.
- `.gitignore` is not parsed and Git tracked/untracked state is not considered.
  `.opslensignore` supports the common patterns documented in the README, but is
  not intended to reproduce every Git ignore edge case.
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
- Tool calls are executed sequentially even when a provider returns independent
  calls in one turn; parallel execution awaits explicit dependency and ordering
  semantics.
- Runner progress events are transient callbacks. Durable messages and tool
  executions remain the source of truth; no server-side event stream exists yet.
- The TUI renders lifecycle events and complete assistant answers but does not
  stream provider token deltas yet. Disposition remains the explicit
  `inv resolve` command after leaving the chat.
- An agent live-query result remains session evidence until a user explicitly
  promotes it into an observation or selected incident/issue outcome.
- The Anthropic agent adapter is intentionally deferred; OpenAI remains the only
  implemented model provider while the runner and durable trajectory stay
  provider-neutral.
- Release automation exists, but no public artifacts have been published; signing
  remains intentionally deferred.
- The module path and private `origin` are `github.com/niuguy/opslens`, and
  `main` has been pushed. Repository visibility, tagging, and artifact
  publication remain explicit release actions.

## Post-v0.1: v0.2 retrieval hardening

Keep the next release narrow. Complete these in order:

### 1. Index reconciliation

- Add an ingestion run ID or a `seen` set.
- Add `opslens ingest --prune`.
- Delete indexed documents inside the selected source scope that no longer exist.
- Treat renames as delete plus insert unless content-hash identity is intentionally
  introduced.
- Add integration tests proving FTS and vectors disappear after pruning.

### 2. Git-aware selection

- Optionally use `git ls-files` when inside a Git repository so tracked,
  ignored, and untracked policy can be explicit.
- Decide whether `.gitignore` should augment `.opslensignore`; keep the
  non-overridable safety deny rules independent of both.
- Extend selection diagnostics only when real repositories expose unsupported
  ignore edge cases.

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

## Post-v0.1 packaging roadmap

- Add artifact signing and SBOMs after the first checksummed release workflow is
  stable.
- Add package-manager distribution such as Homebrew only after the archive names
  and upgrade path have been exercised.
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
5. Choose the next milestone explicitly: finish v0.1 release-candidate
   verification or begin v0.2 index reconciliation. Do not change repository
   visibility, tag, or publish without deliberate authorization.
6. Re-run the demo smoke test as soon as the first change is executable.
7. Keep the final answer explicit about what was verified with the real OpenAI
   API versus fakes.

Suggested continuation prompt:

> Continue OpsLens from PLAN.md. Start v0.2 index reconciliation with
> `opslens ingest --prune`, deletion/rename integration coverage, and an early
> demo smoke test. Preserve the provider-neutral investigation loop and
> SQLite/MongoDB boundary. Do not change repository visibility, tag, or publish
> without explicit authorization.
