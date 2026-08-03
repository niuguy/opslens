# Contributing to OpsLens

Thanks for helping improve OpsLens. Keep changes focused on its local-first
incident investigation workflow and preserve safe, evidence-grounded behavior.

## Before starting

- Search existing issues before opening a new one.
- Open an issue before a large feature or architectural change.
- Do not include customer data, credentials, private logs, or proprietary
  runbooks in issues, tests, screenshots, or recordings.
- Keep raw continuous telemetry in its source system. Tests should use bounded,
  synthetic fixtures.

## Development

Go 1.25 or later is required.

```bash
make check
make eval-investigation
make verify-demo
```

For changes affecting the built CLI or terminal interface, also run:

```bash
make test-e2e
make build
./dist/opslens --help
```

For changes under `web/`, install the pinned frontend dependencies and rebuild
the React assets embedded in the Go binary:

```bash
make web-install
make web-build
```

Commit the generated files under `internal/webui/assets/` with the source
change. Node is not required to build or run OpsLens from those embedded assets.

Tests must not contact a real model or observability provider unless they are
explicitly opt-in. Prefer deterministic fake transports and sanitized fixtures.

## Pull requests

- Explain the operator problem and the resulting behavior.
- Add focused tests for behavior changes.
- Preserve unrelated work and avoid broad mechanical rewrites.
- Update user documentation when commands or data boundaries change.
- Keep agent tools read-only unless a separately reviewed design introduces
  explicit user authorization.

By submitting a contribution, you agree that it is licensed under the repository's
[MIT License](LICENSE).
