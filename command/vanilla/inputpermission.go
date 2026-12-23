package vanilla

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
)

// /inputpermission as BDS 1.26.70 has it. Its answers are whole English sentences, spaces and
// all, not translation keys.

var inputPermissionSpec = command.Spec{
	Name: "inputpermission", Description: "commands.inputpermission.description", Permission: command.GameDirectors,
	Overloads: []command.Runnable{inputPermissionSet{}, inputPermissionQuery{}},
}

// inputPermission is an input a player may be kept from.
type inputPermission string

// inputKind is what an inputPermission locks and what the answers call it.
type inputKind struct {
	lock  player.InputLock
	label string
}

// inputKinds are the inputs by their word; the spaces at the end of some labels are BDS's.
var inputKinds = map[inputPermission]inputKind{
	"camera": {player.LockCamera, "Camera"}, "movement": {player.LockMovement, "Movement"},
	"jump": {player.LockJump, "Jump"}, "lateral_movement": {player.LockLateralMovement, "Lateral Movement "},
	"sneak": {player.LockSneak, "Sneak"}, "dismount": {player.LockDismount, "Dismount "},
	"mount": {player.LockMount, "Mount "}, "move_backward": {player.LockMoveBackward, "Move Backward"},
	"move_forward": {player.LockMoveForward, "Move Forward "}, "move_left": {player.LockMoveLeft, "Move Left"},
	"move_right": {player.LockMoveRight, "Move Right"},
}

// Type is the enum's name in BDS.
func (inputPermission) Type() string { return "permission" }

// Options are the inputs, in BDS's order.
func (inputPermission) Options(command.Source) []string {
	return []string{
		"camera", "movement", "jump", "lateral_movement", "sneak", "dismount", "mount", "move_backward",
		"move_forward", "move_left", "move_right",
	}
}

// inputState is whether an input works.
type inputState string

// The states of an input.
const (
	inputEnabled  inputState = "enabled"
	inputDisabled inputState = "disabled"
)

// Type is the enum's name in BDS.
func (inputState) Type() string { return "state" }

// Options are the states.
func (inputState) Options(command.Source) []string {
	return []string{string(inputEnabled), string(inputDisabled)}
}

// inputPermissionSet is /inputpermission set <targets> <permission> <state>.
type inputPermissionSet struct {
	Option     command.Literal `cmd:"set"`
	Targets    command.Targets
	Permission inputPermission
	State      inputState
}

// inputPermissionQuery is /inputpermission query <targets> <permission> [state].
type inputPermissionQuery struct {
	Option     command.Literal `cmd:"query"`
	Targets    command.TargetsOrNone
	Permission inputPermission
	State      command.Optional[inputState]
}

// Run locks the input for every target, or gives it back.
func (c inputPermissionSet) Run(_ command.Source, out *command.Output) {
	list, ok := onlyPlayers(out, c.Targets.List)
	if !ok {
		return
	}
	kind := inputKinds[c.Permission]
	for _, p := range list {
		p.LockInput(kind.lock, c.State == inputDisabled)
	}
	who := list[0].Name()
	if len(list) > 1 {
		who = strconv.Itoa(len(list)) + " players"
	}
	out.Success(fmt.Sprintf("%s input %s for %s  ", kind.label, c.State, who), strconv.Itoa(len(list)))
}

// Run counts the targets that have the input and those that do not, or only one of the two,
// and names those that have it or are in the state asked for. Nobody found is no failure.
func (c inputPermissionQuery) Run(_ command.Source, out *command.Output) {
	list := players(c.Targets.List)
	if len(list) != len(c.Targets.List) {
		out.Fail("commands.generic.targetNotPlayer")
		return
	}
	kind := inputKinds[c.Permission]
	names := map[inputState][]string{}
	for _, p := range list {
		state := inputEnabled
		if p.InputLocks()&kind.lock != 0 {
			state = inputDisabled
		}
		names[state] = append(names[state], p.Name())
	}
	text, named := fmt.Sprintf("<%s>: %d enabled | %d disabled", kind.label, len(names[inputEnabled]), len(names[inputDisabled])), inputEnabled
	if c.State.Set {
		named = c.State.Value
		text = fmt.Sprintf("<%s>: %d %s", kind.label, len(names[named]), named)
	}
	out.Success(text, strings.Join(names[named], ", "))
}
