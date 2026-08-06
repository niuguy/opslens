package investigation

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestKubernetesTool_Definition(t *testing.T) {
	tool := NewKubernetesTool()
	def := tool.Definition()
	if def.Name != "query_kubernetes" {
		t.Errorf("expected name query_kubernetes, got %q", def.Name)
	}
	if !strings.Contains(def.Description, "Kubernetes API") {
		t.Errorf("description should mention Kubernetes: %q", def.Description)
	}
	if len(def.InputSchema) == 0 || !json.Valid(def.InputSchema) {
		t.Error("input schema should be valid JSON")
	}
}

func TestKubernetesTool_SideEffect(t *testing.T) {
	tool := NewKubernetesTool()
	if tool.SideEffect() != "read" {
		t.Errorf("expected read side effect, got %q", tool.SideEffect())
	}
}

func TestKubernetesTool_Execute_InvalidArguments(t *testing.T) {
	tool := NewKubernetesTool()
	_, err := tool.Execute(nil, json.RawMessage(`"bad"`))
	if err == nil {
		t.Error("expected error for non-object arguments")
	}
}

func TestKubernetesTool_Execute_UnsupportedResource(t *testing.T) {
	tool := NewKubernetesTool()
	_, err := tool.Execute(nil, json.RawMessage(`{"operation":"get","resource":"secrets"}`))
	if err == nil {
		t.Error("expected error for unsupported resource")
	}
}

func TestKubernetesTool_Execute_UnsupportedOperation(t *testing.T) {
	tool := NewKubernetesTool()
	_, err := tool.Execute(nil, json.RawMessage(`{"operation":"delete","resource":"pods"}`))
	if err == nil {
		t.Error("expected error for unsupported operation")
	}
}

func TestKubernetesTool_Execute_DescribeWithoutName(t *testing.T) {
	tool := NewKubernetesTool()
	_, err := tool.Execute(nil, json.RawMessage(`{"operation":"describe","resource":"pods"}`))
	if err == nil {
		t.Error("expected error for describe without name")
	}
}

func TestKubernetesTool_Execute_LogsWrongResource(t *testing.T) {
	tool := NewKubernetesTool()
	_, err := tool.Execute(nil, json.RawMessage(
		`{"operation":"logs","resource":"deployments","name":"foo"}`,
	))
	if err == nil {
		t.Error("expected error for logs on non-pod resource")
	}
}

func TestKubernetesTool_Execute_LogsWithoutName(t *testing.T) {
	tool := NewKubernetesTool()
	_, err := tool.Execute(nil, json.RawMessage(
		`{"operation":"logs","resource":"pods"}`,
	))
	if err == nil {
		t.Error("expected error for logs without pod name")
	}
}

func TestKubernetesTool_Execute_TopWrongResource(t *testing.T) {
	tool := NewKubernetesTool()
	_, err := tool.Execute(nil, json.RawMessage(
		`{"operation":"top","resource":"deployments"}`,
	))
	if err == nil {
		t.Error("expected error for top on unsupported resource")
	}
}

func TestKubernetesTool_Execute_TopNodesNamespace(t *testing.T) {
	tool := NewKubernetesTool()
	_, err := tool.Execute(nil, json.RawMessage(
		`{"operation":"top","resource":"nodes","namespace":"default"}`,
	))
	if err == nil {
		t.Error("expected error for top nodes with namespace")
	}
}

func TestKubernetesTool_Execute_InvalidLogSince(t *testing.T) {
	tool := NewKubernetesTool()
	_, err := tool.Execute(nil, json.RawMessage(
		`{"operation":"logs","resource":"pods","name":"foo","since":"xyz"}`,
	))
	if err == nil {
		t.Error("expected error for invalid since duration")
	}
}
