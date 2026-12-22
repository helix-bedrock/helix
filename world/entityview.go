package world

import (
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
)

// outItem is a packet the movement phase sends: to the players who see from, or to the
// player to alone.
type outItem struct {
	from, to *Entity
	pk       packet.Packet
	// raw is pk encoded once for everyone (encodeOutbox), nil if it could not be.
	raw []byte
}

type known struct {
	id   int64
	seen bool
}

// Forgotten returns the unique IDs of the entities the player e was still shown when it was
// taken out of its region, and forgets them. A player moving to another dimension removes
// them from its client after the dimension change, as BDS does: the client keeps an actor
// until told it is gone, so one left there (the ender dragon) would stay drawn in the new
// dimension. Runs: after e left its region, by its owner.
func (e *Entity) Forgotten() []int64 {
	ids := e.forgot
	e.forgot = nil
	return ids
}

// updateVisibility shows each player the entities that came into its disc
// and removes those that left it, as BDS does every tick.
func (r *Region) updateVisibility() {
	r2 := r.d.entityView.Load()
	n := int32(0)
	for (n+1)*(n+1) <= r2 {
		n++
	}
	r.visR2, r.visN = r2, n
	r.collectSeers()
	if r.visFn == nil {
		r.visFn = r.visibility
	}
	// Each player's scan only changes what that player knows and sends to that player, so a
	// crowded region scans its players on several cores.
	r.Parallel(len(r.seers), r.visFn)
	clear(r.seers)
}

// collectSeers lists the players in the region (the entities that are shown others).
func (r *Region) collectSeers() {
	r.seers = r.seers[:0]
	for _, p := range r.entities {
		if p.known != nil {
			r.seers = append(r.seers, p)
		}
	}
}

// visibility is one player's part of updateVisibility. VisibleTo, StaySeen, Spawn and SpawnFor
// run here, maybe for several players at once.
func (r *Region) visibility(i int) {
	p, r2, n := r.seers[i], r.visR2, r.visN
	for dx := -n; dx <= n; dx++ {
		for dz := -n; dz <= n; dz++ {
			if dx*dx+dz*dz > r2 {
				continue
			}
			for _, o := range r.byChunk[mcdb.ChunkPos{p.chunk[0] + dx, p.chunk[1] + dz}] {
				if o == p || !p.MaySee(o) || o.conf.VisibleTo != nil && !o.conf.VisibleTo(p) {
					continue
				}
				if k, ok := p.known[o]; ok {
					k.seen = true
					p.known[o] = k
					continue
				}
				p.known[o] = known{id: o.conf.UniqueID, seen: true}
				for _, pk := range r.spawnPacketsFor(o, p) {
					p.conf.Viewer.sendEntity(pk)
				}
			}
		}
	}
	for o, k := range p.known {
		if !k.seen {
			if o.conf.StaySeen != nil && o.region == r && p.MaySee(o) && o.conf.StaySeen(p) {
				continue
			}
			delete(p.known, o)
			p.conf.Viewer.sendEntity(&packet.RemoveActor{EntityUniqueID: k.id})
			continue
		}
		k.seen = false
		p.known[o] = k
	}
}

// spawnPacketsFor returns the packets that show o to the player p: its own if
// it has SpawnFor, else the ones shared by every player.
func (r *Region) spawnPacketsFor(o, p *Entity) []packet.Packet {
	if o.conf.SpawnFor != nil {
		return o.conf.SpawnFor(p)
	}
	return r.spawnPackets(o)
}

// spawnPackets returns o's spawn packets, built once per tick of the region.
func (r *Region) spawnPackets(o *Entity) []packet.Packet {
	if o.conf.Spawn == nil {
		return nil
	}
	o.spawnMu.Lock()
	defer o.spawnMu.Unlock()
	if o.spawn == nil || o.spawnIn != r || o.spawnTick != r.ticks {
		o.spawn, o.spawnIn, o.spawnTick = o.conf.Spawn(o), r, r.ticks
	}
	return o.spawn
}

// sendMovement sends each entity that moved this tick to the players who
// see it: one packet per entity, shared by all of them.
func (r *Region) sendMovement() {
	// The moves are built in runtime ID order on the region's goroutine; what they send is
	// kept in one ordered list, then every player takes its share of it, in parallel when
	// the region is crowded. Each player gets the same packets in the same order as when
	// sent one by one.
	r.fanout = true
	for _, e := range r.entities {
		if !e.moved {
			continue
		}
		e.moved = false
		if e.conf.Move == nil {
			continue
		}
		if pk := e.conf.Move(e); pk != nil {
			r.outbox = append(r.outbox, outItem{from: e, pk: pk})
		}
	}
	r.fanout = false
	if len(r.outbox) == 0 {
		return
	}
	r.collectSeers()
	r.encodeOutbox()
	if r.fanFn == nil {
		r.fanFn = r.fanOut
	}
	r.Parallel(len(r.seers), r.fanFn)
	clear(r.seers)
	clear(r.outbox)
	r.outbox = r.outbox[:0]
}

// encodeOutbox encodes each packet meant for more than one player once, so the fan-out
// hands every player the same bytes instead of encoding a packet per player: with 400
// players in view that is 400 encodes of each move saved, and no allocation.
func (r *Region) encodeOutbox() {
	if r.raw == nil {
		r.raw = packet.NewRawWriter(r.d.conf.ShieldID)
	}
	r.rawArena, r.rawEnds = r.rawArena[:0], r.rawEnds[:0]
	for _, it := range r.outbox {
		if it.to == nil {
			if arena, err := r.raw.Append(r.rawArena, it.pk); err == nil {
				r.rawArena = arena
			}
		}
		r.rawEnds = append(r.rawEnds, len(r.rawArena))
	}
	// The views are taken once the arena stops growing.
	start := 0
	for i, end := range r.rawEnds {
		if end > start {
			r.outbox[i].raw = r.rawArena[start:end:end]
		}
		start = end
	}
}

// fanOut sends one player the movement phase's packets meant for it.
func (r *Region) fanOut(i int) {
	p := r.seers[i]
	for _, it := range r.outbox {
		if it.to != nil {
			if it.to == p {
				p.conf.Viewer.sendEntity(it.pk)
			}
			continue
		}
		if _, ok := p.known[it.from]; ok {
			p.conf.Viewer.sendEntityRaw(it.pk, it.raw)
		}
	}
}
