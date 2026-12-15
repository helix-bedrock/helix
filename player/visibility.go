package player

import (
	"maps"
	"slices"

	"github.com/google/uuid"
	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// AnyEntity is any entity of the world: a player, a mob, an item, a projectile and the rest.
// Each has its world entity.
type AnyEntity interface{ Entity() *world.Entity }

// visibilityEntry is what plugins want of one entity in a player's visibility.
type visibilityEntry struct {
	// by are the plugins that want the player to see the entity the other way from its
	// default; nil stands for vanilla's own, which is never turned off.
	by []*plugin.Owner
	// player is the UUID of a player entity, kept off the player list while hidden.
	player uuid.UUID
}

// HideEntity hides e from the player for the plugin s belongs to: the player is sent nothing
// about it and is told it is gone if it sees it, until every plugin that hid it shows it
// again or is turned off. It holds for e's unique ID, so a player who leaves and comes back,
// or a mob that unloads and loads again, stays hidden. A hidden player is also taken off
// the player's player list, and a hidden item cannot be picked up by it. A player is never
// hidden from itself. Runs: owner.
func (p *Player) HideEntity(s *Setup, e AnyEntity) { p.setVisibility(s, e, false) }

// ShowEntity takes back the plugin's HideEntity, or shows the player an entity hidden by
// default (world.Entity.SetVisibleByDefault). Runs: owner.
func (p *Player) ShowEntity(s *Setup, e AnyEntity) { p.setVisibility(s, e, true) }

// CanSee reports whether the player may see e, by e's default and what plugins hid or showed
// of it to the player. Range is not asked: an entity far away may be seen once near. Runs:
// owner.
func (p *Player) CanSee(e AnyEntity) bool {
	we := e.Entity()
	if we == nil {
		return false
	}
	return we == p.entity || p.entity.MaySee(we)
}

// setVisibility records that the plugin wants the player to see e (show) or not.
func (p *Player) setVisibility(s *Setup, e AnyEntity, show bool) {
	we := e.Entity()
	if we == nil || we == p.entity {
		return
	}
	id, by := we.UniqueID(), s.by()
	en := p.visibility[id]
	if show != we.VisibleByDefault() {
		if en == nil {
			en = &visibilityEntry{}
			if o, ok := we.Owner().(*Player); ok {
				en.player = o.uuid
			}
			if p.visibility == nil {
				p.visibility = map[int64]*visibilityEntry{}
			}
			p.visibility[id] = en
		}
		if !slices.Contains(en.by, by) {
			en.by = append(en.by, by)
		}
	} else if en != nil {
		en.by = slices.DeleteFunc(en.by, func(o *plugin.Owner) bool { return o == by })
	}
	p.applyVisibility(id)
}

// applyVisibility puts what plugins want of the entity with unique ID id into the player's visibility:
// the other way from the entity's default while any plugin that asked is on.
func (p *Player) applyVisibility(id int64) {
	en := p.visibility[id]
	if en == nil {
		return
	}
	inverted := slices.ContainsFunc(en.by, func(o *plugin.Owner) bool { return o == nil || o.Enabled() })
	if len(en.by) == 0 {
		delete(p.visibility, id)
	}
	if p.entity.VisibilityInverted(id) != inverted {
		p.entity.InvertVisibility(id, inverted)
	}
	if en.player != uuid.Nil {
		p.listVisible(en.player, inverted)
	}
}

// listVisible keeps a player p hid off its player list, and puts one it sees again back.
// inverted is whether p's visibility turns that player the other way from its default.
func (p *Player) listVisible(id uuid.UUID, inverted bool) {
	o, online := p.s.Find(id)
	// A player away is visible by default when it comes back.
	visible := !inverted
	if online {
		visible = o.entity.VisibleByDefault() != inverted
	}
	if visible == !p.unlists(id) {
		return
	}
	next := map[uuid.UUID]struct{}{}
	if cur := p.unlisted.Load(); cur != nil {
		maps.Copy(next, *cur)
	}
	if visible {
		delete(next, id)
	} else {
		next[id] = struct{}{}
	}
	p.unlisted.Store(&next)
	switch {
	case !visible:
		p.send(&packet.PlayerList{Entries: []protocol.PlayerListEntry{{ActionType: protocol.PlayerListActionRemove, UUID: id}}})
	case online:
		// Sent before the visibility scan spawns the player, which needs its list entry.
		p.send(&packet.PlayerList{Entries: []protocol.PlayerListEntry{o.listEntry()}})
	}
}

// unlists reports whether the player keeps the player with UUID id off its player list.
// Runs: anywhere.
func (p *Player) unlists(id uuid.UUID) bool {
	m := p.unlisted.Load()
	if m == nil {
		return false
	}
	_, ok := (*m)[id]
	return ok
}

// refreshVisibility puts every player's visibility right after a plugin was turned on or off.
func (h *Host) refreshVisibility() {
	for _, p := range h.Online() {
		p.Run(func(p *Player) {
			for id := range p.visibility {
				p.applyVisibility(id)
			}
		})
	}
}
