package player

import (
	"log/slog"
	"testing"

	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/dbkey"
	"github.com/helix-bedrock/world/mcdb"
)

// levelStore is a world store holding level keys in memory; nothing else may be called.
type levelStore struct {
	mcdb.WorldStore
	// keys are the level keys and their values.
	keys map[string][]byte
}

// LoadLevel returns a key's value, or ErrNotFound.
func (l *levelStore) LoadLevel(key string) ([]byte, error) {
	v, ok := l.keys[key]
	if !ok {
		return nil, mcdb.ErrNotFound
	}
	return v, nil
}

// StoreLevel sets a key.
func (l *levelStore) StoreLevel(key string, value []byte) error {
	l.keys[key] = value
	return nil
}

// DeleteLevel removes a key.
func (l *levelStore) DeleteLevel(key string) error {
	delete(l.keys, key)
	return nil
}

// TestLodestoneTracking checks the tracking records against BDS's storage: IDs from 1,
// records under PosTrackDB-0x%08x with the last ID beside them, read back by a new
// server, and a broken lodestone's record deleted and marked removed; a lodestone saves
// its handle only once it has one.
func TestLodestoneTracking(t *testing.T) {
	store := &levelStore{keys: map[string][]byte{}}
	h := &Host{log: slog.New(slog.DiscardHandler), global: newGlobal(nil), trackers: newTrackDB(store)}
	defer h.global.close()
	if a, b := h.createTracker(0, cube.Pos{1, 64, -2}), h.createTracker(1, cube.Pos{8, 30, 8}); a != 1 || b != 2 {
		t.Fatalf("ids %d %d, want 1 2", a, b)
	}
	var rec map[string]any
	if err := nbt.UnmarshalEncoding(store.keys["PosTrackDB-0x00000001"], &rec, nbt.LittleEndian); err != nil {
		t.Fatal(err)
	}
	if rec["id"] != "0x00000001" || rec["dim"] != int32(0) || rec["status"] != uint8(0) || len(nbtInts(rec["pos"])) != 3 {
		t.Fatalf("record %v", rec)
	}
	h.trackers = newTrackDB(store)
	if got := h.trackers.lookup(h, 2); got == nil || got.dim != 1 || got.pos != (cube.Pos{8, 30, 8}) {
		t.Fatalf("read back %+v", got)
	}
	if id := h.createTracker(0, cube.Pos{}); id != 3 {
		t.Fatalf("next id %d, want 3 from %s", id, dbkey.PositionTrackLastID)
	}
	e := &lodestoneEntity{s: h, handle: trackInvalid}
	if _, ok := e.SaveData(cube.Pos{})[trackingHandleTag]; ok {
		t.Fatal("a lodestone without a handle saved one")
	}
	e.handle = 1
	if got := h.loadLodestone(e.SaveData(cube.Pos{})); got.handle != 1 {
		t.Fatalf("loaded handle %d", got.handle)
	}
	e.BlockEntityRemoved(nil, cube.Pos{})
	if _, ok := store.keys["PosTrackDB-0x00000001"]; ok || h.trackers.records[1].status != trackStatusRemoved || e.handle != trackInvalid {
		t.Fatal("breaking the lodestone left its record")
	}
}

// TestTrackingAnswerGoesToAsker checks a compass request is answered to the player who asked
// and nobody else, so one client's requests cannot load every other player.
func TestTrackingAnswerGoesToAsker(t *testing.T) {
	p, other := testPlayer(t), testPlayer(t)
	other.s = p.s
	p.s.global = &global{}
	p.s.global.list.Store(&[]*Player{p, other})
	p.s.trackers = newTrackDB(nil)
	id := p.s.createTracker(0, cube.Pos{1, 64, -2})
	var asked, others int
	p.unsent = func(packet.Packet) { asked++ }
	other.unsent = func(packet.Packet) { others++ }
	for _, id := range []int32{id, 99} {
		handlePositionTrackingRequest(p, &packet.PositionTrackingDBClientRequest{TrackingID: id})
	}
	if asked != 2 || others != 0 {
		t.Fatalf("answers: %d to the asker and %d to another player, want 2 and 0", asked, others)
	}
}
