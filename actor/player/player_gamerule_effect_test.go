package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// withRule runs fn once with the rule set changes made by set off and once on.
func withRule(p *Player, set func(on bool), fn func(on bool)) {
	for _, on := range []bool{false, true} {
		rules := *p.s.rules()
		p.s.ruleSet.Store(&rules)
		set(on)
		fn(on)
	}
}

// TestRuleNaturalRegeneration heals a full player only with naturalregeneration on.
func TestRuleNaturalRegeneration(t *testing.T) {
	p, d := apiWorld(t, func(*Setup) {})
	onRegion(d, func(*world.Region) {
		withRule(p, func(on bool) { p.s.ruleSet.Load().NaturalRegeneration = on }, func(on bool) {
			p.SetHealth(5)
			for range 200 {
				vanillaFoodTick(p)
			}
			if healed := p.Health() > 5; healed != on {
				t.Errorf("naturalregeneration %v: health %v after ten seconds", on, p.Health())
			}
		})
	})
}

// TestRuleTNTDropDecay has TNT drop everything it breaks only with tntexplosiondropdecay off.
func TestRuleTNTDropDecay(t *testing.T) {
	p, d := commandWorld(t)
	onRegion(d, func(*world.Region) {
		withRule(p, func(on bool) { p.s.ruleSet.Load().TNTExplosionDropDecay = on }, func(on bool) {
			if all := (&PrimedTNT{s: p.s, power: 4}).explosion(p.entity, p.entity.Position()).DropRadius == 1; all == on {
				t.Errorf("tntexplosiondropdecay %v: everything drops is %v", on, all)
			}
		})
	})
}

// TestRuleProjectilesBreakBlocks has a projectile break a pot only with
// projectilescanbreakblocks on.
func TestRuleProjectilesBreakBlocks(t *testing.T) {
	p, d := commandWorld(t)
	onRegion(d, func(r *world.Region) {
		withRule(p, func(on bool) { p.s.ruleSet.Load().ProjectilesCanBreakBlocks = on }, func(on bool) {
			pos := cube.Pos{4, -40, 4}
			setNamed(t, p, r, pos, blockname.DecoratedPot, nil)
			p.s.ProjectileHitPot(r, pos)
			if b, _ := r.Block(pos, 0); (b == p.s.reg.Blocks.Air()) != on {
				t.Errorf("projectilescanbreakblocks %v: the pot is now %s", on, p.s.reg.Blocks.Name(b))
			}
		})
	})
}
