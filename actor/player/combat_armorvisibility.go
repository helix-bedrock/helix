package player

import (
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Hidden armour, matching BDS 1.26.70: with the invisiblearmor game rule on, a player
// may ask (PlayerToggleArmorVisibilityRequest) to have its armour hidden. The server
// sets an actor flag the clients draw from; it changes at most once a second.
const (
	// actorFlagArmorHidden is BDS's actor flag for hidden armour. Flags from 128 on
	// go in the third flag set, entity data key 139.
	actorFlagArmorHidden = 132
	flagsThreeFirst      = 128
	actorDataKeyFlags3   = protocol.EntityDataKeyReserved139
	// armorToggleTicks is how long after a change the flag may change again.
	armorToggleTicks = 20
	// hideArmorTag is where BDS saves the flag on the player.
	hideArmorTag = "HideArmor"
)

// armorVisibility is a player's hidden armour state.
type armorVisibility struct {
	// asked says a request is pending: hide is what was asked for, and the flag may
	// change again from tick until.
	asked bool
	hide  bool
	until uint64
	// hidden is the actor flag.
	hidden bool
}

// handleToggleArmorVisibility is BDS's handler: it only records what was asked; the
// tick decides.
func handleToggleArmorVisibility(p *Player, pk *packet.PlayerToggleArmorVisibilityRequest) {
	p.armor.asked, p.armor.hide = true, pk.HideArmor
}

// tickArmorVisibility is BDS's tick for hidden armour. With the rule off a request
// is dropped and the flag cleared at once; with it on the flag follows the request,
// no more than once in armorToggleTicks. A request to show armour is done with once
// the flag is clear and the wait is over. Runs: the player's region, once a tick.
func (p *Player) tickArmorVisibility() {
	a := &p.armor
	if !a.asked || p.entity == nil {
		return
	}
	now := p.entity.Tick()
	if !p.s.rules().InvisibleArmor {
		a.hide = false
		if a.hidden {
			a.hidden = false
			p.sendArmorFlag()
		}
	} else if a.hide != a.hidden && now >= a.until {
		a.hidden = a.hide
		a.until = now + armorToggleTicks
		p.sendArmorFlag()
	}
	if !a.hide && !a.hidden && now >= a.until {
		a.asked = false
	}
}

// actorFlagsThree is the third actor flag set.
func (p *Player) actorFlagsThree() int64 {
	if p.armor.hidden {
		return 1 << (actorFlagArmorHidden - flagsThreeFirst)
	}
	return 0
}

// sendArmorFlag shows the flag to those who see the player and to the player.
func (p *Player) sendArmorFlag() {
	if r := p.entity.Region(); r != nil {
		r.Broadcast(p.eyeBlock(), actorDataAt(p.runtimeID, protocol.EntityMetadata{actorDataKeyFlags3: p.actorFlagsThree()}, p.entity.Tick()), nil)
	}
}

// loadArmorVisibility reads the saved flag as BDS does: as a request to hide, which
// the tick applies when the rule is on.
func (p *Player) loadArmorVisibility(data map[string]any) {
	if b, ok := data[hideArmorTag].(uint8); ok && b != 0 {
		p.armor.asked, p.armor.hide = true, true
	}
}

// saveArmorVisibility saves the flag, as BDS does.
func (p *Player) saveArmorVisibility(data map[string]any) {
	data[hideArmorTag] = nbtnum.Bool(p.armor.hidden)
}
