package network

import (
	"cmp"
	"errors"
	"sync/atomic"
	"time"

	"github.com/helix-bedrock/protocol/packet"
)

// LimitMode is what happens to packets over their limit.
type LimitMode uint8

const (
	// LimitOff counts nothing.
	LimitOff LimitMode = iota
	// LimitLog only logs what would have been dropped.
	LimitLog
	// LimitEnforce drops them, and disconnects a player who keeps on.
	LimitEnforce
)

// PacketLimit is one limit: how many packets may come at once, and how many are earned back each
// second.
type PacketLimit struct {
	Burst, PerSecond float32
}

// PacketLimits limit the packets a player may send after the login. Helix's own rule, beyond the
// groups the game's own data has.
type PacketLimits struct {
	Mode LimitMode
	// Total limits all packets together, Each every kind of its own.
	Total, Each PacketLimit
	// SubChunks limits the requests for sub chunks, in place of Each.
	SubChunks PacketLimit
	// Groups are limits kinds share, in place of Each and SubChunks.
	Groups []PacketGroup
	// Flood is how many packets over a limit, less FloodPerSecond forgiven each second, disconnect
	// the player. 0 never does.
	Flood, FloodPerSecond float32
	// LogInterval is the least time between two log lines about one player's packets over the
	// limits. 0 is DefaultPacketLimitLogInterval.
	LogInterval time.Duration
}

// PacketGroup is packet kinds that share a limit.
type PacketGroup struct {
	IDs   []uint32
	Limit PacketLimit
}

// ErrFlood is read from a player who kept sending packets over the limits.
var ErrFlood = errors.New("network: packet flood")

// DefaultPacketLimits only logs. The groups and their numbers are the game's own
// (packetlimitconfig.json of 1.26.65), without the two login packets, which come before these
// limits apply. The others leave room for everything a client queued while its connection hung.
func DefaultPacketLimits() PacketLimits {
	return PacketLimits{
		Mode:  LimitLog,
		Total: PacketLimit{Burst: 8000, PerSecond: 1000},
		Each:  PacketLimit{Burst: 1200, PerSecond: 200},
		// A client asks for every chunk in view at once.
		SubChunks: PacketLimit{Burst: 8000, PerSecond: 1000},
		Groups: []PacketGroup{
			{[]uint32{packet.IDText, packet.IDBookEdit}, PacketLimit{50, 10}},
			{[]uint32{packet.IDPlayerSkin}, PacketLimit{50, 10}},
			{[]uint32{packet.IDPositionTrackingDBClientRequest}, PacketLimit{60, 20}},
			{[]uint32{matchmakingCancelID}, PacketLimit{5, 1}},
		},
		Flood: 5000, FloodPerSecond: 50,
		LogInterval: DefaultPacketLimitLogInterval,
	}
}

// matchmakingCancelID is ServerboundMatchmakingCancel.
var matchmakingCancelID = (&packet.ServerboundMatchmakingCancel{}).ID()

// limitedIDs is how many packet IDs have their own bucket; higher ones share the last.
const limitedIDs = 512

// limitTable is PacketLimits made ready: the bucket of each packet, and each bucket's limit.
type limitTable struct {
	conf   PacketLimits
	bucket [limitedIDs]uint16
	limits []PacketLimit
}

// newLimitTable makes conf ready; nil if it limits nothing.
func newLimitTable(conf PacketLimits) *limitTable {
	if conf.Mode == LimitOff {
		return nil
	}
	conf.LogInterval = cmp.Or(conf.LogInterval, DefaultPacketLimitLogInterval)
	t := &limitTable{conf: conf, limits: make([]PacketLimit, limitedIDs, limitedIDs+len(conf.Groups))}
	for i := range t.bucket {
		t.bucket[i] = uint16(i) //nolint:gosec // below limitedIDs
		t.limits[i] = conf.Each
	}
	t.limits[packet.IDSubChunkRequest] = conf.SubChunks
	for _, g := range conf.Groups {
		for _, id := range g.IDs {
			t.bucket[min(id, limitedIDs-1)] = uint16(len(t.limits)) //nolint:gosec // few groups
		}
		t.limits = append(t.limits, g.Limit)
	}
	return t
}

// bucket is what is spent of one limit. It is empty at first, so a new one needs no setup.
type bucket struct {
	spent float32
	at    int64 // milliseconds
}

// take spends one of l, and reports whether there was one left.
func (b *bucket) take(l PacketLimit, now int64) bool {
	if l.Burst <= 0 {
		return true
	}
	b.spent = max(b.spent-float32(now-b.at)*l.PerSecond/1000, 0)
	b.at = now
	if b.spent+1 > l.Burst {
		return false
	}
	b.spent++
	return true
}

// packetLimiter counts one player's packets. Used by the goroutine that reads them.
type packetLimiter struct {
	// limits are the server's limits now, t those the buckets are for.
	limits *atomic.Pointer[limitTable]
	t      *limitTable
	// buckets are what is spent of each of t's limits, total of the one for all packets.
	buckets []bucket
	total   bucket
	// flood is the packets over a limit, less what was forgiven since floodAt.
	flood   float32
	floodAt int64
	// over are the packets over a limit since logged.
	over   int
	logged int64
	start  time.Time
}

// newPacketLimiter counts a new player's packets under limits, which hold a table.
func newPacketLimiter(limits *atomic.Pointer[limitTable]) *packetLimiter {
	l := &packetLimiter{limits: limits, start: time.Now()}
	l.use(limits.Load())
	return l
}

// use counts under t from now on, with nothing spent.
func (l *packetLimiter) use(t *limitTable) { l.t, l.buckets = t, make([]bucket, len(t.limits)) }

// enforces reports whether packets over a limit are dropped.
func (l *packetLimiter) enforces() bool { return l.t.conf.Mode == LimitEnforce }

// limitVerdict is what to do with a packet.
type limitVerdict struct {
	over, flood bool
	// report is how many packets were over since the last report, when it is time for one.
	report int
}

// DefaultPacketLimitLogInterval is PacketLimits.LogInterval when it is 0.
const DefaultPacketLimitLogInterval = 10 * time.Second

// count counts a packet at now, milliseconds since the start.
func (l *packetLimiter) count(id uint32, now int64) (v limitVerdict) {
	if t := l.limits.Load(); t != l.t {
		l.use(t) // The limits were read again.
	}
	b := l.t.bucket[min(id, limitedIDs-1)]
	own := l.buckets[b].take(l.t.limits[b], now)
	if own && l.total.take(l.t.conf.Total, now) {
		return v
	}
	v.over = true
	l.flood = max(l.flood-float32(now-l.floodAt)*l.t.conf.FloodPerSecond/1000, 0) + 1
	l.floodAt = now
	v.flood = l.t.conf.Flood > 0 && l.flood > l.t.conf.Flood
	l.over++
	if l.logged == 0 || now-l.logged >= l.t.conf.LogInterval.Milliseconds() {
		v.report, l.over, l.logged = l.over, 0, max(now, 1)
	}
	return v
}
