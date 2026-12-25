package player

import (
	"slices"
	"sync/atomic"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/family"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/game/aimassist"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Aim assist as /aimassist gives it. The client does the aiming; it tells the server whether its
// device and settings allow it, and only then is it given one. The server tells all clients how much
// each kind of mob counts as a target (aimassist.Table), by the numbers mobs and players carry in
// their actor data.

// playerFamilies are the type families of a player as a target.
var playerFamilies = []string{family.Player, family.Mob}

// aimAssistState is the aim assist one player has.
type aimAssistState struct {
	// allowed is set while the client says that it may be given aim assist. Runs: anywhere.
	allowed atomic.Bool
	// wanted is the preset SetAimAssist gave last, nil for none. Runs: anywhere.
	wanted atomic.Pointer[string]
	// using is wanted as the host's table counts it. Runs: the player's region.
	using *string
	// preset, category and target are the player's numbers in the table as clients were last told:
	// what it aims by, and what it is as a target. They stay when the help ends, as on BDS. Runs: the player's region.
	preset, category, target aimassist.Index
}

// data writes the numbers into the player's actor data.
func (a *aimAssistState) data(md protocol.EntityMetadata) {
	md[protocol.EntityDataKeyAimAssistPriorityPresetID] = a.preset.Data()
	md[protocol.EntityDataKeyAimAssistPriorityCategoryID] = a.category.Data()
	md[protocol.EntityDataKeyAimAssistPriorityActorID] = a.target.Data()
}

// AimAssist is how a player's aim is helped.
type AimAssist struct {
	// Preset is the full name of the preset that says what is aimed at.
	Preset string
	// Angle is how far to the sides and up or down of the view targets are looked for, in degrees.
	Angle mgl32.Vec2
	// Distance is how far away a target may be, in blocks.
	Distance float32
	// Mode is protocol.AimAssistTargetModeAngle or protocol.AimAssistTargetModeDistance.
	Mode byte
}

// DefaultAimAssist is the help BDS gives when nothing more is said.
func DefaultAimAssist() AimAssist {
	return AimAssist{Preset: data.DefaultAimAssistPreset, Angle: mgl32.Vec2{50, 50}, Distance: 8.5, Mode: protocol.AimAssistTargetModeAngle}
}

// noAimAssist is what BDS sends beside the word that the help ends.
func noAimAssist() AimAssist {
	return AimAssist{Angle: mgl32.Vec2{30, 45}, Distance: 5.7, Mode: protocol.AimAssistTargetModeAngle}
}

// HasAimAssistPreset reports whether there is an aim assist preset of that full name. Runs: anywhere.
func (s *Host) HasAimAssistPreset(name string) bool {
	return slices.ContainsFunc(s.reg.CameraAimAssist.Presets, func(p protocol.CameraAimAssistPreset) bool { return p.Identifier == name })
}

// SetAimAssist helps the player's aim until ClearAimAssist; false if the client does not allow it.
// Runs: anywhere.
func (p *Player) SetAimAssist(a AimAssist) bool {
	if !p.aimAssist.allowed.Load() {
		return false
	}
	p.sendAimAssist(a, packet.CameraAimAssistActionSet)
	p.aimAssist.wanted.Store(&a.Preset)
	return true
}

// ClearAimAssist ends the help SetAimAssist gave. Runs: anywhere.
func (p *Player) ClearAimAssist() {
	p.aimAssist.wanted.Store(nil)
	p.sendAimAssist(noAimAssist(), packet.CameraAimAssistActionClear)
}

// sendAimAssist tells the client of a change of its aim assist.
func (p *Player) sendAimAssist(a AimAssist, action byte) {
	p.sendNow(&packet.CameraAimAssist{Preset: a.Preset, Angle: a.Angle, Distance: a.Distance, TargetMode: a.Mode, Action: action})
}

// handleAimAssist keeps whether the client allows aim assist, and ends it when the client asks.
func handleAimAssist(p *Player, pk *packet.ClientCameraAimAssist) {
	p.aimAssist.allowed.Store(pk.AllowAimAssist)
	if pk.Action == packet.ClientCameraAimAssistActionClear {
		p.ClearAimAssist()
	}
}

// tickAimAssist follows SetAimAssist and ClearAimAssist, and keeps the numbers of what the player
// holds and of itself. Runs: the player's region.
func (p *Player) tickAimAssist(r *world.Region) {
	a, table := &p.aimAssist, p.s.aimAssist
	if want := a.wanted.Load(); want != a.using {
		if want != nil {
			table.Join(*want)
		}
		p.leaveAimAssist()
		a.using = want
	}
	if a.using != nil {
		preset, category := table.Held(*a.using, p.inventory.Held().Name)
		if preset != a.preset || category != a.category {
			a.preset, a.category = preset, category
			p.showData(protocol.EntityMetadata{
				protocol.EntityDataKeyAimAssistPriorityPresetID:   preset.Data(),
				protocol.EntityDataKeyAimAssistPriorityCategoryID: category.Data(),
			})
		}
	}
	if !p.s.aimAssistDue(r) {
		return
	}
	if target := table.Target(entityname.Player, playerFamilies); target != a.target {
		a.target = target
		p.showData(protocol.EntityMetadata{protocol.EntityDataKeyAimAssistPriorityActorID: target.Data()})
	}
}

// leaveAimAssist takes the player out of the table's count, until its next tick counts it again.
// Runs: the player's region.
func (p *Player) leaveAimAssist() {
	if a := &p.aimAssist; a.using != nil {
		p.s.aimAssist.Leave(*a.using)
		a.using = nil
	}
}

// aimAssistDue reports whether targets are looked at in this tick of r.
func (s *Host) aimAssistDue(r *world.Region) bool {
	return s.aimAssist.Active() && r.CurrentTick()%aimassist.UpdateTicks == 0
}

// tickAimTarget keeps the mob's number as a target of aim assist. Runs: the mob's region.
func (m *Mob) tickAimTarget(r *world.Region) {
	if !m.s.aimAssistDue(r) {
		return
	}
	if target := m.s.aimAssist.Target(m.m.Type(), m.m.Families()); target != m.aimTarget {
		m.aimTarget = target
		m.FlagsChanged(m.m)
	}
}
