package player

import (
	"io/fs"
	"math"
	"sync"
	"sync/atomic"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/mob/npc"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/dialogue"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// NPCs as BDS 1.26.70 runs them: clients draw the dialogue from the NPC's actor data, or from the scene
// they were sent, and say which button was pressed and what was typed into the NPC's editor.

// dialogueCloseTicks is how long after a button's commands the dialogue closes.
const dialogueCloseTicks = 5

// npcPermission is the command level an NPC's commands run at.
const npcPermission = command.GameDirectors

// dialogueState is what the server remembers of the dialogue a player was shown.
type dialogueState struct {
	// mu guards the fields.
	mu sync.Mutex
	// opened is the NPC whose dialogue a command opened, which may be out of the player's reach, until
	// that dialogue closes.
	opened *EntityTarget
	// closes is the NPC whose dialogue closes in closeIn ticks, 0 for none.
	closes  int64
	closeIn int
	// over is the runtime ID of the NPC under the player's crosshair, 0 for none, and offered what the player
	// was told a click on it does. Runs: the player's region.
	over    uint64
	offered string
}

// dialogues are the scenes of the world's behaviour packs.
type dialogues struct {
	// library is nil until they are loaded.
	library atomic.Pointer[dialogue.Library]
}

// LoadDialogues reads the scenes NPCs show from the world's behaviour packs, the topmost pack first, and
// logs those that do not load. Runs: anywhere.
func (h *Host) LoadDialogues(packs []fs.FS) {
	l, problems := dialogue.Load(packs)
	for _, err := range problems {
		h.log.Warn("dialogue left out", "err", err)
	}
	h.dialogues.library.Store(l)
}

// DialogueScene is the scene of a tag. Runs: anywhere.
func (h *Host) DialogueScene(tag string) (*dialogue.Scene, bool) {
	return h.dialogues.library.Load().Find(tag)
}

// NPC is what an NPC says and looks like, nil if the target is none. Runs: anywhere; what of it may be
// used there is up to the state.
func (t EntityTarget) NPC() *npc.State {
	if o, ok := t.e.Owner().(*Mob); ok {
		return o.m.NPC()
	}
	return nil
}

// OpenDialogue shows the player the dialogue of an NPC: a scene, or for nil what the NPC says by itself.
// Runs: anywhere.
func (p *Player) OpenDialogue(t EntityTarget, sc *dialogue.Scene) {
	pk := npcDialogue(t.UniqueID(), sc)
	p.talk.mu.Lock()
	p.talk.opened, p.talk.closeIn = &t, 0
	p.talk.mu.Unlock()
	p.Send(pk)
}

// talkToNPC shows the player what an NPC says when they click it, false for a mob that is none: the scene it
// has for the player alone, or else what it says by itself, which is what a scene given for everybody left it
// with. A scene no pack has any more shows nothing. Runs: the mob's region.
func (p *Player) talkToNPC(o *Mob) bool {
	st := o.m.NPC()
	if st == nil {
		return false
	}
	pk := npcDialogue(o.entity.UniqueID(), nil)
	if tag := st.PlayerScene(p.uniqueID); tag != "" {
		sc, ok := p.s.DialogueScene(tag)
		if !ok {
			return true
		}
		pk = npcDialogue(o.entity.UniqueID(), sc)
	}
	p.Send(pk)
	return true
}

// npcDialogue is the packet that opens an NPC's dialogue: a scene, or for nil what the NPC says by itself.
func npcDialogue(npc int64, sc *dialogue.Scene) *packet.NPCDialogue {
	pk := &packet.NPCDialogue{EntityUniqueID: uint64(npc), ActionType: packet.NPCDialogueActionOpen} //nolint:gosec // the ID's bits
	if sc != nil {
		pk.Dialogue, pk.SceneName, pk.NPCName, pk.ActionJSON = string(sc.Text), sc.Tag, string(sc.NPCName), sc.Actions.Packet()
	}
	return pk
}

// lookAtNPC tells the player what a click on the entity under their crosshair does if it is an NPC: change it
// or talk to it. Looking away takes the words back, and so does the NPC when it goes.
func (p *Player) lookAtNPC(id uint64) {
	var text string
	p.talk.over = 0
	if p.dyingOrLiveNPC(id) != nil {
		p.talk.over, text = id, npc.KeyTalk
		if p.worldBuilder() {
			text = npc.KeyEdit
		}
	}
	if text == p.talk.offered {
		return
	}
	p.talk.offered = text
	p.Send(&packet.SetActorData{EntityRuntimeID: p.runtimeID, EntityMetadata: map[uint32]any{protocol.EntityDataKeyInteractText: text}})
}

// dyingOrLiveNPC is the NPC with a runtime ID near the player, nil for none. One that dies still talks until
// it is gone.
func (p *Player) dyingOrLiveNPC(id uint64) *Mob {
	if o := p.mobIn(id, attackScan); o != nil && o.m.NPC() != nil {
		return o
	}
	return nil
}

// tickDialogue closes the dialogue whose button was pressed, once its time has come, and tells the player when
// a click on the NPC under their crosshair does something else than before. Runs: the player's region.
func (p *Player) tickDialogue() {
	d := &p.talk
	if d.over != 0 {
		p.lookAtNPC(d.over)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closeIn == 0 {
		return
	}
	if d.closeIn--; d.closeIn == 0 {
		p.send(&packet.NPCDialogue{EntityUniqueID: uint64(d.closes), ActionType: packet.NPCDialogueActionClose}) //nolint:gosec // the ID's bits
	}
}

// openedNPC is the NPC with a runtime ID if a command opened its dialogue.
func (d *dialogueState) openedNPC(id uint64) (EntityTarget, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.opened == nil || d.opened.e.RuntimeID() != id {
		return EntityTarget{}, false
	}
	return *d.opened, true
}

// handleNPCRequest is a button pressed in an NPC's dialogue, its opening or closing, or a change made in
// its editor.
func handleNPCRequest(p *Player, pk *packet.NPCRequest) {
	switch pk.RequestType {
	case packet.NPCRequestActionSetActions, packet.NPCRequestActionSetName, packet.NPCRequestActionSetSkin, packet.NPCRequestActionSetInteractText:
		if !p.worldBuilder() {
			return
		}
	}
	if t, ok := p.talk.openedNPC(pk.EntityRuntimeID); ok {
		if pk.RequestType == packet.NPCRequestActionExecuteClosingCommands {
			p.talk.mu.Lock()
			p.talk.opened = nil
			p.talk.mu.Unlock()
		}
		if t.e.Region() != p.entity.Region() {
			RunOnTarget(t, func(t command.Target) {
				if t, ok := t.(EntityTarget); ok {
					p.requestNPC(t, pk)
				}
			})
			return
		}
		p.requestNPC(EntityTarget{e: t.e}, pk)
		return
	}
	if o := p.mobIn(pk.EntityRuntimeID, pickReachCreative+1); o != nil && p.inPickReach(world.BlockAt(o.entity.Position())) {
		p.requestNPC(EntityTarget{e: o.entity}, pk)
	}
}

// requestNPC does what the player asked of an NPC. Runs: the NPC's region.
func (p *Player) requestNPC(t EntityTarget, pk *packet.NPCRequest) {
	st := t.NPC()
	if st == nil || t.e.Removed() {
		return
	}
	actions := func() dialogue.Actions { return st.Actions(p.s.dialogues.library.Load(), pk.SceneName) }
	switch pk.RequestType {
	case packet.NPCRequestActionSetActions:
		st.SetActions(dialogue.TypedActions(pk.CommandString))
	case packet.NPCRequestActionSetName:
		st.SetName(pk.CommandString)
	case packet.NPCRequestActionSetSkin:
		st.SetSkin(int(pk.ActionType))
	case packet.NPCRequestActionSetInteractText:
		st.SetText(pk.CommandString)
	case packet.NPCRequestActionExecuteAction:
		list, i := actions(), int(pk.ActionType)
		if i >= len(list) {
			return
		}
		if list[i].Mode == dialogue.ModeButton && list[i].Kind == dialogue.KindCommand {
			p.talk.mu.Lock()
			p.talk.closes, p.talk.closeIn = t.UniqueID(), dialogueCloseTicks
			p.talk.mu.Unlock()
		}
		p.runNPCAction(t, list[i])
	case packet.NPCRequestActionExecuteOpeningCommands:
		p.runNPCActions(t, actions(), dialogue.ModeOpen)
	case packet.NPCRequestActionExecuteClosingCommands:
		p.runNPCActions(t, actions(), dialogue.ModeClose)
	}
}

// runNPCActions runs every action of a mode. Runs: the NPC's region.
func (p *Player) runNPCActions(t EntityTarget, list dialogue.Actions, mode dialogue.Mode) {
	for _, a := range list {
		if a.Mode == mode {
			p.runNPCAction(t, a)
		}
	}
}

// runNPCAction runs an action's commands as the NPC, with the player as @initiator. Nobody is told what
// they answer. Runs: the NPC's region.
func (p *Player) runNPCAction(t EntityTarget, a dialogue.Action) {
	if a.Kind != dialogue.KindCommand {
		return
	}
	for _, line := range a.Commands {
		if t.e.Removed() {
			return
		}
		c := NewContextSource(&npcSource{h: p.s, t: t})
		c.executor, c.posEntity, c.initiator, c.runOn, c.dim = t, t, p, t.e.Region(), t.Dimension()
		p.s.commands.Execute(c, line.Line)
	}
}

// npcSource is an NPC running the commands of its dialogue.
type npcSource struct {
	h *Host
	// t is the NPC.
	t EntityTarget
}

// Name is the NPC's name tag.
func (s *npcSource) Name() string { return s.t.Name() }

// Permission is the level of every NPC.
func (s *npcSource) Permission() command.Permission { return npcPermission }

// Position is where the NPC stands.
func (s *npcSource) Position() mgl32.Vec3 { return s.t.feet() }

// Rotation is where the NPC looks.
func (s *npcSource) Rotation() (yaw, pitch float32) {
	rot := s.t.Rotation()
	return rot.Yaw, rot.Pitch
}

// Targets resolves a selector around the NPC.
func (s *npcSource) Targets(sel command.Selector) []command.Target {
	c := NewContextSource(s)
	c.executor = s.t
	return c.Targets(sel)
}

// InDialogueRange reports whether /dialogue may show the player the dialogue of an NPC: as far as the
// dimension's simulation distance, height left out. Runs: the NPC's region or from another.
func (p *Player) InDialogueRange(t EntityTarget, d *world.Dimension) bool {
	off := t.position().Sub(p.State().Position)
	return math.Hypot(float64(off[0]), float64(off[2])) <= float64(d.SimulationDistance()*blocksInChunk)
}

// The keys an NPC saves its state under. BDS spells the text's so.
const (
	mobKeyNPCName    = "RawtextName"
	mobKeyNPCText    = "InterativeText"
	mobKeyNPCActions = "Actions"
	mobKeyNPCScene   = "SceneName"
	// mobKeyNPCPlayerScenes is a list with the scene of each player given one of their own.
	mobKeyNPCPlayerScenes = "PlayerSceneMapping"
	mobKeyNPCPlayer       = "PlayerID"
	// mobKeyNPCOldSkin and mobKeyNPCOldPage are what old worlds have: the name of its skin, and the page
	// its one button opened.
	mobKeyNPCOldSkin = "SkinId"
	mobKeyNPCOldPage = "Url"
)

// npcFields are the values an NPC saves.
var npcFields = []mobField{
	npcText(mobKeyNPCName, func(v *npc.Saved) *dialogue.Text { return &v.Name }),
	npcText(mobKeyNPCText, func(v *npc.Saved) *dialogue.Text { return &v.Text }),
	{mobKeyNPCActions, func(o *Mob) any { return o.m.NPC().Saved().Actions.Data() }, func(o *Mob, v any) {
		text, _ := v.(string)
		o.changeNPC(func(s *npc.Saved) { s.Actions = dialogue.SavedActions(text) })
	}},
	{mobKeyNPCScene, func(o *Mob) any {
		if tag := o.m.NPC().Saved().Scene; tag != "" {
			return tag
		}
		return nil
	}, func(o *Mob, v any) {
		tag, _ := v.(string)
		o.changeNPC(func(s *npc.Saved) { s.Scene = tag })
	}},
	{mobKeyNPCPlayerScenes, func(o *Mob) any {
		scenes := o.m.NPC().Saved().PlayerScenes
		list := make([]any, 0, len(scenes))
		for id, tag := range scenes {
			list = append(list, map[string]any{mobKeyNPCPlayer: id, mobKeyNPCScene: tag})
		}
		return list
	}, func(o *Mob, v any) {
		list, _ := v.([]any)
		scenes := map[int64]string{}
		for _, e := range list {
			m, _ := e.(map[string]any)
			id, ok := m[mobKeyNPCPlayer].(int64)
			if tag, _ := m[mobKeyNPCScene].(string); ok {
				scenes[id] = tag
			}
		}
		o.changeNPC(func(s *npc.Saved) { s.PlayerScenes = scenes })
	}},
	{mobKeyNPCOldSkin, unsaved, func(o *Mob, v any) {
		name, _ := v.(string)
		if i, ok := npc.OldSkin(name); ok {
			o.m.NPC().SetSkin(i)
		}
	}},
	{mobKeyNPCOldPage, unsaved, func(o *Mob, v any) {
		if page, ok := v.(string); ok {
			o.changeNPC(func(s *npc.Saved) { s.Actions = append(s.Actions, dialogue.OldPage(page)) })
		}
	}},
}

// unsaved is the value of a key that is only read, from old worlds.
func unsaved(*Mob) any { return nil }

// npcText is one of an NPC's texts, empty for a save without it.
func npcText(key string, of func(v *npc.Saved) *dialogue.Text) mobField {
	return mobField{key: key, save: func(o *Mob) any {
		v := o.m.NPC().Saved()
		return string(*of(&v))
	}, load: func(o *Mob, v any) {
		text, _ := v.(string)
		o.changeNPC(func(s *npc.Saved) { *of(s) = dialogue.Text(text) })
	}}
}

// changeNPC changes what is saved of an NPC being loaded.
func (o *Mob) changeNPC(change func(v *npc.Saved)) {
	v := o.m.NPC().Saved()
	change(&v)
	o.m.NPC().Restore(v)
}
