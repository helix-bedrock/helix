package player

import (
	"errors"
	"fmt"
	"strconv"
	"sync"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/dbkey"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// Lodestones and lodestone compasses, as BDS 1.26.70: a lodestone keeps a tracking ID, a
// compass used on it is linked by that ID, and the world keeps a tracking record per ID
// (the lodestone's dimension and position) that clients ask for to point the compass.
// Records are saved as level keys the moment they are made or removed, as BDS does.

// The tags and values of lodestone tracking.
const (
	// trackingHandleTag is the tracking ID on both the lodestone's block entity and the
	// compass item, an int.
	trackingHandleTag = "trackingHandle"
	// blockEntityLodestone is the lodestone block entity's saved id.
	blockEntityLodestone = "Lodestone"
	// trackInvalid is the ID of no tracking record (BDS's 0xFFFFFFFF).
	trackInvalid int32 = -1
	// trackStatusValid is a record whose lodestone stands.
	trackStatusValid uint8 = 0
	// trackStatusRemoved is a record whose lodestone was broken; it is no longer saved.
	trackStatusRemoved uint8 = 2
	// trackVersion is the version byte of a saved record and the last-ID value.
	trackVersion uint8 = 1
	// vanishingID is the Curse of Vanishing enchantment, which a compass keeps when it
	// becomes a lodestone compass.
	vanishingID int16 = 28
)

// The keys of a tracking record and of the last-ID value, as BDS saves and sends them.
const (
	trackKeyVersion = "version"
	trackKeyID      = "id"
	trackKeyDim     = "dim"
	trackKeyPos     = "pos"
	trackKeyStatus  = "status"
)

// trackRecord is one lodestone tracking record.
type trackRecord struct {
	// dim is the lodestone's dimension: 0 overworld, 1 nether, 2 end.
	dim int32
	// pos is the lodestone's position.
	pos cube.Pos
	// status is trackStatusValid or trackStatusRemoved.
	status uint8
}

// trackDB is the world's tracking records by ID (BDS's position tracking server), read
// from the store on demand. Safe from any goroutine.
type trackDB struct {
	// mu guards everything below.
	mu sync.Mutex
	// store is where records live; nil keeps them in memory only.
	store mcdb.WorldStore
	// records are those read or made this session; a removed one stays as removed.
	records map[int32]*trackRecord
	// last is the last ID handed out; lastRead says it was read from the store.
	last     int32
	lastRead bool
}

// newTrackDB returns the tracking records of a world store.
func newTrackDB(store mcdb.WorldStore) *trackDB {
	return &trackDB{store: store, records: map[int32]*trackRecord{}}
}

// trackIDString is BDS's text of a tracking ID: "0x" and eight lowercase hex digits.
func trackIDString(id int32) string { return fmt.Sprintf("0x%08x", uint32(id)) } //nolint:gosec // the ID's bits as BDS prints them

// trackKey is the level key of a record.
func trackKey(id int32) string { return dbkey.PositionTrackPrefix + trackIDString(id) }

// payload is the record as BDS saves and broadcasts it.
func (t *trackRecord) payload(id int32) map[string]any {
	return map[string]any{
		trackKeyVersion: trackVersion, trackKeyID: trackIDString(id), trackKeyDim: t.dim,
		trackKeyPos:    []int32{int32(t.pos[0]), int32(t.pos[1]), int32(t.pos[2])}, //nolint:gosec // block coordinates fit int32
		trackKeyStatus: t.status,
	}
}

// parseTrackID reads a saved ID string, base 0 as BDS does ("0x..." is hex).
func parseTrackID(v any) (int32, bool) {
	s, ok := v.(string)
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseUint(s, 0, 32)
	if err != nil {
		return 0, false
	}
	return int32(uint32(n)), true //nolint:gosec // the ID's bits
}

// readLast reads the last ID handed out from the store, once. Holds mu.
func (db *trackDB) readLast(s *Host) {
	if db.lastRead {
		return
	}
	db.lastRead = true
	if db.store == nil {
		return
	}
	raw, err := db.store.LoadLevel(dbkey.PositionTrackLastID)
	if err != nil {
		if !errors.Is(err, mcdb.ErrNotFound) {
			s.log.Warn("load lodestone last id", "err", err)
		}
		return
	}
	var m map[string]any
	if err := nbt.UnmarshalEncoding(raw, &m, nbt.LittleEndian); err != nil {
		s.log.Warn("load lodestone last id", "err", err)
		return
	}
	if id, ok := parseTrackID(m[trackKeyID]); ok {
		db.last = id
	}
}

// write saves v under key, logging a failure. Holds mu.
func (db *trackDB) write(s *Host, key string, v map[string]any) {
	if db.store == nil {
		return
	}
	raw, err := nbt.MarshalEncoding(v, nbt.LittleEndian)
	if err == nil {
		err = db.store.StoreLevel(key, raw)
	}
	if err != nil {
		s.log.Error("save lodestone tracking", "key", key, "err", err)
	}
}

// createTracker makes a record for a lodestone, saves it and the last ID, and broadcasts
// it. trackInvalid without tracking records.
func (s *Host) createTracker(dim int32, pos cube.Pos) int32 {
	db := s.trackers
	if db == nil {
		return trackInvalid
	}
	db.mu.Lock()
	db.readLast(s)
	id := db.last + 1
	if id == trackInvalid {
		id++
	}
	db.last = id
	rec := &trackRecord{dim: dim, pos: pos, status: trackStatusValid}
	db.records[id] = rec
	db.write(s, dbkey.PositionTrackLastID, map[string]any{trackKeyVersion: trackVersion, trackKeyID: trackIDString(id)})
	payload := rec.payload(id)
	db.write(s, trackKey(id), payload)
	db.mu.Unlock()
	s.Broadcast(&packet.PositionTrackingDBServerBroadcast{BroadcastAction: packet.PositionTrackingDBBroadcastActionUpdate, TrackingID: id, Payload: payload})
	return id
}

// destroyTracker marks a record removed, deletes it from the store and broadcasts its
// destruction with status 2.
func (s *Host) destroyTracker(id int32) {
	db := s.trackers
	if id == trackInvalid || db == nil {
		return
	}
	db.mu.Lock()
	rec := db.lookup(s, id)
	if rec == nil {
		db.mu.Unlock()
		return
	}
	rec.status = trackStatusRemoved
	if db.store != nil {
		if err := db.store.DeleteLevel(trackKey(id)); err != nil && !errors.Is(err, mcdb.ErrNotFound) {
			s.log.Error("delete lodestone tracking", "id", id, "err", err)
		}
	}
	payload := rec.payload(id)
	db.mu.Unlock()
	s.Broadcast(&packet.PositionTrackingDBServerBroadcast{BroadcastAction: packet.PositionTrackingDBBroadcastActionDestroy, TrackingID: id, Payload: payload})
}

// moveTracker points a valid record at a lodestone's new position, saves it and broadcasts
// the update, so linked compasses follow a lodestone a piston moved. Not checked against
// BDS: how BDS updates the record of a pushed lodestone was not read.
func (s *Host) moveTracker(id, dim int32, pos cube.Pos) {
	db := s.trackers
	if id == trackInvalid || db == nil {
		return
	}
	db.mu.Lock()
	rec := db.lookup(s, id)
	if rec == nil || rec.status != trackStatusValid || (rec.dim == dim && rec.pos == pos) {
		db.mu.Unlock()
		return
	}
	rec.dim, rec.pos = dim, pos
	payload := rec.payload(id)
	db.write(s, trackKey(id), payload)
	db.mu.Unlock()
	s.Broadcast(&packet.PositionTrackingDBServerBroadcast{BroadcastAction: packet.PositionTrackingDBBroadcastActionUpdate, TrackingID: id, Payload: payload})
}

// lookup returns a record, reading it from the store when it is not in memory; nil when
// there is none. Holds mu.
func (db *trackDB) lookup(s *Host, id int32) *trackRecord {
	if rec, ok := db.records[id]; ok {
		return rec
	}
	if db.store == nil {
		return nil
	}
	raw, err := db.store.LoadLevel(trackKey(id))
	if err != nil {
		if !errors.Is(err, mcdb.ErrNotFound) {
			s.log.Warn("load lodestone tracking", "id", id, "err", err)
		}
		return nil
	}
	var m map[string]any
	if err := nbt.UnmarshalEncoding(raw, &m, nbt.LittleEndian); err != nil {
		s.log.Warn("load lodestone tracking", "id", id, "err", err)
		return nil
	}
	rec := &trackRecord{}
	rec.dim, _ = m[trackKeyDim].(int32)
	rec.status, _ = m[trackKeyStatus].(uint8)
	if p := nbtInts(m[trackKeyPos]); len(p) == 3 {
		rec.pos = cube.Pos{int(p[0]), int(p[1]), int(p[2])}
	}
	db.records[id] = rec
	return rec
}

// handlePositionTrackingRequest answers a client asking where a compass points, as BDS:
// to every player, Update with the record, Destroy for a removed one, NotFound with an
// empty compound when there is none, whether or not its chunk is loaded.
func handlePositionTrackingRequest(p *Player, pk *packet.PositionTrackingDBClientRequest) {
	if pk.RequestAction != packet.PositionTrackingDBRequestActionQuery {
		return
	}
	s := p.s
	db := s.trackers
	if db == nil {
		return
	}
	db.mu.Lock()
	rec := db.lookup(s, pk.TrackingID)
	out := &packet.PositionTrackingDBServerBroadcast{TrackingID: pk.TrackingID, Payload: map[string]any{}}
	switch {
	case rec == nil:
		out.BroadcastAction = packet.PositionTrackingDBBroadcastActionNotFound
	case rec.status == trackStatusRemoved:
		out.BroadcastAction, out.Payload = packet.PositionTrackingDBBroadcastActionDestroy, rec.payload(pk.TrackingID)
	default:
		out.BroadcastAction, out.Payload = packet.PositionTrackingDBBroadcastActionUpdate, rec.payload(pk.TrackingID)
	}
	db.mu.Unlock()
	s.Broadcast(out)
}

// lodestoneEntity is a lodestone's block entity (BDS's "Lodestone").
type lodestoneEntity struct {
	// s is the server, for its tracking records.
	s *Host
	// handle is the lodestone's tracking ID, trackInvalid until a compass is first linked.
	handle int32
}

// loadLodestone reads a saved lodestone; a missing or non-int handle is none.
func (s *Host) loadLodestone(saved map[string]any) *lodestoneEntity {
	e := &lodestoneEntity{s: s, handle: trackInvalid}
	if h, ok := saved[trackingHandleTag].(int32); ok {
		e.handle = h
	}
	return e
}

// SaveData is the lodestone as BDS saves it: the handle only when it has one.
func (e *lodestoneEntity) SaveData(pos cube.Pos) map[string]any {
	m := map[string]any{
		nbtkey.ID: blockEntityLodestone, nbtkey.IsMovable: uint8(1),
		nbtkey.X: int32(pos[0]), nbtkey.Y: int32(pos[1]), nbtkey.Z: int32(pos[2]), //nolint:gosec // block coordinates fit int32
	}
	if e.handle != trackInvalid {
		m[trackingHandleTag] = e.handle
	}
	return m
}

// NetworkData is the same.
func (e *lodestoneEntity) NetworkData(pos cube.Pos) map[string]any { return e.SaveData(pos) }

// BlockEntityRemoved destroys the lodestone's tracking record when it is broken, so
// linked compasses spin; the compasses keep their handle.
func (e *lodestoneEntity) BlockEntityRemoved(*world.Region, cube.Pos) {
	if e.s != nil {
		e.s.destroyTracker(e.handle)
	}
	e.handle = trackInvalid
}

// BlockEntityMoving does nothing: the record keeps the old position while the lodestone
// travels, so a compass keeps pointing where it was until it is set down.
func (e *lodestoneEntity) BlockEntityMoving(*world.Region, cube.Pos) {}

// BlockEntityMoved moves the lodestone's tracking record to where a piston set it down.
func (e *lodestoneEntity) BlockEntityMoved(r *world.Region, to cube.Pos) {
	if e.s != nil {
		e.s.moveTracker(e.handle, int32(r.Dimension().ID()), to)
	}
}

// trackingHandle is the tracking ID on an item, trackInvalid for none.
func trackingHandle(s ItemStack) int32 {
	if h, ok := s.Tag[trackingHandleTag].(int32); ok {
		return h
	}
	return trackInvalid
}

// linkCompass is BDS's link of a compass item to the lodestone at pos: false without a
// lodestone block entity there. A compass already linked to it only plays the sound;
// otherwise the lodestone gets a tracking record if it has none and the item its ID.
func (p *Player) linkCompass(r *world.Region, pos cube.Pos, item *ItemStack) bool {
	be, ok := r.BlockEntity(pos)
	if !ok {
		return false
	}
	e, ok := be.(*lodestoneEntity)
	if !ok {
		return false
	}
	if h := trackingHandle(*item); h == trackInvalid || h != e.handle {
		if e.handle == trackInvalid {
			if e.handle = p.s.createTracker(int32(r.Dimension().ID()), pos); e.handle == trackInvalid {
				return false
			}
			r.SaveBlockEntity(pos)
		}
		*item = withTag(*item, trackingHandleTag, e.handle)
	}
	playSound(r, pos, soundEvent{name: packet.SoundEventLinkCompassToLodestone, pos: blockCenter(pos), extra: -1}, nil)
	return true
}

// useCompassOnLodestone is a compass or lodestone compass used on a lodestone, as BDS. A
// lodestone compass is linked where it is held. A plain one becomes a new lodestone
// compass keeping only Curse of Vanishing and its name: outside creative one compass of
// the held stack is used up, and the new one goes into the inventory, or drops at the
// player when it is full. False when the click is not one of those.
func (p *Player) useCompassOnLodestone(r *world.Region, u *BlockUse) bool {
	held := p.inventory.Held()
	if (held.Name != itemname.Compass && held.Name != itemname.LodestoneCompass) || p.s.reg.Blocks.Name(u.Block) != blockname.Lodestone {
		return false
	}
	if held.Name == itemname.LodestoneCompass {
		if !p.linkCompass(r, u.Pos, &held) {
			return false
		}
		p.inventory.main[p.inventory.held] = held
		p.sendHeld()
		p.flush()
		return true
	}
	made := ItemStack{Name: itemname.LodestoneCompass, Count: 1}
	enchantLevels(held, func(id, level int16) {
		if id == vanishingID {
			made = withTag(made, nbtkey.Ench, []any{map[string]any{nbtkey.ID: id, nbtkey.EnchLevel: level}})
		}
	})
	if display, ok := held.Tag[nbtkey.Display].(map[string]any); ok {
		if name, ok := display[nbtkey.Name].(string); ok && name != "" {
			made = withName(made, name)
		}
	}
	if !p.linkCompass(r, u.Pos, &made) {
		return false
	}
	p.useUpHeld()
	if rest := p.Give(made); !rest.Empty() {
		p.s.game.sys.DropItem(p, rest, false)
	}
	p.flush()
	return true
}
