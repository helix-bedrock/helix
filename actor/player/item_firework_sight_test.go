package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/projectile"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestRocketBlastSeesHeads checks a rocket blast beside a wall hurts only the mobs whose head
// point it sees: a pig facing the wall has its head point inside the wall and is not hurt, one
// facing away is, and an iron golem's head point is straight above its feet (BDS r18, r20).
func TestRocketBlastSeesHeads(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	p.s.setUpMobs()
	freeze(d)
	// spawnAdult is the pig's event that makes it grown: a baby's head point is half as far ahead.
	const y, wallZ, spawnAdult = 70, 14, "minecraft:spawn_adult"
	type target struct {
		name    string
		event   string
		x, yaw  float32
		hurt    bool
		spawned *Mob
	}
	targets := []*target{
		{name: entityname.Pig, event: spawnAdult, x: 8.5, yaw: 0, hurt: false},
		{name: entityname.Pig, event: spawnAdult, x: 9.5, yaw: 180, hurt: true},
		{name: entityname.IronGolem, x: 4.5, hurt: true},
	}
	for _, c := range targets {
		o, ok := p.s.SpawnMobEvent(d, c.name, mgl32.Vec3{c.x, y, wallZ - 0.5}, c.yaw, c.event)
		if !ok {
			t.Fatal("no", c.name)
		}
		c.spawned = o
	}
	onRegion(d, func(r *world.Region) {
		stone, _ := p.s.reg.Blocks.Block(blockname.Stone)
		for x := 2; x <= 12; x++ {
			for yy := y; yy < y+4; yy++ {
				r.SetBlock(cube.Pos{x, yy, wallZ}, 0, stone)
			}
		}
		for _, c := range targets {
			c.spawned.m.SetHeadYaw(c.yaw)
		}
		star, _ := p.s.NewItem(itemname.FireworkStar, 1, 0)
		f := p.s.LaunchFirework(r, mgl32.Vec3{6.5, y + 1, wallZ - projectile.RocketHalf}, mgl32.Vec3{}, item.NewRocket(1, star), nil)
		vanillaFirework(r, f)
		for _, c := range targets {
			if hurt := c.spawned.m.HealthValue() < c.spawned.m.MaxHealth(); hurt != c.hurt {
				t.Errorf("%s at x %v with head yaw %v: hurt %v, want %v", c.name, c.x, c.yaw, hurt, c.hurt)
			}
		}
	})
}
