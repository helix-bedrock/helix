package player

import (
	"sync"
	"time"

	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// skinEvery is how often a player's new skin is shown to the others. Faster changes are not lost:
// the last one is shown when the time is up. Helix's own rule, beyond BDS: every change is sent to
// everyone, so a client changing skins all the time would fill every connection.
const skinEvery = time.Second

// skinChange is a skin a player changed to, waiting to be checked and shown.
type skinChange struct {
	mu      sync.Mutex
	next    *protocol.Skin
	waiting bool
	last    time.Time
}

// changeSkin takes the skin a player changed to while playing. Runs: the player's network
// goroutine.
func (p *Player) changeSkin(pk *packet.PlayerSkin) {
	if pk.UUID != p.uuid {
		p.s.log.Debug("skin of another player ignored", "name", p.name)
		return
	}
	c := &p.pendingSkin
	c.mu.Lock()
	defer c.mu.Unlock()
	c.next = &pk.Skin
	if !c.waiting {
		c.waiting = true
		time.AfterFunc(max(0, skinEvery-time.Since(c.last)), p.applySkin)
	}
}

// applySkin checks the waiting skin and shows it. A bad one is ignored: the player keeps the one
// it has. Runs: a goroutine of its own.
func (p *Player) applySkin() {
	defer p.guard()
	c := &p.pendingSkin
	c.mu.Lock()
	next := c.next
	c.next, c.waiting, c.last = nil, false, time.Now()
	c.mu.Unlock()
	if next == nil || p.broken.Load() {
		return
	}
	policy := p.conn.Skins()
	if _, _, err := policy.Apply(*next); err != nil {
		p.s.log.Info("changed skin ignored", "name", p.name, "err", err)
		return
	}
	g := p.s.global
	g.run(func() {
		if g.players[p.uuid] != p {
			return
		}
		p.skin.Store(next)
		pk := &packet.PlayerSkin{UUID: p.uuid, Skin: *next}
		for _, o := range g.order {
			if o != p {
				o.sendNow(pk)
			}
		}
	})
}
