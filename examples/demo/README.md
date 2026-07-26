# Checkout Platform

The demo contains a checkout service and a payment service. Checkout calls the
payment service over gRPC at the address configured by `PAYMENT_SERVICE_ADDR`.

## Failure behaviour

When the payment service is unreachable, checkout records a `payment connection
failed` error and returns `UNAVAILABLE` to the frontend. Operators should verify
the configured payment address and confirm that the payment process is healthy.

Do not retry indefinitely. Checkout uses three attempts with exponential backoff.

`opslens.catalog.json` declares the checkout and payment services, their explicit
log, metric, and span signals, and reusable PromQL/LogQL investigation queries.
`observability/payment.rules.yml` adds a checked-in alert and recording rule.
Build and inspect both sources with:

```bash
opslens catalog build
opslens catalog import-prometheus observability/payment.rules.yml \
  --service shop/checkout
opslens catalog list
opslens catalog list --language promql
opslens search --mode lexical --evidence-kind query \
  CheckoutPaymentFailuresHigh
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
