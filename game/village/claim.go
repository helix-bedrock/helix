package village

import (
	"github.com/helix-bedrock/helix/world"
)

// claim hands free POIs to the inhabitants loaded in r, one of each kind an inhabitant lacks,
// matching BDS: golems, cats and raiders belong to a village and own nothing in it.
func (m *Manager) claim(r *world.Region, v *Village) bool {
	changed := false
	for _, mem := range v.members {
		d, ok := m.env.Dweller(r, mem.id)
		if !ok || d.Role() != RoleInhabitant {
			continue
		}
		for k := range Kind(kinds) {
			if mem.pois[k] != nil {
				continue
			}
			p := m.available(v, d, k)
			if p == nil {
				continue
			}
			m.give(r, d, mem, p)
			changed = true
		}
	}
	return changed
}

// available picks the POI a dweller would take: the first free bed or bell; for a job
// site, the first free one of its preferred profession, else a weighted random free one.
func (m *Manager) available(v *Village, d Dweller, k Kind) *POI {
	if k != Job {
		for _, p := range v.pois[k] {
			if !p.full() {
				return p
			}
		}
		return nil
	}
	if d.Baby() || d.Nitwit() {
		return nil
	}
	if pref := d.Profession(); pref != "" {
		for _, p := range v.pois[Job] {
			if !p.full() && p.Def.Name == pref {
				return p
			}
		}
		return nil
	}
	if d.Locked() {
		return nil
	}
	var total int32
	for _, p := range v.pois[Job] {
		if !p.full() {
			total += max(p.Def.Weight, 0)
		}
	}
	if total <= 0 {
		return nil
	}
	n := m.rnd(total)
	for _, p := range v.pois[Job] {
		if p.full() {
			continue
		}
		if n -= max(p.Def.Weight, 0); n < 0 {
			return p
		}
	}
	return nil
}

// give is a claim, as BDS makes it: the POI goes to the dweller, its init event runs, a job
// site sets the preferred profession, happy villager particles show over the dweller and the
// block, and the dweller says yes.
func (m *Manager) give(r *world.Region, d Dweller, mem *member, p *POI) {
	shown := len(p.owners) < shownOwners
	p.owners = append(p.owners, mem.id)
	mem.pois[p.Def.Kind] = p
	d.SetPOI(p.Def.Kind, p.view(), true)
	if p.Def.InitEvent != "" {
		d.Fire(p.Def.InitEvent)
	}
	if p.Def.Kind == Job && !d.Locked() {
		d.SetProfession(p.Def.Name)
	}
	m.showMood(r, d, happyParticle)
	if shown {
		for range moodCount {
			m.env.LevelEvent(r, particleEvent, happyParticle, m.env.BlockSpot(r, p.Pos))
		}
	}
	m.say(r, d, claimSound)
}

// showMood shows the particles of a claim made or lost over the dweller.
func (m *Manager) showMood(r *world.Region, d Dweller, particle int32) {
	for range moodCount {
		m.env.LevelEvent(r, particleEvent, particle, d.BodySpot())
	}
}

// say plays a level sound at the dweller's head.
func (m *Manager) say(r *world.Region, d Dweller, sound string) {
	at := d.Pos()
	at.Y += d.HeadY()
	m.env.Sound(r, sound, at)
}
