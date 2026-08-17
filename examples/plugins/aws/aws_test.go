package main

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

type recordingRunner struct {
	output json.RawMessage
	err    error
	calls  [][]string
}

func (r *recordingRunner) Run(_ context.Context, arguments []string) (json.RawMessage, error) {
	r.calls = append(r.calls, append([]string(nil), arguments...))
	return append(json.RawMessage(nil), r.output...), r.err
}

func TestAWSToolContracts(t *testing.T) {
	tools := awsTools(&recordingRunner{})
	if len(tools) != 4 {
		t.Fatalf("unexpected tool count: %d", len(tools))
	}
	seen := make(map[string]bool, len(tools))
	for _, tool := range tools {
		if seen[tool.Name] {
			t.Fatalf("duplicate tool %q", tool.Name)
		}
		seen[tool.Name] = true
		if !tool.ReadOnly || strings.TrimSpace(tool.Description) == "" || !json.Valid(tool.InputSchema) {
			t.Fatalf("invalid tool contract: %+v", tool)
		}
		var schema struct {
			Type                 string `json:"type"`
			AdditionalProperties *bool  `json:"additionalProperties"`
		}
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
			t.Fatal(err)
		}
		if schema.Type != "object" || schema.AdditionalProperties == nil || *schema.AdditionalProperties {
			t.Fatalf("tool %q does not expose a strict object schema", tool.Name)
		}
	}
}

func TestGetCallerIdentityBuildsScopedAWSCommand(t *testing.T) {
	runner := &recordingRunner{output: json.RawMessage(`{"Account":"123456789012","Arn":"arn:aws:iam::123456789012:user/reader"}`)}
	output, err := executeTool(t, runner, "get_caller_identity", `{
  "profile":"incident-reader",
  "region":"eu-west-1"
}`)
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{
		"--output", "json", "--no-cli-pager",
		"--profile", "incident-reader", "--region", "eu-west-1",
		"sts", "get-caller-identity",
	}
	if len(runner.calls) != 1 || !reflect.DeepEqual(runner.calls[0], expected) {
		t.Fatalf("unexpected AWS CLI arguments: %#v", runner.calls)
	}
	var result evidence
	if err := json.Unmarshal(output, &result); err != nil {
		t.Fatal(err)
	}
	if result.Source.Provider != "aws" || result.Source.Service != "sts" ||
		result.Source.Operation != "get-caller-identity" || result.Source.Region != "eu-west-1" ||
		!strings.Contains(string(result.Data), "123456789012") {
		t.Fatalf("unexpected evidence: %+v", result)
	}
}

func TestDescribeInstancesRequiresExplicitValidIDs(t *testing.T) {
	runner := &recordingRunner{output: json.RawMessage(`{"Reservations":[]}`)}
	_, err := executeTool(t, runner, "describe_instances", `{"region":"eu-west-1","instanceIds":[]}`)
	if err == nil || !strings.Contains(err.Error(), "between 1 and 20") {
		t.Fatalf("expected bounded instance ID error, got %v", err)
	}
	_, err = executeTool(t, runner, "describe_instances", `{"instanceIds":["--filters"]}`)
	if err == nil || !strings.Contains(err.Error(), "invalid EC2 instance ID") {
		t.Fatalf("expected invalid instance ID error, got %v", err)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("invalid calls reached AWS CLI: %#v", runner.calls)
	}
}

func TestFilterLogEventsUsesMillisecondsAndDisablesPagination(t *testing.T) {
	runner := &recordingRunner{output: json.RawMessage(`{"events":[{"message":"timeout"}]}`)}
	_, err := executeTool(t, runner, "filter_log_events", `{
  "region":"eu-west-1",
  "logGroupName":"/aws/lambda/checkout",
  "startTime":"2026-08-17T09:00:00Z",
  "endTime":"2026-08-17T10:00:00Z",
  "filterPattern":"ERROR",
  "limit":25
}`)
	if err != nil {
		t.Fatal(err)
	}
	expectedTail := []string{
		"logs", "filter-log-events",
		"--log-group-name", "/aws/lambda/checkout",
		"--start-time", "1786957200000",
		"--end-time", "1786960800000",
		"--limit", "25", "--no-paginate", "--filter-pattern", "ERROR",
	}
	call := runner.calls[0]
	if len(call) < len(expectedTail) || !reflect.DeepEqual(call[len(call)-len(expectedTail):], expectedTail) {
		t.Fatalf("unexpected CloudWatch Logs arguments: %#v", call)
	}
}

func TestFilterLogEventsRejectsWideWindowAndUnknownArguments(t *testing.T) {
	runner := &recordingRunner{output: json.RawMessage(`{}`)}
	_, err := executeTool(t, runner, "filter_log_events", `{
  "logGroupName":"service",
  "startTime":"2026-08-15T09:00:00Z",
  "endTime":"2026-08-17T10:00:00Z",
  "limit":25
}`)
	if err == nil || !strings.Contains(err.Error(), "24h0m0s") {
		t.Fatalf("expected bounded window error, got %v", err)
	}
	_, err = executeTool(t, runner, "filter_log_events", `{
  "logGroupName":"service",
  "startTime":"2026-08-17T09:00:00Z",
  "endTime":"2026-08-17T10:00:00Z",
  "limit":25,
  "command":"delete-log-group"
}`)
	if err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("expected unknown-field rejection, got %v", err)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("invalid calls reached AWS CLI: %#v", runner.calls)
	}
}

func TestMetricStatisticsEnforcesAWSDataPointLimit(t *testing.T) {
	runner := &recordingRunner{output: json.RawMessage(`{"Datapoints":[]}`)}
	_, err := executeTool(t, runner, "get_metric_statistics", `{
  "namespace":"AWS/EC2",
  "metricName":"CPUUtilization",
  "dimensions":[{"name":"InstanceId","value":"i-0123456789abcdef0"}],
  "startTime":"2026-08-16T09:00:00Z",
  "endTime":"2026-08-17T10:00:01Z",
  "periodSeconds":60,
  "statistic":"Average"
}`)
	if err == nil || !strings.Contains(err.Error(), "1,440") {
		t.Fatalf("expected data point limit error, got %v", err)
	}

	_, err = executeTool(t, runner, "get_metric_statistics", `{
  "namespace":"AWS/EC2",
  "metricName":"CPUUtilization",
  "dimensions":[{"name":"InstanceId","value":"i-0123456789abcdef0"}],
  "startTime":"2026-08-17T09:00:00Z",
  "endTime":"2026-08-17T10:00:00Z",
  "periodSeconds":300,
  "statistic":"Maximum"
}`)
	if err != nil {
		t.Fatal(err)
	}
	call := strings.Join(runner.calls[0], " ")
	if !strings.Contains(call, "cloudwatch get-metric-statistics") ||
		!strings.Contains(call, `--dimensions [{"Name":"InstanceId","Value":"i-0123456789abcdef0"}]`) {
		t.Fatalf("unexpected metric command: %s", call)
	}
}

func TestRunnerErrorsAreReturned(t *testing.T) {
	runner := &recordingRunner{err: errors.New("access denied")}
	_, err := executeTool(t, runner, "get_caller_identity", `{}`)
	if err == nil || err.Error() != "access denied" {
		t.Fatalf("unexpected runner error: %v", err)
	}
}

func executeTool(
	t *testing.T,
	runner awsRunner,
	name string,
	arguments string,
) (json.RawMessage, error) {
	t.Helper()
	for _, tool := range awsTools(runner) {
		if tool.Name == name {
			return tool.Execute(context.Background(), json.RawMessage(arguments))
		}
	}
	t.Fatalf("tool %q not found", name)
	return nil, nil
}
