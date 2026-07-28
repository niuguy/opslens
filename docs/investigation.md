# Investigation workflow

This guide covers the supported v0.1 path: start from whatever evidence is
available, let the agent inspect read-only project context, continue the same
session, audit what happened, and explicitly choose an outcome.

## Prepare project evidence

Initialize the project and preview the smallest useful runbook or documentation
directory:

```bash
export OPENAI_API_KEY="your-api-key"
opslens init .
opslens ingest runbooks --dry-run
opslens ingest runbooks
```

The dry run neither changes the index nor calls OpenAI. If embeddings are not
allowed, use `opslens ingest runbooks --no-embeddings`; the investigation agent
can still use lexical runbook search.

Run `opslens doctor` to verify the local database, credential, and configured
models before an incident.

## Start with what you have

Pass a symptom or exact error directly:

```bash
opslens inv "checkout cannot reach payment: connection refused"
```

Or pipe a bounded log dump:

```bash
kubectl logs deployment/checkout --since=10m | opslens inv
opslens inv < error.log
```

Input must be UTF-8 and at most 256 KiB. OpsLens normalizes line endings and
redacts common passwords, tokens, API keys, and private-key blocks before
durably storing the intake. Redaction is a safety backstop, not a guarantee;
review incident data before sending it to any model provider.

Use `--title` to override the derived session title. Use `--record-only` to save
the redacted intake without calling a model:

```bash
opslens inv --title "Checkout payment failure" "connection refused"
opslens inv --record-only < error.log
```

## What the agent can do

The agent can call only registered read-only tools:

- Search indexed runbooks and selected source.
- Search the optional service/signal/query catalog.
- Search prior local incidents, issues, and compact observations.
- Inspect one stored compact observation.
- Run a bounded, cataloged Prometheus, Loki, Tempo, or Jaeger query when that
  optional backend is configured.

Live queries must name an exact checked-in query and service, use an explicit
RFC3339 window no longer than one hour, and obey provider-specific result
limits. Their compact result is audited in the session but is not automatically
promoted to an incident observation.

In human mode, OpsLens prints concise turn, tool, synthesis, and completion
progress to stderr while the final findings remain on stdout. `--json` suppresses
the progress stream so automation receives only the documented JSON result.

If the model requests the same tool with identical effective JSON arguments,
OpsLens does not execute it again. The duplicate is recorded as a failed tool
attempt, and the model is told to reuse the existing evidence or change the
query. This protection includes earlier turns and resumed sessions.

The agent cannot execute remediation, change infrastructure, create incidents,
or create issues.

## Follow up without losing context

Resume by ID or select the most recently updated active session:

```bash
opslens inv -s <session-id> "Could DNS be involved?"
opslens inv -s latest "What evidence contradicts the leading hypothesis?"
```

Each follow-up is redacted and appended to the same provider-neutral durable
history. A completed session cannot be resumed. Long histories are rejected
before a model call at the configured 512 KiB serialized-history ceiling; start
a new session with a concise summary when that happens.

## Audit the trajectory

List sessions and inspect one:

```bash
opslens inv list
opslens inv list --status active --json
opslens inv show latest
opslens inv show <session-id> --json
```

`inv show --json` exposes the session, redacted messages, assistant tool calls,
tool results or errors, arguments, read-only side-effect classification,
authorization state, timestamps, and any linked outcomes.

An empty search returns guidance rather than silently implying evidence exists.
An unavailable optional telemetry backend is retained as a failed tool audit so
the agent can continue with local evidence.

The final allowed turn disables further tool use and asks for the strongest
grounded synthesis available, including what remains unproven. If a provider
ignores that no-tools requirement, OpsLens reports a clear provider error rather
than silently extending the loop.

## Explicitly choose the outcome

The investigation remains active until you resolve it:

```bash
# Preserve the trajectory without creating another record.
opslens inv resolve latest --as session

# Create an open local incident.
opslens inv resolve latest --as incident

# Create one typed local remediation issue.
opslens inv resolve latest --as bug
opslens inv resolve latest --as task
opslens inv resolve latest --as follow-up
opslens inv resolve latest --as problem

# Record an incident and one issue atomically.
opslens inv resolve latest --as incident --as follow-up
```

You may override the derived title and summary, IDs, or incident start time with
the documented flags. The selected records, outcome links, and session
completion are committed in one SQLite transaction.

Issues can subsequently be inspected, updated, or closed:

```bash
opslens issue list
opslens issue show <issue-id>
opslens issue update <issue-id> --kind task
opslens issue close <issue-id>
```

## Failure recovery

- Missing API key: export the environment variable named in the error and run
  `opslens doctor`, or repeat with `--record-only`.
- Provider or model failure: the redacted intake remains active; use the exact
  resume command printed in the error after fixing configuration.
- Empty index: inspect selection with `opslens ingest <path> --dry-run`, then
  ingest the smallest useful evidence path.
- Optional telemetry unavailable: continue with local evidence or configure the
  backend described in the [advanced reference](reference.md).
- Tool-call, output-token, or history limit: use the focused follow-up or
  summarized-session guidance in the error. Reaching the normal turn bound
  produces a forced final synthesis instead of a turn-limit error.

For the exact content sent to OpenAI, read [the data boundary](data-boundary.md).
