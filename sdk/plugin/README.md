# OpsLens Go plugin SDK

This package is the small public surface needed to serve an OpsLens plugin over
MCP stdio. It can be imported from a separate Go module:

```go
server := plugin.NewServer("my-plugin", "0.1.0", []plugin.Tool{
    {
        Name:        "inspect_service",
        Description: "Return read-only service evidence.",
        InputSchema: json.RawMessage(`{
          "type":"object",
          "properties":{"service":{"type":"string"}},
          "required":["service"],
          "additionalProperties":false
        }`),
        ReadOnly: true,
        Execute: inspectService,
    },
})
err := server.Serve(context.Background(), os.Stdin, os.Stdout, os.Stderr)
```

The executable must log only to stderr because stdout is reserved for MCP
JSON-RPC messages. See the [plugin architecture](../../docs/plugins.md) for the
manifest, trust, schema, result, and process-limit contracts.
