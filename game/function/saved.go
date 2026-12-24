package function

import (
	"errors"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/google/uuid"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/world/mcdb"
)

// Origin is who asked for a function that waits for an area: it runs as them once the area is there.
type Origin struct {
	// Executor is the unique ID of the player or entity the function runs as, 0 for the server.
	Executor int64
	// Placed is set when /execute gave the function a place of its own; otherwise it runs where the
	// executor is then.
	Placed bool
	// Dimension, Position, Yaw and Pitch are that place.
	Dimension mcdb.Dimension
	// Position is the place's position.
	Position mgl32.Vec3
	// Yaw and Pitch are the way it faces, in degrees.
	Yaw, Pitch float32
	// Asker is the unique ID of the player who typed the command, 0 for none.
	Asker int64
}

// keyNumber is how the number at the end of a level key is written.
const keyNumber = "%010d"

// The tags of a saved request, as BDS spells them.
const (
	tagAction          = "ActionType"
	tagAllowNonTicking = "AllowNonTickingChunks"
	tagAnchor          = "Anchor"
	tagArea            = "AreaType"
	tagCommandPosition = "CommandPosition"
	tagDimension       = "DimensionId"
	tagExecutor        = "ExecutionEntityActorId"
	tagFunction        = "FilePath"
	tagList            = "ChunkRequestListType"
	tagLocal           = "Local"
	tagMaxX            = "MaxX"
	tagMaxZ            = "MaxZ"
	tagMinX            = "MinX"
	tagMinZ            = "MinZ"
	tagOrigin          = "Origin"
	tagOriginType      = "OriginType"
	tagOutput          = "OutputReceiver"
	tagPermission      = "CommandPermissionLevel"
	tagPlayer          = "PlayerId"
	tagPositionOf      = "PositionActorId"
	tagRequest         = "RequestId"
	tagRotationOf      = "RotationActorId"
	tagRotationX       = "RotationX"
	tagRotationY       = "RotationY"
	tagTick            = "TickToExecuteOn"
	tagTickingArea     = "TickingArea"
	tagVersion         = "Version"
)

// Tags of three numbers each: these, then the axis.
const (
	tagOffset   = "Offset"
	tagPosition = "Position"
	tagRelative = "Relative"
)

// axes end the tags of three numbers.
var axes = [3]string{"X", "Y", "Z"}

// actionFunction is the action of a request that runs a function.
const actionFunction uint8 = 0

// BDS's numbers of the kinds of command origin that are saved.
const (
	// originPlayer is a player.
	originPlayer uint8 = 0
	// originServer is the server's console.
	originServer uint8 = 7
	// originMoved is another origin at a place of its own.
	originMoved uint8 = 9
	// originExecute is what /execute made.
	originExecute uint8 = 15
)

const (
	// noEntity is the unique ID saved for no entity.
	noEntity int64 = -1
	// commandVersion is the version of the commands BDS 1.26.70 saves.
	commandVersion int32 = 57
	// serverPermission is the level the server's console has, as BDS saves it.
	serverPermission uint8 = 4
)

// serverDimension is the name BDS saves for the dimension of the server's console.
const serverDimension = "Overworld"

// dimensionWords are the names of the dimensions in a saved place.
var dimensionWords = map[mcdb.Dimension]string{
	mcdb.Overworld: commandword.Overworld, mcdb.Nether: commandword.Nether, mcdb.End: commandword.TheEnd,
}

// errIncomplete is a record without a function's name or time.
var errIncomplete = errors.New("incomplete")

// encode is the value t is saved as.
func (t Timed) encode() ([]byte, error) {
	return nbt.MarshalEncoding(map[string]any{tagAction: actionFunction, tagFunction: t.Function, tagTick: t.At}, nbt.LittleEndian)
}

// decodeAction reads a saved request, false for one that runs no function.
func decodeAction(value []byte) (m map[string]any, ok bool, err error) {
	if err := nbt.UnmarshalEncoding(value, &m, nbt.LittleEndian); err != nil {
		return nil, false, err
	}
	action, _ := m[tagAction].(uint8)
	if action != actionFunction {
		return nil, false, nil
	}
	if name, _ := m[tagFunction].(string); name == "" {
		return nil, false, errIncomplete
	}
	return m, true, nil
}

// decodeTimed reads a saved Timed, false for a record of another action.
func decodeTimed(value []byte) (t Timed, ok bool, err error) {
	m, ok, err := decodeAction(value)
	if !ok {
		return t, false, err
	}
	t.Function, _ = m[tagFunction].(string)
	if t.At, ok = m[tagTick].(int64); !ok {
		return t, false, errIncomplete
	}
	return t, true, nil
}

// encode is the value w is saved as.
func (w Waiting) encode() ([]byte, error) {
	m := map[string]any{
		tagAction: actionFunction, tagFunction: w.Function, tagArea: uint8(w.Area.Kind),
		tagAllowNonTicking: false, tagList: uint8(0), tagOrigin: w.Origin.encode(),
	}
	if w.Area.Kind == TickingArea {
		m[tagTickingArea] = w.Area.Name
	} else {
		m[tagMinX], m[tagMinZ], m[tagMaxX], m[tagMaxZ] = w.Area.Lo[0], w.Area.Lo[1], w.Area.Hi[0], w.Area.Hi[1]
	}
	return nbt.MarshalEncoding(m, nbt.LittleEndian)
}

// decodeWaiting reads a saved Waiting, false for a record of another action.
func decodeWaiting(value []byte) (w Waiting, ok bool, err error) {
	m, ok, err := decodeAction(value)
	if !ok {
		return w, false, err
	}
	w.Function, _ = m[tagFunction].(string)
	kind, _ := m[tagArea].(uint8)
	w.Area.Kind = AreaKind(kind)
	origin, _ := m[tagOrigin].(map[string]any)
	w.Origin = decodeOrigin(origin)
	if w.Area.Kind == TickingArea {
		w.Area.Name, ok = m[tagTickingArea].(string)
	} else {
		var known [4]bool
		w.Area.Lo[0], known[0] = m[tagMinX].(int32)
		w.Area.Lo[1], known[1] = m[tagMinZ].(int32)
		w.Area.Hi[0], known[2] = m[tagMaxX].(int32)
		w.Area.Hi[1], known[3] = m[tagMaxZ].(int32)
		ok = known == [4]bool{true, true, true, true}
	}
	if !ok {
		return w, false, errIncomplete
	}
	return w, true, nil
}

// encodeSource is the saved form of a player, or of the server for ID 0.
func encodeSource(id int64) map[string]any {
	if id != 0 {
		return map[string]any{tagOriginType: originPlayer, tagPlayer: id}
	}
	return map[string]any{
		tagOriginType: originServer, tagPermission: serverPermission, tagDimension: serverDimension,
		tagRequest: uuid.Nil.String(),
	}
}

// encode is the saved form of the origin.
func (o Origin) encode() map[string]any {
	if !o.Placed {
		return encodeSource(o.Executor)
	}
	executor := o.Executor
	if executor == 0 {
		executor = noEntity
	}
	place := map[string]any{
		tagOriginType: originExecute, tagVersion: commandVersion, tagAnchor: int32(0), tagExecutor: executor,
		tagPositionOf: noEntity, tagRotationOf: noEntity, tagDimension: dimensionWords[o.Dimension],
		tagRotationX: o.Pitch, tagRotationY: o.Yaw,
	}
	// The position of the outer origin is the inner one's, with nothing added.
	at := map[string]any{tagLocal: false}
	for i := range 3 {
		place[tagPosition+axes[i]] = o.Position[i]
		at[tagOffset+axes[i]], at[tagRelative+axes[i]] = float32(0), true
	}
	return map[string]any{
		tagOriginType: originMoved, tagVersion: commandVersion, tagCommandPosition: at,
		tagOrigin: place, tagOutput: encodeSource(o.Asker),
	}
}

// decodeOrigin reads a saved origin; one of a kind Helix does not know is the server.
func decodeOrigin(m map[string]any) (o Origin) {
	id := func(m map[string]any, tag string) int64 {
		v, _ := m[tag].(int64)
		if v == noEntity {
			return 0
		}
		return v
	}
	kind, _ := m[tagOriginType].(uint8)
	switch kind {
	case originPlayer:
		o.Executor = id(m, tagPlayer)
		o.Asker = o.Executor
	case originMoved:
		place, _ := m[tagOrigin].(map[string]any)
		output, _ := m[tagOutput].(map[string]any)
		o.Placed, o.Executor, o.Asker = true, id(place, tagExecutor), id(output, tagPlayer)
		word, _ := place[tagDimension].(string)
		for dim, name := range dimensionWords {
			if name == word {
				o.Dimension = dim
			}
		}
		for i := range 3 {
			o.Position[i], _ = place[tagPosition+axes[i]].(float32)
		}
		o.Pitch, _ = place[tagRotationX].(float32)
		o.Yaw, _ = place[tagRotationY].(float32)
	}
	return o
}
