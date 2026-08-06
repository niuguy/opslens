package investigation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/model"
)

const (
	maxAgentKubectlOutputBytes = 60 * 1024
	maxAgentLogLines           = 200
	maxAgentLogSince           = time.Hour
	agentKubectlTimeout        = 15 * time.Second
)

var allowedKubectlResources = map[string]struct{}{
	"pods":                   {},
	"deployments":            {},
	"services":               {},
	"events":                 {},
	"nodes":                  {},
	"namespaces":             {},
	"daemonsets":             {},
	"statefulsets":           {},
	"configmaps":             {},
	"ingresses":              {},
	"jobs":                   {},
	"cronjobs":               {},
	"persistentvolumeclaims": {},
}

type kubernetesTool struct{}

func NewKubernetesTool() AgentTool {
	return &kubernetesTool{}
}

func (t *kubernetesTool) Definition() model.ToolDefinition {
	return model.ToolDefinition{
		Name: "query_kubernetes",
		Description: "Query the Kubernetes API for cluster resource state during investigation. " +
			"Supports get (list resources), describe (detailed resource info), " +
			"logs (retrieve pod container logs), and top (resource usage). " +
			"All operations are read-only. Requires kubectl in PATH.",
		InputSchema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "operation": {
      "type": "string",
      "description": "Kubernetes operation: get, describe, logs, or top.",
      "enum": ["get", "describe", "logs", "top"]
    },
    "resource": {
      "type": "string",
      "description": "Resource type: pods, deployments, services, events, nodes, daemonsets, statefulsets, configmaps, ingresses, jobs, cronjobs, persistentvolumeclaims, or namespaces."
    },
    "namespace": {
      "type": "string",
      "description": "Kubernetes namespace. Omit for cluster-scoped or all-namespace queries."
    },
    "name": {
      "type": "string",
      "description": "Resource name required for describe and logs operations."
    },
    "tail": {
      "type": "integer",
      "description": "Number of recent log lines for logs operation. Default 50, max 200.",
      "minimum": 1,
      "maximum": 200
    },
    "since": {
      "type": "string",
      "description": "Logs since duration, e.g. 15m, 1h. Default 15m, max 1h."
    }
  },
  "required": ["operation", "resource"],
  "additionalProperties": false
}`),
	}
}

func (t *kubernetesTool) SideEffect() domain.ToolSideEffect {
	return domain.ToolSideEffectRead
}

func (t *kubernetesTool) Execute(
	ctx context.Context,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var arguments struct {
		Operation string `json:"operation"`
		Resource  string `json:"resource"`
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
		Tail      int    `json:"tail"`
		Since     string `json:"since"`
	}
	if err := json.Unmarshal(raw, &arguments); err != nil {
		return nil, errors.New(
			"kubectl tool arguments require operation and resource strings",
		)
	}
	arguments.Operation = strings.TrimSpace(arguments.Operation)
	arguments.Resource = strings.TrimSpace(arguments.Resource)
	arguments.Namespace = strings.TrimSpace(arguments.Namespace)
	arguments.Name = strings.TrimSpace(arguments.Name)
	arguments.Since = strings.TrimSpace(arguments.Since)

	if _, err := exec.LookPath("kubectl"); err != nil {
		return nil, errors.New(
			"kubectl is not available in PATH; install kubectl and ensure your Kubernetes context is configured",
		)
	}

	if _, valid := allowedKubectlResources[arguments.Resource]; !valid {
		return nil, fmt.Errorf("unsupported Kubernetes resource %q", arguments.Resource)
	}

	switch arguments.Operation {
	case "get":
		return t.executeGet(ctx, arguments)
	case "describe":
		return t.executeDescribe(ctx, arguments)
	case "logs":
		return t.executeLogs(ctx, arguments)
	case "top":
		return t.executeTop(ctx, arguments)
	default:
		return nil, fmt.Errorf(
			"unsupported kubectl operation %q; valid operations are get, describe, logs, and top",
			arguments.Operation,
		)
	}
}

func (t *kubernetesTool) executeGet(
	ctx context.Context,
	arguments struct {
		Operation string `json:"operation"`
		Resource  string `json:"resource"`
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
		Tail      int    `json:"tail"`
		Since     string `json:"since"`
	},
) (json.RawMessage, error) {
	args := []string{"get", arguments.Resource, "-o", "json"}
	if arguments.Namespace != "" {
		args = append(args, "-n", arguments.Namespace)
	} else {
		args = append(args, "-A")
	}
	output, err := t.runKubectl(ctx, args)
	if err != nil {
		return nil, fmt.Errorf("kubectl get %s: %w", arguments.Resource, err)
	}
	return t.compactKubectlJSON(output, arguments.Resource)
}

func (t *kubernetesTool) executeDescribe(
	ctx context.Context,
	arguments struct {
		Operation string `json:"operation"`
		Resource  string `json:"resource"`
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
		Tail      int    `json:"tail"`
		Since     string `json:"since"`
	},
) (json.RawMessage, error) {
	if arguments.Name == "" {
		return nil, errors.New("resource name is required for describe")
	}
	args := []string{"describe", arguments.Resource, arguments.Name}
	if arguments.Namespace != "" {
		args = append(args, "-n", arguments.Namespace)
	}
	output, err := t.runKubectl(ctx, args)
	if err != nil {
		return nil, fmt.Errorf(
			"kubectl describe %s/%s: %w",
			arguments.Resource,
			arguments.Name,
			err,
		)
	}
	return json.Marshal(struct {
		Kind   string `json:"kind"`
		Name   string `json:"name"`
		Output string `json:"output"`
	}{
		Kind:   arguments.Resource,
		Name:   arguments.Name,
		Output: strings.TrimSpace(output),
	})
}

func (t *kubernetesTool) executeLogs(
	ctx context.Context,
	arguments struct {
		Operation string `json:"operation"`
		Resource  string `json:"resource"`
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
		Tail      int    `json:"tail"`
		Since     string `json:"since"`
	},
) (json.RawMessage, error) {
	if arguments.Resource != "pods" {
		return nil, errors.New("logs operation is only supported for pods")
	}
	if arguments.Name == "" {
		return nil, errors.New("pod name is required for logs")
	}
	tail := arguments.Tail
	if tail <= 0 {
		tail = 50
	}
	if tail > maxAgentLogLines {
		tail = maxAgentLogLines
	}
	since := arguments.Since
	if since == "" {
		since = "15m"
	}
	sinceDuration, err := time.ParseDuration(since)
	if err != nil {
		return nil, fmt.Errorf("invalid logs since duration %q: %w", since, err)
	}
	if sinceDuration > maxAgentLogSince {
		return nil, fmt.Errorf(
			"logs since duration exceeds %s",
			maxAgentLogSince,
		)
	}
	args := []string{
		"logs", arguments.Name,
		"--tail", fmt.Sprintf("%d", tail),
		"--since", since,
		"--prefix",
	}
	if arguments.Namespace != "" {
		args = append(args, "-n", arguments.Namespace)
	}
	output, err := t.runKubectl(ctx, args)
	if err != nil {
		return nil, fmt.Errorf("kubectl logs %s: %w", arguments.Name, err)
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	compact := make([]string, 0, tail)
	for i := len(lines) - 1; i >= 0 && len(compact) < tail; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		compact = append([]string{line}, compact...)
	}
	return json.Marshal(struct {
		Pod   string   `json:"pod"`
		Lines []string `json:"lines"`
		Count int      `json:"count"`
	}{
		Pod:   arguments.Name,
		Lines: compact,
		Count: len(compact),
	})
}

func (t *kubernetesTool) executeTop(
	ctx context.Context,
	arguments struct {
		Operation string `json:"operation"`
		Resource  string `json:"resource"`
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
		Tail      int    `json:"tail"`
		Since     string `json:"since"`
	},
) (json.RawMessage, error) {
	if arguments.Resource != "pods" && arguments.Resource != "nodes" {
		return nil, errors.New("top operation is only supported for pods and nodes")
	}
	args := []string{"top", arguments.Resource, "--no-headers"}
	if arguments.Namespace != "" {
		if arguments.Resource == "nodes" {
			return nil, errors.New("top nodes does not support namespace filtering")
		}
		args = append(args, "-n", arguments.Namespace)
	}
	output, err := t.runKubectl(ctx, args)
	if err != nil {
		return nil, fmt.Errorf("kubectl top %s: %w", arguments.Resource, err)
	}
	lines := []string{}
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, strings.TrimSpace(line))
		}
	}
	return json.Marshal(struct {
		Kind  string   `json:"kind"`
		Items []string `json:"items"`
		Count int      `json:"count"`
	}{
		Kind:  arguments.Resource,
		Items: lines,
		Count: len(lines),
	})
}

func (t *kubernetesTool) runKubectl(
	ctx context.Context,
	args []string,
) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, agentKubectlTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "kubectl", args...)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		stderrOutput := strings.TrimSpace(stderr.String())
		if stderrOutput != "" {
			return "", fmt.Errorf("%s: %w", stderrOutput, err)
		}
		return "", err
	}
	return stdout.String(), nil
}

func (t *kubernetesTool) compactKubectlJSON(
	output string,
	resource string,
) (json.RawMessage, error) {
	if !json.Valid([]byte(output)) {
		return nil, fmt.Errorf("kubectl output is not valid JSON")
	}
	var raw json.RawMessage
	if err := json.Unmarshal([]byte(output), &raw); err != nil {
		return nil, fmt.Errorf("parse kubectl JSON: %w", err)
	}

	items := extractKubectlItems(raw)
	if items == nil {
		encoded := []byte(output)
		if len(encoded) > maxAgentKubectlOutputBytes {
			return nil, fmt.Errorf(
				"kubectl %s output exceeds %d bytes",
				resource,
				maxAgentKubectlOutputBytes,
			)
		}
		return encoded, nil
	}

	compact := make([]json.RawMessage, 0, len(items))
	for _, item := range items {
		compact = append(compact, extractPodSummary(item))
	}

	result, err := json.Marshal(struct {
		Kind  string            `json:"kind"`
		Items []json.RawMessage `json:"items"`
		Count int               `json:"count"`
	}{
		Kind:  resource,
		Items: compact,
		Count: len(compact),
	})
	if err != nil {
		return nil, err
	}
	if len(result) > maxAgentKubectlOutputBytes {
		half := len(compact) / 2
		if half < 1 {
			half = 1
		}
		result, err = json.Marshal(struct {
			Kind  string            `json:"kind"`
			Items []json.RawMessage `json:"items"`
			Count int               `json:"count"`
			Note  string            `json:"note"`
		}{
			Kind:  resource,
			Items: compact[:half],
			Count: len(compact[:half]),
			Note:  fmt.Sprintf("truncated from %d items", len(compact)),
		})
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

func extractKubectlItems(output json.RawMessage) []json.RawMessage {
	var list struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(output, &list); err == nil && len(list.Items) > 0 {
		return list.Items
	}
	return nil
}

func extractPodSummary(item json.RawMessage) json.RawMessage {
	var pod struct {
		Metadata struct {
			Name      string            `json:"name"`
			Namespace string            `json:"namespace"`
			Labels    map[string]string `json:"labels"`
		} `json:"metadata"`
		Status struct {
			Phase             string `json:"phase"`
			Message           string `json:"message"`
			Reason            string `json:"reason"`
			ContainerStatuses []struct {
				Name         string                     `json:"name"`
				Ready        bool                       `json:"ready"`
				RestartCount int                        `json:"restartCount"`
				State        map[string]json.RawMessage `json:"state"`
			} `json:"containerStatuses"`
			Conditions []struct {
				Type   string `json:"type"`
				Status string `json:"status"`
				Reason string `json:"reason"`
			} `json:"conditions"`
		} `json:"status"`
	}

	if err := json.Unmarshal(item, &pod); err != nil || pod.Metadata.Name == "" {
		var deployment struct {
			Metadata struct {
				Name      string `json:"name"`
				Namespace string `json:"namespace"`
			} `json:"metadata"`
			Status struct {
				Replicas            int `json:"replicas"`
				ReadyReplicas       int `json:"readyReplicas"`
				AvailableReplicas   int `json:"availableReplicas"`
				UnavailableReplicas int `json:"unavailableReplicas"`
				Conditions          []struct {
					Type   string `json:"type"`
					Status string `json:"status"`
				} `json:"conditions"`
			} `json:"status"`
		}
		if err := json.Unmarshal(item, &deployment); err == nil && deployment.Metadata.Name != "" {
			summary, _ := json.Marshal(struct {
				Name              string `json:"name"`
				Namespace         string `json:"namespace"`
				Replicas          int    `json:"replicas"`
				ReadyReplicas     int    `json:"readyReplicas"`
				AvailableReplicas int    `json:"availableReplicas"`
			}{
				Name:              deployment.Metadata.Name,
				Namespace:         deployment.Metadata.Namespace,
				Replicas:          deployment.Status.Replicas,
				ReadyReplicas:     deployment.Status.ReadyReplicas,
				AvailableReplicas: deployment.Status.AvailableReplicas,
			})
			return summary
		}
		return item
	}

	var containerSummary []struct {
		Name         string `json:"name"`
		Ready        bool   `json:"ready"`
		RestartCount int    `json:"restartCount"`
	}
	for _, cs := range pod.Status.ContainerStatuses {
		containerSummary = append(containerSummary, struct {
			Name         string `json:"name"`
			Ready        bool   `json:"ready"`
			RestartCount int    `json:"restartCount"`
		}{
			Name:         cs.Name,
			Ready:        cs.Ready,
			RestartCount: cs.RestartCount,
		})
	}
	if containerSummary == nil {
		containerSummary = []struct {
			Name         string `json:"name"`
			Ready        bool   `json:"ready"`
			RestartCount int    `json:"restartCount"`
		}{}
	}

	conditions := []struct {
		Type   string `json:"type"`
		Status string `json:"status"`
	}{}
	for _, condition := range pod.Status.Conditions {
		if condition.Status != "True" {
			conditions = append(conditions, struct {
				Type   string `json:"type"`
				Status string `json:"status"`
			}{Type: condition.Type, Status: condition.Status})
		}
	}

	summary, err := json.Marshal(struct {
		Name       string `json:"name"`
		Namespace  string `json:"namespace"`
		Phase      string `json:"phase"`
		Containers []struct {
			Name         string `json:"name"`
			Ready        bool   `json:"ready"`
			RestartCount int    `json:"restartCount"`
		} `json:"containers"`
		Conditions []struct {
			Type   string `json:"type"`
			Status string `json:"status"`
		} `json:"conditions,omitempty"`
	}{
		Name:       pod.Metadata.Name,
		Namespace:  pod.Metadata.Namespace,
		Phase:      pod.Status.Phase,
		Containers: containerSummary,
		Conditions: conditions,
	})
	if err != nil {
		return item
	}
	return summary
}
