package player

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// NameTag is the name shown over the player's head: its name, unless a plugin set another.
// Runs: the player's region.
func (p *Player) NameTag() string {
	if p.nameTag != "" {
		return p.nameTag
	}
	return p.name
}

// SetNameTag shows tag over the player's head, to everyone who sees it, in place of its name;
// "" shows its name again. The player list, chat and commands still use its name. Runs: the
// player's region.
func (p *Player) SetNameTag(tag string) {
	p.nameTag = tag
	p.showData(protocol.EntityMetadata{protocol.EntityDataKeyName: p.NameTag()})
}

// ScoreTag is the line shown under the player's name tag, "" for none. Runs: the player's
// region.
func (p *Player) ScoreTag() string { return p.scoreTag }

// SetScoreTag shows text under the player's name tag to everyone who sees it, where a
// scoreboard's belowname slot shows a score; "" shows none. Runs: the player's region.
// The world scoreboard's belowname slot writes the same line when the player's score
// changes, as BDS does.
func (p *Player) SetScoreTag(text string) {
	p.belowNameTag = false
	p.showScoreTag(text)
}

// showScoreTag shows text under the player's name tag. Runs: the player's region.
func (p *Player) showScoreTag(text string) {
	p.scoreTag = text
	p.showData(protocol.EntityMetadata{protocol.EntityDataKeyScore: text})
}

// showData sends the player's actor data entries in meta to everyone who sees it and to
// itself.
func (p *Player) showData(meta protocol.EntityMetadata) {
	if p.entity == nil {
		return
	}
	pk := actorDataAt(p.runtimeID, meta, p.entity.Tick())
	p.entity.Send(pk)
	p.send(pk)
	p.flush()
}

// SendBlock shows the player alone block at pos in place of what is there, until the block
// there changes, ResetBlock, or its client loads the chunk again: the world does not change.
// Runs: the player's region.
func (p *Player) SendBlock(pos cube.Pos, block uint32) {
	p.send(&packet.UpdateBlock{Position: blockPos(pos), NewBlockRuntimeID: p.s.reg.Blocks.Hash(block), Flags: world.UpdateBlockFlags})
	p.flush()
}

// ResetBlock shows the player the block at pos as it is again, after SendBlock; false if the
// chunk there is not in the player's region. Runs: the player's region.
func (p *Player) ResetBlock(pos cube.Pos) bool {
	if p.entity == nil {
		return false
	}
	r := p.entity.Region()
	if r == nil {
		return false
	}
	if _, ok := r.Block(pos, 0); !ok {
		return false
	}
	p.sendBlock(r, pos)
	p.flush()
	return true
}

// HUDElement is a part of the screen a player is shown over the world.
type HUDElement int32

// The HUD elements, as the game numbers them.
const (
	HUDPaperDoll HUDElement = iota
	HUDArmour
	HUDToolTips
	HUDTouchControls
	HUDCrosshair
	HUDHotBar
	HUDHealth
	HUDProgressBar
	HUDHunger
	HUDAirBubbles
	HUDHorseHealth
	HUDStatusEffects
	HUDItemText
)

// HideHUD hides elements of the player's HUD until ShowHUD shows them or it joins again.
// Runs: anywhere.
func (p *Player) HideHUD(elements ...HUDElement) { p.setHUD(packet.HudVisibilityHide, elements) }

// ShowHUD shows elements of the player's HUD that HideHUD hid. Runs: anywhere.
func (p *Player) ShowHUD(elements ...HUDElement) { p.setHUD(packet.HudVisibilityReset, elements) }

// setHUD sends the visibility of elements.
func (p *Player) setHUD(visibility int32, elements []HUDElement) {
	if len(elements) == 0 {
		return
	}
	ids := make([]int32, len(elements))
	for i, e := range elements {
		ids[i] = int32(e)
	}
	p.sendNow(&packet.SetHud{Elements: ids, Visibility: visibility})
}

// ShakeCamera shakes the player's camera for seconds at intensity (0 to 4, as /camerashake
// takes); a rotational shake turns the view rather than moving it. A shake added while one
// runs adds to it. Runs: anywhere.
func (p *Player) ShakeCamera(intensity, seconds float32, rotational bool) {
	kind := packet.CameraShakeTypePositional
	if rotational {
		kind = packet.CameraShakeTypeRotational
	}
	p.sendNow(&packet.CameraShake{Intensity: min(max(intensity, 0), maxShake), Duration: max(seconds, 0), Type: kind, Action: packet.CameraShakeActionAdd})
}

// maxShake is the strongest shake /camerashake takes.
const maxShake = 4

// StopCameraShake stops the player's camera shaking. Runs: anywhere.
func (p *Player) StopCameraShake() {
	p.sendNow(&packet.CameraShake{Action: packet.CameraShakeActionStop})
}
