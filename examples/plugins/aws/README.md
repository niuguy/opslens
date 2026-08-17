# AWS CLI OpsLens plugin

This development-stage reference plugin collects bounded, read-only evidence
through AWS CLI v2. It deliberately exposes specific AWS read operations rather
than an arbitrary command passthrough:

- Caller account and ARN through STS.
- Details for up to 20 explicit EC2 instance IDs.
- Up to 100 CloudWatch log events from a window no longer than 24 hours.
- One CloudWatch metric series with at most 1,440 requested data points.

Build and register it from the repository root:

```bash
go build -o examples/plugins/aws/opslens-plugin-aws ./examples/plugins/aws
opslens plugin validate examples/plugins/aws/plugin.json
opslens plugin add examples/plugins/aws/plugin.json
opslens plugin doctor aws
opslens plugin enable aws
```

The `aws` executable must be on `PATH`. The manifest allows the plugin to
inherit standard AWS profile, environment-credential, web-identity, and config
variables. It does not store credentials. Prefer a dedicated investigation
role with only the read permissions needed by the enabled tools.

CloudWatch logs can contain sensitive application data. The selected evidence
is returned to OpsLens, persisted in the investigation audit trail, and sent to
the configured model provider. Review the project data boundary before use.

Example investigation:

```bash
opslens inv "Inspect EC2 instance i-0123456789abcdef0 in eu-west-1 and check its CPU metric for the last hour"
```
