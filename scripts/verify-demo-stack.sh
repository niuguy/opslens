#!/bin/sh
set -eu

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_dir=$(CDPATH= cd -- "$script_dir/.." && pwd)
demo_dir="$repo_dir/examples/demo"
opslens_bin=${OPSLENS_BIN:-$repo_dir/dist/opslens}

cleanup() {
	OPSLENS_BIN="$opslens_bin" sh "$script_dir/demo-stack.sh" reset >/dev/null 2>&1 || true
}
trap cleanup EXIT INT TERM

OPSLENS_BIN="$opslens_bin" sh "$script_dir/demo-stack.sh" up

# Give Prometheus enough samples to calculate a rate over the live counter.
attempt=0
while [ "$attempt" -lt 20 ]; do
	scenario=$(curl -fsS http://localhost:18080/scenario)
	failures=$(printf '%s' "$scenario" | sed -n 's/.*"failures":\([0-9][0-9]*\).*/\1/p')
	if [ -n "$failures" ] && [ "$failures" -ge 5 ]; then
		break
	fi
	attempt=$((attempt + 1))
	sleep 1
done

scenario=$(curl -fsS http://localhost:18080/scenario)
start=$(printf '%s' "$scenario" | sed -n 's/.*"startedAt":"\([^"]*\)".*/\1/p')
end=$(printf '%s' "$scenario" | sed -n 's/.*"currentTime":"\([^"]*\)".*/\1/p')
if [ -z "$start" ] || [ -z "$end" ]; then
	echo "could not read the synthetic incident window: $scenario" >&2
	exit 1
fi

cd "$demo_dir"
loki_output=$("$opslens_bin" telemetry query-loki \
	--query payment_request_failed \
	--service shop/checkout \
	--start "$start" \
	--end "$end" \
	--limit 100 \
	--id demo-live-loki \
	--json)
printf '%s' "$loki_output" | grep -q 'connection refused'
printf '%s' "$loki_output" | grep -q 'payment_request_failed'

prometheus_output=$("$opslens_bin" telemetry query-prometheus \
	--query checkout_payment_failures_total \
	--service shop/checkout \
	--start "$start" \
	--end "$end" \
	--step 2s \
	--id demo-live-prometheus \
	--json)
printf '%s' "$prometheus_output" | grep -q 'checkout_payment_failures_total'

attempt=0
while [ "$attempt" -lt 30 ]; do
	alerts=$(curl -fsS http://localhost:9090/api/v1/alerts 2>/dev/null || true)
	if printf '%s' "$alerts" | grep -q 'CheckoutPaymentFailuresHigh' &&
		printf '%s' "$alerts" | grep -q '"state":"firing"'; then
		break
	fi
	attempt=$((attempt + 1))
	sleep 1
done
if [ "$attempt" -ge 30 ]; then
	echo "the synthetic CheckoutPaymentFailuresHigh alert did not fire" >&2
	exit 1
fi

grafana_loki=$(curl -fsSG \
	'http://localhost:3000/api/datasources/proxy/uid/local-loki/loki/api/v1/query_range' \
	--data-urlencode 'query={service_name="checkout"} |= "payment request failed"' \
	--data-urlencode 'limit=10')
printf '%s' "$grafana_loki" | grep -q 'connection refused'

echo "live demo stack verification passed"
