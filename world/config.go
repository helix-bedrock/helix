package world

import (
	"log/slog"
	"time"

	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// Config configures a Dimension. Start from [DefaultConfig].
type Config struct {
	// Log receives the dimension's log. If nil, slog.Default().
	Log *slog.Logger
	// Dim is which dimension this is.
	Dim mcdb.Dimension
	// Store loads and saves the chunks.
	Store mcdb.WorldStore
	// PlayerSaves saves the players, and the chunks items moved between (ties.go). One is
	// shared by every dimension the same players visit, and closed after them. If nil, the dimension has its own, over Store if that keeps players.
	PlayerSaves *PlayerSaves
	// Blocks and Biomes are the registry's tables.
	Blocks *registry.Blocks
	Biomes *registry.Biomes
	// Generator makes chunks the store does not have. If nil, Empty.
	Generator Generator
	// ShieldID is the shield's item runtime ID, which encoding packets with items needs
	// (the movement fan-out encodes each packet once for every player).
	ShieldID int32
	// DiscardGenerated keeps generated chunks out of the store, even when
	// changed: for a stand-in generator whose chunks must never end up in
	// a world that will get real ones.
	DiscardGenerated bool
	// SimulationDistance is the radius in chunks of each player's
	// simulation zone, BDS's tick-distance.
	SimulationDistance int32
	// Workers is how many goroutines load, generate, encode and save
	// chunks. 0 means one per CPU.
	Workers int
	// CacheBytes is the memory budget of encoded chunks kept after the players near them have
	// all of them, so the next one who comes, or one who turns around, gets them without
	// another encode or load.
	CacheBytes int
	// Scheduler ticks the dimension's regions. If nil, the dimension starts
	// its own with one goroutine per CPU and stops it on Close.
	Scheduler *Scheduler
	// Light says how blocks give and take light. If nil, the registry's values,
	// which are BDS's (RegistryLight). Read when the dimension is made.
	Light LightRules
	// Sky says whether the dimension has sky light: by default the overworld only.
	Sky SkyMode
	// SectionShift sets the size of a section, 1<<SectionShift chunks a
	// side, at most 10.
	SectionShift uint
	// MergeDistance is how close, in sections, two regions may come before
	// they merge, at least 1. Regions are always at least that many empty
	// sections apart, so nothing in one reaches the other within a tick.
	MergeDistance int32
	// EntityViewRadius2 is the square of the radius, in chunks, within which
	// a player sees entities: every chunk with dx*dx+dz*dz at most this.
	// It is separate from the view and tick distances, as in BDS. It must
	// stay within the gap regions keep between them (MergeDistance
	// sections), so no player misses an entity in another region.
	EntityViewRadius2 int32
	// RandomTickSpeed is BDS's randomtickspeed game rule: how many random
	// ticks each sub chunk gets per tick, 2.5 at speed 1. 0 turns random
	// ticks off.
	RandomTickSpeed int32
	// Ticker gives blocks their random and queued ticks. Nil ticks nothing,
	// though scheduled ticks are still kept and saved.
	Ticker BlockTicker
	// AutoSaveTicks is how often every loaded chunk also saves its entities and
	// tick queues, which a tick's block changes do not save, so a crash or a
	// kill loses at most this much of them. Each chunk takes its turn at its
	// own point in the interval, so the saves spread over the ticks. 0 is
	// DefaultAutoSaveTicks; below 0 they are saved only when a chunk unloads
	// and on Close. Helix's own: BDS does not save like this.
	AutoSaveTicks int32
	// SaveDelayTicks is the least time between two saves of a chunk whose blocks
	// keep changing: the first change saves at the end of its tick, later ones wait
	// until this many ticks have passed, so a machine changing a chunk every tick
	// does not save it, block entities and all, 20 times a second. A crash loses at
	// most this much of such a chunk. Unloading, Close and the auto-save always
	// save. 0 is DefaultSaveDelayTicks; below 0 saves every tick. Helix's own: BDS
	// does not save like this.
	SaveDelayTicks int32
	// Weather runs on every ticking chunk before its random ticks, as BDS's chunk tick runs
	// lightning, freezing and snow. Nil has no weather.
	Weather WeatherTicker
	// Spawner runs on every ticking chunk after its block ticks: BDS's natural mob spawner,
	// which BDS 1.26.60 runs once per ticking chunk per tick. Nil spawns nothing.
	Spawner ChunkSpawner
	// Settler queues the ticks a chunk needs to settle when it loads, generated or saved,
	// such as liquid generation left beside open space. Nil queues none.
	Settler Settler
	// BlockRemoved runs when SetBlock put another kind of block on layer 0 in place of old,
	// as BDS's onRemove, before the Ticker's Placed: whatever took the block away, a player, a
	// command or an explosion. A change of the block's own states does not count. It runs for
	// every such change, so it must be cheap for blocks it does nothing for. Nil runs nothing.
	// Runs: owner of the region.
	BlockRemoved func(r *Region, pos cube.Pos, old uint32)
	// Kept is the block flags ([registry.Properties].TypeFlags bits) of blocks that only a
	// forced write ([Region.Forced], [Region.Overwrite]) may replace with a block of another
	// type: every other SetBlock over one leaves the cell as it is and reports false, so the
	// rest of what wrote goes on without it. Their own changes of state still go through. 0
	// keeps none.
	Kept uint64
	// OperatorTicks is the block flags ([registry.Properties].TypeFlags bits) of operator blocks
	// (command and structure blocks) whose scheduled ticks wait apart from all others, on each
	// chunk's operatorTicks queue. They are apart so that a flood of other ticks, which fills the
	// one queue's maxQueuedTicks a tick, can never starve them; the operator queue has a limit of
	// maxQueuedTicks a tick of its own. Among themselves they run in the order of the one queue.
	// 0 keeps none apart: all share one queue, as on BDS.
	OperatorTicks uint64
	// ParallelMin is how many items a phase of Region.Parallel (mob AI and the like) needs
	// before a crowded region spreads it over idle cores; 0 means DefaultParallelMin.
	ParallelMin int
	// ParallelHelpers is how many goroutines at most help one region's phase besides its
	// own; 0 means one per core besides the region's (DefaultParallelHelpers) and below 0
	// keeps every region on one core.
	ParallelHelpers int
	// OverrunLogInterval is the least time between two warnings of one region that its ticks take
	// too long. 0 is DefaultOverrunLogInterval.
	OverrunLogInterval time.Duration
	// SubChunkRate is how many sub chunks a second a client may ask for; what it asks for beyond
	// that is not answered. 0 is DefaultSubChunkRate.
	SubChunkRate int
}

// DefaultConfig returns BDS 1.26.60's tick-distance of 4 chunks and its
// entity view disc (squared radius 17, 57 chunks), a 64 MiB chunk cache,
// sections of 8 by 8 chunks, a merge distance of one section and BDS's
// random tick speed of 1. The section size and merge distance were picked
// with BenchmarkRegionLayout: of the layouts the entity view disc allows,
// it had the fewest slow ticks overall, split towns into the most regions
// and made no regions by merges and splits.
func DefaultConfig() Config {
	return Config{SimulationDistance: 4, CacheBytes: 8 << 20, SectionShift: 3, MergeDistance: 1, EntityViewRadius2: 17, RandomTickSpeed: DefaultRandomTickSpeed}
}
