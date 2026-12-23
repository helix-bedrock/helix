package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// With the rule on the flag follows the request at most once a second; with it off a
// request is dropped and the flag cleared.
func TestArmorVisibility(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	p.flush = func() {}
	p.entity = d.NewEntity(world.EntityConfig{UniqueID: 2, RuntimeID: p.s.runtimeIDs.Add(1), Pos: mgl32.Vec3{4, 0, 5}, Owner: p})
	d.Add(p.entity)
	waitRegion(t, d, func(*world.Region) bool { return p.entity.Region() != nil })
	onRegion(d, func(*world.Region) {
		handleToggleArmorVisibility(p, &packet.PlayerToggleArmorVisibilityRequest{HideArmor: true})
		p.tickArmorVisibility()
		if p.armor.hidden {
			t.Fatal("hidden with the rule off")
		}
		if p.armor.asked {
			t.Fatal("request kept with the rule off")
		}
		p.s.ruleSet.Load().InvisibleArmor = true
		handleToggleArmorVisibility(p, &packet.PlayerToggleArmorVisibilityRequest{HideArmor: true})
		p.tickArmorVisibility()
		if !p.armor.hidden || p.actorFlagsThree() != 1<<4 {
			t.Fatalf("not hidden: %+v", p.armor)
		}
		handleToggleArmorVisibility(p, &packet.PlayerToggleArmorVisibilityRequest{HideArmor: false})
		p.tickArmorVisibility()
		if !p.armor.hidden {
			t.Fatal("changed back within a second")
		}
		p.armor.until = 0
		p.tickArmorVisibility()
		if p.armor.hidden {
			t.Fatal("not shown after the wait")
		}
		data := map[string]any{}
		p.saveArmorVisibility(data)
		if data[hideArmorTag] != uint8(0) {
			t.Fatalf("saved %v", data[hideArmorTag])
		}
	})
}
