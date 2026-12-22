package player

import (
	"time"

	"github.com/helix-bedrock/protocol/packet"
)

// handleRequestAbility answers a client that asks for one ability for itself, as BDS does.
// Only flying can be had this way, by a player who may fly, is creative or may change
// permissions; everyone is told when it changes. Any other ability, a value that is not a
// yes or no, or a player who may not fly changes nothing, and the sender is shown its real
// abilities. Each request costs a command credit (see commandCreditMax). Runs: the sender's
// region.
func handleRequestAbility(p *Player, pk *packet.RequestAbility) {
	if !p.spendCommand(time.Now()) {
		return
	}
	on, isFlag := pk.Value.(bool)
	may := p.creative() || p.abilities.Flag(AbilityMayFly) || p.mayChangePermissions()
	real := &packet.UpdateAbilities{}
	switch asked := pk.Ability == packet.AbilityFlying && isFlag; {
	case asked && on == p.abilities.layers[AbilityLayerBase][AbilityFlying].flag:
		return
	case asked && may && p.askFlying(on):
		real.AbilityData = p.abilities.Data(p.uniqueID)
		p.broadcast(real)
	default:
		p.s.log.Debug("Ability request refused", "name", p.name, "ability", pk.Ability, "value", pk.Value)
		real.AbilityData = p.abilities.Data(p.uniqueID)
	}
	p.send(real)
	p.flush()
}
