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
	if !p.s.game.skinEv.Has() {
		p.showSkin(next, false)
		return
	}
	p.Run(func(p *Player) {
		e := SkinChangeEvent{Player: p, Skin: *next}
		p.s.game.skinEv.fire(&e)
		if e.Cancelled() {
			// Its client shows the skin it changed to until it is sent the one kept.
			p.sendNow(&packet.PlayerSkin{UUID: p.uuid, Skin: *p.skin.Load()})
			return
		}
		p.showSkin(&e.Skin, false)
	})
}

// showSkin makes skin the player's and shows it to the others, and to the player itself when
// self.
func (p *Player) showSkin(skin *protocol.Skin, self bool) {
	g := p.s.global
	g.run(func() {
		if g.players[p.uuid] != p {
			return
		}
		p.skin.Store(skin)
		pk := &packet.PlayerSkin{UUID: p.uuid, Skin: *skin}
		for _, o := range g.order {
			if o != p || self {
				o.sendNow(pk)
			}
		}
	})
}

// SkinChangeEvent fires when a player changed its skin while playing and the server's skin
// rules let it, before the others are shown it. Cancelled, they keep seeing the old one and the
// player is shown it again; Skin may be changed. Runs: the player's region.
type SkinChangeEvent struct {
	Cancellable
	Player *Player
	// Skin is the skin it changed to. Its slices must not be changed.
	Skin protocol.Skin
}

// OnSkinChange listens to players changing their skins.
func OnSkinChange(s *Setup, fn func(e *SkinChangeEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.skinEv, fn, p, opts...)
}

// Skin is the skin the player shows. Its slices must not be changed. Runs: anywhere.
func (p *Player) Skin() protocol.Skin { return *p.skin.Load() }

// SetSkin shows the player in skin, to the others and to itself, as if it changed to it: no
// SkinChangeEvent fires, and the server's skin rules are not checked. Runs: anywhere.
func (p *Player) SetSkin(skin protocol.Skin) { p.showSkin(&skin, true) }
