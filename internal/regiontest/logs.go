package regiontest

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// PacketLog keeps what a viewer was sent. Its methods may be called from anywhere.
type PacketLog struct {
	// mu guards pks, which are the packets in the order they came.
	mu  sync.Mutex
	pks []packet.Packet
}

// Add keeps pk; it is the viewer's send function.
func (l *PacketLog) Add(pk packet.Packet) {
	l.mu.Lock()
	l.pks = append(l.pks, pk)
	l.mu.Unlock()
}

// Packets returns what was sent so far.
func (l *PacketLog) Packets() []packet.Packet {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.pks)
}

// Has reports whether a packet matching fn was sent.
func (l *PacketLog) Has(fn func(packet.Packet) bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.ContainsFunc(l.pks, fn)
}

// Reset forgets what was sent so far.
func (l *PacketLog) Reset() {
	l.mu.Lock()
	l.pks = nil
	l.mu.Unlock()
}

// Sent returns the packets of type T in l.
func Sent[T packet.Packet](l *PacketLog) []T {
	var out []T
	for _, pk := range l.Packets() {
		if one, ok := pk.(T); ok {
			out = append(out, one)
		}
	}
	return out
}

// LevelStore is a world store that holds level keys in memory; nothing else may be called.
type LevelStore struct {
	mcdb.WorldStore
	// Keys are the level keys and their values.
	Keys map[string][]byte
}

// LoadLevel returns a key's value, or ErrNotFound.
func (l *LevelStore) LoadLevel(key string) ([]byte, error) {
	v, ok := l.Keys[key]
	if !ok {
		return nil, mcdb.ErrNotFound
	}
	return v, nil
}

// StoreLevel sets a key.
func (l *LevelStore) StoreLevel(key string, value []byte) error {
	l.Keys[key] = value
	return nil
}

// DeleteLevel removes a key.
func (l *LevelStore) DeleteLevel(key string) error {
	delete(l.Keys, key)
	return nil
}

// ForEachLevel calls fn with every key that starts with prefix until it returns false.
func (l *LevelStore) ForEachLevel(prefix string, fn func(key string, value []byte) bool) error {
	for k, v := range l.Keys {
		if strings.HasPrefix(k, prefix) && !fn(k, v) {
			break
		}
	}
	return nil
}

// WaitZone waits until the zone of v is loaded: an entity put in a chunk nothing holds yet goes
// with it as it unloads.
func WaitZone(tb testing.TB, v *world.Viewer) {
	tb.Helper()
	select {
	case <-v.Ready():
	case <-time.After(testwait.Limit):
		tb.Fatal("zone never loaded")
	}
}

// WaitTicks waits until the region that owns the chunk at pos has ticked n more times. It counts the
// ticks that ran, not the clock: a server that fell behind skips tick numbers in which nothing moved.
func WaitTicks(tb testing.TB, d *world.Dimension, pos mcdb.ChunkPos, n uint64) {
	tb.Helper()
	var last int64
	Run(d, pos, func(r *world.Region) { last = r.CurrentTick() })
	var ran uint64
	Wait(tb, d, pos, func(r *world.Region) bool {
		if now := r.CurrentTick(); now != last {
			last = now
			ran++
		}
		return ran >= n
	})
}

// TickLog is a world.Ticker that notes the scheduled ticks it is given and does nothing else: no
// block takes random ticks.
type TickLog struct {
	// mu guards queued: every region tells the log.
	mu     sync.Mutex
	queued []cube.Pos
}

// RandomTicks tells that no block takes random ticks.
func (*TickLog) RandomTicks(uint32, uint8) bool { return false }

// RandomTick does nothing.
func (*TickLog) RandomTick(*world.Region, cube.Pos, uint32, uint8) {}

// QueuedTick notes the place.
func (l *TickLog) QueuedTick(_ *world.Region, pos cube.Pos, _ uint32) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.queued = append(l.queued, pos)
}

// Placed does nothing.
func (*TickLog) Placed(*world.Region, cube.Pos, uint32, uint8) {}

// NeighbourChanged does nothing.
func (*TickLog) NeighbourChanged(*world.Region, cube.Pos, cube.Pos, uint32, uint8) {}

// Queued gives the places of the scheduled ticks so far, in order. Runs: anywhere.
func (l *TickLog) Queued() []cube.Pos {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.queued)
}
