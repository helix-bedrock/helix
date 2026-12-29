package player

import (
	"errors"
	"sync"
	"time"

	"github.com/helix-bedrock/helix/server/skin"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Messages everyone else gets when a player changed its skin, as translation keys.
const (
	// SkinMessage is for any skin but a persona.
	SkinMessage = "§e%multiplayer.player.changeToSkin§r"
	// PersonaMessage is for a persona, a skin made in the game's character creator.
	PersonaMessage = "§e%multiplayer.player.changeToPersona§r"
)

// skinChange is a skin a player changed to, from its packet until the others are shown it. A
// player has one on its way at a time; of the ones sent meanwhile only the last is kept.
type skinChange struct {
	mu sync.Mutex
	// next is the skin changed to last that has not had its turn; nil for none.
	next *protocol.Skin
	// busy is set while a change is on its way.
	busy bool
	// last is when the last change was done.
	last time.Time
}

// put keeps s as the next change and reports whether none was on its way, so that the caller
// starts it, after wait.
func (c *skinChange) put(s *protocol.Skin, every time.Duration) (wait time.Duration, start bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.next = s
	if c.busy {
		return 0, false
	}
	c.busy = true
	return max(0, every-time.Since(c.last)), true
}

// take gives the skin whose turn it is.
func (c *skinChange) take() *protocol.Skin {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.next
	c.next = nil
	return s
}

// done ends a change and reports whether another came meanwhile, which is then on its way.
func (c *skinChange) done() (again bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.last, c.busy = time.Now(), c.next != nil
	return c.busy
}

// skinQueue is the line the players' skin changes wait in, so that together they send nobody more
// than skin.Pace allows and are checked one after another. Each player has one place at most, so
// one that keeps changing holds up the others by no more than one skin. Global owner only.
type skinQueue struct {
	waiting []*Player
	// free is when the next one may go.
	free time.Time
}

// turn lets the changes go whose turn it is at now.
func (q *skinQueue) turn(g *global, now time.Time) {
	for len(q.waiting) > 0 && !now.Before(q.free) {
		p := q.waiting[0]
		q.waiting[0] = nil
		q.waiting = q.waiting[1:]
		if g.players[p.uuid] != p {
			continue
		}
		if s := p.pendingSkin.take(); s != nil {
			q.free = now.Add(p.conn.Skins().Pace.Time(skin.Cost(s)))
			go p.applySkin(s)
		}
	}
}

// changeSkin takes the skin a player changed to while playing. It is always the sender's own that
// changes, whoever the packet names. Runs: the player's network goroutine.
func (p *Player) changeSkin(pk *packet.PlayerSkin) {
	if pk.UUID != p.uuid {
		p.s.log.Debug("skin change names another player", "name", p.name, "uuid", pk.UUID)
	}
	s := pk.Skin
	every := p.conn.Skins().Pace.Interval
	if wait, start := p.pendingSkin.put(&s, every); start {
		time.AfterFunc(wait, p.queueSkin)
	}
}

// queueSkin puts the player's change in the line. Runs: anywhere.
func (p *Player) queueSkin() {
	g := p.s.global
	g.run(func() { g.skins.waiting = append(g.skins.waiting, p) })
}

// skinDone ends the player's change and starts the one that came meanwhile. Runs: anywhere.
func (p *Player) skinDone() {
	if p.pendingSkin.done() {
		time.AfterFunc(p.conn.Skins().Pace.Interval, p.queueSkin)
	}
}

// applySkin checks a skin the player changed to and shows it. In place of a refused one everyone
// sees the plain skin the rules give, the player too, as on BDS; with skin.Kick it keeps the one
// it had. Runs: a goroutine of its own.
func (p *Player) applySkin(next *protocol.Skin) {
	defer p.guard()
	out, keep, err := p.conn.Skins().Apply(*next)
	if err != nil {
		p.s.log.Info("changed skin refused", "name", p.name, "err", err)
		p.tellSkinRefused(err)
	}
	if keep {
		p.keepSkin()
		return
	}
	e := SkinChangeEvent{Player: p, Skin: out, Refused: err != nil}
	switch {
	// BDS tells the others of a custom skin that is not let as of any change.
	case e.Refused && !errors.Is(err, skin.ErrCustom):
	case out.PersonaSkin:
		e.Message = PersonaMessage
	default:
		e.Message = SkinMessage
	}
	e.Params = []string{p.name}
	if !p.s.game.skinEv.Has() {
		p.showSkin(&e)
		return
	}
	// A player that no longer runs anything is leaving, and its change with it.
	p.Run(func(p *Player) {
		p.s.game.skinEv.fire(&e)
		if e.Cancelled() {
			p.keepSkin()
			return
		}
		// Checking a skin takes longer than a tick has.
		go p.recheckSkin(&e)
	})
}

// tellSkinRefused tells the player that its skin was refused for the reason err, in the words of the
// server's skin rules, so that a mistake does not go unnoticed. Helix's own message. Runs: anywhere.
func (p *Player) tellSkinRefused(err error) {
	notice := p.conn.Skins().Notice
	if notice == nil {
		return
	}
	if text := notice(err); text != "" {
		p.sendNow(&packet.Text{TextType: packet.TextTypeRaw, Message: text})
	}
}

// recheckSkin checks a skin the listeners of e may have changed, and shows it. Runs: a goroutine
// of its own.
func (p *Player) recheckSkin(e *SkinChangeEvent) {
	defer p.guard()
	if err := p.conn.Skins().Vet(&e.Skin); err != nil {
		p.s.log.Warn("skin changed by a plugin refused", "name", p.name, "err", err)
		p.keepSkin()
		return
	}
	p.showSkin(e)
}

// keepSkin ends a change that is not made: the player's own game shows the new skin until it is
// sent the one kept. Runs: anywhere.
func (p *Player) keepSkin() {
	p.sendNow(&packet.PlayerSkin{UUID: p.uuid, Skin: *p.skin.Load()})
	p.skinDone()
}

// showSkin ends a change that is made: everyone is shown it, the player too, as BDS does, and the
// others are told. Runs: anywhere.
func (p *Player) showSkin(e *SkinChangeEvent) {
	g := p.s.global
	g.run(func() {
		if g.sendSkin(p, &e.Skin) && e.Message != "" {
			g.sendOthers(p, translatedText(e.Message, e.Params))
		}
		p.skinDone()
	})
}

// sendSkin makes s the player's and shows it to everyone who has the player on its list; false if
// it is no longer online. Global owner only.
func (g *global) sendSkin(p *Player, s *protocol.Skin) bool {
	if g.players[p.uuid] != p {
		return false
	}
	p.skin.Store(s)
	// Before the others have it on their list, that list brings the skin.
	if !p.announced.Load() {
		return true
	}
	pk := &packet.PlayerSkin{UUID: p.uuid, Skin: *s}
	for _, o := range g.order {
		if !o.unlists(p.uuid) {
			o.sendNow(pk)
		}
	}
	return true
}

// SkinChangeEvent fires when a player changed its skin while playing, before anyone is shown it.
// Cancelled, they keep seeing the old one and the player is shown it again; Skin may be changed
// to one the server's skin rules let. Runs: the player's region.
type SkinChangeEvent struct {
	Cancellable
	// Player is who changed its skin.
	Player *Player
	// Skin is the skin it is shown in. Its slices must not be changed.
	Skin protocol.Skin
	// Refused says that the server's skin rules refused what the player changed to, and Skin is
	// the one it gets instead.
	Refused bool
	// Message is the translation key shown to every other player, SkinMessage or PersonaMessage
	// unless changed. Empty, as for a refused skin (but not for one refused with
	// skin.ErrCustom), shows nothing.
	Message string
	// Params are the message's parameters: the player's name unless changed.
	Params []string
}

// OnSkinChange listens to players changing their skins.
func OnSkinChange(s *Setup, fn func(e *SkinChangeEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.skinEv, fn, p, opts...)
}

// Skin is the skin the player shows. Its slices must not be changed. Runs: anywhere.
func (p *Player) Skin() protocol.Skin { return *p.skin.Load() }

// SetSkin shows the player in s, to the others and to itself, as if it changed to it: no
// SkinChangeEvent fires. A skin the server's skin rules refuse changes nothing; the error says
// why. Runs: anywhere.
func (p *Player) SetSkin(s protocol.Skin) error {
	if err := p.conn.Skins().Vet(&s); err != nil {
		return err
	}
	g := p.s.global
	g.run(func() { g.sendSkin(p, &s) })
	return nil
}
