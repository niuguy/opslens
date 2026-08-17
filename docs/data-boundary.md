# Local and model-provider data boundary

OpsLens is local-first, not model-free. This document describes the current data
flow implemented in the CLI so an operator can decide which commands and model
providers are appropriate for a project.

## Always local

The following remain on the local machine unless a command explicitly selects
some of their content for a request to the configured model provider:

- Source files, runbooks, and structured playbooks, which remain authoritative
  on disk.
- `.opslens/config.json`, containing provider URLs, model names, limits, and
  API-key environment-variable names.
- `.opslens/opslens.db`, containing selected document chunks, returned
  embeddings, investigation sessions, redacted messages, tool audits, incidents,
  issues, catalog records, compact observations, and answer provenance.
- Raw continuous logs, metrics, and traces held by existing observability
  systems.

OpsLens reads credentials from environment variables. It does not write API
keys or observability passwords into its configuration or database.

## Data sent by command

### `doctor`

When the configured API key exists, `doctor` requests the provider's model list.
It sends authentication and provider/model metadata, but no project document,
incident, or investigation content.

### `ingest`

`ingest --dry-run` is local and makes no model call.

Normal ingestion sends batches of selected plaintext chunk content to the
configured OpenAI embedding endpoint. The embedding request does not include the
source path or line range. Returned vectors are stored locally in SQLite.

`ingest --no-embeddings` is entirely local.

For a structured playbook, ingestion also parses and validates the local YAML
and projects embedded telemetry queries into the local query catalog. With
embeddings enabled, the selected playbook chunks—including query expressions—
are part of the plaintext sent for embedding. Ingestion never executes an
embedded query.

### `playbook validate`

`playbook validate` reads and validates only matching local YAML files. It does
not initialize a project, open the database, call a model, or execute telemetry.

### `search`

Lexical search is local. Vector and hybrid search send the search query text to
the embedding endpoint, then compare the returned vector with locally stored
vectors. Matching project chunks are not sent merely to perform vector search.

Use `search --mode lexical` for a local-only query.

### `ask`

`ask` sends the question, model instructions, and the retrieved evidence text
with citation labels. Labels can include local paths and line ranges, evidence
IDs, or source URLs. Incident-scoped answers can also include incident
lifecycle text, compact observations, and related catalog evidence.

Rendered incident-answer context is capped at 256 KiB before the request. An
oversized request fails before calling OpenAI or recording answer provenance.

### `inv`

A model-backed investigation sends:

- OpsLens agent instructions and read-only tool schemas.
- The redacted user intake and subsequent redacted follow-ups.
- The durable provider-neutral conversation needed for the current turn.
- Retrieved runbook excerpts and their evidence identifiers, paths, and line
  ranges when a search tool is called.
- Matching catalog, prior incident, issue, and compact observation text when
  those tools are called.
- A bounded live query result, including compact representative logs, metric
  statistics, trace references, query provenance, and source URLs, when the
  agent invokes an optional telemetry tool.
- Retrieved structured-playbook excerpts when runbook search selects them.

OpenAI Responses requests set `store: false`. This is a request setting, not a
substitute for reviewing OpenAI's current service and retention terms.
Encrypted reasoning continuation returned by OpenAI may be sent back during the
same bounded tool loop; it is not the durable provider-neutral session record.
When Anthropic is selected for `models.agent`, the same investigation content is
sent through the Anthropic Messages API instead; review Anthropic's current
service and retention terms.

When `kubectl` is available, an investigation may also invoke bounded,
read-only Kubernetes inspection using the machine's current context. Compact
resource descriptions, status, events, metrics, or logs returned by `kubectl`
are stored in the tool audit and sent to the configured agent provider in the
next turn. Commands use a fixed resource allowlist and timeout; logs are capped
at 200 lines and one hour. OpsLens does not bypass the current context's RBAC.

When a trusted external plugin is enabled, OpsLens starts its checksum-pinned
executable locally and communicates through MCP over standard input and output.
The process inherits only baseline process settings and environment variables
explicitly declared by its trusted manifest. Plugin tool results are bounded,
stored in the same tool audit, and sent to the configured agent provider on the
next turn. A plugin is executable code with the operator's OS permissions; the
manifest policy and environment filtering are not an OS sandbox. Project config
alone cannot activate a plugin without a matching user-level project grant.

`inv --record-only` stores the redacted intake locally and makes no model call.

## Data not sent automatically

OpsLens does not automatically upload:

- The SQLite database as a file.
- Every file in the project.
- Files rejected by safe ingestion or `.opslensignore`.
- Continuous raw observability streams.
- Environment-variable values as part of project evidence.
- An incident or issue record merely because the agent suggested one.

Only `inv resolve` creates selected outcome records, and that operation is local.
`incident update` and `incident note` are also explicit local mutations. Notes
become part of searchable incident history and may later be included in a
model-backed investigation when the history tool retrieves them.

## Safety limitations

- Filename rules and high-confidence secret patterns reduce accidental
  ingestion but are not a complete secret scanner.
- Investigation redaction covers common formats but cannot recognize every
  credential or sensitive business value.
- Retrieved operational text can itself contain secrets or personal data.
- A configured live telemetry query may return sensitive bounded evidence that
  is then included in an agent turn.
- Provider URLs can point to a compatible gateway; that gateway receives the
  same request content described above.

Review `ingest --dry-run`, scope log dumps and telemetry windows tightly, and
use local-only modes when project policy does not permit provider processing.

## Fully local command subset

```bash
opslens init .
opslens playbook validate playbooks
opslens ingest runbooks --dry-run
opslens ingest runbooks --no-embeddings
opslens search --mode lexical "exact error text"
opslens stats
opslens inv --record-only < error.log
opslens inv list
opslens inv show latest
opslens inv resolve latest --as session
opslens export latest > investigation.md
opslens ui
opslens incident update <incident-id> --severity high
opslens incident note <incident-id> --kind observation "Operator note"
```

Catalog building, investigation export, local issue/incident lifecycle
commands, deterministic evaluation, and JSONL replay also operate locally
unless followed by a model-backed `ask` or `inv` command.

## Current support limits

- One operator and one project-local SQLite database.
- OpenAI implements embedding, answer, and investigation-agent roles; Anthropic
  implements the investigation-agent role only.
- Exact vector scanning is intended for small and medium local indexes.
- No automatic remediation or agent write tools.
- Optional live telemetry and Kubernetes adapters are preview features, not a
  supported production mirroring pipeline.
- External plugins are local, explicitly trusted, read-only MCP executables;
  remote installation and write-capable plugins are not supported.
- No shared database or external issue-tracker synchronization yet.
