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
	return `Chat commands
/new                 Start a blank investigation
/resume [latest|id]  Resume an active investigation
/sessions            List recent investigations
/show [latest|id]    Inspect a saved investigation
/record               Choose a numbered outcome
/doctor               Check local configuration and model access
/stats                Show local index statistics
/catalog              Inspect optional service and query context
/playbooks [path]     Validate structured playbooks
/incidents [id]       List or inspect incidents
/issues [id]          List or inspect remediation issues
/ingest [path]        Preview and confirm safe ingestion
/note [kind] <text>   Confirm a note on the linked incident
/close <type> <id>    Confirm closing an incident or issue
/help                 Show this command list
/exit                 Leave and preserve the session

Normal text continues the iterative investigation. Prefix a literal slash with //.`
}
