# Example OpsLens plugin

The example uses the public `github.com/niuguy/opslens/sdk/plugin` Go package.
External plugins can import that package without depending on OpsLens internal
packages, or implement the documented MCP stdio contract in another language.

Build and register the reference plugin from the repository root:

```bash
go build -o examples/plugins/example/opslens-plugin-example ./examples/plugins/example
opslens plugin validate examples/plugins/example/plugin.json
opslens plugin add examples/plugins/example/plugin.json
opslens plugin doctor example
opslens plugin enable example
```

The generated binary is intentionally not checked in.
