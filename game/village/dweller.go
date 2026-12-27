package village

import (
	"slices"

	"github.com/google/uuid"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/world"
)

// How mobs come to belong to a village and leave it: a dweller joins and is told what it has
// in its own update, and leaves when it lives elsewhere, dies or is gone.

// DwellerTick is a dweller's periodic update, matching BDS: it asks for a POI
// scan when it can find POIs, joins the nearest village when it has none, marks itself
// near its village, and gets back its village and POIs (after a reload, or a job loss
// that happened while it was away). Runs: the dweller's region, outside its think.
func (m *Manager) DwellerTick(r *world.Region, d Dweller, findPOI, migrate bool) {
	if findPOI {
		m.Submit(d.ID(), d.Pos(), r.CurrentTick())
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := r.CurrentTick()
	m.now = now
	v := m.byDweller[d.ID()]
	if v == nil {
		if id := d.VillageID(); id != uuid.Nil {
			v = m.village(id)
		}
		if v == nil && migrate {
			v, _ = m.within(d.Pos(), joinRange)
		}
		if v != nil {
			if v.member(d.ID()) == nil {
				v.members = append(v.members, &member{id: d.ID(), seen: now, role: roleIndex(d.Role())})
				v.publish()
			}
			m.byDweller[d.ID()] = v
		}
	}
	m.sync(d, v, now)
}

// sync gives the dweller its village and POIs as the village has them.
func (m *Manager) sync(d Dweller, v *Village, now int64) {
	d.SetVillage(v)
	var mem *member
	if v != nil {
		mem = v.member(d.ID())
	}
	if mem == nil {
		for k := range Kind(kinds) {
			d.SetPOI(k, behavior.POI{}, false)
		}
		return
	}
	p := d.Pos()
	mem.pos = blockOf(p)
	mem.health = d.HealthValue()
	if mem.pending != "" {
		d.Fire(mem.pending)
		mem.pending = ""
	}
	if Within(grown(v.Bounds(), nearRange), p) {
		mem.seen = now
	} else if now-mem.seen > InactiveTicks {
		if v.raid != nil && v.raid.Fighting(int64(mem.id)) {
			// Here and not in the raid's tick: the raider may be in another region than the village.
			d.Fire(expiredEvent)
		}
		m.forget(v, mem)
		v.drop(mem)
		v.publish()
		m.sync(d, nil, now)
		return
	}
	mem.missed = false
	if mem.lostJob {
		mem.lostJob = false
		d.SetPOI(Job, behavior.POI{}, false)
		dropProfession(d, m.table.jobLost)
	}
	for k := range Kind(kinds) {
		if p := mem.pois[k]; p != nil {
			d.SetPOI(k, p.view(), true)
		} else {
			d.SetPOI(k, behavior.POI{}, false)
		}
	}
}

// lose is a claimed POI going, in the claimed-POI update, for any kind of POI, beds
// too: the dweller forgets it, drops its profession unless locked into it (running the POI's
// end event, which beds have none of), and shows angry villager particles and the haggle.no
// sound at its head.
func (m *Manager) lose(r *world.Region, d Dweller, def *Def) {
	d.SetPOI(def.Kind, behavior.POI{}, false)
	dropProfession(d, def.EndEvent)
	for range lostCount {
		m.env.LevelEvent(r, particleEvent, angryParticle, d.BodySpot())
	}
	at := d.Pos()
	at.Y += d.HeadY()
	m.env.Sound(r, lostSound, at)
}

// dropProfession clears the preferred profession of a dweller not locked into it and runs
// end. BDS keeps the profession only when the dweller is locked and has one.
func dropProfession(d Dweller, end string) {
	if d.Locked() && d.Profession() != "" {
		return
	}
	d.SetProfession("")
	if end != "" {
		d.Fire(end)
	}
}

// dropInactive removes the dwellers not seen near for a day that are gone: the place they were
// last seen in is loaded in r, and they are not there. One whose place is not loaded waits
// there and keeps its village, bed and work for as long as that takes, as in BDS; one that is
// loaded and too far away leaves in its own update (sync).
func (m *Manager) dropInactive(r *world.Region, v *Village, now int64) bool {
	changed := false
	v.members = slices.DeleteFunc(v.members, func(mem *member) bool {
		if now-mem.seen <= InactiveTicks {
			return false
		}
		if _, here := m.env.Dweller(r, mem.id); here {
			return false
		}
		if _, loaded := m.env.POIAt(r, mem.pos); !loaded {
			mem.seen, mem.missed = now, false
			return false
		}
		if !mem.missed { // its chunk may have loaded just now, and it comes a moment later
			mem.missed = true
			return false
		}
		m.forget(v, mem)
		changed = true
		return true
	})
	return changed
}

// forget takes a member's claims back and removes it from the dweller index.
func (m *Manager) forget(v *Village, mem *member) {
	for k, p := range mem.pois {
		if p != nil {
			p.owners = slices.DeleteFunc(p.owners, func(id behavior.ID) bool { return id == mem.id })
			mem.pois[k] = nil
		}
	}
	if m.byDweller[mem.id] == v {
		delete(m.byDweller, mem.id)
	}
}
