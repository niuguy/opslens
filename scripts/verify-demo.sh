#!/bin/sh
set -eu

repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
tmp_dir=$(mktemp -d)
trap 'rm -rf "$tmp_dir"' EXIT

mkdir -p "$tmp_dir/project"
cp -R "$repo_dir/examples/demo/." "$tmp_dir/project/"
# A developer may have initialized the in-place live demo. Its ignored local
# state is not part of the fixture copied into this disposable project.
rm -rf "$tmp_dir/project/.opslens"

go build -o "$tmp_dir/opslens" "$repo_dir/cmd/opslens"
"$tmp_dir/opslens" init "$tmp_dir/project"
cd "$tmp_dir/project"
"$tmp_dir/opslens" playbook validate playbooks
"$tmp_dir/opslens" catalog build
"$tmp_dir/opslens" catalog import-prometheus observability/payment.rules.yml \
  --service shop/checkout
"$tmp_dir/opslens" catalog list --json > "$tmp_dir/catalog.json"
grep -q 'checkout_payment_failures_total' "$tmp_dir/catalog.json"
grep -q 'CheckoutPaymentFailuresHigh' "$tmp_dir/catalog.json"
"$tmp_dir/opslens" search \
  --mode lexical \
  --evidence-kind query \
  --service shop/checkout \
  --json \
  CheckoutPaymentFailuresHigh > "$tmp_dir/query-search.json"
grep -q '"evidenceKind": "query"' "$tmp_dir/query-search.json"
"$tmp_dir/opslens" telemetry replay incident.jsonl \
  --service shop/checkout \
  --start 2026-07-26T09:00:00Z \
  --end 2026-07-26T09:01:00Z \
  --id demo-capture
"$tmp_dir/opslens" telemetry show demo-capture --json > "$tmp_dir/observation.json"
grep -q '"sampleCount": 2' "$tmp_dir/observation.json"
"$tmp_dir/opslens" search \
  --mode lexical \
  --evidence-kind observation \
  --service shop/checkout \
  --json \
  checkout_payment_failures_total > "$tmp_dir/observation-search.json"
grep -q '"evidenceKind": "observation"' "$tmp_dir/observation-search.json"
"$tmp_dir/opslens" ingest --no-embeddings
"$tmp_dir/opslens" catalog list --json > "$tmp_dir/catalog-after-playbook.json"
grep -q 'playbook-payment-errors' "$tmp_dir/catalog-after-playbook.json"
grep -q 'playbook-payment-failure-rate' "$tmp_dir/catalog-after-playbook.json"
"$tmp_dir/opslens" stats
"$tmp_dir/opslens" search --mode lexical --json "payment service unreachable" > "$tmp_dir/results.json"
grep -q 'payment-unreachable.opslens-playbook.yaml' "$tmp_dir/results.json"

echo "demo verification passed"
