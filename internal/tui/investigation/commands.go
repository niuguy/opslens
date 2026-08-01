package investigationtui

import (
	"fmt"
	"strings"
)

type chatCommandName string

const (
	chatCommandHelp      chatCommandName = "help"
	chatCommandExit      chatCommandName = "exit"
	chatCommandNew       chatCommandName = "new"
	chatCommandResume    chatCommandName = "resume"
	chatCommandSessions  chatCommandName = "sessions"
	chatCommandShow      chatCommandName = "show"
	chatCommandRecord    chatCommandName = "record"
	chatCommandDoctor    chatCommandName = "doctor"
	chatCommandStats     chatCommandName = "stats"
	chatCommandCatalog   chatCommandName = "catalog"
	chatCommandPlaybooks chatCommandName = "playbooks"
	chatCommandIncidents chatCommandName = "incidents"
	chatCommandIssues    chatCommandName = "issues"
	chatCommandIngest    chatCommandName = "ingest"
	chatCommandNote      chatCommandName = "note"
	chatCommandClose     chatCommandName = "close"
)

type chatInput struct {
	command   chatCommandName
	args      []string
	literal   string
	isCommand bool
}

type chatCommandSpec struct {
	name        chatCommandName
	usage       string
	description string
	acceptsArgs bool
}

var chatCommandSpecs = []chatCommandSpec{
	{name: chatCommandNew, usage: "/new", description: "Start a blank investigation"},
	{name: chatCommandResume, usage: "/resume [latest|id]", description: "Resume an active investigation", acceptsArgs: true},
	{name: chatCommandSessions, usage: "/sessions", description: "List recent investigations"},
	{name: chatCommandShow, usage: "/show [latest|id]", description: "Inspect a saved investigation", acceptsArgs: true},
	{name: chatCommandRecord, usage: "/record", description: "Choose a numbered outcome"},
	{name: chatCommandDoctor, usage: "/doctor", description: "Check configuration and model access"},
	{name: chatCommandStats, usage: "/stats", description: "Show local index statistics"},
	{name: chatCommandCatalog, usage: "/catalog", description: "Inspect service and query context"},
	{name: chatCommandPlaybooks, usage: "/playbooks [path]", description: "Validate structured playbooks", acceptsArgs: true},
	{name: chatCommandIncidents, usage: "/incidents [id]", description: "List or inspect incidents", acceptsArgs: true},
	{name: chatCommandIssues, usage: "/issues [id]", description: "List or inspect remediation issues", acceptsArgs: true},
	{name: chatCommandIngest, usage: "/ingest [path]", description: "Preview and confirm safe ingestion", acceptsArgs: true},
	{name: chatCommandNote, usage: "/note [kind] <text>", description: "Confirm a note on the linked incident", acceptsArgs: true},
	{name: chatCommandClose, usage: "/close <type> <id>", description: "Confirm closing an incident or issue", acceptsArgs: true},
	{name: chatCommandHelp, usage: "/help", description: "Show the full command reference"},
	{name: chatCommandExit, usage: "/exit", description: "Leave and preserve the session"},
}

var chatCommandAliases = map[string]chatCommandName{
	"exit":      chatCommandExit,
	"catalog":   chatCommandCatalog,
	"doctor":    chatCommandDoctor,
	"help":      chatCommandHelp,
	"history":   chatCommandSessions,
	"incident":  chatCommandIncidents,
	"incidents": chatCommandIncidents,
	"issue":     chatCommandIssues,
	"issues":    chatCommandIssues,
	"ingest":    chatCommandIngest,
	"note":      chatCommandNote,
	"close":     chatCommandClose,
	"new":       chatCommandNew,
	"quit":      chatCommandExit,
	"record":    chatCommandRecord,
	"resume":    chatCommandResume,
	"sessions":  chatCommandSessions,
	"show":      chatCommandShow,
	"stats":     chatCommandStats,
	"playbook":  chatCommandPlaybooks,
	"playbooks": chatCommandPlaybooks,
}

type LocalCommandRequest struct {
	Name string
	Args []string
}

func parseChatInput(raw string) (chatInput, error) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "/") {
		return chatInput{literal: raw}, nil
	}
	if strings.HasPrefix(raw, "//") {
		return chatInput{literal: strings.TrimPrefix(raw, "/")}, nil
	}
	fields := strings.Fields(strings.TrimPrefix(raw, "/"))
	if len(fields) == 0 {
		return chatInput{}, fmt.Errorf("enter /help to list chat commands")
	}
	name := strings.ToLower(fields[0])
	command, found := chatCommandAliases[name]
	if !found {
		return chatInput{}, fmt.Errorf("unknown chat command /%s; enter /help to list commands", name)
	}
	return chatInput{
		command:   command,
		args:      fields[1:],
		isCommand: true,
	}, nil
}

func chatCommandHelpText() string {
	var help strings.Builder
	help.WriteString("Chat commands")
	for _, command := range chatCommandSpecs {
		fmt.Fprintf(&help, "\n%-22s %s", command.usage, command.description)
	}
	help.WriteString("\n\nNormal text continues the iterative investigation. Prefix a literal slash with //.")
	return help.String()
}

func chatCommandSuggestions(raw string) []chatCommandSpec {
	raw = strings.TrimLeft(raw, " \t\r\n")
	if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return nil
	}
	query := strings.TrimPrefix(raw, "/")
	if separator := strings.IndexAny(query, " \t\r\n"); separator >= 0 {
		query = query[:separator]
	}
	query = strings.ToLower(query)
	var suggestions []chatCommandSpec
	for _, command := range chatCommandSpecs {
		if strings.HasPrefix(string(command.name), query) {
			suggestions = append(suggestions, command)
		}
	}
	return suggestions
}

func exactChatCommand(raw string) bool {
	parsed, err := parseChatInput(raw)
	return err == nil && parsed.isCommand
}
