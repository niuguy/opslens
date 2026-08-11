# Investigation workflow

OpsLens starts from whatever an operator has: an alert, exact error, symptom,
or focused log dump. It preserves the conversation and tool trajectory as an
investigation session. An incident or remediation issue is created only after
the operator explicitly chooses that outcome.

## Prepare the project

Initialize OpsLens once in the project:

```bash
export OPENAI_API_KEY="your-api-key"
opslens init .
opslens doctor
```

Project ingestion is optional. When runbooks or selected source would improve
the investigation, preview the smallest useful directory first:

```bash
opslens ingest runbooks --dry-run
opslens ingest runbooks
```

The dry run changes nothing and makes no model call. Use `--no-embeddings` for
local lexical-only indexing. Review `.opslensignore` before a broad project
ingest.

Structured playbooks are also optional. They can be validated locally without
initializing a project or calling a model:

```bash
opslens playbook validate playbooks
```

See the [playbook specification](playbook-spec.md) for the portable YAML format.

## Open the chat

Run OpsLens with no subcommand inside an initialized project:

```bash
opslens
```

Describe the failure or paste evidence, then press Enter. Use `Ctrl+J` for a
newline. Each ordinary message starts a bounded reasoning run in the same durable
session. Tool lifecycle events appear in the transcript before the agent returns
its grounded conclusion.

Type `/` to replace the transcript temporarily with the command palette. It
shows one command per row. Continue typing to filter, use the arrow keys to
select, and press Tab or Enter to complete the highlighted command. The palette
stays focused on investigation actions; use `opslens ui` to browse saved
history, incidents, issues, playbooks, catalog context, and index coverage.
`/help` shows the complete chat reference and `/exit` preserves the session
before leaving. Use `//` when literal evidence begins with a slash.

`Ctrl+C` has two meanings:

- While the agent is working, cancel only the current reasoning run.
- While idle, leave the chat and preserve the session.

## What the agent can inspect

The registered agent tools are read-only. Depending on available configuration,
the agent can:

- Search indexed runbooks, playbooks, and selected source.
- Search the optional service, signal, and saved-query catalog.
- Search prior local investigations, incidents, issues, and compact
  observations.
- Inspect one stored compact observation.
- Run a bounded cataloged query against Prometheus, Loki, Tempo, or Jaeger.
- When `kubectl` is available, inspect allowlisted Kubernetes resources using
  bounded, read-only `get`, `describe`, `logs`, and `top` operations.

Live queries must name a cataloged query and service, use an explicit RFC3339
window no longer than one hour, and obey result limits. Tool arguments, results,
failures, and duplicate-call rejections are retained in the session audit.
Kubernetes inspection uses the machine's current context and is limited to a
fixed resource allowlist, 15-second commands, at most 200 log lines, and log
windows no longer than one hour.

The agent cannot execute a mitigation, change infrastructure, create an
incident, or create an issue.

## Continue or audit a session

Resume the most recently updated active session or choose an ID:

```bash
opslens inv -s latest
opslens inv -s <session-id>
```

Export a saved trajectory to Markdown or structured JSON when it needs to be
shared or used in a post-mortem:

```bash
opslens export latest > investigation.md
opslens export <session-id> --json > investigation.json
```

Browse saved trajectories and their audited tool activity in the local UI:

```bash
opslens ui
```

Compatible list and JSON commands remain available for scripts:

```bash
opslens inv list
opslens inv show latest
opslens inv show <session-id> --json
```

The JSON view includes redacted messages, assistant tool calls, tool results or
errors, arguments, timestamps, incident association, and recorded outcomes.
Completed sessions remain auditable but cannot be resumed.

## Choose the outcome

After each conclusion, the chat presents four numbered choices:

```text
1. Keep this investigation as a session only
2. Record an incident
3. Create a remediation issue
4. Record both an incident and a remediation issue
```

Choices 3 and 4 ask whether the issue is a bug, task, follow-up, or problem.
Typing a non-numeric response continues the investigation instead. `/record`
reopens the outcome choices later.

For non-interactive workflows, resolve the session explicitly:

```bash
opslens inv resolve latest --as session
opslens inv resolve latest --as incident
opslens inv resolve latest --as bug
opslens inv resolve latest --as incident --as follow-up
```

Start a new session against an existing open incident with:

```bash
opslens inv --incident <incident-id> "checkout errors increased"
```

The selected records, links, and session completion are written in one SQLite
transaction. The model has no write tool and cannot bypass this operator choice.

## Piped and one-shot input

Piped input runs once and exits because stdin is carrying the evidence:

```bash
kubectl logs deployment/checkout --since=10m | opslens
opslens < error.log
```

Use `--once` for terminal input with print-and-exit behavior, `--json` for
machine-readable output, or `--record-only` to save a redacted intake without a
model call:

```bash
opslens inv --once "payment connection refused"
opslens inv --json "payment connection refused"
opslens inv --record-only < error.log
```

Input must be UTF-8 and no larger than 256 KiB. OpsLens redacts common tokens,
passwords, API keys, and private-key blocks before storing intake, but redaction
is a backstop rather than a complete secret scanner.

## Incident and issue follow-up

Browse incidents and remediation issues with `opslens ui`. The chat provides
confirmed `/note` and `/close` operations for the active investigation.
Scriptable lifecycle commands remain available:

```bash
opslens incident show <incident-id>
opslens incident update <incident-id> --severity critical
opslens incident note <incident-id> --kind observation "What was observed"
opslens issue show <issue-id>
opslens issue close <issue-id>
```

Incident notes are immutable and become searchable history. See the
[advanced reference](reference.md) for all lifecycle and telemetry commands.

## Recover from common failures

- Missing API key: export the variable named in the error and run
  `opslens doctor`, or use `--record-only`.
- Empty index: run `opslens ingest <path> --dry-run`, then ingest a focused
  evidence directory.
- Provider failure: the redacted session remains saved; fix configuration and
  resume using the printed session ID.
- Optional telemetry unavailable: continue with local evidence or configure the
  backend in the advanced reference.
- History or token limit: start a new session with a concise summary of the
  supported findings and remaining questions.

For the exact content sent to OpenAI, read the [data boundary](data-boundary.md).
