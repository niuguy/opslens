# Release process

OpsLens v0.1 uses GitHub Actions and a repository-owned Go packaging tool.
The public module is `github.com/niuguy/opslens`, and the project is released
under the MIT License. The public `github.com/niuguy/opslens` repository and
`niuguy/homebrew-tap` published `v0.1.0` on 2026-07-31. This document is the
repeatable process for subsequent releases.

The packaging tool checks the confirmed module against `go.mod` and refuses to
run without `LICENSE`.

## Required preflight

1. Confirm the GitHub repository visibility matches the intended release and the
   local `origin` points to `github.com/niuguy/opslens`.
2. Run the deterministic verification baseline:

   ```bash
   make fmt-check
   go vet ./...
   go test ./...
   make eval-investigation
   make verify-demo
   ```

3. In a terminal, verify `opslens --help`, `opslens doctor`, and `opslens stats`
   use the inline OpsLens presentation. Verify redirected output remains plain:

   ```bash
   opslens stats > /tmp/opslens-stats.txt
   ```

4. Run one manual real-OpenAI investigation and record the model and outcome
   separately from deterministic CI:

   ```bash
   export OPENAI_API_KEY="your-api-key"
   make build

   project="$(mktemp -d)"
   cp -R examples/demo/. "$project/"
   ./dist/opslens init "$project"
   cd "$project"
   /path/to/opslens/dist/opslens ingest runbooks
   /path/to/opslens/dist/opslens inv \
     "checkout cannot reach payment: connection refused"
   ```

The final command opens the investigation chat. Ask at least one follow-up, then
enter `/exit`. The answers should cite ingested evidence, identify
payment-service reachability or `PAYMENT_SERVICE_ADDR`, distinguish hypotheses
from observations, and avoid creating an incident or issue without
`inv resolve`. Use `--once` when validating the non-interactive one-turn path.

The current release record already includes a real OpenAI investigation and
durable follow-up from 2026-07-26, plus an OpenAI/Grafana-proxied Loki
investigation from 2026-07-27. A freshly built binary repeated the isolated real
OpenAI acceptance after agent-loop hardening on 2026-07-28 using
`gpt-5.6-terra`; it completed in two turns with one successful runbook search
and durable session history. The interactive terminal candidate was then tested
against the same real model in a clean project: the initial prompt and a DNS
follow-up both completed in one chat, six local retrieval executions were
audited under their two distinct run IDs, and `/exit` preserved the active
session. Repeat the acceptance on the final candidate if model, agent,
retrieval, or provider code changes after that run.

## Version metadata

Release binaries inject:

- Version, such as `v0.1.0`.
- Full or abbreviated source commit.
- RFC3339 build date, normally the commit timestamp.

Verify it with:

```bash
opslens --version
```

Expected shape:

```text
opslens v0.1.0 (commit=<commit>, built=<RFC3339 timestamp>)
```

Development builds report `dev` while retaining available commit/date metadata.

## Build release artifacts locally

Use an empty output directory and explicitly confirm the public module:

```bash
make package-release \
  VERSION=v0.1.0 \
  PUBLIC_MODULE=github.com/niuguy/opslens
```

The packaging tool:

- Validates semantic version, commit, RFC3339 date, module identity, README, and
  license.
- Refuses to overwrite a nonempty output directory.
- Cross-compiles with `CGO_ENABLED=0` for:
  - macOS amd64 and arm64
  - Linux amd64 and arm64
  - Windows amd64 and arm64
- Creates deterministic `.tar.gz` archives for macOS/Linux and `.zip` archives
  for Windows.
- Includes `opslens` or `opslens.exe`, `README.md`, and `LICENSE`.
- Writes sorted SHA-256 values to `dist/release/checksums.txt`.
- Executes the native target and verifies version, commit, and build date.

Use a different empty directory when repeating a package run:

```bash
go run ./scripts/release \
  -version v0.1.0 \
  -commit "$(git rev-parse HEAD)" \
  -build-date "$(git show -s --format=%cI HEAD)" \
  -module github.com/niuguy/opslens \
  -output /tmp/opslens-release
```

## CI and publication

`.github/workflows/ci.yml` runs formatting checks, vet, all unit/integration/E2E
tests, deterministic investigation evaluation, demo verification, a native
CGo-free build, and all six cross-compilation targets.

`.github/workflows/release.yml` runs on a `v*` tag. It repeats the release
verification, derives module identity from the GitHub repository, builds all
archives, verifies checksums and the Linux binary metadata, and publishes the
tag through GitHub Releases.

After the preflight passes, choose a new semantic version; published tags are
immutable:

```bash
version=v0.1.1
git tag -a "$version" -m "OpsLens $version"
git push origin "$version"
```

## Homebrew publication

The release packager writes `opslens.rb` from the same architecture-specific
archives and SHA-256 values uploaded to GitHub Releases. The public
`niuguy/homebrew-tap` repository copies that generated formula into
`Formula/opslens.rb`, after which users install with:

```bash
brew install niuguy/tap/opslens
```

The tap's update workflow reads only the latest public GitHub Release and uses
its own repository-scoped `GITHUB_TOKEN`; the OpsLens repository does not need a
cross-repository personal access token. For a release, publish the GitHub
Release first, dispatch the tap update, then run:

```bash
brew update
brew reinstall niuguy/tap/opslens
brew test niuguy/tap/opslens
opslens --version
```

Release signing, SBOMs, attestations, and submission to `homebrew/core` remain
future work. Keep the third-party tap until OpsLens meets Homebrew's public
notability and maintenance requirements.
