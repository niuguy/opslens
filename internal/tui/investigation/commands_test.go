package investigationtui

import (
	"strings"
	"testing"
)

func TestParseChatInput(t *testing.T) {
	tests := []struct {
		raw       string
		command   chatCommandName
		args      int
		literal   string
		isCommand bool
		wantError bool
	}{
		{raw: "payment failed", literal: "payment failed"},
		{raw: "/help", command: chatCommandHelp, isCommand: true},
		{raw: "/resume session-1", command: chatCommandResume, args: 1, isCommand: true},
		{raw: "/history", command: chatCommandSessions, isCommand: true},
		{raw: "//healthz is failing", literal: "/healthz is failing"},
		{raw: "/unknown", wantError: true},
	}
	for _, test := range tests {
		parsed, err := parseChatInput(test.raw)
		if (err != nil) != test.wantError {
			t.Fatalf("parseChatInput(%q) error = %v", test.raw, err)
		}
		if err != nil {
			continue
		}
		if parsed.command != test.command ||
			len(parsed.args) != test.args ||
			parsed.literal != test.literal ||
			parsed.isCommand != test.isCommand {
			t.Fatalf("parseChatInput(%q) = %+v", test.raw, parsed)
		}
	}
}

func TestChatCommandHelpPrioritizesInvestigationActions(t *testing.T) {
	help := chatCommandHelpText()
	for _, expected := range []string{
		"/new",
		"/resume",
		"/record",
		"/doctor",
		"/ingest",
		"opslens ui",
		"//",
	} {
		if !strings.Contains(help, expected) {
			t.Fatalf("chat help missing %q:\n%s", expected, help)
		}
	}
	for _, movedToUI := range []string{
		"/sessions",
		"/show",
		"/stats",
		"/catalog",
		"/playbooks",
		"/incidents",
		"/issues",
	} {
		if strings.Contains(help, movedToUI) {
			t.Fatalf("chat help still promotes UI-first command %q:\n%s", movedToUI, help)
		}
	}
}

func TestSlashPromptsEveryCanonicalChatCommand(t *testing.T) {
	suggestions := chatCommandSuggestions("/")
	if len(suggestions) != len(chatCommandSpecs) {
		t.Fatalf("slash suggestions = %d, want %d", len(suggestions), len(chatCommandSpecs))
	}
	for index, command := range chatCommandSpecs {
		if suggestions[index].name != command.name {
			t.Fatalf("suggestion %d = %q, want %q", index, suggestions[index].name, command.name)
		}
	}
}

func TestSlashSuggestionsFilterByCommandPrefix(t *testing.T) {
	suggestions := chatCommandSuggestions("/do")
	if len(suggestions) != 1 || suggestions[0].name != chatCommandDoctor {
		t.Fatalf("/do suggestions = %+v", suggestions)
	}
	if suggestions := chatCommandSuggestions("/st"); len(suggestions) != 0 {
		t.Fatalf("UI-first /stats unexpectedly appeared in palette: %+v", suggestions)
	}
	if suggestions := chatCommandSuggestions("//healthz"); len(suggestions) != 0 {
		t.Fatalf("escaped slash unexpectedly prompted commands: %+v", suggestions)
	}
}

func TestUIFirstChatCommandsRemainAcceptedForCompatibility(t *testing.T) {
	for _, command := range []string{
		"/sessions",
		"/show latest",
		"/stats",
		"/catalog",
		"/playbooks",
		"/incidents",
		"/issues",
	} {
		parsed, err := parseChatInput(command)
		if err != nil || !parsed.isCommand {
			t.Fatalf("compatibility command %q was not accepted: %+v %v", command, parsed, err)
		}
	}
}
