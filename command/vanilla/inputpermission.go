package vanilla

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
)

// /inputpermission as BDS 1.26.70 has it. Its answers are whole English sentences, spaces and
// all, not translation keys.

var inputPermissionSpec = command.Spec{
	Name: commandname.Inputpermission, Permission: command.GameDirectors,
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
	commandword.Camera: {player.LockCamera, "Camera"}, commandword.Movement: {player.LockMovement, "Movement"},
	commandword.Jump: {player.LockJump, "Jump"}, commandword.LateralMovement: {player.LockLateralMovement, "Lateral Movement "},
	commandword.Sneak: {player.LockSneak, "Sneak"}, commandword.Dismount: {player.LockDismount, "Dismount "},
	commandword.Mount: {player.LockMount, "Mount "}, commandword.MoveBackward: {player.LockMoveBackward, "Move Backward"},
	commandword.MoveForward: {player.LockMoveForward, "Move Forward "}, commandword.MoveLeft: {player.LockMoveLeft, "Move Left"},
	commandword.MoveRight: {player.LockMoveRight, "Move Right"},
}

// Type is the enum's name in BDS.
func (inputPermission) Type() string { return commandenum.Permission }

// inputState is whether an input works.
type inputState string

// The states of an input.
const (
	inputEnabled  inputState = commandword.Enabled
	inputDisabled inputState = commandword.Disabled
)

// Type is the enum's name in BDS.
func (inputState) Type() string { return commandenum.State }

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
		out.Fail(messagekey.CommandsGenericTargetNotPlayer)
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
