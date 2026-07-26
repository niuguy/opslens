# Payment service unreachable

Symptoms include failed checkout requests, gRPC `UNAVAILABLE`, and connection
refused errors for the payment service.

## Diagnosis

1. Confirm the payment service process is healthy.
2. Inspect `PAYMENT_SERVICE_ADDR` in the checkout environment.
3. Compare the address with the service-discovery name and port.
4. Inspect a representative trace to verify the failing downstream span.

## Recovery

Restore the payment service or correct `PAYMENT_SERVICE_ADDR`. Confirm successful
test purchases before resolving the incident.
