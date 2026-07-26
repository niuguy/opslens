# Checkout Platform

The demo contains a checkout service and a payment service. Checkout calls the
payment service over gRPC at the address configured by `PAYMENT_SERVICE_ADDR`.

## Failure behaviour

When the payment service is unreachable, checkout records a `payment connection
failed` error and returns `UNAVAILABLE` to the frontend. Operators should verify
the configured payment address and confirm that the payment process is healthy.

Do not retry indefinitely. Checkout uses three attempts with exponential backoff.

`opslens.catalog.json` declares the checkout and payment services plus their
explicit log, metric, and span signals. Build and inspect it with:

```bash
opslens catalog build
opslens catalog list
```
