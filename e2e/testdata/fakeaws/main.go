package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

func main() {
	arguments := os.Args[1:]
	switch {
	case adjacent(arguments, "sts", "get-caller-identity"):
		write(map[string]string{
			"Account": "123456789012",
			"Arn":     "arn:aws:sts::123456789012:assumed-role/opslens-reader/e2e",
			"UserId":  "AROAE2E:opslens-reader",
		})
	case adjacent(arguments, "ec2", "describe-instances"):
		write(map[string]any{"Reservations": []any{}})
	case adjacent(arguments, "logs", "filter-log-events"):
		if !contains(arguments, "--no-paginate") || valueAfter(arguments, "--limit") != "10" {
			fail("filter-log-events was not bounded")
		}
		write(map[string]any{
			"events": []map[string]any{{
				"eventId": "e2e-1", "timestamp": 1786960799000,
				"message": "checkout dependency timeout",
			}},
		})
	case adjacent(arguments, "cloudwatch", "get-metric-statistics"):
		write(map[string]any{"Label": "CPUUtilization", "Datapoints": []any{}})
	default:
		fail("unsupported fake AWS CLI call: " + strings.Join(arguments, " "))
	}
}

func adjacent(arguments []string, first, second string) bool {
	for index := 0; index+1 < len(arguments); index++ {
		if arguments[index] == first && arguments[index+1] == second {
			return true
		}
	}
	return false
}

func contains(arguments []string, expected string) bool {
	for _, argument := range arguments {
		if argument == expected {
			return true
		}
	}
	return false
}

func valueAfter(arguments []string, option string) string {
	for index := 0; index+1 < len(arguments); index++ {
		if arguments[index] == option {
			return arguments[index+1]
		}
	}
	return ""
}

func write(value any) {
	if err := json.NewEncoder(os.Stdout).Encode(value); err != nil {
		fail(err.Error())
	}
}

func fail(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(2)
}
