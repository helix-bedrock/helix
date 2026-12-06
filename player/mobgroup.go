package player

// Test helpers that change the mobs near a player. Runs: any goroutine; the work runs on the
// player's region and the count comes later through done.

// AddMobGroupNear adds the component group to every mob within radius blocks (flat) of p, as
// an event's add does, for in-game tests: a zombie with minecraft:can_break_doors, which BDS
// gives only one spawn in ten. It reports false when p's region could not be reached.
func (s *Host) AddMobGroupNear(p *Player, group string, radius float32, done func(n int)) bool {
	return mobsNear(p, radius, func(m *Mob) bool {
		m.m.AddGroup(group)
		return true
	}, done)
}

// RunMobEventNear runs the event of the mobs' own file on every mob within radius blocks
// (flat) of p, for in-game tests: minecraft:oxidize_copper on a copper golem, which takes
// hours to come by itself. It reports false when p's region could not be reached.
func (s *Host) RunMobEventNear(p *Player, event string, radius float32, done func(n int)) bool {
	return mobsNear(p, radius, func(m *Mob) bool {
		m.m.RunEvent(event)
		return true
	}, done)
}

// SetTransformTimerNear sets the ticks left of every transforming mob within radius blocks
// (flat) of p, such as a zombie villager being cured. It reports false when p's region could
// not be reached; done gets the number of mobs changed.
func (s *Host) SetTransformTimerNear(p *Player, ticks int32, radius float32, done func(n int)) bool {
	return mobsNear(p, radius, func(m *Mob) bool { return m.m.SetTransformTimer(ticks) }, done)
}

// mobsNear runs fn on every living mob within radius blocks (flat) of p and gives done the
// number fn returned true for.
func mobsNear(p *Player, radius float32, fn func(*Mob) bool, done func(n int)) bool {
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
			if fn(m) {
				n++
			}
		}
		done(n)
	})
}
