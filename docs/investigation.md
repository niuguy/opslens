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

Structured OpsLens playbooks are optional, versioned project evidence. Teams can
validate them without initialization or a model call:

```bash
opslens playbook validate playbooks
```

When ingested, their investigation steps are searchable and embedded telemetry
queries join the optional query catalog. The agent uses a matching playbook as a
diagnostic plan, not as evidence that its expected cause is present. It must
corroborate findings with retrieved documents, history, or a bounded live query.
Mitigations remain advisory and require an explicit operator approval outside
the agent. See [the playbook specification](playbook-spec.md).

## Start with what you have

In an initialized project, bare `opslens` opens the interactive chat:

```bash
opslens
```

Use `/help` inside the chat for session navigation, local diagnostics, optional
catalog/playbook inspection, preview-first ingestion, and incident/issue views.
These commands do not pass through a shell. Normal text remains a fresh bounded
ReAct run in the same durable investigation session. Typing `/` opens all chat
commands; keep typing to filter, use the arrow keys to select, and press Tab or
Enter to complete the highlighted command.

You can still pass a symptom or exact error directly:

```bash
opslens inv "checkout cannot reach payment: connection refused"
```

When stdin and stdout are terminals, this opens a full-window chat. The agent
runs a bounded ReAct cycle for the first message, shows tool lifecycle updates,
returns a grounded conclusion, and then waits for another user message. Use:

- `Enter` to send.
- `Ctrl+J` to insert a newline.
- `Ctrl+C` while busy to cancel the current run without deleting the session.
- `/exit` or an idle `Ctrl+C` to leave the chat.

Or pipe a bounded log dump:

```bash
kubectl logs deployment/checkout --since=10m | opslens inv
opslens inv < error.log
```

Piped input is processed once and exits because stdin is occupied by the
evidence. `--once` provides the same print-and-exit behavior from a terminal;
`--json` remains the machine-readable one-shot interface.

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

If an open incident already exists, attach the new session at intake:

```bash
opslens inv --incident <incident-id> "checkout errors increased"
kubectl logs deployment/checkout --since=10m |
  opslens inv --incident <incident-id>
```

OpsLens validates the incident before storing the session. The agent receives
the incident ID, current title, summary, and status as operator-supplied context,
while continuing to treat root cause as unproven. Closed or missing incidents
are rejected. Resume the resulting session normally with `inv -s`; `--incident`
cannot be used to change an existing session's association.

## What the agent can do

The agent can call only registered read-only tools:

- Search indexed runbooks and selected source.
- Use a matching structured playbook as a source-backed diagnostic plan.
- Search the optional service/signal/query catalog.
- Search prior local incidents, issues, and compact observations.
- Inspect one stored compact observation.
- Run a bounded, cataloged Prometheus, Loki, Tempo, or Jaeger query when that
  optional backend is configured.

Live queries must name an exact checked-in query and service, use an explicit
RFC3339 window no longer than one hour, and obey provider-specific result
limits. Their compact result is audited in the session but is not automatically
promoted to an incident observation.

The chat renders turn, tool, synthesis, and completion events in its transcript.
Human `--once` mode prints concise progress to stderr while findings remain on
stdout. `--json` suppresses progress so automation receives only documented
JSON.

If the model requests the same tool with identical effective JSON arguments,
OpsLens does not execute it again. The duplicate is recorded as a failed tool
attempt, and the model is told to reuse the existing evidence or change the
query. This protection is scoped to one user-triggered reasoning run. A later
follow-up starts a new run and may intentionally repeat a retrieval or refresh a
telemetry query.

The agent cannot execute remediation, including structured-playbook
mitigations, change infrastructure, create incidents, or create issues.

## Follow up without losing context

Continue in the open chat, or reopen by ID or the most recently updated active
session:

```bash
opslens inv -s <session-id>
opslens inv -s latest
```

Each follow-up is redacted and appended to the same provider-neutral durable
history. An optional initial follow-up can still be supplied on the command
line. A completed session cannot be resumed. Long histories are rejected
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
authorization state, timestamps, its linked incident, and any completed
outcomes. `incident show` exposes all associated investigations, while
`issue show` exposes investigations that produced that issue.

An empty search returns guidance rather than silently implying evidence exists.
An unavailable optional telemetry backend is retained as a failed tool audit so
the agent can continue with local evidence.

The final allowed turn disables further tool use and asks for the strongest
grounded synthesis available, including what remains unproven. If a provider
ignores that no-tools requirement, OpsLens reports a clear provider error rather
than silently extending the loop.

## Explicitly choose the outcome

In the interactive chat, every conclusion presents:

```text
1. Keep this investigation as a session only
2. Record an incident
3. Create a remediation issue
4. Record both an incident and a remediation issue
```

Enter the number directly. Choices 3 and 4 open a second numbered selection for
bug, task, follow-up, or problem. Any non-numeric response continues the agent
conversation. The explicit selection invokes the same atomic resolution service
as the scriptable command below; the model itself still has no write tool.

For non-interactive use, the investigation remains active until you resolve it:

```bash
# Preserve the trajectory without creating another record.
opslens inv resolve latest --as session

# Create an open local incident.
opslens inv resolve latest --as incident

# Attach an unlinked completed investigation to an existing open incident.
opslens inv resolve latest --as incident --incident-id <incident-id>

# Create one typed local remediation issue.
opslens inv resolve latest --as bug
opslens inv resolve latest --as task
opslens inv resolve latest --as follow-up
opslens inv resolve latest --as problem

# Record an incident and one issue atomically.
opslens inv resolve latest --as incident --as follow-up
```

When a session was started with `--incident`, resolving it as an incident reuses
that record. For an unlinked session, `--incident-id` reuses an existing open
incident when found or creates that exact ID otherwise. `--start` applies only
when creating an incident. The selected records, outcome links, association, and
session completion are committed in one SQLite transaction.

Issues can subsequently be inspected, updated, or closed:

```bash
opslens issue list
opslens issue show <issue-id>
opslens issue update <issue-id> --kind task
opslens issue close <issue-id>
```

## Maintain the incident timeline

Open incidents have a small mutable header and an append-only timeline:

```bash
opslens incident update <incident-id> \
  --title "Checkout payment unavailable" \
  --summary "Checkout cannot reach the payment endpoint." \
  --severity critical \
  --service shop/checkout \
  --service shop/payment

opslens incident note <incident-id> --kind observation \
  "Payment connection refusals confirmed."
opslens incident note <incident-id> --kind decision \
  "Keep the rollback while validating recovery."
opslens incident note <incident-id> --kind mitigation < mitigation.txt
opslens incident note <incident-id> --kind action \
  "Asked the payment owner to validate the endpoint."
```

Severity is optional and limited to `critical`, `high`, `medium`, or `low`.
Repeated `--service` values replace the affected-service list; they are
free-form references and do not require catalog membership. Title, summary,
severity, and services may change only while the incident is open. Notes are
immutable, ordered by timestamp, limited to 64 KiB of UTF-8, and also reject
closed incidents.

`incident show` returns notes in chronological order. Every update or note
rebuilds the incident's lexical history projection, so later investigations can
retrieve the current incident fields and its recorded observations, decisions,
mitigations, and actions. Mutable-field changes are not a separate audit log;
use notes for facts or decisions that must remain chronological.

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
