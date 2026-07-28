package cli

import "testing"

func TestCLIFlagEnabled(t *testing.T) {
	for _, test := range []struct {
		args    []string
		name    string
		enabled bool
	}{
		{args: []string{"stats"}, name: "--json"},
		{args: []string{"stats", "--json"}, name: "--json", enabled: true},
		{args: []string{"stats", "--json=true"}, name: "--json", enabled: true},
		{args: []string{"stats", "--json=false"}, name: "--json"},
		{args: []string{"inv", "--once=0"}, name: "--once"},
	} {
		if got := cliFlagEnabled(test.args, test.name); got != test.enabled {
			t.Fatalf(
				"cliFlagEnabled(%v, %q) = %t, want %t",
				test.args,
				test.name,
				got,
				test.enabled,
			)
		}
	}
}

func TestInvestigationSubcommand(t *testing.T) {
	for _, test := range []struct {
		args       []string
		subcommand bool
	}{
		{args: []string{"inv", "payment unavailable"}},
		{args: []string{"inv", "-s", "latest"}},
		{args: []string{"inv", "list"}, subcommand: true},
		{args: []string{"inv", "--json", "show", "latest"}, subcommand: true},
		{args: []string{"stats"}},
	} {
		if got := investigationSubcommand(test.args); got != test.subcommand {
			t.Fatalf(
				"investigationSubcommand(%v) = %t, want %t",
				test.args,
				got,
				test.subcommand,
			)
		}
	}
}
