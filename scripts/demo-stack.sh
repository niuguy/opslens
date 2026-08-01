#!/bin/sh
set -eu

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_dir=$(CDPATH= cd -- "$script_dir/.." && pwd)
demo_dir="$repo_dir/examples/demo"
compose_file="$demo_dir/compose.yaml"

compose() {
	docker compose -f "$compose_file" "$@"
}

require_command() {
	if ! command -v "$1" >/dev/null 2>&1; then
		echo "missing required command: $1" >&2
		exit 1
	fi
}

resolve_opslens() {
	if [ -n "${OPSLENS_BIN:-}" ]; then
		if [ ! -x "$OPSLENS_BIN" ]; then
			echo "OPSLENS_BIN is not executable: $OPSLENS_BIN" >&2
			exit 1
		fi
		case "$OPSLENS_BIN" in
			/*) opslens_bin=$OPSLENS_BIN ;;
			*) opslens_bin=$(CDPATH= cd -- "$(dirname -- "$OPSLENS_BIN")" && pwd)/$(basename -- "$OPSLENS_BIN") ;;
		esac
	elif [ -x "$repo_dir/dist/opslens" ]; then
		opslens_bin="$repo_dir/dist/opslens"
	elif command -v opslens >/dev/null 2>&1; then
		opslens_bin=$(command -v opslens)
	else
		echo "opslens is not installed; run 'make build' or 'brew install niuguy/tap/opslens'" >&2
		exit 1
	fi
}

wait_for_url() {
	name=$1
	url=$2
	attempt=0
	while [ "$attempt" -lt 90 ]; do
		if curl -fsS "$url" >/dev/null 2>&1; then
			return 0
		fi
		attempt=$((attempt + 1))
		sleep 1
	done
	echo "$name did not become ready: $url" >&2
	compose ps >&2
	return 1
}

wait_for_evidence() {
	attempt=0
	while [ "$attempt" -lt 60 ]; do
		loki_values=$(curl -fsSG 'http://localhost:3100/loki/api/v1/label/service_name/values' 2>/dev/null || true)
		prometheus_result=$(curl -fsSG 'http://localhost:9090/api/v1/query' \
			--data-urlencode 'query=checkout_payment_failures_total' 2>/dev/null || true)
		if printf '%s' "$loki_values" | grep -q 'checkout' &&
			printf '%s' "$prometheus_result" | grep -q 'checkout_payment_failures_total'; then
			return 0
		fi
		attempt=$((attempt + 1))
		sleep 1
	done
	echo "the monitoring services are ready, but synthetic evidence was not observable" >&2
	compose logs --tail=50 incident-generator prometheus loki >&2
	return 1
}

wait_for_stack() {
	wait_for_url Loki http://localhost:3100/ready
	wait_for_url Prometheus http://localhost:9090/-/ready
	wait_for_url Grafana http://localhost:3000/api/health
	wait_for_url incident-generator http://localhost:18080/healthz
	wait_for_evidence
}

prepare_opslens() {
	resolve_opslens
	if [ ! -f "$demo_dir/.opslens/config.json" ]; then
		"$opslens_bin" init "$demo_dir"
	fi
	(
		cd "$demo_dir"
		"$opslens_bin" playbook validate playbooks
		"$opslens_bin" catalog build
		"$opslens_bin" catalog import-prometheus observability/payment.rules.yml --service shop/checkout
		"$opslens_bin" ingest playbooks --no-embeddings
	)
}

print_ready() {
	cat <<EOF

OpsLens live incident demo is ready.

  Grafana:    http://localhost:3000/d/opslens-payment-unreachable
  Prometheus: http://localhost:9090
  Loki:       http://localhost:3100

Run the investigation agent:

  cd $demo_dir
  opslens inv "\$(curl -fsS http://localhost:18080/investigation-prompt)"

Stop services with 'make demo-down'. Remove services and demo volumes with
'make demo-reset'.
EOF
}

command=${1:-help}
case "$command" in
	up)
		require_command docker
		require_command curl
		resolve_opslens
		docker info >/dev/null
		compose config --quiet
		compose up --detach --build
		wait_for_stack
		prepare_opslens
		print_ready
		;;
	wait)
		require_command docker
		require_command curl
		wait_for_stack
		;;
	status)
		require_command docker
		compose ps
		if command -v curl >/dev/null 2>&1; then
			curl -fsS http://localhost:18080/scenario || true
		fi
		;;
	prompt)
		require_command curl
		curl -fsS http://localhost:18080/investigation-prompt
		echo
		;;
	down)
		require_command docker
		compose down --remove-orphans
		;;
	reset)
		require_command docker
		compose down --volumes --remove-orphans
		;;
	*)
		echo "usage: $0 {up|wait|status|prompt|down|reset}" >&2
		exit 2
		;;
esac
