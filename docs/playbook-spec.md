# OpsLens Investigation Playbook Specification

Status: experimental `v1alpha1`

The OpsLens Investigation Playbook Specification is an open, portable YAML
format for describing how an operator should investigate an operational
symptom. It is intentionally useful in Git without OpsLens and structured enough
for OpsLens to retrieve relevant guidance, register bounded read-only telemetry
queries, and help an investigation agent follow a reviewed diagnostic plan.

This repository defines the format; `v1alpha1` is not represented as an external
industry standard. Compatibility is identified by:

```yaml
apiVersion: opslens.playbook/v1alpha1
kind: InvestigationPlaybook
```

The normative machine-readable shape is
[`schemas/opslens-playbook-v1alpha1.schema.json`](../schemas/opslens-playbook-v1alpha1.schema.json).
The CLI applies additional semantic checks that JSON Schema cannot express
concisely, including unique IDs, valid evidence references, query-kind
compatibility, declared service references, and mandatory human approval for
mitigations.

## Design principles

1. Source YAML in Git is authoritative. SQLite and a future MongoDB backend hold
   derived query definitions and search projections.
2. Playbooks guide investigation; they are not evidence that a suspected cause
   is present.
3. Diagnostic queries must name a supported read-only language and a bounded
   service scope.
4. Mitigation is advisory. Every mitigation must set
   `requiresApproval: true`, state its risk, define recovery validation, and
   provide rollback guidance.
5. The agent cannot execute mitigation or mutate an incident. Existing explicit
   CLI commands remain the authorization boundary.
6. YAML fields are strict. Unknown fields fail validation rather than being
   silently ignored.
7. A playbook remains readable and reviewable without OpsLens.

## File naming and validation

Playbook files use one of these suffixes:

```text
*.opslens-playbook.yaml
*.opslens-playbook.yml
```

Validate one file or a directory recursively without a model call:

```bash
opslens playbook validate playbooks
opslens playbook validate playbooks/payment-unreachable.opslens-playbook.yaml --json
```

Normal ingestion validates recognized playbooks before indexing them:

```bash
opslens ingest playbooks --dry-run
opslens ingest playbooks
```

Ingestion keeps the YAML searchable as project evidence. It also reconciles
embedded PromQL, LogQL, TraceQL, and structured Jaeger queries into the same
backend-neutral query catalog used by the agent's bounded live-telemetry tools.

## Fields

### Metadata

- `id`: stable lowercase identifier. Renaming it creates a different playbook.
- `title`: human-readable title.
- `version`: author-controlled version string.
- `description`: concise scope.
- `owners`: one or more accountable teams or people.
- `tags`: optional discovery terms.
- `lastReviewed`: `YYYY-MM-DD`.
- `sources`: optional titled source URLs and license identifiers.

### Applicability

- `services`: optional free-form `namespace/name` service references.
- `triggers.alerts`: exact alert names.
- `triggers.errors`: exact or representative error text.
- `triggers.symptoms`: human descriptions of visible impact.
- `prerequisites`: access, time-window, and context requirements.

At least one trigger is required. Triggers help retrieval; they do not fire the
playbook automatically.

### Evidence

Each evidence request has a stable `id`, a `kind`, a `purpose`, and optional
statements describing what the result would support or contradict. Supported
kinds are:

```text
log metric trace document history manual
```

Log, metric, and trace evidence require a service and query. Supported query
languages and default providers are:

| Language | Default provider |
|---|---|
| `logql` | Loki |
| `promql` | Prometheus |
| `traceql` | Tempo |
| `jaeger` | Jaeger |

The expression is stored locally in the derived query catalog. It is sent to the
configured telemetry backend only after the investigation agent explicitly calls
the matching read-only tool with a bounded time window.

### Investigation

`investigation` is an ordered list of diagnostic instructions. A step may refer
to zero or more evidence IDs. The agent uses these steps as a plan, may skip
inapplicable steps, and must distinguish playbook expectations from observed
results.

`v1alpha1` deliberately has no arbitrary command execution or workflow branching.
Observed demand should determine whether a later version adds conditions.

### Mitigation and completion

Every mitigation requires:

- an `action`;
- a concrete `risk`;
- `requiresApproval: true`;
- one or more `validation` checks;
- one or more `rollback` steps.

`escalation` describes when or where to hand off. `completion` describes the
evidence and records required before the investigation is considered complete.

## Bringing existing runbooks

Existing Markdown, wiki, and vendor runbooks remain ingestible as ordinary
documents. To transfer one into the structured format:

1. Preserve its original source and license.
2. Give it an owner, stable ID, version, and review date.
3. Extract alerts, exact errors, and user-visible symptoms into triggers.
4. Separate prerequisites from diagnostic steps.
5. Turn logs, metrics, traces, documents, and history checks into evidence
   requests.
6. Connect each diagnostic step to its required evidence IDs.
7. Separate mitigation from investigation and add risk, approval, validation,
   and rollback.
8. Validate the result and exercise it against a fixture or controlled incident.

Automated conversion can later draft this transformation, but a human owner must
review and accept the result before it is treated as an OpsLens playbook.

## Backend portability

The YAML format is independent of SQLite and MongoDB. SQLite currently stores
derived document chunks and query definitions. A future shared MongoDB backend
can store the same parsed playbook metadata, source hash, and revisions while
retaining the Git path and content hash as provenance. Backend records never
become more authoritative than the checked-in source unless a future explicit
shared-authoring mode defines a different ownership policy.
