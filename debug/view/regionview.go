package view

import (
	"image/color"
	"strconv"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
)

// Regions view (the "regions" debug view, view.go, on a debug shape set): Helix ticks
// each region of a dimension on its own, so how a place runs is a matter of its region. The
// view draws the border of the player's region within range, gold walls wherever a chunk of
// the region meets one that is not, and a panel over the player's chunk, refreshed once a
// second, with the region's ID and size (chunks, players, entities), the server's and the
// region's ticks per second, and how long the region's last tick took and its ticks take on
// average, split by the parts of a tick (world.Region.PhaseTimes).
//
// The region records its parts only while a view asks, so a region nobody watches pays one
// nil check a tick. The parts are the ones a region tick is timed in already: liquids run as
// scheduled block ticks and are counted with them.

const (
	// regionsName is the regions view's name in Views.
	regionsName = "regions"
	// regionWallHeight is how tall the border walls are, in blocks: the player's sub-chunk
	// and half of the ones above and below.
	regionWallHeight = 32
	// regionPanelOff is how far north of its chunk's middle the panel is, in blocks, so it
	// stays clear of the chunk info view's panel in the middle.
	regionPanelOff = 5
	// regionPanelAbove is how far above the player's eyes the panel's bottom line is.
	regionPanelAbove = 1
)

// Shape tags of the regions view (Key.tag).
const (
	// regionTagPanel is the panel.
	regionTagPanel uint8 = iota + 1
	// regionTagWallX and regionTagWallZ are border walls on a chunk's east and south sides.
	regionTagWallX
	regionTagWallZ
)

// regionBorderColour is the colour of the player's region's border.
var regionBorderColour = color.RGBA{R: 255, G: 170, B: 0, A: 255}

const (
	// tpsGood and tpsPoor are where a tick rate turns from green to yellow, and to red.
	tpsGood = 19.5
	tpsPoor = 15
)

// regionRow is one line of the panel's tick split: its title and the parts of a region tick
// (world.Phase constants) it adds up.
type regionRow struct {
	// title is the row's name on the panel.
	title string
	// phases are the parts counted in the row.
	phases []int
}

// regionRows are the panel's rows, in the order a tick runs them.
var regionRows = [...]regionRow{
	{"players", []int{world.PhasePlayers}},
	{"block ticks, liquids", []int{world.PhaseBlocks}},
	{"mobs, entities", []int{world.PhaseEntities}},
	{redstoneName, []int{world.PhaseCircuits}},
	{lightName, []int{world.PhaseLight}},
	{"chunk send", []int{world.PhaseViewers, world.PhaseChunks}},
	{"network send", []int{world.PhaseMovement, world.PhaseFlush}},
	{"save", []int{world.PhaseSave}},
	{"other", []int{world.PhaseDrain, world.PhaseHandOff}},
}

// regionView is the regions debug view of one player.
type regionView struct {
	ShapeSet
	// regions are the region IDs of this refresh.
	regions regionCache
	// text is reused to build the panel's text.
	text []byte
	// panelChunk is the chunk the panel was placed for, panelY its height: the player's eyes
	// when it entered that chunk or last went more than chunkFollowY away. panelSet is false
	// until it was placed.
	panelChunk [2]int32
	panelY     float32
	panelSet   bool
}

// Gather wants the border of the player's region within radius chunks and the panel.
func (v *regionView) Gather(m *Manager, r *world.Region, at mgl32.Vec3, radius float32, dst []Thing) []Thing {
	v.Reset()
	v.regions.reset(r.Dimension())
	cx, cz := m.chunk[0], m.chunk[1]
	n, own := int32(radius), r.ID()
	mid := float32(m.sub)*16 + 8
	for i := -n; i <= n; i++ {
		for j := -n; j <= n; j++ {
			x, z := cx+i, cz+j
			in := v.regions.at(x, z) == own
			if i < n && (v.regions.at(x+1, z) == own) != in {
				dst = v.Add(Key{Tag: regionTagWallX, X: x, Z: z}, Shape{Kind: protocol.PrimitiveShapeBox, At: mgl32.Vec3{float32(x+1) * 16, mid, float32(z)*16 + 8}, Size: mgl32.Vec3{0, regionWallHeight, 16}, Colour: regionBorderColour}, at, dst)
			}
			if j < n && (v.regions.at(x, z+1) == own) != in {
				dst = v.Add(Key{Tag: regionTagWallZ, X: x, Z: z}, Shape{Kind: protocol.PrimitiveShapeBox, At: mgl32.Vec3{float32(x)*16 + 8, mid, float32(z+1) * 16}, Size: mgl32.Vec3{16, regionWallHeight, 0}, Colour: regionBorderColour}, at, dst)
			}
		}
	}
	chunks, viewers, entities := r.Size()
	var lines int
	v.text, lines = appendRegionPanel(v.text[:0], own, chunks, viewers, entities, m.who.Server.MeanTPS(), r.TPS(), r.PhaseTimes(), m.who.Server.TickTimes())
	key := Key{Tag: regionTagPanel}
	text := v.ShownText(key, v.text)
	if !v.panelSet || v.panelChunk != m.chunk || chunkFollow(v.panelY, at[1]) {
		v.panelChunk, v.panelY, v.panelSet = m.chunk, at[1], true
	}
	top := v.panelY + regionPanelAbove + float32(lines)*textLineHeight*redstonePanelScale/2
	return v.Add(key, Shape{Kind: protocol.PrimitiveShapeText, At: mgl32.Vec3{float32(cx)*16 + 8, top, float32(cz)*16 + 8 - regionPanelOff}, Colour: White, Text: text, Scale: redstonePanelScale}, at, dst)
}

// appendRegionPanel appends the panel's text and reports its line count: the region's ID and
// size, the server's and the region's ticks per second, the region's last and mean tick time
// in milliseconds, one row per regionRows with the last and mean time of its parts, and the
// tick times of every region (mean and 95th percentile, world.Scheduler.TickTimes).
func appendRegionPanel(b []byte, id uint64, chunks, viewers, entities int, serverTPS, regionTPS float64, t world.PhaseTimes, all world.TickTimeStats) ([]byte, int) {
	b = append(b, "§eRegion "...)
	b = strconv.AppendUint(b, id, 10)
	b = append(b, " §f"...)
	b = strconv.AppendInt(b, int64(chunks), 10)
	b = append(b, " chunks · "...)
	b = strconv.AppendInt(b, int64(viewers), 10)
	b = append(b, " players · "...)
	b = strconv.AppendInt(b, int64(entities), 10)
	b = append(b, " entities\n§7TPS: server "...)
	b = appendTPS(b, serverTPS)
	b = append(b, " §7· region "...)
	b = appendTPS(b, regionTPS)
	b = append(b, "\n§7Tick ms: last §f"...)
	b = appendMillis(b, t.LastTotal)
	b = append(b, " §7· avg §f"...)
	b = appendMillis(b, t.MeanTotal)
	b = append(b, " §7("...)
	b = strconv.AppendInt(b, int64(t.Ticks), 10)
	b = append(b, " ticks)"...)
	lines := 3
	for i := range regionRows {
		row := &regionRows[i]
		var last, mean time.Duration
		for _, p := range row.phases {
			last, mean = last+t.Last[p], mean+t.Mean[p]
		}
		b = append(append(append(b, "\n §7"...), row.title...), " §f"...)
		b = appendMillis(b, last)
		b = append(b, " §7· §f"...)
		b = appendMillis(b, mean)
		lines++
	}
	b = append(b, "\n§7All regions ms: avg §f"...)
	b = appendMillis(b, all.Mean)
	b = append(b, " §7· p95 §f"...)
	b = appendMillis(b, all.P95)
	return b, lines + 1
}

// appendTPS appends a tick rate with one decimal, in its colour (TPSColour).
func appendTPS(b []byte, tps float64) []byte {
	return strconv.AppendFloat(append(b, TPSColour(tps)...), tps, 'f', 1, 64)
}

// TPSColour is the colour code a tick rate shows in: green from tpsGood, yellow from tpsPoor,
// red below.
func TPSColour(tps float64) string {
	switch {
	case tps >= tpsGood:
		return "§a"
	case tps >= tpsPoor:
		return "§e"
	}
	return "§c"
}

// appendMillis appends a duration in milliseconds with two decimals.
func appendMillis(b []byte, d time.Duration) []byte {
	return strconv.AppendFloat(b, float64(d)/float64(time.Millisecond), 'f', 2, 64)
}
