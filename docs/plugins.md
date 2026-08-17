# OpsLens plugin architecture

Status: `v1alpha1` local plugin foundation.

OpsLens integrations can be supplied by trusted external executables instead
of being compiled into the core binary. A plugin implements MCP over standard
input and output, publishes strict read-only tools, and is described by a
versioned manifest. The host remains responsible for discovery, namespacing,
limits, auditing, and deciding which plugins a project may use.

## Trust and execution model

Plugins are executable code with the same operating-system permissions as the
OpsLens process. The manifest policy limits what OpsLens exposes to a model; it
is not an operating-system sandbox.

OpsLens therefore does not discover or execute manifests merely because they
exist in a repository. An operator must explicitly register a manifest. The
user-level registry records SHA-256 hashes of both the manifest and resolved
executable. A project can then enable the trusted plugin by ID. Changed files
must be reviewed and registered again before execution.

The first implementation supports only local MCP stdio executables and
read-only tools. Remote installation, a public registry, write-capable tools,
and automatic project trust are deliberately excluded.

## Manifest

Manifests follow
[`schemas/opslens-plugin-v1alpha1.schema.json`](../schemas/opslens-plugin-v1alpha1.schema.json).
Each manifest declares:

- A stable plugin name and version.
- The MCP stdio executable, arguments, and optional working directory.
- Environment variable names the executable may inherit.
- An explicit tool allowlist.
- Capabilities used for future tool routing.
- Startup, call, and output limits.

Manifests are configuration, not secret storage. Credentials should remain in
the provider's normal credential store or an explicitly approved inherited
environment variable.

Each MCP tool must set `readOnlyHint=true` and `destructiveHint=false`, provide
a non-empty description, and use an object input schema with
`additionalProperties=false`. OpsLens exposes it to models as
`<plugin>__<tool>` to prevent collisions.

Go plugin authors can use the public [`sdk/plugin`](../sdk/plugin/README.md)
package to serve the protocol. A plugin executable must reserve stdout for MCP
messages and write operational logs to stderr. The executable can otherwise be
implemented in any language with an MCP stdio server.

Tool calls should return JSON through MCP `structuredContent`. A single text
content block containing JSON is accepted for compatibility. Results remain
subject to the plugin output limit and the global investigation tool limit.
They are written to the existing audit trajectory and sent to the configured
model provider on the next turn.

## Operator workflow

```bash
opslens plugin validate ./plugin.json
opslens plugin add ./plugin.json
opslens plugin inspect example
opslens plugin doctor example
opslens plugin enable example
opslens plugin list
```

`inspect` accepts several plugin names or `--all`; it never starts plugin
processes. `doctor` performs the MCP handshake and validates discovered tools.

## Repository strategy

The core repository owns the manifest schema, host implementation,
conformance tests, a small example, and a development-stage
[AWS CLI reference plugin](../examples/plugins/aws/README.md). The examples use
the public `github.com/niuguy/opslens/sdk/plugin` Go package; plugins in other
languages can implement the MCP contract directly. Once the contract
stabilizes, official integrations can live in an optional plugin monorepo and
third-party plugins can live anywhere. A future registry should contain signed
release metadata and checksums rather than requiring all source code in one
repository.

## Next phases

1. Add capability-aware tool routing when enabled plugin tools become numerous.
2. Publish language-neutral conformance fixtures and small SDK helpers.
3. Add signed artifact installation and registry metadata.
4. Design a separate, human-approved contract before allowing write tools.
5. Evaluate optional OS or container sandboxing for higher-risk deployments.
