package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	pluginsdk "github.com/niuguy/opslens/sdk/plugin"
)

const (
	awsCommandTimeout = 12 * time.Second
	maxAWSOutputBytes = 48 * 1024
	maxAWSErrorBytes  = 8 * 1024
)

var (
	profilePattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.@+-]{0,127}$`)
	regionPattern     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,62}$`)
	instanceIDPattern = regexp.MustCompile(`^i-[0-9A-Fa-f]{8,17}$`)
)

type awsRunner interface {
	Run(context.Context, []string) (json.RawMessage, error)
}

type commandRunner struct{}

func (commandRunner) Run(ctx context.Context, arguments []string) (json.RawMessage, error) {
	commandContext, cancel := context.WithTimeout(ctx, awsCommandTimeout)
	defer cancel()

	cmd := exec.CommandContext(commandContext, "aws", arguments...)
	cmd.Env = awsCLIEnvironment(os.Environ())
	var stdout, stderr cappedBuffer
	stdout.limit = maxAWSOutputBytes
	stderr.limit = maxAWSErrorBytes
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(commandContext.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("AWS CLI timed out after %s", awsCommandTimeout)
		}
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = err.Error()
		}
		return nil, fmt.Errorf("AWS CLI failed: %s", message)
	}
	if stdout.exceeded {
		return nil, fmt.Errorf("AWS CLI output exceeded %d bytes", maxAWSOutputBytes)
	}
	output := bytes.TrimSpace(stdout.Bytes())
	if len(output) == 0 || !json.Valid(output) {
		return nil, errors.New("AWS CLI returned invalid JSON")
	}
	return append(json.RawMessage(nil), output...), nil
}

func awsCLIEnvironment(current []string) []string {
	values := make(map[string]string, len(current)+2)
	for _, entry := range current {
		name, value, found := strings.Cut(entry, "=")
		if found {
			values[name] = value
		}
	}
	values["AWS_CLI_AUTO_PROMPT"] = "off"
	values["AWS_PAGER"] = ""
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	result := make([]string, 0, len(names))
	for _, name := range names {
		result = append(result, name+"="+values[name])
	}
	return result
}

type cappedBuffer struct {
	buffer   bytes.Buffer
	limit    int
	exceeded bool
}

func (b *cappedBuffer) Write(data []byte) (int, error) {
	written := len(data)
	remaining := b.limit - b.buffer.Len()
	if remaining > 0 {
		if len(data) < remaining {
			remaining = len(data)
		}
		_, _ = b.buffer.Write(data[:remaining])
	}
	if len(data) > remaining {
		b.exceeded = true
	}
	return written, nil
}

func (b *cappedBuffer) Bytes() []byte  { return b.buffer.Bytes() }
func (b *cappedBuffer) String() string { return b.buffer.String() }

type requestScope struct {
	Profile string `json:"profile"`
	Region  string `json:"region"`
}

type identityInput struct {
	requestScope
}

type instancesInput struct {
	requestScope
	InstanceIDs []string `json:"instanceIds"`
}

type logsInput struct {
	requestScope
	LogGroupName string `json:"logGroupName"`
	StartTime    string `json:"startTime"`
	EndTime      string `json:"endTime"`
	Filter       string `json:"filterPattern"`
	Limit        int    `json:"limit"`
}

type metricDimension struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type metricsInput struct {
	requestScope
	Namespace  string            `json:"namespace"`
	MetricName string            `json:"metricName"`
	Dimensions []metricDimension `json:"dimensions"`
	StartTime  string            `json:"startTime"`
	EndTime    string            `json:"endTime"`
	Period     int               `json:"periodSeconds"`
	Statistic  string            `json:"statistic"`
}

type evidence struct {
	Summary    string          `json:"summary"`
	Source     evidenceSource  `json:"source"`
	CapturedAt string          `json:"capturedAt"`
	Data       json.RawMessage `json:"data"`
}

type evidenceSource struct {
	Provider  string `json:"provider"`
	Service   string `json:"service"`
	Operation string `json:"operation"`
	Region    string `json:"region,omitempty"`
}

func awsTools(runner awsRunner) []pluginsdk.Tool {
	return []pluginsdk.Tool{
		{
			Name:        "get_caller_identity",
			Description: "Return the AWS account and caller ARN for the active read-only CLI identity.",
			InputSchema: json.RawMessage(identitySchema),
			ReadOnly:    true,
			Execute: func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
				var input identityInput
				if err := decodeArguments(raw, &input); err != nil {
					return nil, err
				}
				if err := validateScope(input.requestScope); err != nil {
					return nil, err
				}
				return executeAWS(ctx, runner, input.requestScope, "sts", "get-caller-identity", nil,
					"Retrieved the active AWS caller identity")
			},
		},
		{
			Name:        "describe_instances",
			Description: "Describe up to 20 explicitly identified EC2 instances; broad account-wide listing is not supported.",
			InputSchema: json.RawMessage(instancesSchema),
			ReadOnly:    true,
			Execute: func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
				var input instancesInput
				if err := decodeArguments(raw, &input); err != nil {
					return nil, err
				}
				if err := validateScope(input.requestScope); err != nil {
					return nil, err
				}
				if len(input.InstanceIDs) == 0 || len(input.InstanceIDs) > 20 {
					return nil, errors.New("instanceIds must contain between 1 and 20 IDs")
				}
				seen := make(map[string]struct{}, len(input.InstanceIDs))
				for _, id := range input.InstanceIDs {
					if !instanceIDPattern.MatchString(id) {
						return nil, fmt.Errorf("invalid EC2 instance ID %q", id)
					}
					if _, duplicate := seen[id]; duplicate {
						return nil, fmt.Errorf("duplicate EC2 instance ID %q", id)
					}
					seen[id] = struct{}{}
				}
				parameters := append([]string{"--instance-ids"}, input.InstanceIDs...)
				parameters = append(parameters, "--no-paginate")
				return executeAWS(ctx, runner, input.requestScope, "ec2", "describe-instances", parameters,
					fmt.Sprintf("Described %d EC2 instance(s)", len(input.InstanceIDs)))
			},
		},
		{
			Name:        "filter_log_events",
			Description: "Read at most 100 CloudWatch log events from one group in a bounded time window without automatic pagination.",
			InputSchema: json.RawMessage(logsSchema),
			ReadOnly:    true,
			Execute: func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
				var input logsInput
				if err := decodeArguments(raw, &input); err != nil {
					return nil, err
				}
				if err := validateScope(input.requestScope); err != nil {
					return nil, err
				}
				if err := validateValue("logGroupName", input.LogGroupName, 512); err != nil {
					return nil, err
				}
				if len(input.Filter) > 1024 {
					return nil, errors.New("filterPattern exceeds 1024 bytes")
				}
				start, end, err := boundedWindow(input.StartTime, input.EndTime, 24*time.Hour)
				if err != nil {
					return nil, err
				}
				if input.Limit < 1 || input.Limit > 100 {
					return nil, errors.New("limit must be between 1 and 100")
				}
				parameters := []string{
					"--log-group-name", input.LogGroupName,
					"--start-time", strconv.FormatInt(start.UnixMilli(), 10),
					"--end-time", strconv.FormatInt(end.UnixMilli(), 10),
					"--limit", strconv.Itoa(input.Limit),
					"--no-paginate",
				}
				if input.Filter != "" {
					parameters = append(parameters, "--filter-pattern", input.Filter)
				}
				return executeAWS(ctx, runner, input.requestScope, "logs", "filter-log-events", parameters,
					fmt.Sprintf("Read bounded CloudWatch log evidence from %s", input.LogGroupName))
			},
		},
		{
			Name:        "get_metric_statistics",
			Description: "Read one bounded CloudWatch metric series with at most 1,440 requested data points.",
			InputSchema: json.RawMessage(metricsSchema),
			ReadOnly:    true,
			Execute: func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
				var input metricsInput
				if err := decodeArguments(raw, &input); err != nil {
					return nil, err
				}
				if err := validateScope(input.requestScope); err != nil {
					return nil, err
				}
				if err := validateValue("namespace", input.Namespace, 255); err != nil {
					return nil, err
				}
				if err := validateValue("metricName", input.MetricName, 255); err != nil {
					return nil, err
				}
				start, end, err := boundedWindow(input.StartTime, input.EndTime, 31*24*time.Hour)
				if err != nil {
					return nil, err
				}
				if !validMetricPeriod(input.Period) {
					return nil, errors.New("periodSeconds must be 1, 5, 10, 20, 30, 60, or a positive multiple of 60 up to 86400")
				}
				periodDuration := time.Duration(input.Period) * time.Second
				requestedPoints := (end.Sub(start) + periodDuration - 1) / periodDuration
				if requestedPoints > 1440 {
					return nil, errors.New("metric request exceeds 1,440 data points; increase periodSeconds or narrow the time window")
				}
				if !validStatistic(input.Statistic) {
					return nil, errors.New("statistic must be Average, Sum, Minimum, Maximum, or SampleCount")
				}
				if len(input.Dimensions) > 30 {
					return nil, errors.New("dimensions exceeds 30 entries")
				}
				dimensions := make([]map[string]string, len(input.Dimensions))
				for index, dimension := range input.Dimensions {
					if err := validateValue("dimension name", dimension.Name, 255); err != nil {
						return nil, err
					}
					if err := validateValue("dimension value", dimension.Value, 1024); err != nil {
						return nil, err
					}
					dimensions[index] = map[string]string{"Name": dimension.Name, "Value": dimension.Value}
				}
				parameters := []string{
					"--namespace", input.Namespace,
					"--metric-name", input.MetricName,
					"--start-time", start.UTC().Format(time.RFC3339),
					"--end-time", end.UTC().Format(time.RFC3339),
					"--period", strconv.Itoa(input.Period),
					"--statistics", input.Statistic,
				}
				if len(dimensions) > 0 {
					encoded, marshalErr := json.Marshal(dimensions)
					if marshalErr != nil {
						return nil, marshalErr
					}
					parameters = append(parameters, "--dimensions", string(encoded))
				}
				return executeAWS(ctx, runner, input.requestScope, "cloudwatch", "get-metric-statistics", parameters,
					fmt.Sprintf("Read CloudWatch metric %s/%s", input.Namespace, input.MetricName))
			},
		},
	}
}

func executeAWS(
	ctx context.Context,
	runner awsRunner,
	scope requestScope,
	service string,
	operation string,
	parameters []string,
	summary string,
) (json.RawMessage, error) {
	arguments := []string{"--output", "json", "--no-cli-pager"}
	if scope.Profile != "" {
		arguments = append(arguments, "--profile", scope.Profile)
	}
	if scope.Region != "" {
		arguments = append(arguments, "--region", scope.Region)
	}
	arguments = append(arguments, service, operation)
	arguments = append(arguments, parameters...)
	data, err := runner.Run(ctx, arguments)
	if err != nil {
		return nil, err
	}
	result, err := json.Marshal(evidence{
		Summary: summary,
		Source: evidenceSource{
			Provider: "aws", Operation: operation, Service: service, Region: scope.Region,
		},
		CapturedAt: time.Now().UTC().Format(time.RFC3339),
		Data:       data,
	})
	return json.RawMessage(result), err
}

func decodeArguments(raw json.RawMessage, destination any) error {
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return fmt.Errorf("invalid tool arguments: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("invalid tool arguments: more than one JSON value")
		}
		return fmt.Errorf("invalid tool arguments: %w", err)
	}
	return nil
}

func validateScope(scope requestScope) error {
	if scope.Profile != "" && !profilePattern.MatchString(scope.Profile) {
		return errors.New("profile contains unsupported characters")
	}
	if scope.Region != "" && !regionPattern.MatchString(scope.Region) {
		return errors.New("region contains unsupported characters")
	}
	return nil
}

func validateValue(name, value string, maximum int) error {
	if strings.TrimSpace(value) == "" || strings.HasPrefix(value, "-") {
		return fmt.Errorf("%s is required and must not start with a hyphen", name)
	}
	if len(value) > maximum {
		return fmt.Errorf("%s exceeds %d bytes", name, maximum)
	}
	return nil
}

func boundedWindow(startValue, endValue string, maximum time.Duration) (time.Time, time.Time, error) {
	start, err := time.Parse(time.RFC3339, startValue)
	if err != nil {
		return time.Time{}, time.Time{}, errors.New("startTime must be RFC3339")
	}
	end, err := time.Parse(time.RFC3339, endValue)
	if err != nil {
		return time.Time{}, time.Time{}, errors.New("endTime must be RFC3339")
	}
	if !start.Before(end) {
		return time.Time{}, time.Time{}, errors.New("startTime must be before endTime")
	}
	if end.Sub(start) > maximum {
		return time.Time{}, time.Time{}, fmt.Errorf("time window must not exceed %s", maximum)
	}
	return start, end, nil
}

func validMetricPeriod(period int) bool {
	if period == 1 || period == 5 || period == 10 || period == 20 || period == 30 {
		return true
	}
	return period >= 60 && period <= 86400 && period%60 == 0
}

func validStatistic(statistic string) bool {
	switch statistic {
	case "Average", "Sum", "Minimum", "Maximum", "SampleCount":
		return true
	default:
		return false
	}
}

const identitySchema = `{
  "type": "object",
  "properties": {
    "profile": {"type": "string", "pattern": "^[A-Za-z0-9][A-Za-z0-9_.@+-]{0,127}$"},
    "region": {"type": "string", "pattern": "^[A-Za-z0-9][A-Za-z0-9-]{0,62}$"}
  },
  "additionalProperties": false
}`

const instancesSchema = `{
  "type": "object",
  "properties": {
    "profile": {"type": "string", "pattern": "^[A-Za-z0-9][A-Za-z0-9_.@+-]{0,127}$"},
    "region": {"type": "string", "pattern": "^[A-Za-z0-9][A-Za-z0-9-]{0,62}$"},
    "instanceIds": {
      "type": "array", "minItems": 1, "maxItems": 20, "uniqueItems": true,
      "items": {"type": "string", "pattern": "^i-[0-9A-Fa-f]{8,17}$"}
    }
  },
  "required": ["instanceIds"],
  "additionalProperties": false
}`

const logsSchema = `{
  "type": "object",
  "properties": {
    "profile": {"type": "string", "pattern": "^[A-Za-z0-9][A-Za-z0-9_.@+-]{0,127}$"},
    "region": {"type": "string", "pattern": "^[A-Za-z0-9][A-Za-z0-9-]{0,62}$"},
    "logGroupName": {"type": "string", "minLength": 1, "maxLength": 512},
    "startTime": {"type": "string", "format": "date-time"},
    "endTime": {"type": "string", "format": "date-time"},
    "filterPattern": {"type": "string", "maxLength": 1024},
    "limit": {"type": "integer", "minimum": 1, "maximum": 100}
  },
  "required": ["logGroupName", "startTime", "endTime", "limit"],
  "additionalProperties": false
}`

const metricsSchema = `{
  "type": "object",
  "properties": {
    "profile": {"type": "string", "pattern": "^[A-Za-z0-9][A-Za-z0-9_.@+-]{0,127}$"},
    "region": {"type": "string", "pattern": "^[A-Za-z0-9][A-Za-z0-9-]{0,62}$"},
    "namespace": {"type": "string", "minLength": 1, "maxLength": 255},
    "metricName": {"type": "string", "minLength": 1, "maxLength": 255},
    "dimensions": {
      "type": "array", "maxItems": 30,
      "items": {
        "type": "object",
        "properties": {
          "name": {"type": "string", "minLength": 1, "maxLength": 255},
          "value": {"type": "string", "minLength": 1, "maxLength": 1024}
        },
        "required": ["name", "value"],
        "additionalProperties": false
      }
    },
    "startTime": {"type": "string", "format": "date-time"},
    "endTime": {"type": "string", "format": "date-time"},
    "periodSeconds": {"type": "integer", "minimum": 1, "maximum": 86400},
    "statistic": {"type": "string", "enum": ["Average", "Sum", "Minimum", "Maximum", "SampleCount"]}
  },
  "required": ["namespace", "metricName", "startTime", "endTime", "periodSeconds", "statistic"],
  "additionalProperties": false
}`
