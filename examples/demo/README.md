# Checkout Platform

The demo contains a checkout service and a payment service. Checkout calls the
payment service over gRPC at the address configured by `PAYMENT_SERVICE_ADDR`.

## Run a live investigation

From the repository root, start the local monitoring stack and prepare the demo
catalog and playbook:

```bash
export OPENAI_API_KEY="your-api-key"
make demo-up
```

This starts pinned Grafana, Loki, and Prometheus containers plus a small
synthetic incident generator. The generator continuously publishes fresh
checkout payment-connection failures to Loki and exposes the corresponding
Prometheus counter. Then run the interactive agent against the exact current
incident window:

```bash
cd examples/demo
opslens inv "$(curl -fsS http://localhost:18080/investigation-prompt)"
```

The agent should search the catalog, execute the checked-in bounded LogQL and
PromQL queries, correlate `connection refused` log evidence with the checkout
failure rate, and clearly separate evidence from hypotheses. It will not create
an incident or remediation issue unless you later choose an outcome with
`opslens inv resolve`.

Inspect the same evidence in the provisioned interfaces:

- Grafana dashboard: <http://localhost:3000/d/opslens-payment-unreachable>
- Prometheus: <http://localhost:9090>
- Loki: <http://localhost:3100>

Useful lifecycle commands from the repository root are:

```bash
make demo-status
make demo-down
make demo-reset  # also removes the demo's Grafana and Prometheus volumes
```

All published ports bind to loopback. The stack is optional and does not change
the local-first CLI architecture: raw generated events remain in Loki, while
OpsLens keeps only its normal local session/audit data and sends bounded tool
results to the configured model during investigation.

## Record the terminal demo

The checked-in [VHS tapes](tapes) keep the public walkthrough reproducible. The
first tape is deterministic and does not need Docker or an API key:

```bash
brew install vhs
make demo-tapes-validate
make demo-tape-onboarding
```

It records project initialization, the one-column `/` command palette, local
index statistics, and confirmed lexical-only playbook ingestion. GIF, MP4, and
a command-palette still are written to the ignored `dist/vhs/` directory.

The live tape uses the same Grafana, Loki, Prometheus, and OpenAI path as a real
investigation. It is deliberately separate because it starts Docker services
and makes billable model calls:

```bash
export OPENAI_API_KEY="your-api-key"
make demo-tape-live
make demo-down
```

To regenerate the shorter recording embedded in the repository README:

```bash
export OPENAI_API_KEY="your-api-key"
make demo-tape-readme
```

The key is inherited by the recording process; it is never written into a tape
or typed on screen. Hidden setup creates a disposable project under
`/tmp/opslens-vhs/` so recording does not change the checked-in demo state or
add copied packages to repository-wide Go checks.

## Failure behaviour

When the payment service is unreachable, checkout records a `payment connection
failed` error and returns `UNAVAILABLE` to the frontend. Operators should verify
the configured payment address and confirm that the payment process is healthy.

Do not retry indefinitely. Checkout uses three attempts with exponential backoff.

`playbooks/payment-unreachable.opslens-playbook.yaml` is a portable structured
investigation playbook. It declares exact triggers, evidence requests, ordered
diagnostic steps, and human-approved mitigations with validation and rollback.
Validate and ingest it with:

```bash
opslens playbook validate playbooks
opslens ingest playbooks --no-embeddings
```

Ingestion keeps the playbook searchable and reconciles its embedded PromQL and
LogQL into the same read-only query catalog used by the investigation agent.

`opslens.catalog.json` separately declares the checkout and payment services and
their explicit log, metric, and span signals.
`observability/payment.rules.yml` adds a checked-in alert and recording rule.
Build and inspect these optional sources with:

```bash
opslens catalog build
opslens catalog import-prometheus observability/payment.rules.yml \
  --service shop/checkout
opslens catalog list
opslens catalog list --language promql
opslens search --mode lexical --evidence-kind query \
  CheckoutPaymentFailuresHigh
opslens search --mode lexical --evidence-kind query \
  playbook-payment-errors
```

With `.opslens/config.json` pointed at compatible endpoints, capture cataloged
queries over a bounded window. The timestamps below are illustrative; for the
live stack, use the current window printed by
`curl http://localhost:18080/scenario`:

```bash
opslens telemetry query-prometheus \
  --query checkout_payment_failures_total \
  --service shop/checkout \
  --start 2026-07-26T09:00:00Z \
  --end 2026-07-26T09:10:00Z \
  --step 30s

opslens telemetry query-loki \
  --query payment_request_failed \
  --service shop/checkout \
  --start 2026-07-26T09:00:00Z \
  --end 2026-07-26T09:10:00Z \
  --limit 1000
```

`incident.jsonl` is a deterministic bounded telemetry replay fixture. It contains
duplicate checkout error logs and payment-failure metric samples. Capture only
the compact observation:

```bash
opslens telemetry replay incident.jsonl \
  --service shop/checkout \
  --start 2026-07-26T09:00:00Z \
  --end 2026-07-26T09:01:00Z \
  --id demo-capture
opslens telemetry show demo-capture
```
