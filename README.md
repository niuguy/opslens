# OpsLens

OpsLens is a local-first incident investigation CLI. Start with an alert, exact
error, symptom, or log dump. OpsLens opens an iterative terminal chat, retrieves
project and incident context, runs bounded read-only evidence tools, and keeps a
cited investigation trail for follow-up.

It ships as a single CGo-free Go binary. Project state stays in local SQLite;
OpenAI provides embeddings and investigation reasoning when a model-backed
command is used.

## Demo

[![OpsLens investigates a live Loki and Prometheus incident](docs/assets/opslens-demo.gif)](examples/demo/README.md)

The reproducible [VHS tapes](examples/demo/tapes) are checked in. See the
[demo recording guide](examples/demo/README.md#record-the-terminal-demo) to
render the deterministic walkthrough or the opt-in live investigation.

## Install

Homebrew works on macOS and Linux:

```bash
brew install niuguy/tap/opslens
```

Prebuilt archives and checksums are also available from
[GitHub Releases](https://github.com/niuguy/opslens/releases).

## Start an investigation

```bash
export OPENAI_API_KEY="your-api-key"
cd /path/to/project

opslens init .
opslens
```

Type what you know. OpsLens accepts a vague symptom, exact error, pasted alert,
or a focused log sample. The agent shows each read-only tool call and keeps the
chat open for follow-up questions.

Type `/` to open the command palette. Commands cover session navigation, local
diagnostics, evidence ingestion, playbooks, incidents, and issues. Use the arrow
keys to select, Tab or Enter to complete, and `/exit` to leave. The session is
preserved. Prefix literal slash-leading evidence with `//`.

After a conclusion, choose what should be recorded:

1. Keep only the investigation session.
2. Record an incident.
3. Create a remediation issue.
4. Record both.

The model cannot make this choice or execute remediation.

## Add project context when useful

Ingestion is optional. Preview the smallest useful documentation or source
directory before indexing it:

```bash
opslens ingest runbooks --dry-run
opslens ingest runbooks
```

Use `--no-embeddings` for local FTS5-only indexing. Sensitive paths such as
`.env*`, credentials, private keys, databases, binaries, and archives are denied
by default. Add a root `.opslensignore` for project-specific exclusions.

Existing Markdown runbooks work as ordinary evidence. Teams that want reviewed,
portable diagnostic structure can also keep versioned OpsLens playbooks beside
their code:

```bash
opslens playbook validate playbooks
opslens ingest playbooks --dry-run
```

The open `v1alpha1` YAML format can describe triggers, evidence requests,
bounded PromQL/LogQL/TraceQL/Jaeger queries, investigation steps, mitigation
safeguards, ownership, and source attribution. Playbooks guide the agent; live
or historical evidence must still support its findings.

See the [playbook specification](docs/playbook-spec.md) and
[demo playbook](examples/demo/playbooks/payment-unreachable.opslens-playbook.yaml).

## Try the live monitoring demo

The optional Docker Compose demo starts Grafana, Loki, Prometheus, and a
synthetic checkout workload that emits current payment-connection failures:

```bash
export OPENAI_API_KEY="your-api-key"
make demo-up

cd examples/demo
opslens inv "$(curl -fsS http://localhost:18080/investigation-prompt)"
```

Open the provisioned
[Grafana dashboard](http://localhost:3000/d/opslens-payment-unreachable) to see
the same logs and metric. Run `make demo-down` to stop the stack, or
`make demo-reset` to stop it and remove only its Docker volumes. Docker is not a
runtime dependency of the CLI.

## Scripts and existing incidents

The interactive chat is the default on a terminal. One-shot and machine-readable
paths remain available:

```bash
opslens inv --once "payment connection refused"
kubectl logs deployment/checkout --since=10m | opslens
opslens inv --json "payment connection refused"
opslens inv --record-only < error.log
```

Resume with `opslens inv -s latest`. Start against an existing incident with
`opslens inv --incident <incident-id> "symptom"`. Use `opslens --help` and the
[advanced reference](docs/reference.md) for the complete scriptable command
surface.

## Privacy and safety

Source files remain authoritative on disk. Configuration, indexed chunks,
returned embeddings, investigation history, tool audits, incidents, issues, and
compact observations are stored under `.opslens/`. Credentials are read from
environment variables and are not written to config.

Model-backed commands send only the selected content needed for that request;
OpsLens does not upload the SQLite database or indiscriminately send the whole
project. Raw continuous telemetry remains in the observability backend. Live
tools require bounded windows and persist audited compact results rather than a
telemetry mirror.

Read the [data boundary](docs/data-boundary.md) before using sensitive project or
incident data.

## Current scope

- One operator and one project-local SQLite database.
- OpenAI is the implemented model provider.
- Exact local vector scanning is intended for small and medium indexes.
- Agent tools are read-only; remediation is never automatic.
- Catalog and Prometheus, Loki, Tempo, and Jaeger integrations are optional.
- Shared storage, additional model providers, and external issue export are not
  implemented yet.

The CLI and local workflow are MIT licensed and will remain useful without a
hosted service. Future team collaboration or managed hosting may be offered as a
separate product over documented, portable interfaces.

## Documentation

- [Investigation workflow](docs/investigation.md)
- [Investigation playbook specification](docs/playbook-spec.md)
- [Local and OpenAI data boundary](docs/data-boundary.md)
- [Advanced command and telemetry reference](docs/reference.md)

Contributions are welcome; read [CONTRIBUTING.md](CONTRIBUTING.md) before
submitting a change. Report vulnerabilities using the private process in
[SECURITY.md](SECURITY.md). The project name and branding are covered separately
in [TRADEMARKS.md](TRADEMARKS.md).

## Development

Go 1.25 or later is required:

```bash
make check
make eval-investigation
make verify-demo
make build
```

Deterministic tests use fake OpenAI and observability endpoints. A real provider
is contacted only by explicitly selected live tests.

OpsLens is available under the [MIT License](LICENSE).
