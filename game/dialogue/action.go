package dialogue

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/helix-bedrock/protocol/packet"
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

// The keys of an action.
const (
	keyButtonName = "button_name"
	keyCommands   = "data"
	keyMode       = "mode"
	keyText       = "text"
	keyKind       = "type"
)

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
	// Commands are run in order; a page's action has none, not even an empty list.
	Commands []Command `json:"data,omitzero"`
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

// TypedActions reads the actions a client sent for an NPC; what is no list of actions is none. The commands
// are the lines of an action's text: those the client wrote down beside it do not count.
func TypedActions(text string) Actions {
	list := readActions(text)
	for i := range list {
		if list[i].Kind != KindCommand {
			continue
		}
		list[i].Commands = []Command{}
		for line := range strings.SplitSeq(list[i].Text, "\n") {
			if line = strings.Trim(line, lineSpace); line != "" {
				list[i].Commands = append(list[i].Commands, Command{Line: line, Version: currentCommandVersion})
			}
		}
		list[i].Text = list[i].lines()
	}
	return list
}

// SavedActions reads the actions an NPC was saved with; what is no list of actions is none.
func SavedActions(text string) Actions {
	list := readActions(text)
	for i := range list {
		if list[i].Kind == KindCommand {
			list[i].Text = list[i].lines()
		}
	}
	return list
}

// oldPageButton is the button of an NPC from an old world, in the server's language.
const oldPageButton = "Learn More"

// OldPage is the action of an NPC from an old world, which had one button that opened a page.
func OldPage(url string) Action {
	return Action{ButtonName: oldPageButton, Mode: ModeButton, Kind: KindURL, Text: url}
}

// lineSpace is what is cut off both ends of a typed command.
const lineSpace = " \t\r\n"

// readActions reads a list of actions as BDS does: what is no object is left out, and so is an action with a
// command that cannot be read; an object without all it needs is an action that does nothing.
func readActions(text string) Actions {
	var entries []json.RawMessage
	if json.Unmarshal([]byte(text), &entries) != nil {
		return nil
	}
	var list Actions
	for _, e := range entries {
		var fields map[string]json.RawMessage
		if json.Unmarshal(e, &fields) != nil {
			continue
		}
		if a, ok := readAction(fields); ok {
			list = append(list, a)
		}
	}
	return list
}

// readAction reads one action, false for one with a command that cannot be read.
func readAction(fields map[string]json.RawMessage) (Action, bool) {
	var name, text *string
	var mode, kind *int32
	for key, to := range map[string]any{keyButtonName: &name, keyText: &text, keyMode: &mode, keyKind: &kind} {
		if json.Unmarshal(fields[key], to) != nil {
			return idleAction(), true
		}
	}
	if name == nil || text == nil || mode == nil || kind == nil {
		return idleAction(), true
	}
	// Both numbers are kept in a byte.
	a := Action{ButtonName: *name, Text: *text, Mode: Mode(uint8(*mode)), Kind: Kind(uint8(*kind))} //nolint:gosec // cut as the game does
	switch a.Kind {
	case KindURL:
		return a, true
	case KindCommand:
	default:
		return idleAction(), true
	}
	a.Commands = []Command{}
	var data []json.RawMessage
	if json.Unmarshal(fields[keyCommands], &data) != nil {
		return a, true
	}
	for _, d := range data {
		var c struct {
			Line    *string `json:"cmd_line"`
			Version *int    `json:"cmd_ver"`
		}
		if json.Unmarshal(d, &c) != nil || c.Line == nil || c.Version == nil {
			return Action{}, false
		}
		a.Commands = append(a.Commands, Command{Line: *c.Line, Version: *c.Version})
	}
	return a, true
}

// idleAction is the action read from an object that is none: it has no button and no commands.
func idleAction() Action {
	return Action{Mode: ModeClose, Kind: KindCommand, Commands: []Command{}}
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

// OpenPacket is the packet that opens an NPC's dialogue: a scene, or for nil what the NPC says by itself.
func OpenPacket(npc int64, sc *Scene) *packet.NPCDialogue {
	pk := &packet.NPCDialogue{EntityUniqueID: uint64(npc), ActionType: packet.NPCDialogueActionOpen} //nolint:gosec // the ID's bits
	if sc != nil {
		pk.Dialogue, pk.SceneName, pk.NPCName, pk.ActionJSON = string(sc.Text), sc.Tag, string(sc.NPCName), sc.Actions.Packet()
	}
	return pk
}
