# OpsLens

OpsLens is a local-first CLI that turns project documentation and selected source
files into searchable operational evidence. The MVP ships as one Go binary and
stores its index in a project-local SQLite database.

The first release uses:

- SQLite for documents, chunks, incidents, and telemetry summaries.
- SQLite FTS5 for lexical search.
- Exact cosine vector search in Go for small and medium local indexes.
- Reciprocal-rank fusion for hybrid search.
- OpenAI embeddings and Responses APIs for optional semantic search and cited
  answers.

The storage and retrieval interfaces are intentionally separated so a MongoDB
backend can be added in phase two without changing the CLI or ingestion model.

## Status

This is an MVP. It supports a complete local document RAG path, but it does not
yet capture live telemetry or run fault-injection scenarios. Those are the next
vertical slice after validating retrieval on real repositories.

## Build

Go 1.25 or later is required.

```bash
make build
./dist/opslens --help
```

The current implementation uses the CGo-free `modernc.org/sqlite` driver, so the
resulting executable does not require a system SQLite installation.

## Quick start

Initialize OpsLens inside an existing project:

```bash
cd /path/to/project
/path/to/opslens init
```

For a lexical-only first run:

```bash
opslens ingest --no-embeddings
opslens search --mode lexical "payment connection refused"
opslens stats
```

For hybrid retrieval and answers, provide an OpenAI API key:

```bash
export OPENAI_API_KEY="your-api-key"
opslens doctor
opslens ingest
opslens search "payment service unreachable"
opslens ask "What should I inspect when checkout cannot reach payment?"
```

Configuration is written to `.opslens/config.json`. The database defaults to
`.opslens/opslens.db`; add `.opslens/` to the project's `.gitignore`.
The configuration stores only the API-key environment-variable name. OpsLens
does not write the key to disk.

## Verify with the demo project

The repository contains a small checkout/payment sample and a smoke test that
builds a new binary, initializes a clean project, ingests the sample, and verifies
that FTS5 retrieves the correct runbook.

```bash
make verify-demo
```

This path deliberately uses `--no-embeddings`, so it is deterministic and does
not require an API key. HTTP tests use a fake OpenAI transport, while focused
tests cover vector and hybrid behaviour.

## Commands

```text
opslens init [directory]       Create config, database, and schema
opslens doctor                 Check SQLite, OpenAI credentials, and model access
opslens ingest [path]          Incrementally ingest supported files
opslens search <query>         Run lexical, vector, or hybrid retrieval
opslens ask <question>         Generate a cited answer through the OpenAI API
opslens stats                  Display index size and embedding coverage
```

Useful options:

```bash
opslens ingest --no-embeddings
opslens search --mode lexical --json "exact error text"
opslens search --mode vector --limit 10 "semantic description"
opslens search --mode hybrid --full "checkout payment failure"
```

## What gets indexed

OpsLens currently accepts common documentation, configuration, infrastructure,
and source-code extensions. It skips large or binary files and excludes common
generated/dependency directories such as `.git`, `node_modules`, `vendor`,
`dist`, `build`, and `target`.

Indexing is content-hash based. Unchanged files do not get re-chunked or
re-embedded. The original source remains authoritative; search results retain the
file and line range needed for citations.

## OpenAI data boundary

The index and source-of-truth files remain local. When embeddings are enabled,
selected chunks are sent to the configured OpenAI embeddings endpoint. The
`ask` command sends the retrieved evidence and question to the OpenAI Responses
API with response storage disabled. Use `--no-embeddings` and lexical search if
the project must remain entirely offline.

## Data policy

Do not ingest continuous raw logs into the durable evidence index. The intended
telemetry design is:

1. Query the existing observability backend for a bounded incident window.
2. Group duplicate errors and select representative traces.
3. Persist a compact telemetry snapshot and source links in SQLite.
4. Vector-index the summary, not every event.
5. Expire any temporary raw events with a short retention period.

## Development

```bash
make check
make test-integration
make test-e2e
make verify-demo
```

The integration suite runs the Cobra commands in-process against SQLite and a
deterministic fake OpenAI HTTP server. The end-to-end suite builds the real
binary and verifies `init`, `doctor`, incremental ingestion, hybrid search, and
cited answers through the same fake API. Neither suite makes billable OpenAI
requests.

See [docs/architecture.md](docs/architecture.md) for package boundaries and the
MongoDB phase-two plan.
