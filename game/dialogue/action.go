package dialogue

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
)

// Mode is when an action runs.
type Mode int

const (
	// ModeButton runs when its button is pressed.
	ModeButton Mode = iota
	// ModeClose runs when the dialogue closes.
	ModeClose
	// ModeOpen runs when the dialogue opens.
	ModeOpen
)

// Kind is what an action does.
type Kind int

const (
	// KindURL opens a page on the client.
	KindURL Kind = iota
	// KindCommand runs commands.
	KindCommand
)

// The versions of the command syntax actions are written down with.
const (
	// sceneCommandVersion is that of a dialogue file's commands.
	sceneCommandVersion = 45
	// currentCommandVersion is that of commands a player typed into an NPC.
	currentCommandVersion = 57
)

// indent is one step of an NPC's own action list, which is written over several lines.
const indent = "   "

// Command is one command of an action.
type Command struct {
	// Line is the command as typed.
	Line string `json:"cmd_line"`
	// Version is the version of the command syntax it was written in.
	Version int `json:"cmd_ver"`
}

// Action is a button of a dialogue, or what runs when it opens or closes. The fields stand in the
// order the game writes them.
type Action struct {
	// ButtonName is what the button says, empty for an action without one.
	ButtonName string `json:"button_name"`
	// Commands are run in order.
	Commands []Command `json:"data"`
	// Mode is when the action runs.
	Mode Mode `json:"mode"`
	// Text is the commands as the client's editor shows them, one a line.
	Text string `json:"text"`
	// Kind is what the action does.
	Kind Kind `json:"type"`
}

// newAction is the action of a dialogue file's commands.
func newAction(mode Mode, button string, lines []string) Action {
	a := Action{ButtonName: button, Mode: mode, Kind: KindCommand, Commands: make([]Command, 0, len(lines))}
	for _, line := range lines {
		a.Commands = append(a.Commands, Command{Line: line, Version: sceneCommandVersion})
	}
	a.Text = a.lines()
	return a
}

// lines is the action's commands, each ended by a line break.
func (a Action) lines() string {
	var b strings.Builder
	for _, c := range a.Commands {
		b.WriteString(c.Line)
		b.WriteByte('\n')
	}
	return b.String()
}

// Actions are the actions of a dialogue, in the order the client counts them.
type Actions []Action

// TypedActions reads the actions a client sent for an NPC; what is no list of actions is none.
func TypedActions(text string) Actions {
	list := SavedActions(text)
	for i := range list {
		for j := range list[i].Commands {
			list[i].Commands[j].Version = currentCommandVersion
		}
	}
	return list
}

// SavedActions reads the actions an NPC was saved with; what is no list of actions is none.
func SavedActions(text string) Actions {
	var list Actions
	if json.Unmarshal([]byte(text), &list) != nil {
		return nil
	}
	for i := range list {
		if list[i].Kind == KindCommand {
			list[i].Text = list[i].lines()
		}
	}
	return list
}

// key is a field's name at the start of a line, up to its colon.
var key = regexp.MustCompile(`(?m)^( *"[a-z_]+"):`)

// Data is the actions as an NPC keeps them, over several lines; empty for none.
func (l Actions) Data() string {
	return key.ReplaceAllString(l.write(indent), "$1 :")
}

// Packet is the actions as an opened dialogue sends them, on one line; empty for none.
func (l Actions) Packet() string { return l.write("") }

// write is the actions as JSON and a line break, empty for none.
func (l Actions) write(indent string) string {
	if len(l) == 0 {
		return ""
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", indent)
	if e.Encode(l) != nil {
		return ""
	}
	return b.String()
}
