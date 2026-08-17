# Example OpsLens plugin

Build and register the reference plugin from the repository root:

```bash
go build -o examples/plugins/example/opslens-plugin-example ./examples/plugins/example
opslens plugin validate examples/plugins/example/plugin.json
opslens plugin add examples/plugins/example/plugin.json
opslens plugin doctor example
opslens plugin enable example
```

The generated binary is intentionally not checked in.
