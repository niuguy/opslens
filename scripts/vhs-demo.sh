#!/bin/sh
set -eu

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_dir=$(CDPATH= cd -- "$script_dir/.." && pwd)
work_root="/tmp/opslens-vhs"
opslens_bin="$repo_dir/dist/opslens"

fail() {
	echo "$1" >&2
	exit 1
}

require_binary() {
	[ -x "$opslens_bin" ] || fail "OpsLens is not built; run 'make build' first"
}

prepare_project() {
	project_name=$1
	case "$project_name" in
		onboarding-project | live-project) ;;
		*) fail "unsupported VHS project: $project_name" ;;
	esac

	target="$work_root/$project_name"
	mkdir -p "$work_root"
	rm -rf -- "$target"
	mkdir -p "$target"
	cp -R "$repo_dir/examples/demo/." "$target/"
	rm -rf -- "$target/.opslens"
}

command=${1:-}
case "$command" in
	onboarding)
	require_binary
	prepare_project onboarding-project
	echo "VHS onboarding project ready"
	;;
	live)
	require_binary
	[ -n "${OPENAI_API_KEY:-}" ] || fail "OPENAI_API_KEY is required for the live recording"
	command -v curl >/dev/null 2>&1 || fail "curl is required for the live recording"
	curl -fsS http://localhost:18080/healthz >/dev/null ||
		fail "the live demo is not ready; run 'make demo-up' first"
	prepare_project live-project
	"$opslens_bin" init "$work_root/live-project" >/dev/null
	(
		cd "$work_root/live-project"
		"$opslens_bin" playbook validate playbooks >/dev/null
		"$opslens_bin" catalog build >/dev/null
		"$opslens_bin" catalog import-prometheus observability/payment.rules.yml \
			--service shop/checkout >/dev/null
		"$opslens_bin" ingest playbooks --no-embeddings >/dev/null
	)
	echo "VHS live project ready"
	;;
	*)
	echo "usage: $0 {onboarding|live}" >&2
	exit 2
	;;
esac
