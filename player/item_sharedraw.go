package player

import (
	"slices"
	"sync"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/protocol/packet"
)

// sharedRaw holds the big packets every joining player gets alike (the registries,
// creative items, recipes), each encoded once in the latest version, so a join writes
// their bytes instead of encoding megabytes again. An entry is kept per packet ID and
// replaced when the server swaps that packet for an edited one.
type sharedRaw struct {
	mu sync.Mutex
	w  *packet.RawWriter
	m  map[uint32]sharedRawEntry
}

// sharedRawEntry is one packet and its encoding.
type sharedRawEntry struct {
	pk packet.Packet
	b  []byte
}

// encoded returns pk encoded in the latest version, from the cache when pk is the packet
// encoded last for its ID. The bytes are shared: never change them.
func (c *sharedRaw) encoded(s *Host, pk packet.Packet) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := pk.ID()
	if e, ok := c.m[id]; ok && e.pk == pk {
		return e.b, nil
	}
	if c.w == nil {
		var shield int32
		if s.reg != nil && s.reg.Items != nil {
			if t, ok := s.reg.Items.ByName(itemname.Shield); ok {
				shield = int32(t.ID)
			}
		}
		c.w = packet.NewRawWriter(shield)
		c.m = map[uint32]sharedRawEntry{}
	}
	b, err := c.w.Encode(pk)
	if err != nil {
		return nil, err
	}
	b = slices.Clone(b)
	c.m[id] = sharedRawEntry{pk: pk, b: b}
	return b, nil
}

// sendShared sends packets that many players get alike, as bytes encoded once (sharedRaw)
// where the client takes them raw, else as send does. A failed send is logged, as by send.
func (p *Player) sendShared(pks ...packet.Packet) {
	for _, pk := range pks {
		if p.conn == nil || !p.conn.RawOK() || len(p.s.trace) > 0 || p.traceSends.Load() > 0 {
			if !p.send(pk) {
				return
			}
			continue
		}
		b, err := p.s.sharedRaw.encoded(p.s, pk)
		if err != nil {
			if !p.send(pk) {
				return
			}
			continue
		}
		if err := p.conn.WriteRaw(b); err != nil {
			p.logSendError(err, pk)
			return
		}
	}
}
