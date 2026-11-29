package player

// AddMobGroupNear adds the component group to every mob within radius blocks (flat) of p, as
// an event's add does, for in-game tests: a zombie with minecraft:can_break_doors, which BDS
// gives only one spawn in ten. It reports false when p's region could not be reached. The
// count comes later through done. Runs: any goroutine; the work runs on p's region.
func (s *Host) AddMobGroupNear(p *Player, group string, radius float32, done func(n int)) bool {
	return p.Run(func(p *Player) {
		r := p.entity.Region()
		if r == nil {
			done(0)
			return
		}
		at := p.entity.Position()
		n := 0
		for _, e := range r.AppendEntitiesIn(nil, at[0]-radius, at[2]-radius, at[0]+radius, at[2]+radius) {
			m, ok := e.Owner().(*Mob)
			if !ok || m.Dead() {
				continue
			}
			pos := e.Position()
			dx, dz := pos[0]-at[0], pos[2]-at[2]
			if dx*dx+dz*dz > radius*radius {
				continue
			}
			m.m.AddGroup(group)
			n++
		}
		done(n)
	})
}
