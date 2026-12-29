package player

import (
	"slices"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/worldmap"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// Map items, from BDS 1.26.60: their inventory tick, empty maps, and what clients ask about
// maps. The maps themselves are game/worldmap.
const (
	// mapSaveTicks is how often changed maps are saved.
	mapSaveTicks = 600

	// gameModeSpectator is the game mode of spectators, whom maps do not show.
	gameModeSpectator = 6
)

// mapDimension is BDS's number of an open dimension, as maps keep it.
func (s *Host) mapDimension(d *world.Dimension) mcdb.Dimension {
	return mcdb.Dimension(s.dimensionID(d))
}

// useEmptyMap matches BDS: a filled map of the empty map's scale, centred on
// the player, its name numbered by the player's maps, a locator if the empty map was one.
func (p *Player) useEmptyMap(held ItemStack) bool {
	if p.entity == nil {
		return false
	}
	r := p.entity.Region()
	if r == nil {
		return false
	}
	filled := ItemStack{Name: itemname.FilledMap, Count: 1}
	if held.Meta == worldmap.MetaLocator {
		filled = filled.WithTag(worldmap.TagPlayers, uint8(1))
	}
	if display, ok := held.Tag[nbtkey.Display].(map[string]any); ok {
		if name, ok := display[nbtkey.Name].(string); ok {
			filled = filled.WithName(name)
		}
	}
	p.mapIndex++
	filled = filled.WithTag(worldmap.TagNameIndex, p.mapIndex)
	scale, _ := nbtnum.IntAt(held.Tag, worldmap.TagScale)
	pos := p.eyeBlock()
	d := p.s.maps.Create(p.s.Rand(), p.s.mapDimension(p.dim), pos, uint8(min(max(scale, 0), worldmap.MaxScale))) //nolint:gosec // clamped
	filled = filled.WithTag(worldmap.TagID, d.ID())
	p.send(p.s.maps.Creation(d))
	inv := &p.inventory
	if s := &inv.main[inv.held]; s.Count > 1 {
		s.Count--
		p.sendHeld()
		if rest := p.Give(p.s.freshStack(filled)); !rest.Empty() {
			p.Drop(rest)
		}
	} else {
		*s = p.s.freshStack(filled)
		p.sendHeld()
	}
	playSound(r, pos, soundEvent{name: packet.SoundEventUicartographyTableUse, pos: p.entity.Position(), extra: -1, entity: entityname.Player}, nil)
	p.sendEquipment()
	p.flush()
	return true
}

// tickMaps is MapItem's inventory tick for every map the player carries: the map follows the
// players, a held one is redrawn every 20 or so ticks, and held ones send what changed.
func (p *Player) tickMaps() {
	if p.entity == nil || p.dead() {
		return
	}
	inv := &p.inventory
	for i := range inv.main {
		if inv.main[i].IsMap() {
			p.tickMap(&inv.main[i], i == int(inv.held), func() { p.sendSlot(i) })
		}
	}
	if inv.offhand[0].IsMap() {
		p.tickMap(&inv.offhand[0], true, p.sendOffhand)
	}
}

// tickMap is one carried map's tick; an explorer map not made yet is made on its first.
func (p *Player) tickMap(st *ItemStack, held bool, resend func()) {
	r := p.entity.Region()
	if r == nil {
		return
	}
	if worldmap.ItemFlag(*st, worldmap.TagUnmade) {
		*st = p.s.makeExplorerMap(*st, p.eyeBlock())
		resend()
		return
	}
	dim := p.s.mapDimension(p.dim)
	d := p.s.maps.ByID(worldmap.ItemID(*st))
	if d == nil {
		if worldmap.ItemID(*st) != -1 {
			return
		}
		// A filled map with no data is made where the player is, as BDS does.
		d = p.s.maps.Create(p.s.Rand(), dim, p.eyeBlock(), 0)
		*st = st.WithTag(worldmap.TagID, d.ID())
		resend()
	}
	turn := d.Carry(p.uniqueID, r.CurrentTick())
	defer turn.Done()
	if turn.Locked() && st.Meta != worldmap.MetaLocked {
		st.Meta = worldmap.MetaLocked
		resend()
	}
	p.s.trackPlayers(turn)
	if !held {
		return
	}
	turn.Draw(p.s.mapPalette, r, dim, p.entity.Position())
	if pk := turn.Update(); pk != nil {
		p.send(pk)
	}
}

// trackPlayers has a carried map follow every online player in its dimension.
func (s *Host) trackPlayers(turn worldmap.Turn) {
	for _, o := range s.global.online() {
		state := o.State()
		if state.Region == nil || s.mapDimension(state.Region.Dimension()) != turn.Dimension() || state.GameMode == gameModeSpectator {
			continue
		}
		turn.Follow(worldmap.Seen{
			ID: o.uniqueID, Dimension: state.Region.Dimension(), Position: state.Position,
			Yaw: state.Rotation.Yaw, Colour: playerColour(o.index),
		})
	}
	turn.Forget()
}

// sendFullMap sends a player a map whole, as BDS answers a MapInfoRequest: the creation packet
// then every pixel with the markers.
func (p *Player) sendFullMap(d *worldmap.Map) {
	p.send(p.s.maps.Creation(d), d.Full())
	p.flush()
}

// mapAnswerEvery is the ticks a client waits before it is sent the same whole map again.
// Helix's own rule, beyond BDS: a whole map is 64 KiB of pixels for a request of a few bytes,
// and the client still has the answer it was just sent.
const mapAnswerEvery = 20

// handleMapInfoRequest is a client asking for a map it sees, in a hand, a frame or a slot. As
// on BDS it is sent any map there is, but one map only every mapAnswerEvery ticks.
func handleMapInfoRequest(p *Player, pk *packet.MapInfoRequest) {
	d := p.s.maps.ByID(pk.MapID)
	if d == nil {
		return
	}
	now := p.tick()
	if at, ok := p.mapAnswers[pk.MapID]; ok && now-at < mapAnswerEvery {
		return
	}
	if p.mapAnswers == nil {
		p.mapAnswers = map[int64]uint64{}
	}
	p.mapAnswers[pk.MapID] = now
	p.sendFullMap(d)
}

// handleMapCreateLockedCopy is a client locking a map at a cartography table under an ID of its
// own: the player must carry the map, and is sent the locked copy to show. Helix's own rule,
// beyond BDS: the copy is not kept. The craft makes the map the item gets under an ID of the
// server's, so a kept copy was never used, and a client sending new IDs over and over filled
// the world with maps.
func handleMapCreateLockedCopy(p *Player, pk *packet.MapCreateLockedCopy) {
	if !p.carriesMap(pk.OriginalMapID) || p.s.maps.ByID(pk.NewMapID) != nil {
		return
	}
	if orig := p.s.maps.ByID(pk.OriginalMapID); orig != nil {
		p.sendFullMap(orig.LockedCopy(pk.NewMapID))
	}
}

// carriesMap reports whether a map item with an ID is in the player's slots.
func (p *Player) carriesMap(id int64) bool {
	inv := &p.inventory
	for _, l := range [][]ItemStack{inv.main[:], inv.offhand[:], inv.ui[:]} {
		for _, s := range l {
			if s.IsMap() && worldmap.ItemID(s) == id {
				return true
			}
		}
	}
	return false
}

// Explorer maps: the maps loot tables and cartographers give (exploration_map), which lead to
// a structure. As in BDS 1.26.70 the item is marked map_regenerate, and the map is made around
// the player who first carries it. BDS makes one when the loot is rolled too and throws it
// away then; Helix does not, as nobody can look at it. The search and the drawing run in the
// background, where BDS stops the server for the search. Checked against the maps of a BDS
// world: target, centre, marker and every pixel.

// explorerMap finds the first kind of explorer map that fits.
func (s *Host) explorerMap(fits func(e data.ExplorerMap) bool) (data.ExplorerMap, bool) {
	i := slices.IndexFunc(s.game.explorers, fits)
	if i < 0 {
		return data.ExplorerMap{}, false
	}
	return s.game.explorers[i], true
}

// explorerMapByMeta finds the destination of a map item's aux value.
func (s *Host) explorerMapByMeta(meta int16) (data.ExplorerMap, bool) {
	return s.explorerMap(func(e data.ExplorerMap) bool { return e.Meta == meta })
}

// explorerMapItem turns a map item into the explorer map to a destination, to be made when a
// player carries it. An unknown destination leaves the item as it is.
func (s *Host) explorerMapItem(st ItemStack, destination string) ItemStack {
	name := identifier.Short(destination)
	e, ok := s.explorerMap(func(e data.ExplorerMap) bool { return name == e.Name || name != "" && name == e.OldName })
	if !ok || !st.IsMap() || s.maps == nil {
		return st
	}
	st.Meta = e.Meta
	st = st.WithTag(worldmap.TagPlayers, uint8(1))
	// An ID of its own keeps two maps from stacking before they are made.
	st = st.WithTag(worldmap.TagID, s.maps.NewID(s.Rand()))
	return st.WithTag(worldmap.TagUnmade, uint8(1))
}

// makeExplorerMap gives an explorer map item its map, around block at in the overworld. The
// map is empty until the search for its target, in the background, ends.
func (s *Host) makeExplorerMap(st ItemStack, at cube.Pos) ItemStack {
	st = st.WithTag(worldmap.TagUnmade, nil)
	e, ok := s.explorerMapByMeta(st.Meta)
	if !ok || s.overworld == nil {
		return st
	}
	all := s.maps.CreateScales(s.Rand(), s.mapDimension(s.overworld), at)
	d := all[worldmap.ExplorerScale]
	d.SetUnlimited()
	st = st.WithTag(worldmap.TagPlayers, uint8(1))
	st = st.WithTag(worldmap.TagID, d.ID())
	if g, ok := s.overworld.ExplorerMapper(); ok {
		s.wg.Go(func() { s.maps.Explore(s.overworld, s.reg.Biomes, g, all, e, at) })
	}
	return st
}
