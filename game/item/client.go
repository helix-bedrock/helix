package item

import (
	"errors"

	"github.com/helix-bedrock/protocol/nbt"
)

const (
	// ClientPacketLimit is the most bytes one packet a client sends may have once inflated.
	// Measured on BDS 1.26.70: an item with 10,480,000 bytes of data in a client's equipment
	// packet passes, one with 10,490,000 has the server close the connection (10 MiB).
	ClientPacketLimit = 10 << 20

	// copiesPerTransaction is how often one inventory transaction names the same stack: as
	// the old and the new item of each of a move's two actions, and once more as the held item.
	copiesPerTransaction = 2*2 + 1
	// copiesPerBatch is how often one batch of a client can name a stack it holds: an
	// inventory transaction, the use-item transaction of its movement packet, and its
	// equipment packet.
	copiesPerBatch = 2*copiesPerTransaction + 1

	// ClientDataLimit is the most bytes of stored data (the item's tag and block lists) an item
	// sent to a client may have. A client sends a stack it holds back several times in one
	// batch (copiesPerBatch); an item over this would make that batch too large for the
	// server, which then turns the client away every time it joins with the item in hand. A
	// larger item is shown to clients without its data (Fits), and is kept whole on the server.
	ClientDataLimit = ClientPacketLimit / copiesPerBatch

	// userDataHeader is the bytes before an item's tag in the stack's user data: the length
	// marker and the version.
	userDataHeader = 2 + 1
	// listHeader is the bytes before a block list: its length.
	listHeader = 4
	// stringHeader is the bytes before a string of a block list: its length.
	stringHeader = 2
)

// errOverLimit stops counting once a size is over the limit.
var errOverLimit = errors.New("item: data over the client limit")

// limitCounter counts bytes written to it and fails once they are over left.
type limitCounter struct{ left int }

// Write counts p.
func (c *limitCounter) Write(p []byte) (int, error) {
	c.left -= len(p)
	if c.left < 0 {
		return 0, errOverLimit
	}
	return len(p), nil
}

// fitsLimit reports whether a tag and block lists, in the form a client gets them, are at most
// limit bytes.
func fitsLimit(tag map[string]any, limit int, lists ...[]string) bool {
	c := limitCounter{left: limit - userDataHeader}
	for _, list := range lists {
		c.left -= listHeader
		for _, s := range list {
			c.left -= stringHeader + len(s)
		}
	}
	if c.left < 0 {
		return false
	}
	if len(tag) == 0 {
		return true
	}
	return nbt.NewEncoderWithEncoding(&c, nbt.LittleEndian).Encode(tag) == nil
}

// Fits reports whether the stack's data, as a client gets it in its own slots, is within
// ClientDataLimit. A stack that does not fit is never made from data a player brings
// (a block's or an entity's picked with its data).
func (s Stack) Fits() bool {
	return s.Empty() || fitsLimit(s.networkTag(true), ClientDataLimit, s.CanPlaceOn(), s.CanDestroy())
}

// standIn is the stack as a client is shown it when its data is too large for one: the
// same item without its data. Helix's own rule, beyond BDS, which sends the item whole and
// so locks the player out (ClientDataLimit).
func (s Stack) standIn() Stack {
	return Stack{Name: s.Name, Meta: s.Meta, Count: s.Count, Block: s.Block, NetID: s.NetID}
}

// ClientNBT is the item in its saved form as a client is shown it in a block entity's data,
// whole (a lectern's book, a jukebox's disc): the stand-in when it is over ClientDataLimit.
func (s Stack) ClientNBT() map[string]any {
	return clientNBT(s, s.NBT(0, false))
}

// clientNBT is m, the saved form of s, or that of its stand-in when m is over ClientDataLimit.
func clientNBT(s Stack, m map[string]any) map[string]any {
	if s.Empty() || fitsLimit(m, ClientDataLimit) {
		return m
	}
	return s.standIn().NBT(0, false)
}
