package vanilla

import (
	"slices"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/tickingarea"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// /tickingarea as BDS 1.26.70 has it: areas of chunks kept loaded and ticked with nobody near,
// at most tickingarea.MaxAreas in a world and tickingarea.MaxChunks chunks each, saved with
// the world.

var tickingAreaSpec = command.Spec{
	Name: "tickingarea", Description: "commands.tickingarea.description", Permission: command.GameDirectors,
	Overloads: []command.Runnable{
		taAddBox{}, taAddCircle{}, taRemovePos{}, taRemoveName{}, taRemoveAll{}, taList{}, taPreloadPos{}, taPreloadName{},
	},
}

// taWord is one of /tickingarea's one-word enums: its BDS name and its word.
type taWord[T taWordKind] string

// taWordKind names a one-word enum.
type taWordKind interface{ names() (enum, word string) }

// Type is the enum's name in BDS.
func (taWord[T]) Type() string { var k T; e, _ := k.names(); return e }

// Options is the enum's one word.
func (taWord[T]) Options(command.Source) []string { var k T; _, w := k.names(); return []string{w} }

type (
	taAddKind       struct{}
	taRemoveKind    struct{}
	taRemoveAllKind struct{}
	taListKind      struct{}
	taPreloadKind   struct{}
	taCircleKind    struct{}
	taAllDimsKind   struct{}
)

func (taAddKind) names() (string, string)       { return "TickingAreaModeAdd", "add" }
func (taRemoveKind) names() (string, string)    { return "TickingAreaModeRemove", "remove" }
func (taRemoveAllKind) names() (string, string) { return "TickingAreaModeRemoveAll", "remove_all" }
func (taListKind) names() (string, string)      { return "TickingAreaModeList", "list" }
func (taPreloadKind) names() (string, string)   { return "TickingAreaModePreload", "preload" }
func (taCircleKind) names() (string, string)    { return "AddTickingAreaType", "circle" }
func (taAllDimsKind) names() (string, string)   { return "AllDimensions", "all-dimensions" }

// taAddBox is /tickingarea add <from> <to> [name] [preload].
type taAddBox struct {
	Mode    taWord[taAddKind]        `cmd:"mode"`
	From    command.BlockPosition    `cmd:"from"`
	To      command.BlockPosition    `cmd:"to"`
	Name    command.Optional[string] `cmd:"name"`
	Preload command.Optional[bool]   `cmd:"preload"`
}

// Run adds a box.
func (c taAddBox) Run(src command.Source, out *command.Output) {
	from, to := c.From.Resolve(src), c.To.Resolve(src)
	a := tickingarea.Box(int32(from[0]), int32(from[2]), int32(to[0]), int32(to[2])) //nolint:gosec // block coordinates
	addTickingArea(src, out, a, c.Name, c.Preload.Value)
}

// taAddCircle is /tickingarea add circle <center> <radius> [name] [preload].
type taAddCircle struct {
	Mode    taWord[taAddKind]        `cmd:"mode"`
	Circle  taWord[taCircleKind]     `cmd:"circle"`
	Center  command.BlockPosition    `cmd:"center"`
	Radius  int32                    `cmd:"radius"`
	Name    command.Optional[string] `cmd:"name"`
	Preload command.Optional[bool]   `cmd:"preload"`
}

// Run adds a circle.
func (c taAddCircle) Run(src command.Source, out *command.Output) {
	if c.Radius < 0 {
		out.Fail("commands.generic.radiusNegative")
		return
	}
	at := c.Center.Resolve(src)
	// A radius past the limit cannot be squared into an int32 box safely: hold it there, it fails
	// the chunk count all the same.
	a := tickingarea.Circle(int32(at[0]), int32(at[2]), min(c.Radius, tickingarea.MaxRadius+1)) //nolint:gosec // block coordinates
	addTickingArea(src, out, a, c.Name, c.Preload.Value)
}

// addTickingArea checks and adds a in the source's dimension, in BDS's order: the area count,
// the chunk count, then the name.
func addTickingArea(src command.Source, out *command.Output, a tickingarea.Area, name command.Optional[string], preload bool) {
	h, d, ok := tickingAreaHost(src, out)
	if !ok {
		return
	}
	areas := h.TickingAreas()
	switch {
	case areas.Len() >= tickingarea.MaxAreas:
		out.Fail("commands.tickingarea-add.failure", strconv.Itoa(tickingarea.MaxAreas))
		return
	case a.ChunkCount() > tickingarea.MaxChunks && a.Circle:
		out.Fail("commands.tickingarea-add.radiusfailure", strconv.Itoa(tickingarea.MaxRadius))
		return
	case a.ChunkCount() > tickingarea.MaxChunks:
		out.Fail("commands.tickingarea-add.chunkfailure", strconv.Itoa(tickingarea.MaxChunks))
		return
	}
	a.Dimension, a.Preload = d.ID(), preload
	if a.Name = name.Value; a.Name == "" {
		a.Name = areas.FreeName(a.Dimension)
	} else if areas.Named(a.Dimension, a.Name) {
		out.Fail("commands.tickingarea-add.conflictingname", a.Name)
		return
	}
	a = h.AddTickingArea(a)
	key := "commands.tickingarea-add-bounds"
	params := []string{coord(a.MinX), "0", coord(a.MinZ), coord(a.MaxX + 15), "0", coord(a.MaxZ + 15)}
	if a.Circle {
		x, z, r := a.Centre()
		key = "commands.tickingarea-add-circle"
		params = []string{coord(x), "0", coord(z), coord(r)}
	}
	if preload {
		key += ".preload"
	}
	out.Success(key+".success", params...)
	inUse(out, areas)
}

// tickingAreaHost is the host and the dimension a /tickingarea works in, or false after
// answering why there is none.
func tickingAreaHost(src command.Source, out *command.Output) (*player.Host, *world.Dimension, bool) {
	h, ok := player.SourceHost(src)
	d := player.SourceDimension(src)
	if !ok || d == nil {
		out.Fail("commands.generic.dimension.notFound")
		return nil, nil, false
	}
	return h, d, true
}

// inUse is the line telling how many of the world's areas are used.
func inUse(out *command.Output, areas *tickingarea.Areas) {
	out.Success("commands.tickingarea.inuse", strconv.Itoa(areas.Len()), strconv.Itoa(tickingarea.MaxAreas))
}

// coord is a coordinate in decimal.
func coord(v int32) string { return strconv.Itoa(int(v)) }

// blockWords is a block position as three parameters.
func blockWords(p cube.Pos) []string {
	return []string{strconv.Itoa(p[0]), strconv.Itoa(p[1]), strconv.Itoa(p[2])}
}

// taRemovePos is /tickingarea remove <position>.
type taRemovePos struct {
	Mode     taWord[taRemoveKind]  `cmd:"mode"`
	Position command.BlockPosition `cmd:"position"`
}

// Run removes every area of the dimension holding the block's chunk.
func (c taRemovePos) Run(src command.Source, out *command.Output) {
	at := cube.Pos(c.Position.Resolve(src))
	removeTickingAreas(src, out, "commands.tickingarea-remove", func(a tickingarea.Area) bool {
		return a.Contains(int32(at[0]), int32(at[2])) //nolint:gosec // block coordinates
	}, "commands.tickingarea-remove.failure", blockWords(at)...)
}

// taRemoveName is /tickingarea remove <name>.
type taRemoveName struct {
	Mode taWord[taRemoveKind] `cmd:"mode"`
	Name string               `cmd:"name"`
}

// Run removes the areas of the dimension so named.
func (c taRemoveName) Run(src command.Source, out *command.Output) {
	removeTickingAreas(src, out, "commands.tickingarea-remove", func(a tickingarea.Area) bool {
		return strings.EqualFold(a.Name, c.Name)
	}, "commands.tickingarea-remove.byname.failure", c.Name)
}

// taRemoveAll is /tickingarea remove_all.
type taRemoveAll struct {
	Mode taWord[taRemoveAllKind] `cmd:"mode"`
}

// Run removes every area of the dimension.
func (taRemoveAll) Run(src command.Source, out *command.Output) {
	removeTickingAreas(src, out, "commands.tickingarea-remove_all", func(tickingarea.Area) bool { return true },
		"commands.tickingarea.noneExist.currentDimension")
}

// removeTickingAreas removes the areas of the source's dimension that match and lists them,
// or fails with none and its parameters.
func removeTickingAreas(src command.Source, out *command.Output, done string, match func(tickingarea.Area) bool, none string, params ...string) {
	h, d, ok := tickingAreaHost(src, out)
	if !ok {
		return
	}
	gone := h.RemoveTickingAreas(func(a tickingarea.Area) bool { return a.Dimension == d.ID() && match(a) })
	if len(gone) == 0 {
		out.Fail(none, params...)
		return
	}
	out.Success(done+".success", "")
	out.Print(describeAreas(gone))
	inUse(out, h.TickingAreas())
}

// taList is /tickingarea list [all-dimensions].
type taList struct {
	Mode taWord[taListKind]                      `cmd:"mode"`
	All  command.Optional[taWord[taAllDimsKind]] `cmd:"all-dimensions"`
}

// Run lists the areas of the dimension, or of all of them.
func (c taList) Run(src command.Source, out *command.Output) {
	h, d, ok := tickingAreaHost(src, out)
	if !ok {
		return
	}
	areas := h.TickingAreas()
	all := areas.All()
	if len(all) == 0 {
		if c.All.Set {
			out.Fail("commands.tickingarea-list.failure.allDimensions")
		} else {
			// The whole world's count decides, so an area elsewhere gives an empty list.
			out.Fail("commands.tickingarea.noneExist.currentDimension")
		}
		return
	}
	key := "commands.tickingarea-list.success.allDimensions"
	if !c.All.Set {
		key = "commands.tickingarea-list.success.currentDimension"
		all = slices.DeleteFunc(all, func(a tickingarea.Area) bool { return a.Dimension != d.ID() })
	}
	out.Success(key, "")
	out.Print(strings.TrimSuffix(describeAreas(all), "\n"))
	inUse(out, areas)
}

// describeAreas is the list of areas BDS prints, one line each, each ending in a newline.
func describeAreas(list []tickingarea.Area) string {
	var b strings.Builder
	for _, a := range list {
		b.WriteString(describeArea(a))
		b.WriteByte('\n')
	}
	return b.String()
}

// describeArea is an area's line, its words in the client's language.
func describeArea(a tickingarea.Area) string {
	var b strings.Builder
	b.WriteString("- ")
	if a.Name != "" {
		b.WriteString(a.Name)
		if a.Circle {
			b.WriteString(" (%commands.tickingarea-list.type.circle)")
		}
		b.WriteString(": ")
	}
	if a.Circle {
		x, z, r := a.Centre()
		b.WriteString(coord(x) + " 0 " + coord(z) + " %commands.tickingarea-list.circle.radius: " + coord(r) + " %commands.tickingarea-list.chunks")
	} else {
		b.WriteString(coord(a.MinX) + " 0 " + coord(a.MinZ) + " %commands.tickingarea-list.to " + coord(a.MaxX+15) + " 0 " + coord(a.MaxZ+15))
	}
	if a.Preload {
		b.WriteString(" %commands.tickingarea-list.preload")
	}
	return b.String()
}

// taPreloadPos is /tickingarea preload <position> [preload].
type taPreloadPos struct {
	Mode     taWord[taPreloadKind]  `cmd:"mode"`
	Position command.BlockPosition  `cmd:"position"`
	Preload  command.Optional[bool] `cmd:"preload"`
}

// Run tells or sets whether the areas holding the block preload.
func (c taPreloadPos) Run(src command.Source, out *command.Output) {
	at := cube.Pos(c.Position.Resolve(src))
	preloadTickingAreas(src, out, c.Preload, "commands.tickingarea-preload.byposition.failure", blockWords(at)...)(func(a tickingarea.Area) bool {
		return a.Contains(int32(at[0]), int32(at[2])) //nolint:gosec // block coordinates
	})
}

// taPreloadName is /tickingarea preload <name> [preload].
type taPreloadName struct {
	Mode    taWord[taPreloadKind]  `cmd:"mode"`
	Name    string                 `cmd:"name"`
	Preload command.Optional[bool] `cmd:"preload"`
}

// Run tells or sets whether the area named preloads.
func (c taPreloadName) Run(src command.Source, out *command.Output) {
	preloadTickingAreas(src, out, c.Preload, "commands.tickingarea-preload.byname.failure", c.Name)(func(a tickingarea.Area) bool {
		return strings.EqualFold(a.Name, c.Name)
	})
}

// preloadTickingAreas sets the preload flag of the matching areas of the source's dimension
// and lists them, or tells how many of them preload.
func preloadTickingAreas(src command.Source, out *command.Output, set command.Optional[bool], none string, params ...string) func(match func(tickingarea.Area) bool) {
	return func(match func(tickingarea.Area) bool) {
		h, d, ok := tickingAreaHost(src, out)
		if !ok {
			return
		}
		found := h.TickingAreas().SetPreload(func(a tickingarea.Area) bool { return a.Dimension == d.ID() && match(a) }, set.Set, set.Value)
		if len(found) == 0 {
			out.Fail(none, params...)
			return
		}
		count := 0
		for _, a := range found {
			if a.Preload {
				count++
			}
		}
		if set.Set {
			out.Success("commands.tickingarea-preload.success", "")
			out.Print(describeAreas(found))
		}
		out.Success("commands.tickingarea-preload.count", strconv.Itoa(count))
	}
}
