# OpsLens

OpsLens is a local-first incident investigation CLI. Give it a symptom, exact
error, alert, or log dump; it retrieves project evidence, runs bounded read-only
tools, opens an iterative terminal chat, returns cited findings, and preserves
the investigation for follow-up. Teams can optionally keep versioned OpsLens
playbooks beside their code so the same diagnostic intent, evidence queries,
mitigation safeguards, and source attribution are available during an incident.

The v0.1 release is designed for one operator working in one project. It ships
as a single CGo-free Go binary, stores durable state in project-local SQLite,
and uses OpenAI for embeddings and investigation reasoning.

## Install

Install the latest stable release with Homebrew on macOS or Linux:

```bash
brew install niuguy/tap/opslens
```

Release archives and checksums remain available from GitHub Releases for manual
installation.

## Quickstart

Set the API key, initialize the project, then open the investigation chat:

```bash
export OPENAI_API_KEY="your-api-key"
cd /path/to/project

opslens init .
opslens
```

In a terminal, `inv` opens the investigation chat immediately, shows each
read-only tool as it runs, and keeps accepting follow-ups until `/exit` or an
idle `Ctrl+C`. Press `Ctrl+C` while the agent is busy to cancel only the current
reasoning run; the durable session remains available. After each conclusion,
choose a numbered outcome: session only, incident, remediation issue, or both.
Issue outcomes open a second numbered bug/task/follow-up/problem choice. Typing
a sentence instead continues the investigation.

Inside the chat, `/help` lists concise controls including `/new`, `/resume`,
`/sessions`, `/show`, `/record`, `/doctor`, `/stats`, `/catalog`, `/playbooks`,
`/incidents`, `/issues`, preview-first `/ingest`, confirmed `/note`, and
confirmed `/close`. Slash commands execute typed local application operations;
normal text continues the audited ReAct agent loop. Use `//` when evidence
itself begins with a slash. Typing `/` opens a filterable command palette; use
the arrow keys to choose and Tab or Enter to complete a command.

All human-facing terminal commands use the same Bubble Tea and Lip Gloss visual
system. Non-interactive results stay in terminal scrollback as compact inline
panels; the investigation chat alone uses the full-window interface. Redirected
output, JSON, shell completion, and deterministic evaluation remain plain and
ANSI-free for scripts.

Ingestion is optional enrichment. From the chat, `/ingest runbooks` previews
selection and asks for a numbered lexical-only or embeddings choice. The
scriptable equivalent remains:

```bash
opslens ingest runbooks --dry-run
```

Sensitive paths such as `.env*`, credentials, private keys, databases, binaries,
and archives are denied by default. Add a root `.opslensignore` for
project-specific exclusions.

## Live incident demo

The repository includes an optional Docker Compose demo that starts Grafana,
Loki, Prometheus, and a small synthetic checkout workload. The workload emits
current payment-connection failures, so the investigation agent exercises the
same bounded live-query path used with a real monitoring stack:

```bash
export OPENAI_API_KEY="your-api-key"
make demo-up

cd examples/demo
opslens inv "$(curl -fsS http://localhost:18080/investigation-prompt)"
```

Open the provisioned [Grafana dashboard](http://localhost:3000/d/opslens-payment-unreachable)
to inspect the same logs and metric. Use `make demo-down` to stop the services,
or `make demo-reset` to also delete only the demo's Docker volumes. The core CLI
does not require Docker; this stack is for evaluation and demonstrations.

## Structured playbooks (optional)

OpsLens defines an open, versioned YAML format for investigation playbooks.
Validate a playbook locally—even before `opslens init`—then ingest it like any
other selected project evidence:

```bash
opslens playbook validate playbooks
opslens ingest playbooks --dry-run
opslens ingest playbooks
```

Files use the suffix `.opslens-playbook.yaml` or `.opslens-playbook.yml`.
Embedded PromQL, LogQL, TraceQL, and Jaeger queries become governed query
definitions in the optional catalog. The agent treats steps as guidance, not
proof, corroborates them with current or historical evidence, and never executes
a mitigation. Existing runbooks can remain Markdown and be converted
incrementally.

See the [playbook format and conversion guide](docs/playbook-spec.md) and the
[demo playbook](examples/demo/playbooks/payment-unreachable.opslens-playbook.yaml).

## Continue and decide the outcome

An investigation is a durable session, not automatically an incident. Continue
inside the chat, or reopen it later:

```bash
opslens inv -s latest
opslens inv show latest
```

For scripts or the previous print-and-exit behavior, use `--once` or `--json`.
Piped input remains one-shot because stdin is carrying the evidence:

```bash
opslens inv --once "payment connection refused"
kubectl logs deployment/checkout --since=10m | opslens inv
opslens inv --json "payment connection refused"
```

After reviewing the findings, explicitly choose what to record:

```bash
opslens inv resolve latest --as session
opslens inv resolve latest --as incident
opslens inv resolve latest --as bug
opslens inv resolve latest --as incident --as follow-up
```

If an incident already exists, start with
`opslens inv --incident <incident-id> "symptom"` or attach an unlinked session
at resolution with
`opslens inv resolve latest --as incident --incident-id <incident-id>`.
`incident show` and `inv show` expose the association in both directions.

Keep the active incident current without opening an editor:

```bash
opslens incident update <incident-id> \
  --severity critical \
  --service shop/checkout \
  --service shop/payment \
  --summary "Checkout cannot reach payment."
opslens incident note <incident-id> --kind observation \
  "Payment connection refusals confirmed."
opslens incident note <incident-id> --kind mitigation \
  "Rolled back the payment endpoint configuration."
opslens incident show <incident-id>
```

Affected service references are free-form and do not require a catalog.
Incident notes are immutable, timestamped, and searchable with the rest of the
incident history.

The agent has no write tool. Only `inv resolve` can create an incident or local
remediation issue.

## What stays local and what is sent

Project files remain authoritative on disk. Configuration, indexed chunks,
embeddings returned by the provider, investigation history, tool audits,
incidents, issues, and compact observations are stored in `.opslens/`.
Credentials are read from environment variables and are not written to config.

Depending on the command, OpsLens sends selected chunk text, search questions,
investigation messages, retrieved excerpts, and bounded tool results to OpenAI.
It does not upload the SQLite database or indiscriminately send the whole
project. Use lexical-only commands and `inv --record-only` when no model call is
allowed.

Read [the exact data boundary](docs/data-boundary.md) before using sensitive
project or incident data.

## v0.1 support boundary

- One local operator and project; SQLite is the only supported backend.
- OpenAI is the only implemented model adapter.
- Vector search is an exact local scan intended for small and medium indexes.
- Agent tools are read-only and remediation is never automatic.
- Prometheus, Loki, Tempo, Jaeger, catalog, and replay commands are preview
  capabilities, not required onboarding dependencies.
- MongoDB, shared deployments, additional model providers, production telemetry
  mirroring, and external issue export are deferred.

## Build and verify

Go 1.25 or later is required:

```bash
make build
./dist/opslens --help
```

The resulting binary uses the CGo-free `modernc.org/sqlite` driver and does not
require a system SQLite installation.

Release archives contain the binary, README, and license for macOS, Linux, and
Windows on amd64 and arm64, plus a shared `checksums.txt`. After downloading the
archive for your platform from GitHub Releases:

```bash
# Linux
grep 'linux_amd64' checksums.txt | sha256sum --check -
tar -xzf opslens_0.1.0_linux_amd64.tar.gz
install -m 0755 opslens /usr/local/bin/opslens

# macOS
grep 'darwin_arm64' checksums.txt | shasum -a 256 --check
tar -xzf opslens_0.1.0_darwin_arm64.tar.gz
install -m 0755 opslens /usr/local/bin/opslens
```

On Windows, verify the archive hash with `Get-FileHash -Algorithm SHA256`,
expand the `.zip`, and place `opslens.exe` on `PATH`.

For a fully local lexical workflow:

```bash
opslens ingest runbooks --no-embeddings
opslens search --mode lexical "payment connection refused"
opslens inv --record-only < error.log
```

## Guides

- [Investigation workflow](docs/investigation.md)
- [OpsLens playbook format](docs/playbook-spec.md)
- [Local and OpenAI data boundary](docs/data-boundary.md)
- [Advanced catalog, telemetry, incident, and command reference](docs/reference.md)
- [Architecture and future MongoDB boundary](docs/architecture.md)
- [Release process](docs/releasing.md)
- [Continuation and release plan](PLAN.md)
- [MIT License](LICENSE)

## Development

```bash
make check
make test-integration
make test-e2e
make eval-investigation
make verify-demo
```

Deterministic tests use fake OpenAI and observability endpoints. Tests contact a
real provider only when an explicitly opt-in live test is selected.
