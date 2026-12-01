package player

import (
	"math"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// hiveTestRadius is how far from the player the hive test reaches, in blocks.
const hiveTestRadius = 8

// HiveTest is the -testcmds stand-in that speeds up watching bees: on every beehive and bee
// nest within 8 blocks of p it sets honey_level to honey (when honey is 0 to 5) and, with
// rush, ends every bee's stay so it leaves on its next exit roll. Not BDS behaviour; only for
// testing. Runs: any goroutine; the change happens on p's region.
func (s *Host) HiveTest(p *Player, honey int32, rush bool) bool {
	return p.Run(func(p *Player) {
		r := p.entity.Region()
		if r == nil {
			return
		}
		at := p.entity.Position()
		c := cube.Pos{int(math.Floor(float64(at[0]))), int(math.Floor(float64(at[1]))), int(math.Floor(float64(at[2])))}
		s.eachHiveNear(r, c, func(pos cube.Pos, h *Beehive) {
			if honey >= 0 && honey <= hiveHoneyMax {
				s.setHoneyLevel(r, pos, honey)
			}
			if rush {
				for i := range h.bees {
					h.bees[i].ticks = 0
				}
				h.changed()
			}
		})
	})
}

// eachHiveNear calls f for every hive block entity in the cube of hiveTestRadius around c.
func (s *Host) eachHiveNear(r *world.Region, c cube.Pos, f func(cube.Pos, *Beehive)) {
	for x := -hiveTestRadius; x <= hiveTestRadius; x++ {
		for y := -hiveTestRadius; y <= hiveTestRadius; y++ {
			for z := -hiveTestRadius; z <= hiveTestRadius; z++ {
				pos := c.Add(cube.Pos{x, y, z})
				if h, ok := BeehiveAt(r, pos); ok {
					f(pos, h)
				}
			}
		}
	}
}
