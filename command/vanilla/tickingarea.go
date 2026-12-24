package vanilla

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/messagekey"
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
	Name: commandname.Tickingarea, Permission: command.GameDirectors,
	Overloads: []command.Runnable{
		taAddBox{}, taAddCircle{}, taRemovePos{}, taRemoveName{}, taRemoveAll{}, taList{}, taPreloadPos{}, taPreloadName{},
	},
}

type (
	taAddKind       struct{}
	taRemoveKind    struct{}
	taRemoveAllKind struct{}
	taListKind      struct{}
	taPreloadKind   struct{}
	taCircleKind    struct{}
	taAllDimsKind   struct{}
)

func (taAddKind) enum() string       { return commandenum.TickingAreaModeAdd }
func (taRemoveKind) enum() string    { return commandenum.TickingAreaModeRemove }
func (taRemoveAllKind) enum() string { return commandenum.TickingAreaModeRemoveAll }
func (taListKind) enum() string      { return commandenum.TickingAreaModeList }
func (taPreloadKind) enum() string   { return commandenum.TickingAreaModePreload }
func (taCircleKind) enum() string    { return commandenum.AddTickingAreaType }
func (taAllDimsKind) enum() string   { return commandenum.AllDimensions }

// taAddBox is /tickingarea add <from> <to> [name] [preload].
type taAddBox struct {
	Mode    fixedWord[taAddKind]     `cmd:"mode"`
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
	Mode    fixedWord[taAddKind]     `cmd:"mode"`
	Circle  fixedWord[taCircleKind]  `cmd:"circle"`
	Center  command.BlockPosition    `cmd:"center"`
	Radius  int32                    `cmd:"radius"`
	Name    command.Optional[string] `cmd:"name"`
	Preload command.Optional[bool]   `cmd:"preload"`
}

// Run adds a circle.
func (c taAddCircle) Run(src command.Source, out *command.Output) {
	if c.Radius < 0 {
		out.Fail(command.KeyRadiusNegative)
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
		out.Fail(messagekey.CommandsTickingareaAddFailure, strconv.Itoa(tickingarea.MaxAreas))
		return
	case a.ChunkCount() > tickingarea.MaxChunks && a.Circle:
		out.Fail(messagekey.CommandsTickingareaAddRadiusfailure, strconv.Itoa(tickingarea.MaxRadius))
		return
	case a.ChunkCount() > tickingarea.MaxChunks:
		out.Fail(messagekey.CommandsTickingareaAddChunkfailure, strconv.Itoa(tickingarea.MaxChunks))
		return
	}
	a.Dimension, a.Preload = d.ID(), preload
	if a.Name = name.Value; a.Name == "" {
		a.Name = areas.FreeName(a.Dimension)
	} else if areas.Named(a.Dimension, a.Name) {
		out.Fail(messagekey.CommandsTickingareaAddConflictingname, a.Name)
		return
	}
	a = h.AddTickingArea(a)
	key, preloadKey := messagekey.CommandsTickingareaAddBoundsSuccess, messagekey.CommandsTickingareaAddBoundsPreloadSuccess
	params := []string{columnWords(a.MinX, a.MinZ), columnWords(a.MaxX+15, a.MaxZ+15)}
	if a.Circle {
		x, z, r := a.Centre()
		key, preloadKey = messagekey.CommandsTickingareaAddCircleSuccess, messagekey.CommandsTickingareaAddCirclePreloadSuccess
		params = []string{columnWords(x, z), coord(r)}
	}
	if preload {
		key = preloadKey
	}
	out.Success(key, params...)
	inUse(out, areas)
}

// dimensionNameKey is the message naming a dimension, before its number.
const dimensionNameKey = "dimension.dimensionName"

// tickingAreaHost is the host and the dimension a /tickingarea works in, or false after
// answering why there is none.
func tickingAreaHost(src command.Source, out *command.Output) (*player.Host, *world.Dimension, bool) {
	h, ok := player.SourceHost(src)
	d := player.SourceDimension(src)
	if !ok || d == nil {
		out.Fail(messagekey.CommandsGenericDimensionNotFound)
		return nil, nil, false
	}
	return h, d, true
}

// inUse is the line telling how many of the world's areas are used.
func inUse(out *command.Output, areas *tickingarea.Areas) {
	out.Also(messagekey.CommandsTickingareaInuse, strconv.Itoa(areas.Len()), strconv.Itoa(tickingarea.MaxAreas))
}

// coord is a coordinate in decimal.
func coord(v int32) string { return strconv.Itoa(int(v)) }

// blockWords is a block position as one parameter.
func blockWords(x, y, z int) string {
	return strconv.Itoa(x) + ", " + strconv.Itoa(y) + ", " + strconv.Itoa(z)
}

// columnWords is a column as blockWords tells the areas' corners and centres: at height 0.
func columnWords(x, z int32) string { return blockWords(int(x), 0, int(z)) }

// taRemovePos is /tickingarea remove <position>.
type taRemovePos struct {
	Mode     fixedWord[taRemoveKind] `cmd:"mode"`
	Position command.BlockPosition   `cmd:"position"`
}

// Run removes every area of the dimension holding the block's chunk.
func (c taRemovePos) Run(src command.Source, out *command.Output) {
	at := cube.Pos(c.Position.Resolve(src))
	removeTickingAreas(src, out, messagekey.CommandsTickingareaRemoveSuccess, func(a tickingarea.Area) bool {
		return a.Contains(int32(at[0]), int32(at[2])) //nolint:gosec // block coordinates
	}, messagekey.CommandsTickingareaRemoveFailure, blockWords(at[0], at[1], at[2]))
}

// taRemoveName is /tickingarea remove <name>.
type taRemoveName struct {
	Mode fixedWord[taRemoveKind] `cmd:"mode"`
	Name string                  `cmd:"name"`
}

// Run removes the areas of the dimension so named.
func (c taRemoveName) Run(src command.Source, out *command.Output) {
	removeTickingAreas(src, out, messagekey.CommandsTickingareaRemoveSuccess, func(a tickingarea.Area) bool {
		return strings.EqualFold(a.Name, c.Name)
	}, messagekey.CommandsTickingareaRemoveBynameFailure, c.Name)
}

// taRemoveAll is /tickingarea remove_all.
type taRemoveAll struct {
	Mode fixedWord[taRemoveAllKind] `cmd:"mode"`
}

// Run removes every area of the dimension.
func (taRemoveAll) Run(src command.Source, out *command.Output) {
	removeTickingAreas(src, out, messagekey.CommandsTickingareaRemoveAllSuccess, func(tickingarea.Area) bool { return true },
		messagekey.CommandsTickingareaNoneExistCurrentDimension)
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
	out.Success(done)
	out.Also(describeAreas(gone))
	inUse(out, h.TickingAreas())
}

// taList is /tickingarea list [all-dimensions].
type taList struct {
	Mode fixedWord[taListKind]                      `cmd:"mode"`
	All  command.Optional[fixedWord[taAllDimsKind]] `cmd:"all-dimensions"`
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
			out.Fail(messagekey.CommandsTickingareaListFailureAllDimensions)
		} else {
			// The whole world's count decides, so an area elsewhere gives an empty list.
			out.Fail(messagekey.CommandsTickingareaNoneExistCurrentDimension)
		}
		return
	}
	key, list := messagekey.CommandsTickingareaListSuccessAllDimensions, ""
	if c.All.Set {
		slices.SortStableFunc(all, func(a, b tickingarea.Area) int { return cmp.Compare(b.Dimension, a.Dimension) })
		for i, a := range all {
			if i == 0 || all[i-1].Dimension != a.Dimension {
				list += clientText + dimensionNameKey + strconv.Itoa(int(a.Dimension)) + ": \n"
			}
			list += describeArea(a) + "\n"
		}
	} else {
		key = messagekey.CommandsTickingareaListSuccessCurrentDimension
		list = describeAreas(slices.DeleteFunc(all, func(a tickingarea.Area) bool { return a.Dimension != d.ID() }))
	}
	out.Success(listColour + clientText + key)
	out.Also(strings.TrimSuffix(list, "\n"))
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
	Mode     fixedWord[taPreloadKind] `cmd:"mode"`
	Position command.BlockPosition    `cmd:"position"`
	Preload  command.Optional[bool]   `cmd:"preload"`
}

// Run tells or sets whether the areas holding the block preload.
func (c taPreloadPos) Run(src command.Source, out *command.Output) {
	at := cube.Pos(c.Position.Resolve(src))
	preloadTickingAreas(src, out, c.Preload, messagekey.CommandsTickingareaPreloadBypositionFailure, blockWords(at[0], at[1], at[2]))(func(a tickingarea.Area) bool {
		return a.Contains(int32(at[0]), int32(at[2])) //nolint:gosec // block coordinates
	})
}

// taPreloadName is /tickingarea preload <name> [preload].
type taPreloadName struct {
	Mode    fixedWord[taPreloadKind] `cmd:"mode"`
	Name    string                   `cmd:"name"`
	Preload command.Optional[bool]   `cmd:"preload"`
}

// Run tells or sets whether the area named preloads.
func (c taPreloadName) Run(src command.Source, out *command.Output) {
	preloadTickingAreas(src, out, c.Preload, messagekey.CommandsTickingareaPreloadBynameFailure, c.Name)(func(a tickingarea.Area) bool {
		return strings.EqualFold(a.Name, c.Name)
	})
}

// preloadTickingAreas sets the preload flag of the matching areas of the source's dimension
// if set, lists them and tells how many of them preload.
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
			out.Also(messagekey.CommandsTickingareaPreloadSuccess)
		}
		out.Also(describeAreas(found))
		out.Success(messagekey.CommandsTickingareaPreloadCount, strconv.Itoa(count))
	}
}
