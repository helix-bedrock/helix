package village

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/game/raid"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// Villages are saved as BDS 1.26.60 saves them: five level keys per village,
// VILLAGE_<dimension>_<uuid>_ and then INFO, DWELLERS, POI,
// PLAYERS and RAID (deleted while there is no raid).
// The dwellers keep the village's UUID in their own save (DwellerComponent).
//
// Only claimed POIs are saved, as in BDS: free ones are found again by the scans. Not
// modelled, so saved as BDS's defaults: the village's MTick, PDTick, BDTime and GDTime (0),
// the raid box of a village without a raid (the POI box), player standings (none) and last_worked.

// Store is where villages are saved: a world's level keys. mcdb.WorldStore is one.
type Store interface {
	LoadLevel(key string) ([]byte, error)
	StoreLevel(key string, value []byte) error
	DeleteLevel(key string) error
	ForEachLevel(prefix string, fn func(key string, value []byte) bool) error
}

// The key suffixes.
const (
	keyInfo     = "INFO"
	keyDwellers = "DWELLERS"
	keyPOI      = "POI"
	keyPlayers  = "PLAYERS"
	keyRaid     = "RAID"
)

// saveVersion is INFO's Version byte.
const saveVersion = 1

// The dweller roles: the values of a dweller component's role.
const (
	// RoleInhabitant is a villager, the only role that claims points of interest.
	RoleInhabitant = "inhabitant"
	// RoleDefender is an iron golem.
	RoleDefender = "defender"
	// RoleHostile is a raider.
	RoleHostile = "hostile"
	// RolePassive is any other mob of a village, such as a cat.
	RolePassive = "passive"
)

// The roles by number, in the order villages save them: DWELLERS holds one list per role.
const (
	roleInhabitant = iota
	roleDefender
	roleHostile
	rolePassive
	roles
)

// roleNames are the roles by their numbers.
var roleNames = [roles]string{roleInhabitant: RoleInhabitant, roleDefender: RoleDefender, roleHostile: RoleHostile, rolePassive: RolePassive}

// roleIndex is a role's number, an inhabitant's for an unknown one.
func roleIndex(name string) uint8 {
	return uint8(max(0, slices.Index(roleNames[:], name))) //nolint:gosec // below 4
}

func villageKey(dim mcdb.Dimension, id uuid.UUID, suffix string) string {
	return mcdb.LevelPrefixVillageIn(dim) + id.String() + "_" + suffix
}

// Rewinding notes which villages the store may have, before the manager is put back to what it was earlier. Call done after
// that: the next Save then deletes the noted ones that are gone. Runs: anywhere.
func (m *Manager) Rewinding() (done func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	stored := slices.Clone(m.removed)
	for _, v := range m.villages {
		stored = append(stored, v.ID)
	}
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.removed = slices.DeleteFunc(append(m.removed, stored...), func(id uuid.UUID) bool {
			return slices.ContainsFunc(m.villages, func(v *Village) bool { return v.ID == id })
		})
	}
}

// Save writes every village of the manager to the store and deletes the keys of villages
// removed since the last save. Runs: anywhere; it takes the lock while it encodes.
func (m *Manager) Save(store Store, dim mcdb.Dimension) error {
	type record struct {
		key   string
		value []byte
	}
	m.mu.Lock()
	var recs []record
	var errs []error
	for _, v := range m.villages {
		for _, part := range []struct {
			suffix string
			tag    map[string]any
		}{
			{keyInfo, m.infoTag(v)},
			{keyDwellers, dwellersTag(v)},
			{keyPOI, poiTag(v)},
			{keyPlayers, map[string]any{nbtkey.VillagePlayers: []any{}}},
			{keyRaid, v.raidTag()},
		} {
			if part.tag == nil {
				continue
			}
			raw, err := nbt.MarshalEncoding(part.tag, nbt.LittleEndian)
			if err != nil {
				errs = append(errs, fmt.Errorf("village %v %s: %w", v.ID, part.suffix, err))
				continue
			}
			recs = append(recs, record{villageKey(dim, v.ID, part.suffix), raw})
		}
	}
	gone := m.removed
	m.removed = nil
	ids := make([]uuid.UUID, 0, len(m.villages))
	for _, v := range m.villages {
		if v.raidTag() == nil { // its raid is over, or it never had one
			ids = append(ids, v.ID)
		}
	}
	m.mu.Unlock()
	for _, r := range recs {
		if err := store.StoreLevel(r.key, r.value); err != nil {
			errs = append(errs, err)
		}
	}
	for _, id := range ids {
		if err := store.DeleteLevel(villageKey(dim, id, keyRaid)); err != nil && !errors.Is(err, mcdb.ErrNotFound) {
			errs = append(errs, err)
		}
	}
	var left []uuid.UUID // whose keys are still there: the next save tries again
	for _, id := range gone {
		failed := false
		for _, s := range []string{keyInfo, keyDwellers, keyPOI, keyPlayers, keyRaid} {
			if err := store.DeleteLevel(villageKey(dim, id, s)); err != nil && !errors.Is(err, mcdb.ErrNotFound) {
				errs = append(errs, err)
				failed = true
			}
		}
		if failed {
			left = append(left, id)
		}
	}
	if len(left) > 0 {
		m.mu.Lock()
		m.removed = append(m.removed, left...)
		m.mu.Unlock()
	}
	return errors.Join(errs...)
}

// infoTag is INFO: the ticks, the POI box and the raid box as ints, Initialized and
// Version.
func (m *Manager) infoTag(v *Village) map[string]any {
	x0, y0, z0 := int32(v.min[0]), int32(v.min[1]), int32(v.min[2]) //nolint:gosec // world positions fit
	x1, y1, z1 := int32(v.max[0]), int32(v.max[1]), int32(v.max[2]) //nolint:gosec // world positions fit
	raided := v.raidArea
	if v.raid == nil {
		raided = v.Bounds()
	}
	return map[string]any{
		nbtkey.VillageTick: m.now, nbtkey.VillageMTick: int64(0), nbtkey.VillagePDTick: v.nextCat, nbtkey.VillageBDTime: int64(0), nbtkey.VillageGDTime: int64(0),
		nbtkey.VillageInitialized: uint8(1),
		nbtkey.VillageMinX:        x0, nbtkey.VillageMinY: y0, nbtkey.VillageMinZ: z0, nbtkey.VillageMaxX: x1, nbtkey.VillageMaxY: y1, nbtkey.VillageMaxZ: z1,
		nbtkey.VillageRaidMinX: int32(raided.Min.X), nbtkey.VillageRaidMinY: int32(raided.Min.Y), nbtkey.VillageRaidMinZ: int32(raided.Min.Z),
		nbtkey.VillageRaidMaxX: int32(raided.Max.X), nbtkey.VillageRaidMaxY: int32(raided.Max.Y), nbtkey.VillageRaidMaxZ: int32(raided.Max.Z),
		nbtkey.VillageVersion: uint8(saveVersion),
	}
}

// raidTag is RAID, nil for a village without a raid that goes on.
func (v *Village) raidTag() map[string]any {
	if v.raid == nil || v.raid.State() == raid.Finished {
		return nil
	}
	return v.raid.Save()
}

// dwellersTag is DWELLERS: one {actors} compound per role, each actor its ID, the tick it
// was last near (TS) and where it last was.
func dwellersTag(v *Village) map[string]any {
	lists := make([]any, roles)
	for r := range roles {
		actors := []any{}
		for _, mem := range v.members {
			if int(mem.role) != r {
				continue
			}
			actor := map[string]any{
				nbtkey.VillageActorID: int64(mem.id), nbtkey.VillageActorSeen: mem.seen,
				nbtkey.VillageActorPos: []int32{int32(mem.pos[0]), int32(mem.pos[1]), int32(mem.pos[2])}, //nolint:gosec // world positions fit
			}
			if mem.hasWorked {
				actor[nbtkey.VillageActorWorked] = mem.worked
			}
			actors = append(actors, actor)
		}
		lists[r] = map[string]any{nbtkey.VillageActors: actors}
	}
	return map[string]any{nbtkey.VillageDwellers: lists}
}

// poiTag is POI: for each dweller with a claim, its bed, bell and job site, a {Skip: 1}
// for a kind it has none of.
func poiTag(v *Village) map[string]any {
	list := []any{}
	for _, mem := range v.members {
		if mem.pois == [kinds]*POI{} {
			continue
		}
		inst := make([]any, kinds)
		for k, p := range mem.pois {
			if p == nil {
				inst[k] = map[string]any{nbtkey.VillagePOISkip: uint8(1)}
				continue
			}
			inst[k] = poiInstanceTag(p)
		}
		list = append(list, map[string]any{nbtkey.VillagePOIOwner: int64(mem.id), nbtkey.VillagePOIInstances: inst})
	}
	return map[string]any{nbtkey.VillagePOI: list}
}

// poiInstanceTag matches BDS.
func poiInstanceTag(p *POI) map[string]any {
	return map[string]any{
		nbtkey.VillagePOIX: int32(p.Pos[0]), nbtkey.VillagePOIY: int32(p.Pos[1]), nbtkey.VillagePOIZ: int32(p.Pos[2]), //nolint:gosec // world positions fit
		nbtkey.Name: p.Def.Name, nbtkey.VillagePOIInitEvent: p.Def.InitEvent, nbtkey.VillagePOIType: int32(p.Def.Kind),
		nbtkey.VillagePOIUseBox: nbtnum.Bool(p.Def.UseBox), nbtkey.VillagePOIRadius: p.Def.Radius,
		nbtkey.VillagePOIOwners: int64(len(p.owners)), nbtkey.VillagePOICapacity: int64(p.Def.Capacity), nbtkey.VillagePOIWeight: int64(p.Def.Weight),
		nbtkey.VillagePOISound: p.Def.Sound, nbtkey.VillagePOISkip: uint8(0),
	}
}

// saved is one village's keys as read.
type saved struct {
	info, dwellers, poi, raid map[string]any
}

// Load reads the dimension's villages from the store (BDS scans the VILLAGE_ prefix when a
// dimension opens). Villages the manager already has are kept. Runs: before the dimension
// ticks.
func (m *Manager) Load(store Store, dim mcdb.Dimension) error {
	prefix := mcdb.LevelPrefixVillageIn(dim)
	byID := map[uuid.UUID]*saved{}
	var order []uuid.UUID
	var errs []error
	err := store.ForEachLevel(prefix, func(key string, value []byte) bool {
		id, suffix, ok := splitKey(strings.TrimPrefix(key, prefix))
		if !ok {
			return true
		}
		var tag map[string]any
		if err := nbt.UnmarshalEncoding(value, &tag, nbt.LittleEndian); err != nil {
			errs = append(errs, fmt.Errorf("village key %q: %w", key, err))
			return true
		}
		s := byID[id]
		if s == nil {
			s = &saved{}
			byID[id] = s
			order = append(order, id)
		}
		switch suffix {
		case keyInfo:
			s.info = tag
		case keyDwellers:
			s.dwellers = tag
		case keyPOI:
			s.poi = tag
		case keyRaid:
			s.raid = tag
		}
		return true
	})
	if err != nil {
		errs = append(errs, err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range order {
		s := byID[id]
		if s.info == nil || m.village(id) != nil {
			continue
		}
		m.villages = append(m.villages, m.restore(id, s))
	}
	m.reindex()
	m.publishRaids()
	return errors.Join(errs...)
}

// splitKey splits "<uuid>_<suffix>".
func splitKey(rest string) (uuid.UUID, string, bool) {
	const n = 36
	if len(rest) < n+2 || rest[n] != '_' {
		return uuid.UUID{}, "", false
	}
	id, err := uuid.Parse(rest[:n])
	if err != nil {
		return uuid.UUID{}, "", false
	}
	return id, rest[n+1:], true
}

// village is the village with the ID. Call with the lock held.
func (m *Manager) village(id uuid.UUID) *Village {
	for _, v := range m.villages {
		if v.ID == id {
			return v
		}
	}
	return nil
}

// restore builds a village from its saved keys. Call with the lock held.
func (m *Manager) restore(id uuid.UUID, s *saved) *Village {
	v := &Village{ID: id, nextCat: nbtnum.Long(s.info[nbtkey.VillagePDTick])}
	v.min = cube.Pos{int(nbtnum.Long(s.info[nbtkey.VillageMinX])), int(nbtnum.Long(s.info[nbtkey.VillageMinY])), int(nbtnum.Long(s.info[nbtkey.VillageMinZ]))}
	v.max = cube.Pos{int(nbtnum.Long(s.info[nbtkey.VillageMaxX])), int(nbtnum.Long(s.info[nbtkey.VillageMaxY])), int(nbtnum.Long(s.info[nbtkey.VillageMaxZ]))}
	lists, _ := s.dwellers[nbtkey.VillageDwellers].([]any)
	for r, l := range lists {
		c, _ := l.(map[string]any)
		actors, _ := c[nbtkey.VillageActors].([]any)
		for _, a := range actors {
			t, ok := a.(map[string]any)
			if !ok {
				continue
			}
			mem := &member{id: behavior.ID(nbtnum.Long(t[nbtkey.VillageActorID])), seen: nbtnum.Long(t[nbtkey.VillageActorSeen]), role: uint8(min(r, roles-1))} //nolint:gosec // 0 to 3
			if p := nbtnum.Ints(t[nbtkey.VillageActorPos]); len(p) == 3 {
				mem.pos = cube.Pos{int(p[0]), int(p[1]), int(p[2])}
			}
			if worked, ok := t[nbtkey.VillageActorWorked].(int64); ok {
				mem.worked, mem.hasWorked = worked, true
			}
			if v.member(mem.id) == nil {
				v.members = append(v.members, mem)
				m.byDweller[mem.id] = v
			}
		}
	}
	claims, _ := s.poi[nbtkey.VillagePOI].([]any)
	for _, c := range claims {
		t, ok := c.(map[string]any)
		if !ok {
			continue
		}
		m.restoreClaims(v, behavior.ID(nbtnum.Long(t[nbtkey.VillagePOIOwner])), t[nbtkey.VillagePOIInstances])
	}
	v.measure()
	v.publish()
	if v.raid = raid.Load(s.raid); v.raid != nil {
		v.raidArea = behavior.Box{
			Min: behavior.Vec3{X: float32(nbtnum.Long(s.info[nbtkey.VillageRaidMinX])), Y: float32(nbtnum.Long(s.info[nbtkey.VillageRaidMinY])), Z: float32(nbtnum.Long(s.info[nbtkey.VillageRaidMinZ]))},
			Max: behavior.Vec3{X: float32(nbtnum.Long(s.info[nbtkey.VillageRaidMaxX])), Y: float32(nbtnum.Long(s.info[nbtkey.VillageRaidMaxY])), Z: float32(nbtnum.Long(s.info[nbtkey.VillageRaidMaxZ]))},
		}
	}
	return v
}

// restoreClaims gives a saved inhabitant back its POIs, making each POI once. One saved for a dweller
// of another role, as older Helix worlds have them, is free again.
func (m *Manager) restoreClaims(v *Village, id behavior.ID, raw any) {
	mem := v.member(id)
	if mem == nil {
		mem = &member{id: id}
		v.members = append(v.members, mem)
		m.byDweller[id] = v
	}
	inst, _ := raw.([]any)
	for k, i := range inst {
		t, ok := i.(map[string]any)
		if !ok || k >= kinds || nbtnum.Long(t[nbtkey.VillagePOISkip]) != 0 {
			continue
		}
		pos := cube.Pos{int(nbtnum.Long(t[nbtkey.VillagePOIX])), int(nbtnum.Long(t[nbtkey.VillagePOIY])), int(nbtnum.Long(t[nbtkey.VillagePOIZ]))}
		p := m.known[pos]
		if p == nil {
			d := m.savedDef(t)
			if d == nil {
				continue
			}
			p = &POI{Pos: pos, Def: d}
			m.known[pos] = p
			v.pois[d.Kind] = append(v.pois[d.Kind], p)
		}
		if mem.role == roleInhabitant && mem.pois[p.Def.Kind] == nil && !p.full() {
			mem.pois[p.Def.Kind] = p
			p.owners = append(p.owners, id)
		}
	}
}

// savedDef is the table's POI with a saved POI's name and type, else one made from what
// was saved.
func (m *Manager) savedDef(t map[string]any) *Def {
	name, _ := t[nbtkey.Name].(string)
	kind := Kind(nbtnum.Long(t[nbtkey.VillagePOIType]))
	if kind < 0 || int(kind) >= kinds {
		return nil
	}
	if d := m.table.find(name, kind); d != nil {
		return d
	}
	d := &Def{Name: name, Kind: kind, Capacity: int32(nbtnum.Long(t[nbtkey.VillagePOICapacity])), Weight: int32(nbtnum.Long(t[nbtkey.VillagePOIWeight])), UseBox: nbtnum.Long(t[nbtkey.VillagePOIUseBox]) != 0} //nolint:gosec // small saved numbers
	d.Radius, _ = t[nbtkey.VillagePOIRadius].(float32)
	d.Sound, _ = t[nbtkey.VillagePOISound].(string)
	d.InitEvent, _ = t[nbtkey.VillagePOIInitEvent].(string)
	if kind == Job {
		d.EndEvent = m.table.jobLost
	}
	return d
}
