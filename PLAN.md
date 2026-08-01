# OpsLens Continuation Plan

Last updated: 2026-07-31

This file is the handoff context for continuing OpsLens in a new Codex task or a
fresh development session. Start by reading `README.md`, this file, and
`docs/architecture.md`.

## Product objective

OpsLens is a language-independent, local-first incident and issue investigation
workbench. It starts with whatever an operator has—an alert, symptom, exact
error, log dump, or existing incident—uses read-only tools to investigate, and
turns the result into a durable incident, linked remediation issue, or retained
investigation session.

The v0.1 product is intentionally for one operator and one project. It is not a
team incident-coordination platform: paging, escalation, chat channels, roles,
and stakeholder communication are outside the initial promise. Selected project
knowledge, prior investigations, and an optional service/query context layer can
improve findings, but no catalog or telemetry setup may be required before the
first useful investigation.

The distribution goal is a single Go CLI binary. SQLite is the default embedded
store; a future MongoDB backend supports shared incident, investigation, issue,
and optional operational-context data when real multi-user demand exists.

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
- Strict, versioned `opslens.playbook/v1alpha1` investigation-playbook YAML with
  standalone local validation, JSON Schema, semantic safety rules, and a
  documented conversion path from existing runbooks.
- Structured-playbook ingestion as cited document evidence plus source-scoped
  projection of embedded PromQL, LogQL, TraceQL, and Jaeger queries into the
  existing optional catalog. The agent treats playbooks as guidance rather than
  proof and is explicitly forbidden from executing their mitigations.
- Demo, unit, CLI integration, built-binary E2E, and smoke-test coverage for the
  structured payment-unreachable playbook.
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
- `opslens inv --incident <incident-id>` starts a session linked to an existing
  open incident. The association is stored independently of completion
  outcomes, every agent turn receives the current incident record as explicitly
  labeled operator context, and missing/closed incidents are rejected.
- Investigation, incident, and remediation-issue detail expose their associated
  sessions. The zero-catalog built-binary E2E verifies the active link, reverse
  incident lookup, and reuse of the incident at disposition.
- Incidents have an optional fixed severity, free-form affected-service
  references, mutable title/summary fields, and an `incident update` command.
  Closed incidents reject further header changes.
- `incident note` appends immutable timestamped observations, decisions,
  mitigations, or actions from argument text or bounded UTF-8 stdin. Notes are
  returned chronologically by `incident show`; adding a note atomically refreshes
  the incident update time.
- Incident creation, update, notes, and close rebuild one incident-owned lexical
  projection containing current fields and chronological notes. Integration and
  zero-catalog built-binary E2E coverage verify later history retrieval and note
  retention after close.
- Explicit `opslens inv resolve <session-id> --as ...` disposition with
  session-only, incident, or typed `bug`/`task`/`follow_up`/`problem` remediation
  outcomes. Repeated `--as` records an incident plus one issue. A linked
  incident is reused, and `--incident-id` can attach an unlinked session to an
  existing open incident instead of creating a duplicate.
- Interactive conclusions present deterministic numbered outcome choices.
  Selecting an issue or combined outcome opens a second numbered issue-kind
  menu; non-numeric text remains an investigation follow-up. The selection uses
  the same resolution service and transaction as `inv resolve`.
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
- The current public README centers on the three-command `init` → `ingest` →
  `inv` path. This accurately documents the implemented flow, but the revised
  v0.1 onboarding milestone must remove ingestion as a prerequisite. Focused
  investigation and data-boundary guides already document follow-up, audits,
  outcomes, local-only modes, exact OpenAI request content, and v0.1 support
  limits; catalog and telemetry details live in an optional advanced reference.
- Human `init` and successful `inv` output print safe, copyable next commands.
  JSON output remains stable and contains no presentation-only guidance.
- Build-time version, commit, and RFC3339 date metadata are injected through
  linker flags; `opslens --version` reports all three.
- Repository-owned release packaging validates semantic version, source commit,
  build date, explicit public module identity, README, license, and an empty
  output directory. It creates deterministic macOS/Linux tarballs and Windows
  zip files for amd64/arm64 plus sorted SHA-256 checksums.
- Deterministic Homebrew formula generation from the same release archives and
  SHA-256 values, targeting the public `niuguy/homebrew-tap` while OpsLens is too
  new for `homebrew/core`.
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
- Optional, pinned Docker Compose live-demo stack with Grafana, Loki,
  Prometheus, a provisioned checkout-failure dashboard, and a static Go
  synthetic incident generator that emits current Loki logs and a matching
  Prometheus counter. `make demo-up` prepares the demo catalog/playbook and
  prints a current-window `opslens inv` command; deterministic unit and
  real-stack verification do not call OpenAI.
- Bare `opslens` launches the investigation chat on a TTY; piped evidence uses
  the same one-shot intake path, while empty redirected input retains help.
  Typed chat commands provide `/new`, `/resume`, `/sessions`, `/show`,
  `/record`, local `/doctor`, `/stats`, optional `/catalog` and `/playbooks`,
  incident/issue inspection, preview-plus-numbered-confirmation `/ingest`, and
  confirmed incident-note and incident/issue-close operations. Ordinary text
  remains an iterative bounded ReAct turn, `//` escapes literal slash-prefixed
  evidence, and chat commands never invoke a shell or recursively dispatch
  Cobra.

Current commands:

```text
opslens init [directory]
opslens doctor
opslens playbook validate [path] [--json]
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

## Released: v0.1.0

### Product promise

OpsLens v0.1 is a local-first investigation and follow-up management workbench
for one project and one operator. It turns an alert, symptom, exact error, log
dump, or existing incident into an auditable investigation; preserves follow-up
context; and lets the operator explicitly retain the session, create or update
an incident, and create linked work that needs to be fixed.

The release should not claim to replace a shared incident-management or issue
tracker. Its wedge is the time-critical path from raw evidence to a grounded,
managed local record:

```text
available evidence
  → iterative read-only investigation
  → operator conclusion
  → retain session, create/attach incident, create linked issue, or both
  → update notes/status and close the local records
```

The release topology is deliberately small:

```text
one CGo-free opslens binary
  + project-local .opslens/config.json and SQLite
  + OpenAI API for investigation reasoning
  + optional selected project knowledge and saved query context
```

No ingestion, service catalog, hosted OpsLens service, Docker, MongoDB, Grafana,
or telemetry backend is required to begin or manage a v0.1 investigation.
Without project knowledge, the agent must distinguish general reasoning from
local evidence and say what remains unproven.

### v0.1 scope rule

Every release-critical capability must directly improve this daily loop:

```text
capture → investigate → decide → track → close
```

Capabilities that mainly improve retrieval experiments, telemetry coverage, or
future shared deployments may remain implemented and tested, but are not part of
the onboarding promise.

### Primary v0.1 command surface

The target onboarding and compatibility promise should focus on:

```text
opslens init [directory]
opslens doctor
opslens inv [symptom...]
opslens inv --incident <incident-id> [evidence...]
opslens inv -s <session-id|latest> [follow-up...]
opslens inv list
opslens inv show <session-id|latest>
opslens inv resolve <session-id|latest> --as <outcome>
opslens incident create|list|show|update|note|close
opslens issue create|list|show|update|close
```

The new or changed commands in that target surface are:

- `inv --incident <id>` starts or resumes investigation work already associated
  with an existing open incident.
- `incident update` changes mutable incident fields while preserving creation
  time and audit ordering.
- `incident note` appends timestamped operational facts or actions without
  rewriting prior history.
- `issue create` records work directly, even when no agent session is needed.
- Incident, investigation, and issue views expose their links in both human and
  JSON output.

`ingest`, `search`, `stats`, `ask`, catalog, telemetry, and deterministic
evaluation may remain in the binary as utilities or preview capabilities. They
must not make first-run help or onboarding look like required setup.

The public quickstart should require only an API key and two commands:

```bash
export OPENAI_API_KEY="your-api-key"
opslens init .
opslens inv "paste the symptom or exact error here"
```

Optional project evidence can be added before or after the first investigation:

```bash
opslens playbook validate playbooks
opslens ingest runbooks --dry-run
opslens ingest runbooks
```

Follow-up, audit, disposition, and record management should then be discoverable:

```bash
opslens inv -s latest
opslens inv show latest
opslens inv resolve latest --as incident
opslens incident note <incident-id> "Rollback started"
opslens issue create "Fix stale payment endpoint" --kind bug --incident <incident-id>
```

### Catalog and telemetry policy for daily use

The current typed service, signal, query, and observation model remains useful,
but manual `opslens.catalog.json` construction is not a v0.1 prerequisite.

- An absent catalog must never block local investigation, history search,
  incident management, issue management, or release acceptance.
- If catalog data exists, the agent may use service aliases, source-backed
  context, and governed read-only telemetry queries.
- Prefer importing existing authoritative sources—Prometheus rules, checked-in
  dashboards/queries, OpenTelemetry configuration, and later Backstage or other
  service catalogs—over asking users to duplicate them.
- Treat saved PromQL, LogQL, TraceQL, and Jaeger definitions as optional
  investigation recipes. Keep explicit bounds and read-only execution policy.
- Signal inventory is preview enrichment, not a form the operator must maintain
  during daily incident work.
- Catalog freshness problems should produce diagnostics, never stop an
  investigation that can continue from supplied evidence, runbooks, or history.
- Preserve the backend-neutral records and reconciliation code for later shared
  MongoDB use; demote the setup, not the architectural boundary.

### Structured playbook policy

The OpsLens playbook format is optional enrichment for v0.1, not another
onboarding prerequisite. Its product value is portability: a team can keep
ordinary Markdown runbooks, adopt the structured format for one high-value
failure mode, and convert the rest incrementally.

- Keep the canonical format checked into Git with
  `apiVersion: opslens.playbook/v1alpha1` and
  `kind: InvestigationPlaybook`.
- Require explicit triggers, investigation steps, ownership, version, and review
  date. Keep evidence requests, telemetry queries, escalation, and completion
  criteria optional where the procedure does not need them.
- Require every mitigation to state risk, validation, rollback, and
  `requiresApproval: true`; the investigation agent remains read-only.
- Treat steps and hypotheses as guidance. Only current or historical evidence
  can support an incident finding.
- Reuse the existing `QueryDefinition` projection and catalog-first live-query
  controls instead of creating a second telemetry execution path.
- Keep the YAML source authoritative. SQLite and future MongoDB records are
  rebuildable projections identified by project, source path, playbook ID,
  version, and content hash.
- Defer a remote registry, team review workflow, automatic free-form conversion,
  and adapters for other playbook standards until adoption shows which
  interoperability work matters.

### Required work before tagging v0.1.0

Complete these remaining release milestones in order.

#### 1. Existing-incident investigation and relationship model

- [x] Add an explicit durable link from an investigation session to an existing
  incident without completing the session.
- [x] Add `opslens inv --incident <incident-id>` with open-incident validation,
  history inclusion, human/JSON output, and built-binary E2E coverage.
- [x] Allow disposition to attach a completed investigation to an existing
  incident instead of always constructing a new incident.
- [x] Make `inv show`, `incident show`, and `issue show` expose their directly
  associated investigation/incident records. Explicit incident-to-issue links
  remain part of milestone 3.
- [x] Preserve the rule that agent tools are read-only and every record mutation
  is an explicit user command.

#### 2. Minimum useful incident lifecycle

- [x] Add `incident update` for mutable title, summary, severity, and affected
  service references; reject updates to closed incidents. Service references may
  be free-form or catalog-backed and must not require catalog membership.
- [x] Add append-only timestamped incident notes for observations, decisions,
  mitigations, and operator actions.
- [x] Add `incident note <id> [text...]` with stdin/JSON support and ensure notes
  appear in chronological `incident show` output.
- [x] Keep the v0.1 status model at `open` and `closed`; severity plus typed
  append-only notes carry the daily response state without a configurable
  workflow engine.
- [x] Include incident changes and notes in rebuildable history evidence so later
  investigations can retrieve what actually happened.

#### 3. Minimum useful issue lifecycle

- [ ] Add direct `issue create` with kind, title, description, and optional source
  incident/investigation links.
- [ ] Preserve existing issue update/close behavior and ensure link records remain
  stable when issue kind or description changes.
- [ ] Show source incident and investigation provenance in issue detail and expose
  linked issues from incident detail.
- [ ] Keep local issue status deliberately small for v0.1. Priority, assignment,
  due dates, reopening, external synchronization, and custom workflows require
  observed user demand.

#### 4. Zero-catalog onboarding and product language

- [ ] Make a clean `init` → `inv` flow useful and explicit when no documents,
  embeddings, catalog, incidents, or telemetry are present.
- [ ] Rewrite README/root help around investigation and local follow-up
  management; move ingestion to optional enrichment and catalog/telemetry to an
  advanced preview section.
- [ ] Ensure empty local evidence produces a grounded “insufficient local
  evidence” answer rather than presenting model knowledge as an observation.
- [ ] Consider renaming the public catalog concept to `context` or `recipes`
  after validating user language. Do not churn the storage/domain names before
  that validation.
- [ ] Add one built-binary onboarding E2E proving no catalog or ingestion command
  is needed before the first durable investigation.

#### 5. Completed safety, investigation, and packaging foundation

- [x] Deny `.env`, private keys, credential files, databases, binaries, archives,
  and `.opslens/` by default even when the user selects a broad directory.
- [x] Add `.opslensignore` with gitignore-style patterns.
- [x] Add `opslens ingest --dry-run` so users can review included, excluded,
  unchanged, oversized, and sensitive-file decisions.
- [x] Document selected-path ingestion first; do not recommend `opslens ingest .`
  until the safe-selection tests pass.
- [x] Preserve content-hash incremental behavior and verify that a second ingest
  performs no model work.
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
- [x] Rewrite the README opening around the investigation quickstart.
- [x] Add a focused investigation guide covering intake, follow-ups, audit, and
  outcomes; move catalog and telemetry setup into optional advanced guides.
- [x] Document exactly what remains local in SQLite and what content is sent to
  OpenAI for embeddings or reasoning.
- [x] State the v0.1 limits clearly: one project/operator, SQLite only, OpenAI only,
  exact local vector scan, no automatic remediation, and no production telemetry
  mirroring.
- [x] Have `init` and successful `inv` output concise next commands for ingestion,
  follow-up, audit, and resolution.
- [x] Release under the MIT License.
- [x] Set the public repository/module path to `github.com/niuguy/opslens`.
  The repository is public, configured as `origin`, and `main` is pushed.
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
init followed directly by inv works without ingestion or catalog setup
inv accepts a pasted error or stdin and returns evidence-grounded findings
a follow-up resumes the same durable provider-neutral session
an investigation can start from or attach to an existing open incident
inv show exposes messages, tool calls, bounds, results, and outcome links
an active incident can be updated and receive append-only timestamped notes
an issue can be created directly or from an investigation and linked to an incident
incident and issue detail expose their linked investigations and each other
optional runbook ingestion improves evidence but is not required for first use
catalog absence never blocks investigation or local record management
the agent cannot create records; explicit commands authorize every mutation
JSON and redirected output remain stable and ANSI-free
the complete fake-provider release suite passes from a clean checkout
one real-OpenAI investigation acceptance run passes and is reported separately
release archives report v0.1.0 and have published checksums
```

### Explicitly deferred beyond v0.1

- Prometheus, Loki, Tempo, Jaeger, Grafana, and multi-provider incident capture
  as a supported onboarding path. Existing adapters remain preview features.
- A mandatory OpsLens-owned service/signal catalog. Existing catalog and saved
  query support remains optional preview enrichment.
- A hosted playbook registry, automated playbook generation/conversion, and
  multi-user review/approval workflow. The checked-in v1alpha1 format and local
  validation can ship as optional enrichment.
- MongoDB and shared/multi-user deployments.
- Paging, escalation policies, responder roles, chat-channel automation,
  stakeholder updates, configurable incident workflows, and collaborative
  coordination.
- Anthropic and other model-provider adapters.
- Controlled fault scenarios and the OpenTelemetry Astronomy Shop lab.
- Retrieval benchmark-driven vector-index replacement.
- Priority, assignment, due dates, issue reopening, external issue export, and
  bidirectional Jira/GitHub synchronization.
- Full Recall@k/MRR/live-model evaluation, release signing, SBOMs,
  `homebrew/core` submission, and other package-manager automation.
- Language-aware source chunking, session archival, and long-session
  summarization.

### Release verdict

OpsLens `v0.1.0` was published on 2026-07-31 from commit
`4b35abad15dc616c27213081c3fc7b12e4367a5d`. GitHub Releases contains six
CGo-free platform archives, checksums, and the generated Homebrew formula. The
public `niuguy/homebrew-tap` installed and tested the macOS arm64 artifact
successfully with `brew install niuguy/tap/opslens`.

The release intentionally shipped before direct issue creation and explicit
incident-to-issue links were implemented. Treat those unchecked lifecycle items
above, together with the zero-catalog onboarding rewrite, as the leading v0.1.x
follow-ups rather than retroactively describing the published tag as complete.
No hosted deployment is required.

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
make verify-demo-stack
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
4. Structured playbooks remain portable, versioned source. Their database
   records and query definitions are rebuildable projections; playbook guidance
   never substitutes for observed evidence.
5. Lexical search is important for exact errors, identifiers, symbols, routes,
   configuration keys, and environment variables.
6. Vector search is important for intent and conceptual questions.
7. Rank fusion belongs in `internal/retrieval`, not the CLI.
8. Model APIs belong in `internal/model`; storage must not call models directly.
9. Keep provider and storage interfaces small so SQLite, MongoDB, OpenAI, and
   future providers can be replaced independently.
10. Exact vector scanning is acceptable for the MVP. Benchmark before introducing
   `sqlite-vec` or SQLite Vec1.
11. Any future scenario command execution must use explicit argument arrays,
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
internal/playbook/                    structured playbook parsing and validation
internal/incident/service.go         incident update/note application lifecycle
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
examples/demo/compose.yaml            optional live monitoring demo stack
examples/demo/cmd/incident-generator/ synthetic current incident workload
schemas/opslens-playbook-v1alpha1.schema.json  public playbook JSON Schema
scripts/verify-demo.sh               deterministic end-to-end smoke test
scripts/demo-stack.sh                 live-demo lifecycle and onboarding
scripts/verify-demo-stack.sh          self-cleaning real telemetry verification
scripts/release/                      deterministic cross-platform packager
.github/workflows/ci.yml              release verification and cross-build CI
.github/workflows/release.yml         guarded tag publication workflow
docs/architecture.md                 architecture and MongoDB boundary
docs/investigation.md                supported v0.1 investigation workflow
docs/playbook-spec.md                v1alpha1 playbook and conversion contract
docs/data-boundary.md                exact local and OpenAI request boundaries
docs/reference.md                    optional catalog/telemetry/command reference
docs/releasing.md                    guarded v0.1 release procedure
```

## Known MVP gaps

- Remediation issues cannot be created directly or explicitly linked to an
  incident outside the common investigation outcome.
- Incident and issue detail expose their investigation sessions, but there is no
  explicit incident-to-issue link or complete bidirectional view between those
  two record types.
- The public quickstart still presents ingestion as required enrichment, and the
  advanced manifest/catalog workflow is more prominent than the revised
  zero-catalog daily-use promise permits.
- Structured playbooks have no automated Markdown/import conversion, branching
  step semantics, hosted registry, or multi-user review workflow. v1alpha1 is
  intentionally a small, checked-in investigation contract.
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
- Public GitHub and Homebrew release automation is operational; artifact signing
  and SBOMs remain intentionally deferred.
- The public module and `origin` are `github.com/niuguy/opslens`; `v0.1.0` and
  `niuguy/homebrew-tap` are published.

## Post-v0.1 backlog: retrieval hardening

Do not start this work until the revised v0.1 daily management loop is complete
and exercised by real operators. When retrieval becomes the measured bottleneck,
complete these in order:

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

## Implemented preview: optional service and telemetry context

This section records an already implemented preview slice; it is not the next
v0.1 milestone. The typed context explains which services, signals, and governed
queries exist, while bounded live queries can attach incident-time observations
to those definitions. The architecture remains language-independent and shared
by offline fixtures, SQLite, and a future MongoDB backend.

For daily use, the catalog is optional enrichment. A user must be able to
investigate and manage local incidents/issues when every catalog table is empty.
Prefer importing existing authoritative configuration over requiring a second
OpsLens-owned inventory.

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

### Optional context inputs

Prefer existing explicit and deterministic inputs; add heuristic extractors only
when their confidence and maintenance burden are visible:

1. Prometheus rules and alert definitions.
2. OpenTelemetry Collector and service configuration.
3. Dashboard and checked-in PromQL/LogQL/TraceQL definitions.
4. Validated OpsLens playbooks with source-backed evidence requests and queries.
5. Existing Backstage or other service-catalog descriptors when configured.
6. An optional OpsLens project/service manifest for missing local context.
7. Conservative source-code extraction for known logging, metric, and tracing
   APIs, always retaining confidence and source references.

Never infer a production fact solely from a source-code match. The catalog should
distinguish imported explicit configuration from heuristic extraction. Do not
ask users to maintain a complete signal inventory merely to unlock investigation.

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

### Historical delivery plan

The following sequence describes how the preview was built; it does not set the
current product priority:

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

Preview commands:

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
tools. Live tool results are stored in the audited session trajectory but are not
automatically promoted into `observation_windows` or attached to an incident.
Deterministic trajectory evaluation is now implemented as a versioned golden
corpus replayed through the production runner. It scores tool choice, bounded
query arguments, evidence use, unsupported claims, disposition restraint, and
runner limits without contacting a model or observability backend. This is a
conformance baseline, not a live-model quality claim.

Further incident-capture orchestration is paused until real daily use shows that
catalog-selected log/metric/trace bundles are more valuable than the remaining
v0.1 management gaps. The next executable work is direct issue creation and
explicit incident-to-issue links, followed by zero-catalog onboarding. The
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

Do not begin until the SQLite investigation/incident/issue lifecycle is stable
and real usage demonstrates a need for shared access, multiple operators, or
cross-project history. MongoDB is first the shared incident, investigation,
issue, and operational-knowledge store. Catalog and compact telemetry records
remain optional context; MongoDB is not the primary log, metric, or trace
backend.

### Collection model

Use typed source-of-truth collections:

```text
projects                 workspace and repository configuration
documents / chunks       existing documentation and code evidence
playbook_revisions        parsed metadata and source-hashed playbook revisions
incidents                 incident lifecycle and conclusions
incident_notes            append-only response facts, decisions, and actions
remediation_issues        bugs, tasks, follow-ups, or external issue references
incident_answers          generated answers and exact evidence provenance
investigation_sessions    neutral investigation scope, state, and provider/model
session_messages          provider-neutral user/assistant/tool content
tool_executions           arguments, bounds, authorization, results, and latency
investigation_outcomes    typed links from a session to incidents and/or issues
record_links              explicit incident/session/issue relationships
search_documents          rebuildable projection for unified lexical/vector search
services                  optional canonical service identities and ownership
signal_definitions        optional log, metric, span, and alert definitions
query_definitions         optional governed observability query recipes
observation_windows       optional bounded evidence captured from live sources
evaluations               retrieval and answer-quality results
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

1. Complete and stabilize backend-neutral incident update/note, direct issue
   creation, and record-link capabilities in SQLite.
2. Split the current broad store contract into small knowledge, investigation,
   incident, issue, link, optional-context, and search capabilities.
3. Build backend-neutral store conformance fixtures and run them against SQLite.
4. Extend storage config with a tagged SQLite/MongoDB union.
5. Add `internal/store/mongodb` for the core project, document, investigation,
   incident, incident-note, remediation-issue, link, and search capabilities.
6. Create unique indexes for stable record identities and compound scope indexes
   beginning with `workspace_id` and `project_id`.
7. Maintain the derived `search_documents` projection transactionally or with an
   explicit, retryable indexing job.
8. Implement lexical retrieval with MongoDB Search and semantic retrieval with
   MongoDB Vector Search, including mandatory tenant prefilters.
9. Add a source-hashed playbook-revision projection and conformance fixtures
   using the same parser, validation rules, query reconciliation, and Git
   provenance as SQLite. Do not make MongoDB-authored playbooks authoritative
   without a separately designed shared-authoring workflow.
10. Add optional catalog reconciliation and observation-window capabilities only
   after the core management conformance suite passes.
11. Initially keep reciprocal-rank fusion in Go to preserve identical behaviour
   across backends.
12. Add native `$rankFusion` and reranking only as capability-gated strategies
    where the selected deployment supports them.
13. Run the same lifecycle and evaluation corpus against SQLite and MongoDB and
    compare lifecycle correctness, tenant isolation, recall, citation accuracy,
    ingestion time, freshness, p95 latency, storage, and operational complexity.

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
- Keep `niuguy/homebrew-tap` synchronized and exercise the upgrade path on every
  release. Consider `homebrew/core` only after its public-interest and
  maintenance requirements are met.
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
5. Continue the revised v0.1 management slice with direct issue creation and
   explicit incident-to-issue links, then zero-catalog onboarding.
6. Do not begin retrieval hardening, more telemetry orchestration, MongoDB,
   repository visibility changes, tagging, or publication without deliberate
   authorization.
7. Re-run the demo smoke test as soon as the first change is executable.
8. Keep the final answer explicit about what was verified with the real OpenAI
   API versus fakes.

Suggested continuation prompt:

> Continue OpsLens from PLAN.md. Implement the minimum useful issue lifecycle:
> add direct `issue create`, explicit incident/investigation links, and
> bidirectional linked detail views with persistence, human/JSON output, search
> projection, and built-binary E2E coverage. Preserve the read-only agent
> boundary and optional catalog/telemetry architecture. Do not change repository
> visibility, tag, or publish without explicit authorization.
