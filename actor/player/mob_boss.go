package player

import (
	"math"
	"strings"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// A boss's bar across the top of the screen of the players near it (minecraft:boss), as BDS
// 1.21.3 does (read from its boss code; the 1.26.70 copy is unnamed and not checked): every
// round of bossBarEvery ticks, each player in range the client has not registered for the bar
// is shown it, whether or not the client has the boss; a client that takes the bar answers
// with a register (handleBossEvent), and only that stops the offers. A bar a client dropped
// (sent before it had the boss, or the boss left its view, with or without an unregister) is
// so offered again each round until the client keeps it: a registered player whose client no
// longer has the boss stops counting as registered.
// The bar is taken from a registered player who leaves the range or the dimension on the tick
// it happens, whether or not the boss is in the player's view;
// and the health goes to the registered players on each tick its whole points change.

// bossBarEvery is how often, in ticks, players who came in range and have no bar yet are
// shown it (BDS 1.21.3: once a second).
const bossBarEvery = 20

// bossBarFirst is the tick of its life, counted from 1, on which a boss first shows its
// bar, and from then on every bossBarEvery ticks. BDS 1.26.70 sends the wither's first bar
// on the third tick, after the AddActor (recorded): a bar sent on the first tick reached the
// client before the boss itself, and the client never moved it as the boss healed.
const bossBarFirst = 3

// dragonBarRange is the ender dragon's hud_range.
const dragonBarRange = 125

// mobBossBar is the boss bar of one boss.
type mobBossBar struct {
	// viewers are the players whose client registered for the bar, until they leave its
	// range or unregister. Only a register adds one: a Show the client dropped adds none.
	viewers map[*Player]struct{}
	// whole is the health, rounded up to whole points, the viewers were last told.
	whole int32
	// age counts the boss's ticks, for a boss that keeps no count of its own.
	age int32
	// share and colour are the health share and colour the bar was last ticked with, for a
	// bar sent again when a client asks for it (handleBossEvent).
	share  float32
	colour uint8
}

// showPacket is the BossEvent that shows b of boss m to a client.
func (m *Mob) showPacket(b *mobBossBar) *packet.BossEvent {
	return &packet.BossEvent{
		BossEntityUniqueID: m.entity.UniqueID(), EventType: packet.BossEventShow,
		BossBarTitle: strings.TrimPrefix(m.displayName(), "%"), HealthPercentage: b.share, Colour: b.colour,
	}
}

// bossBar is m's boss bar, or nil for a mob without one.
func (m *Mob) bossBar() *mobBossBar {
	switch {
	case m.dragonBar != nil:
		return m.dragonBar
	case m.wither != nil:
		return &m.wither.bar
	}
	return nil
}

// handleBossEvent takes the boss bar messages a client sends, as BDS 1.21.3 does (research
// ender-dragon C6, wither-spec-1 section 4): a client that keeps a shown bar registers and
// is counted as having it; one that drops a boss (it left its view) unregisters, so the next
// round of bossBarTick offers the bar again; and a query is answered with the bar again, but
// only to a registered player. The packet names no player (it is the sender). The
// other event types are the server's and are ignored.
func handleBossEvent(p *Player, pk *packet.BossEvent) {
	if p.entity == nil || p.dead() {
		return
	}
	switch pk.EventType {
	case packet.BossEventRegisterPlayer, packet.BossEventUnregisterPlayer, packet.BossEventRequest:
	default:
		return
	}
	if pk.BossEntityUniqueID == p.uniqueID {
		p.handleRaidBar(pk.EventType)
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	// A boss whose bar the player can have is within the longest hud range of it, in the
	// player's region (bossBarTick).
	pos := p.feet()
	const reach = dragonBarRange
	for _, e := range r.AppendEntitiesIn(nil, pos[0]-reach, pos[2]-reach, pos[0]+reach, pos[2]+reach) {
		if e.UniqueID() != pk.BossEntityUniqueID {
			continue
		}
		m, ok := e.Owner().(*Mob)
		if !ok || m.entity == nil || m.gone {
			return
		}
		b := m.bossBar()
		if b == nil {
			return
		}
		_, has := b.viewers[p]
		switch pk.EventType {
		case packet.BossEventUnregisterPlayer:
			delete(b.viewers, p)
		case packet.BossEventRegisterPlayer:
			if !has {
				if b.viewers == nil {
					b.viewers = make(map[*Player]struct{})
				}
				b.viewers[p] = struct{}{}
			}
		case packet.BossEventRequest:
			if has {
				p.entity.SendTo(m.showPacket(b))
			}
		}
		return
	}
}

// bossBarTick keeps b on the clients within reach of the boss: age is the boss's tick count
// from 1 and health the health the bar shows.
func (m *Mob) bossBarTick(r *world.Region, b *mobBossBar, age int32, reach float32, colour uint8, health float32) {
	uid, pos := m.entity.UniqueID(), mglVec(m.m.Pos())
	share := health / max(m.m.MaxHealth(), 1)
	b.share, b.colour = share, colour
	for p := range b.viewers {
		// One in another region is out of range: regions keep further apart than the bar
		// reaches, and its position belongs to its own region's tick. Whether the boss is in
		// the player's view does not count, as in BDS: the bar (and the End fog that comes
		// with the dragon's) stays while the boss flies out of view.
		if p.entity == nil || p.entity.Region() != r || p.feet().Sub(pos).Len() >= reach {
			witherSend(r, p, &packet.BossEvent{BossEntityUniqueID: uid, EventType: packet.BossEventHide})
			delete(b.viewers, p)
			continue
		}
		// A client drops the bar with the boss when the boss leaves its view, and does not
		// always tell the server (no unregister). The player then no longer counts as having
		// the bar, so the next rounds offer it again and the client takes it as soon as the
		// boss is back in its view, as a BDS client gets it again. No Hide: the client has
		// no bar left to hide.
		if !p.entity.Sees(m.entity) {
			delete(b.viewers, p)
		}
	}
	if whole := int32(math.Ceil(float64(health))); whole != b.whole {
		b.whole = whole
		for p := range b.viewers {
			p.entity.SendTo(&packet.BossEvent{BossEntityUniqueID: uid, EventType: packet.BossEventHealthPercentage, HealthPercentage: share})
		}
	}
	if age%bossBarEvery != bossBarFirst {
		return
	}
	var show *packet.BossEvent
	for _, e := range r.AppendEntities(nil) {
		p, ok := e.Owner().(*Player)
		// Anyone in reach whose client has not registered, as BDS: whether the client has the
		// boss does not count. One that drops the bar (still loading, or without the boss)
		// sends no register and is offered it again next round.
		if !ok || p.entity == nil || p.feet().Sub(pos).Len() >= reach {
			continue
		}
		if _, ok := b.viewers[p]; ok {
			continue
		}
		if show == nil {
			show = m.showPacket(b)
		}
		p.entity.SendTo(show)
	}
}

// bossBarGone takes b from everyone as the boss leaves.
func (m *Mob) bossBarGone(b *mobBossBar) {
	if m.entity == nil {
		return
	}
	r := m.entity.Region()
	for p := range b.viewers {
		witherSend(r, p, &packet.BossEvent{BossEntityUniqueID: m.entity.UniqueID(), EventType: packet.BossEventHide})
	}
	b.viewers = nil
}

// tickDragonBar keeps the ender dragon's boss bar: its health, which
// stays at 1 while a killed dragon flies to the podium.
func (m *Mob) tickDragonBar(r *world.Region) {
	if !m.isDragon() || m.entity == nil || r == nil || m.gone {
		return
	}
	if m.dragonBar == nil {
		m.dragonBar = &mobBossBar{}
	}
	b := m.dragonBar
	b.age++
	m.bossBarTick(r, b, b.age, dragonBarRange, packet.BossEventColourPurple, m.m.HealthValue())
}

// dragonGone takes the dragon's bar from everyone as it leaves.
func (m *Mob) dragonGone() {
	if m.dragonBar != nil {
		m.bossBarGone(m.dragonBar)
	}
}

// The ender dragon's experience while it dies, matching BDS: from past dragonXPFrom ticks
// of its death, every dragonXPEvery ticks it drops dragonXPShare of its experience, and
// dragonLastXPShare as it leaves; ten drops and the last make up the whole.
const (
	dragonXPFrom      = 150
	dragonXPEvery     = 5
	dragonXPShare     = 0.08
	dragonLastXPShare = 0.2
)

// dragonDeathTick drops the dying ender dragon's experience in bursts where it died, as BDS
// does. Runs: the mob's region.
func (m *Mob) dragonDeathTick(e *world.Entity) {
	// A dead mob's moves are otherwise not applied: its last flight step still counts.
	b := m.m.Body()
	pitch, yaw, head, _ := m.m.Rotation()
	e.Apply(world.Movement{Pos: mglVec(b.Pos), Rot: world.Rotation{Pitch: pitch, Yaw: yaw, HeadYaw: head}, Tick: e.Tick()})
	t := m.m.DeathTime()
	if t == 1 {
		// No move follows, so players far off, who get only some of them, get this one.
		m.moves.sendNow(e)
	}
	if !dragonBurstDue(t) || m.s.dragonXP == nil || !m.s.mobLoot() || m.sculkTaken {
		return
	}
	if r := e.Region(); r != nil {
		m.s.SpawnExperience(r, e.Position(), dragonBurst(m.s.dragonXP()))
	}
}

// dragonBurstDue reports whether a dragon dead for t ticks drops experience then.
func dragonBurstDue(t int32) bool { return t > dragonXPFrom && t%dragonXPEvery == 0 }

// dragonBurst is one burst's part of the dragon's experience.
func dragonBurst(total int32) int32 { return int32(float32(total) * dragonXPShare) }

// dragonLast is the part that comes as the dragon leaves.
func dragonLast(total int32) int32 { return int32(float32(total) * dragonLastXPShare) }
