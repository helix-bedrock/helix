package vanilla

import (
	"slices"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/command"
)

// helpLines is how many ways to call commands one page of /help shows.
const helpLines = 7

// The colours /help writes in.
const (
	// helpPageColour is what the first and last line of a page start with: dark green.
	helpPageColour = "§2"
	// helpNameColour is what a command's name and description start with: yellow.
	helpNameColour = "§e"
)

// helpSpec is /help, and /?.
var helpSpec = command.Spec{
	Name: commandname.Help, Permission: command.Any,
	Overloads: []command.Runnable{helpPage{}, helpCommand{}},
}

// helpTopic is the name of a command, kept as it was typed.
type helpTopic string

// Type is BDS's name of the list.
func (helpTopic) Type() string { return command.EnumCommandName }

// AsTyped keeps the case the name was typed in, which BDS answers with.
func (helpTopic) AsTyped() {}

// helpPage is /help <page>.
type helpPage struct {
	// Page is the page's number, from 1.
	Page int32
}

// Run shows the page, the nearest one there is.
func (h helpPage) Run(src command.Source, out *command.Output) {
	host, ok := hostOf(src, out)
	if !ok {
		return
	}
	lines := host.Commands().HelpPages(src)
	pages := (len(lines) + helpLines - 1) / helpLines
	page := min(max(int(h.Page), 1), pages)
	lines = lines[(page-1)*helpLines : min(page*helpLines, len(lines))]
	out.Answer(helpPageColour+clientText+messagekey.CommandsHelpHeader, strconv.Itoa(page), strconv.Itoa(pages))
	out.Also(strings.Join(lines, "\n"))
	out.Also(helpPageColour + clientText + messagekey.CommandsHelpFooter)
}

// helpCommand is /help [command].
type helpCommand struct {
	// Command is what help is asked about; the first page without it.
	Command command.Optional[helpTopic]
}

// Run shows how to call the command.
func (h helpCommand) Run(src command.Source, out *command.Output) {
	if !h.Command.Set {
		helpPage{}.Run(src, out)
		return
	}
	host, ok := hostOf(src, out)
	if !ok {
		return
	}
	name := string(h.Command.Value)
	c, usages, ok := host.Commands().HelpOf(src, name)
	if !ok {
		out.Fail(messagekey.CommandsGenericUnknown, name)
		return
	}
	if aliases := c.Aliases(); len(aliases) != 0 {
		slices.Sort(aliases)
		slices.Reverse(aliases)
		out.Answer(messagekey.CommandsHelpCommandAliases, helpNameColour+c.Name(), strings.Join(aliases, ", "))
	} else {
		out.Answer(helpNameColour + name + ":")
	}
	out.Also(helpNameColour + clientText + c.Description())
	out.Also(messagekey.CommandsGenericUsageNoparam)
	out.Also("- " + strings.Join(usages, "\n- "))
}
