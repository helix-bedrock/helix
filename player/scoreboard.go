package player

import (
	"github.com/helix-bedrock/helix/game/scoreboard"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Scoreboard is the world's scoreboard. Plugins may read and change it from anywhere;
// every change is sent to the players as BDS sends it. Runs: anywhere.
func (h *Host) Scoreboard() *scoreboard.Board { return h.board }

// setUpScoreboard keeps the world's scoreboard, an empty one for none, and sends its
// changes to the players who were sent its state.
func (h *Host) setUpScoreboard(b *scoreboard.Board) {
	if b == nil {
		b = scoreboard.New()
	}
	h.board = b
	b.Watch(h.scoreboardChanged)
}

// scoreboardChanged sends a scoreboard change to every player who has the scoreboard.
// Runs: under the board's lock, wherever the change was made.
func (h *Host) scoreboardChanged(c scoreboard.Change) {
	pks := scoreboardPackets(c)
	if len(pks) == 0 {
		return
	}
	for _, p := range h.global.online() {
		if p.scoreboardSent.Load() {
			p.sendNow(pks...)
		}
	}
}

// scoreboardPackets are the packets that tell clients of a change. Clients only know the
// objectives shown in a slot, so changes to others send nothing, as with BDS.
func scoreboardPackets(c scoreboard.Change) []packet.Packet {
	switch c.Kind {
	case scoreboard.DisplaySet:
		return displayPackets(c.Slot, c.Order, c.Objective, c.Scores)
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

// displayPackets show an objective in a slot with all its scores.
func displayPackets(slot scoreboard.Slot, order scoreboard.SortOrder, o scoreboard.Objective, scores []scoreboard.Score) []packet.Packet {
	pks := []packet.Packet{&packet.SetDisplayObjective{
		DisplaySlot: string(slot), ObjectiveName: o.Name, DisplayName: o.DisplayName, CriteriaName: o.Criteria, SortOrder: int32(order),
	}}
	if len(scores) > 0 {
		pks = append(pks, &packet.SetScore{Entries: scoreEntries(scores)})
	}
	return pks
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

// sendScoreboard sends a joining player every slot in use with its scores, then lets it
// hear changes. Done under the board's lock, so no change is missed or comes first.
func (p *Player) sendScoreboard() {
	p.s.board.View(func(shown []scoreboard.Shown) {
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
