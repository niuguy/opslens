# Checkout Platform

The demo contains a checkout service and a payment service. Checkout calls the
payment service over gRPC at the address configured by `PAYMENT_SERVICE_ADDR`.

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

With `.opslens/config.json` pointed at a Prometheus-compatible endpoint, capture
the cataloged metric query over a bounded window:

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
