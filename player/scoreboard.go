package player

import (
	"strconv"
	"sync"

	"github.com/helix-bedrock/helix/game/scoreboard"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Scoreboard is the world's scoreboard. Plugins may read and change it from anywhere;
// every change is sent to the players who see it as BDS sends it. Runs: anywhere.
func (h *Host) Scoreboard() *scoreboard.Board { return h.board }

// setUpScoreboard keeps the world's scoreboard, an empty one for none, sends its changes
// to the players who see it, and drops the scores of the dimensions' entities that are
// removed for good, as BDS does (not of those whose chunk unloads, nor of players).
func (h *Host) setUpScoreboard(b *scoreboard.Board, dims ...*world.Dimension) {
	if b == nil {
		b = scoreboard.New()
	}
	h.board = b
	if d, ok := b.Display(scoreboard.BelowName); ok {
		if o, ok := b.Objective(d.Objective); ok {
			h.belowName.Store(&o)
		}
	}
	h.boards.watched = map[*scoreboard.Board]*boardWatch{}
	h.boards.watched[b] = &boardWatch{stop: b.Watch(func(c scoreboard.Change) { h.scoreboardChanged(b, c) })}
	for _, d := range dims {
		if d != nil {
			d.OnEntityRemoved(h.entityScoresGone)
		}
	}
}

// entityScoresGone resets every score of an entity removed for good and forgets it. Runs:
// the entity's region.
func (h *Host) entityScoresGone(e *world.Entity) {
	if _, isPlayer := e.Owner().(*Player); isPlayer {
		return
	}
	h.board.RemoveIdentity(scoreboard.EntityKey(e.UniqueID()))
}

// boardViews are the scoreboards players see other than the world's, each watched while
// someone sees it.
type boardViews struct {
	mu sync.Mutex
	// watched are the boards watched, with how many players see each; the world's board
	// is always watched.
	watched map[*scoreboard.Board]*boardWatch
}

// boardWatch is one watched board.
type boardWatch struct {
	// viewers is how many players see the board (not counted for the world's).
	viewers int
	// stop stops watching it.
	stop func()
}

// seeBoard starts watching a plugin's board for one more player.
func (h *Host) seeBoard(b *scoreboard.Board) {
	if b == h.board {
		return
	}
	h.boards.mu.Lock()
	defer h.boards.mu.Unlock()
	w, ok := h.boards.watched[b]
	if !ok {
		w = &boardWatch{stop: b.Watch(func(c scoreboard.Change) { h.scoreboardChanged(b, c) })}
		h.boards.watched[b] = w
	}
	w.viewers++
}

// unseeBoard is one player fewer seeing a plugin's board; the last stops its watch.
func (h *Host) unseeBoard(b *scoreboard.Board) {
	if b == nil || b == h.board {
		return
	}
	h.boards.mu.Lock()
	defer h.boards.mu.Unlock()
	w, ok := h.boards.watched[b]
	if !ok {
		return
	}
	if w.viewers--; w.viewers <= 0 {
		delete(h.boards.watched, b)
		go w.stop() // Watch's stop takes the board's lock, which a change may hold now.
	}
}

// scoreboardChanged sends a change of board b to every player who sees b and was sent
// its state. Runs: under b's lock, wherever the change was made.
func (h *Host) scoreboardChanged(b *scoreboard.Board, c scoreboard.Change) {
	if b == h.board {
		h.belowNameChanged(c)
	}
	pks := scoreboardPackets(c)
	if len(pks) == 0 {
		return
	}
	for _, p := range h.global.online() {
		if p.scoreboardSent.Load() && p.Scoreboard() == b {
			p.sendNow(pks...)
		}
	}
}

// Scoreboard is the scoreboard the player sees: the world's, unless SetScoreboard gave it
// another. Runs: anywhere.
func (p *Player) Scoreboard() *scoreboard.Board {
	if b := p.board.Load(); b != nil {
		return b
	}
	return p.s.board
}

// SetScoreboard shows the player a scoreboard of its own instead of the world's, as
// Paper's Player.setScoreboard does: what it shows is taken off the player's screen and
// b's slots and scores are sent, and from then on b's changes. Nil goes back to the
// world's. The board is a plugin's (scoreboard.New); it is not saved. Commands and
// selectors still read the world's scoreboard. Runs: anywhere.
func (p *Player) SetScoreboard(b *scoreboard.Board) {
	if b == nil {
		b = p.s.board
	}
	old := p.Scoreboard()
	if old == b {
		return
	}
	p.s.seeBoard(b)
	old.View(func(shown []scoreboard.Shown) {
		p.scoreboardSent.Store(false)
		for _, s := range shown {
			p.send(&packet.RemoveObjective{ObjectiveName: s.Objective.Name})
		}
		if b == p.s.board {
			p.board.Store(nil)
		} else {
			p.board.Store(b)
		}
	})
	p.s.unseeBoard(old)
	p.sendScoreboard()
	p.flushNow()
}

// scoreboardPackets are the packets that tell clients of a change, as BDS sends them.
// Clients only know the objectives shown in a slot, so changes to others send nothing; a
// removed objective is told whether shown or not.
func scoreboardPackets(c scoreboard.Change) []packet.Packet {
	switch c.Kind {
	case scoreboard.DisplaySet:
		pks := displayPackets(c.Slot, c.Order, c.Objective, nil)
		if c.Slot == scoreboard.BelowName || len(c.Scores) == 0 {
			// BDS sends belowname's scores only on join and as they change (the name tags
			// carry them), and no SetScore for an objective without scores.
			return pks
		}
		// Sent even when the slot shows none of the scores, as BDS does.
		return append(pks, &packet.SetScore{Entries: scoreEntries(shownScores(c.Slot, c.Scores))})
	case scoreboard.IdentityClaimed:
		if c.Displayed {
			return []packet.Packet{&packet.SetScoreboardIdentity{
				ActionType: packet.ScoreboardIdentityActionRegister,
				Entries: []protocol.ScoreboardIdentityEntry{{
					EntryID: int64(c.Identity.ID), EntityUniqueID: protocol.Option(c.Identity.Key.UniqueID),
				}},
			}}
		}
	case scoreboard.DisplayCleared:
		return []packet.Packet{&packet.SetDisplayObjective{DisplaySlot: string(c.Slot)}}
	case scoreboard.ObjectiveRemoved:
		return []packet.Packet{&packet.RemoveObjective{ObjectiveName: c.Objective.Name}}
	case scoreboard.ScoreSet:
		if c.Displayed {
			return []packet.Packet{&packet.SetScore{Entries: scoreEntries(c.Scores)}}
		}
	case scoreboard.ScoreReset:
		if c.Displayed {
			return []packet.Packet{&packet.SetScore{Entries: []protocol.ScoreboardEntry{{
				EntryID: int64(c.Identity.ID), ObjectiveName: c.Objective.Name, IdentityType: protocol.ScoreboardIdentityRemove,
			}}}}
		}
	}
	return nil
}

// displayPackets show an objective in a slot with the scores the slot shows of scores;
// no SetScore when it shows none, as BDS sends a joining player.
func displayPackets(slot scoreboard.Slot, order scoreboard.SortOrder, o scoreboard.Objective, scores []scoreboard.Score) []packet.Packet {
	pks := []packet.Packet{&packet.SetDisplayObjective{
		DisplaySlot: string(slot), ObjectiveName: o.Name, DisplayName: o.DisplayName, CriteriaName: o.Criteria, SortOrder: int32(order),
	}}
	if shown := shownScores(slot, scores); len(shown) > 0 {
		pks = append(pks, &packet.SetScore{Entries: scoreEntries(shown)})
	}
	return pks
}

// shownScores are the scores of scores a slot shows (scoreboard.Slot.Shows), in order.
func shownScores(slot scoreboard.Slot, scores []scoreboard.Score) []scoreboard.Score {
	out := make([]scoreboard.Score, 0, len(scores))
	for _, sc := range scores {
		if slot.Shows(sc.Identity.Key) {
			out = append(out, sc)
		}
	}
	return out
}

// scoreEntries are scores as the network sends them: players and entities by unique ID,
// fake players by name.
func scoreEntries(scores []scoreboard.Score) []protocol.ScoreboardEntry {
	out := make([]protocol.ScoreboardEntry, 0, len(scores))
	for _, s := range scores {
		e := protocol.ScoreboardEntry{EntryID: int64(s.Identity.ID), ObjectiveName: s.Objective, Score: s.Value}
		switch k := s.Identity.Key; k.Type {
		case scoreboard.Player:
			e.IdentityType, e.EntityUniqueID = protocol.ScoreboardIdentityPlayer, k.UniqueID
		case scoreboard.Entity:
			e.IdentityType, e.EntityUniqueID = protocol.ScoreboardIdentityEntity, k.UniqueID
		default:
			e.IdentityType, e.DisplayName = protocol.ScoreboardIdentityFakePlayer, k.Name
		}
		out = append(out, e)
	}
	return out
}

// joinScoreboard gives a joining player the scores of a fake player with its name, as BDS
// does, then sends it the scoreboard.
func (p *Player) joinScoreboard() {
	p.s.board.ClaimFake(p.name, scoreboard.PlayerKey(p.uniqueID))
	p.sendScoreboard()
	if o := p.s.belowName.Load(); o != nil {
		if v, ok := p.s.board.Score(o.Name, scoreboard.PlayerKey(p.uniqueID)); ok {
			text := belowNameText(v, *o)
			p.Run(func(p *Player) { p.setBelowNameTag(text) })
		}
	}
}

// belowNameChanged keeps the line under each online player's name tag showing its score
// in the objective of the world scoreboard's belowname slot, "<score> <display name>",
// as BDS writes it into the player's actor data: set when the slot is set or the score
// changes, cleared when the score is reset, the slot cleared or the objective removed.
// Only the world's board writes it: the line is the same for everyone who sees the
// player. Runs: under the board's lock.
func (h *Host) belowNameChanged(c scoreboard.Change) {
	shown := h.belowName.Load()
	switch c.Kind {
	case scoreboard.DisplaySet:
		if c.Slot != scoreboard.BelowName {
			return
		}
		o := c.Objective
		h.belowName.Store(&o)
		for _, sc := range c.Scores {
			h.queueBelowName(sc.Identity.Key, belowNameText(sc.Value, o))
		}
	case scoreboard.DisplayCleared:
		if c.Slot == scoreboard.BelowName {
			h.clearBelowNames()
		}
	case scoreboard.ObjectiveRemoved:
		if shown != nil && shown.Name == c.Objective.Name {
			h.clearBelowNames()
		}
	case scoreboard.ScoreSet:
		if shown != nil && shown.Name == c.Objective.Name {
			for _, sc := range c.Scores {
				h.queueBelowName(sc.Identity.Key, belowNameText(sc.Value, *shown))
			}
		}
	case scoreboard.ScoreReset:
		if shown != nil && shown.Name == c.Objective.Name {
			h.queueBelowName(c.Identity.Key, "")
		}
	}
}

// clearBelowNames forgets the belowname objective and clears every online player's
// belowname line. Runs: under the board's lock.
func (h *Host) clearBelowNames() {
	h.belowName.Store(nil)
	for _, p := range h.global.online() {
		p.Run(func(p *Player) { p.setBelowNameTag("") })
	}
}

// queueBelowName sets the belowname line of the online player with key k, if k is a
// player's, on its region. Runs: anywhere.
func (h *Host) queueBelowName(k scoreboard.Key, text string) {
	if k.Type != scoreboard.Player {
		return
	}
	for _, p := range h.global.online() {
		if p.uniqueID == k.UniqueID {
			p.Run(func(p *Player) { p.setBelowNameTag(text) })
			return
		}
	}
}

// belowNameText is the line the belowname slot puts under a player's name: the score,
// a space and the objective's display name, as BDS writes it.
func belowNameText(score int32, o scoreboard.Objective) string {
	return strconv.FormatInt(int64(score), 10) + " " + o.DisplayName
}

// setBelowNameTag shows the belowname line under the player's name tag; "" clears it,
// unless a plugin's line is shown, which the scoreboard leaves alone. Runs: the player's
// region.
func (p *Player) setBelowNameTag(text string) {
	if text == "" && !p.belowNameTag {
		return
	}
	p.belowNameTag = text != ""
	p.showScoreTag(text)
}

// sendScoreboard sends a player every slot in use with its scores, then lets it hear
// changes. Done under the board's lock, so no change is missed or comes first.
func (p *Player) sendScoreboard() {
	p.Scoreboard().View(func(shown []scoreboard.Shown) {
		for _, s := range shown {
			p.send(displayPackets(s.Slot, s.Order, s.Objective, s.Scores)...)
		}
		p.scoreboardSent.Store(true)
	})
}

// scoreKey is the scoreboard key of a command target: a player by its unique ID, any other
// entity by its own; ok is false for anything else.
func scoreKey(t any) (scoreboard.Key, bool) {
	switch v := t.(type) {
	case *Player:
		return scoreboard.PlayerKey(v.uniqueID), true
	case EntityTarget:
		return scoreboard.EntityKey(v.e.UniqueID()), true
	}
	return scoreboard.Key{}, false
}

// ScoreKey is the scoreboard key of a command target (a player or an entity a selector
// found); ok is false for any other target. Runs: anywhere.
func ScoreKey(t any) (scoreboard.Key, bool) { return scoreKey(t) }
