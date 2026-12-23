package player

import (
	"math"
	"strconv"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/game/raid"
	"github.com/helix-bedrock/helix/game/village"
	"github.com/helix-bedrock/protocol/packet"
)

// A raid as a player brings and sees it. Bad Omen turns into Raid Omen in a village, and
// when that runs out the village where it began is raided, wherever the player is by then.
// The bar of the raid is the player's own: its boss is the player.

// RaidOmenTicks is how long Raid Omen lasts, as the player's definition gives it
// (minecraft:add_raid_omen): 30 seconds.
const RaidOmenTicks = 600

// The save keys of where Raid Omen began.
const (
	raidOmenKey  = "RaidOmenPosition"
	raidOmenKeyX = "x"
	raidOmenKeyY = "y"
	raidOmenKeyZ = "z"
)

// The texts of the raid's bar, which the client translates: a text that is one key goes
// without the percent sign, as BDS sends it.
const (
	// RaidBarName is the bar's text while a wave comes or fights with many raiders left.
	RaidBarName     = "raid.name"
	raidBarLong     = "%" + RaidBarName + " - %raid."
	raidBarWon      = raidBarLong + "victory"
	raidBarLost     = raidBarLong + "defeat"
	raidBarProgress = raidBarLong + "progress "
)

// raidBarFew is how many raiders are left when the bar begins to count them.
const raidBarFew = 2

// raidSight is what a player has of raids.
type raidSight struct {
	// omen is where Raid Omen began, nil without the effect.
	omen *behavior.Pos
	// shown is set while the player is in a raided area, and registered once the client
	// took the bar.
	shown, registered bool
	// offer counts the ticks to the next offer of the bar.
	offer int32
	// title and share are what the client was last told.
	title string
	share float32
}

// badOmenTick turns Bad Omen into Raid Omen in a village, as the player's definition does
// (its environment sensor). The level of Bad Omen is lost: no raid depends on it.
func badOmenTick(p *Player, _, _ int32) {
	if p.gameMode == packet.GameTypeSpectator {
		return
	}
	mgr := p.villageManager()
	if mgr == nil {
		return
	}
	if _, ok := mgr.At(vec(p.feet())); !ok {
		return
	}
	p.RemoveEffect(EffectBadOmen)
	p.GiveEffect(ActiveEffect{ID: EffectRaidOmen, Duration: RaidOmenTicks})
	p.send(&packet.OnScreenTextureAnimation{AnimationType: uint32(EffectRaidOmen)})
}

// raidOmenTick keeps where Raid Omen began.
func raidOmenTick(p *Player, _, _ int32) {
	if p.raid.omen != nil || p.gameMode == packet.GameTypeSpectator {
		return
	}
	f := p.feet()
	p.raid.omen = &behavior.Pos{X: floor32(f[0]), Y: floor32(f[1]), Z: floor32(f[2])}
}

// floor32 is the block a coordinate is in.
func floor32(v float32) int32 { return int32(math.Floor(float64(v))) }

// raidOmenExpired begins the raid where Raid Omen began.
func raidOmenExpired(p *Player) {
	at := p.raid.omen
	p.raid.omen = nil
	if at == nil || p.gameMode == packet.GameTypeSpectator {
		return
	}
	if mgr := p.villageManager(); mgr != nil {
		mgr.StartRaid(p.entity.Region(), behavior.Vec3{X: float32(at.X), Y: float32(at.Y), Z: float32(at.Z)})
	}
}

// villageManager is the villages of the player's dimension, nil without any. Runs: the
// player's region.
func (p *Player) villageManager() *village.Manager {
	if p.s.villages == nil || p.entity == nil {
		return nil
	}
	return p.s.villages.Manager(p.entity.Region())
}

// saveRaidOmen writes where Raid Omen began, as BDS does.
func (p *Player) saveRaidOmen(data map[string]any) {
	if o := p.raid.omen; o != nil {
		data[raidOmenKey] = map[string]any{raidOmenKeyX: o.X, raidOmenKeyY: o.Y, raidOmenKeyZ: o.Z}
	} else {
		delete(data, raidOmenKey)
	}
}

// loadRaidOmen reads it back.
func (p *Player) loadRaidOmen(data map[string]any) {
	t, ok := data[raidOmenKey].(map[string]any)
	if !ok {
		return
	}
	x, okX := t[raidOmenKeyX].(int32)
	y, okY := t[raidOmenKeyY].(int32)
	z, okZ := t[raidOmenKeyZ].(int32)
	if okX && okY && okZ {
		p.raid.omen = &behavior.Pos{X: x, Y: y, Z: z}
	}
}

// raidBarTitle is the text of the bar of the raid v.
func raidBarTitle(v village.RaidView) string {
	switch {
	case v.Status == raid.Won:
		return raidBarWon
	case v.Status == raid.Lost:
		return raidBarLost
	case v.State == raid.Fight && v.Raiders <= raidBarFew:
		return raidBarProgress + strconv.Itoa(v.Raiders)
	}
	return RaidBarName
}

// tickRaidBar shows the player the bar of the nearest raid while in its area: offered every
// bossBarEvery ticks until the client registers for it, then kept as the raid is. Without a
// raid anywhere it costs a pointer read. Runs: the player's region, once per tick.
func (p *Player) tickRaidBar() {
	mgr := p.villageManager()
	if mgr == nil || mgr.Raids() == nil && !p.raid.shown {
		return
	}
	v, ok := mgr.NearestRaid(vec(p.feet()))
	b := &p.raid
	if !ok || !v.Holds(vec(p.feet())) {
		if b.shown {
			b.shown, b.registered = false, false
			p.send(&packet.BossEvent{BossEntityUniqueID: p.uniqueID, EventType: packet.BossEventHide})
			p.reclaimBossBar()
		}
		return
	}
	if !b.shown {
		b.shown, b.offer = true, 0
		p.yieldBossBar()
	}
	title := raidBarTitle(v)
	if !b.registered {
		b.title, b.share = title, v.Bar
		if b.offer--; b.offer < 0 {
			b.offer = bossBarEvery - 1
			p.send(p.raidBarPacket(packet.BossEventShow))
		}
		return
	}
	if title != b.title {
		b.title = title
		p.send(p.raidBarPacket(packet.BossEventTitle))
	}
	if v.Bar != b.share {
		b.share = v.Bar
		p.send(p.raidBarPacket(packet.BossEventHealthPercentage))
	}
}

// raidBarPacket is a BossEvent of the raid's bar as the client should have it.
func (p *Player) raidBarPacket(event uint8) *packet.BossEvent {
	return &packet.BossEvent{
		BossEntityUniqueID: p.uniqueID, EventType: event,
		BossBarTitle: p.raid.title, HealthPercentage: p.raid.share, Colour: BossBarRed,
	}
}

// handleRaidBar takes what the client says about the raid's bar.
func (p *Player) handleRaidBar(event uint8) {
	switch b := &p.raid; {
	case !b.shown:
	case event == packet.BossEventRegisterPlayer:
		b.registered = true
	case event == packet.BossEventUnregisterPlayer:
		b.registered = false
	case b.registered:
		p.send(p.raidBarPacket(packet.BossEventShow))
	}
}
