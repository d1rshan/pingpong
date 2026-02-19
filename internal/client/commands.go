package client

import (
	"sort"
	"strings"
)

type CommandKind string

const (
	CommandUnknown CommandKind = "unknown"
	CommandJoin    CommandKind = "join"
	CommandRooms   CommandKind = "rooms"
	CommandNick    CommandKind = "nick"
	CommandHelp    CommandKind = "help"
	CommandQuit    CommandKind = "quit"
)

type ParsedCommand struct {
	Kind      CommandKind
	Arg       string
	IsValid   bool
	Usage     string
	ErrorHint string
}

type commandSpec struct {
	kind       CommandKind
	usage      string
	requires   bool
	deprecated bool
	errorHint  string
}

var commandSpecs = map[string]commandSpec{
	"/join":  {kind: CommandJoin, usage: "/join <room>", requires: true},
	"/rooms": {kind: CommandRooms, usage: "/rooms"},
	"/nick": {
		kind:       CommandNick,
		usage:      "/nick <new_name>",
		requires:   true,
		deprecated: true,
		errorHint:  "nickname is fixed for this session; reconnect to change",
	},
	"/help": {kind: CommandHelp, usage: "/help"},
	"/quit": {kind: CommandQuit, usage: "/quit"},
}

func ParseCommand(line string) ParsedCommand {
	parts := strings.Fields(strings.TrimSpace(line))
	if len(parts) == 0 || !strings.HasPrefix(parts[0], "/") {
		return ParsedCommand{Kind: CommandUnknown, IsValid: false, ErrorHint: "commands start with /"}
	}

	spec, ok := commandSpecs[parts[0]]
	if !ok {
		return ParsedCommand{Kind: CommandUnknown, IsValid: false, ErrorHint: "unknown command; try /help"}
	}

	cmd := ParsedCommand{Kind: spec.kind, IsValid: true, Usage: spec.usage}
	if spec.deprecated {
		cmd.IsValid = false
		cmd.ErrorHint = spec.errorHint
		return cmd
	}
	if spec.requires {
		if len(parts) < 2 {
			cmd.IsValid = false
			cmd.ErrorHint = "usage: " + spec.usage
			return cmd
		}
		cmd.Arg = parts[1]
	}
	return cmd
}

func SuggestCommands(prefix string) []string {
	prefix = strings.TrimSpace(prefix)
	if !strings.HasPrefix(prefix, "/") {
		return nil
	}

	matches := make([]string, 0, len(commandSpecs))
	for cmd, spec := range commandSpecs {
		if spec.deprecated {
			continue
		}
		if strings.HasPrefix(cmd, prefix) {
			matches = append(matches, cmd)
		}
	}
	sort.Strings(matches)
	return matches
}

func CommandUsageList() []string {
	usages := make([]string, 0, len(commandSpecs))
	for _, spec := range commandSpecs {
		if spec.deprecated {
			continue
		}
		usages = append(usages, spec.usage)
	}
	sort.Strings(usages)
	return usages
}

func CommandUsageHint(prefix string) string {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return ""
	}
	if spec, ok := commandSpecs[prefix]; ok {
		if spec.deprecated {
			return ""
		}
		return spec.usage
	}
	for cmd, spec := range commandSpecs {
		if spec.deprecated {
			continue
		}
		if strings.HasPrefix(cmd, prefix) {
			return spec.usage
		}
	}
	return ""
}
