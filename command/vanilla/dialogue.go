package vanilla

import (
	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/mob/npc"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/dialogue"
)

// dialogueSpec is /dialogue as BDS 1.26.70 has it, which shows players an NPC's dialogue or changes it.
var dialogueSpec = command.Spec{
	Name: commandname.Dialogue, Permission: command.GameDirectors,
	Overloads: []command.Runnable{dialogueOpen{}, dialogueChange{}},
}

type (
	// dialogueOpenKind and dialogueChangeKind are the lists of the one word each.
	dialogueOpenKind   struct{}
	dialogueChangeKind struct{}
)

// enum is the list's name in BDS.
func (dialogueOpenKind) enum() string { return commandenum.DialogueOpenAction }

// enum is the list's name in BDS.
func (dialogueChangeKind) enum() string { return commandenum.DialogueChangeAction }

// dialogueOpen is /dialogue open <npc> <player> [sceneName].
type dialogueOpen struct {
	Open      fixedWord[dialogueOpenKind] `cmd:"mode"`
	NPC       command.TargetsOrNone       `cmd:"npc"`
	Player    command.Targets             `cmd:"player"`
	SceneName command.Optional[string]    `cmd:"sceneName"`
}

// Run shows each player the scene named, or else the one the NPC has for them alone, or else what the NPC
// says by itself. Players too far from the NPC are named in an answer of their own.
func (c dialogueOpen) Run(src command.Source, out *command.Output) {
	t, state, ok := oneNPC(out, c.NPC)
	h, known := player.SourceHost(src)
	if !ok || !known {
		return
	}
	var far, shown []command.Target
	for _, target := range c.Player.List {
		p, ok := target.(*player.Player)
		if !ok {
			continue
		}
		if !p.InDialogueRange(t, player.SourceDimension(src)) {
			far = append(far, target)
			continue
		}
		tag := c.SceneName.Value
		if tag == "" {
			tag = state.PlayerScene(p.RideID())
		}
		var scene *dialogue.Scene
		if tag != "" {
			if scene, ok = h.DialogueScene(tag); !ok {
				out.Fail(messagekey.CommandsDialogueInvalidScene)
				continue
			}
		}
		p.OpenDialogue(t, scene)
		shown = append(shown, target)
	}
	if len(far) > 0 {
		out.Fail(messagekey.CommandsDialogueNpcNotInRange, targetNames(far))
	}
	if len(shown) > 0 {
		out.Success(messagekey.CommandsDialogueSuccess, targetNames(shown))
	}
}

// dialogueChange is /dialogue change <npc> <sceneName> [players].
type dialogueChange struct {
	Change    fixedWord[dialogueChangeKind]           `cmd:"mode"`
	NPC       command.TargetsOrNone                   `cmd:"npc"`
	SceneName string                                  `cmd:"sceneName"`
	Players   command.Optional[command.TargetsOrNone] `cmd:"players"`
}

// Run gives the NPC a scene for everybody, or for the players named alone; nothing is said if none of
// those is found.
func (c dialogueChange) Run(src command.Source, out *command.Output) {
	t, state, ok := oneNPC(out, c.NPC)
	h, known := player.SourceHost(src)
	if !ok || !known {
		return
	}
	scene, ok := h.DialogueScene(c.SceneName)
	if !ok {
		out.Fail(messagekey.CommandsDialogueInvalidScene)
		return
	}
	if !c.Players.Set {
		if player.OnSource(src, t) {
			state.SetScene(scene)
		} else {
			player.RunOnTarget(t, func(command.Target) { state.SetScene(scene) })
		}
		out.Success(messagekey.CommandsDialogueChangeSuccess)
		return
	}
	var given []command.Target
	for _, target := range c.Players.Value.List {
		if p, ok := target.(*player.Player); ok {
			state.SetPlayerScene(p.RideID(), scene)
			given = append(given, target)
		}
	}
	if len(given) > 0 {
		out.Success(messagekey.CommandsDialogueChangePerPlayerSuccess, targetNames(given))
	}
}

// oneNPC is the only target of a list, which must be an NPC, or false after answering why there is none.
func oneNPC(out *command.Output, targets command.TargetsOrNone) (player.EntityTarget, *npc.State, bool) {
	switch len(targets.List) {
	case 0:
		out.Fail(command.KeyNoTarget)
		out.Fail(messagekey.CommandsDialogueNpcNotFound)
		return player.EntityTarget{}, nil, false
	case 1:
	default:
		out.Fail(messagekey.CommandsDialogueTooManyNPCs)
		return player.EntityTarget{}, nil, false
	}
	t, ok := targets.List[0].(player.EntityTarget)
	if ok {
		if state := t.NPC(); state != nil {
			return t, state, true
		}
	}
	out.Fail(messagekey.CommandsDialogueNoNpcComponent)
	return player.EntityTarget{}, nil, false
}
