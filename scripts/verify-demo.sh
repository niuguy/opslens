#!/bin/sh
set -eu

repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
tmp_dir=$(mktemp -d)
trap 'rm -rf "$tmp_dir"' EXIT

mkdir -p "$tmp_dir/project"
cp -R "$repo_dir/examples/demo/." "$tmp_dir/project/"

go build -o "$tmp_dir/opslens" "$repo_dir/cmd/opslens"
"$tmp_dir/opslens" init "$tmp_dir/project"
cd "$tmp_dir/project"
"$tmp_dir/opslens" catalog build
"$tmp_dir/opslens" catalog list --json > "$tmp_dir/catalog.json"
grep -q 'checkout_payment_failures_total' "$tmp_dir/catalog.json"
"$tmp_dir/opslens" ingest --no-embeddings
"$tmp_dir/opslens" stats
"$tmp_dir/opslens" search --mode lexical --json "payment service unreachable" > "$tmp_dir/results.json"
grep -q 'payment-unreachable.md' "$tmp_dir/results.json"

echo "demo verification passed"
