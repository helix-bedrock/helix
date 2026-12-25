package vanilla

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/protocol"
)

// cameraSpec is /camera as BDS 1.26.70 has it, its forms in the order BDS lists them. The forms of
// "set" are runs of the same parts, so they share one type, cameraSet; the others are in cameraeffect.go.
var cameraSpec = command.Spec{
	Name: commandname.Camera, Permission: command.GameDirectors,
	Overloads: []command.Runnable{
		cameraSet[cameraEase, cameraPos, cameraRot, noPart]{},
		cameraSet[cameraEase, cameraPos, cameraFacingEntity, noPart]{},
		cameraSet[cameraEase, cameraPos, cameraFacingPosition, noPart]{},
		cameraSet[cameraEase, cameraPos, noPart, noPart]{},
		cameraSet[cameraEase, cameraRot, noPart, noPart]{},
		cameraSet[cameraEase, cameraFacingEntity, noPart, noPart]{},
		cameraSet[cameraEase, cameraFacingPosition, noPart, noPart]{},
		cameraSet[cameraEase, cameraDefault, noPart, noPart]{},
		cameraSet[cameraPos, cameraRot, noPart, noPart]{},
		cameraSet[cameraPos, cameraFacingEntity, noPart, noPart]{},
		cameraSet[cameraPos, cameraFacingPosition, noPart, noPart]{},
		cameraAttach{}, cameraDetach{}, cameraPlaySpline{},
		cameraTarget[noOffset]{}, cameraTarget[cameraTargetOffset]{}, cameraRemoveTarget{},
		cameraSet[cameraViewOffset, noPart, noPart, noPart]{},
		cameraSet[cameraEntityOffset, noPart, noPart, noPart]{},
		cameraSet[cameraRot, cameraViewOffset, noPart, noPart]{},
		cameraSet[cameraRot, cameraEntityOffset, noPart, noPart]{},
		cameraSet[cameraViewOffset, cameraEntityOffset, noPart, noPart]{},
		cameraSet[cameraRot, cameraViewOffset, cameraEntityOffset, noPart]{},
		cameraSet[cameraEase, cameraViewOffset, noPart, noPart]{},
		cameraSet[cameraEase, cameraEntityOffset, noPart, noPart]{},
		cameraSet[cameraEase, cameraRot, cameraViewOffset, noPart]{},
		cameraSet[cameraEase, cameraRot, cameraEntityOffset, noPart]{},
		cameraSet[cameraEase, cameraViewOffset, cameraEntityOffset, noPart]{},
		cameraSet[cameraEase, cameraRot, cameraViewOffset, cameraEntityOffset]{},
		cameraSet[cameraPos, noPart, noPart, noPart]{},
		cameraSet[cameraRot, noPart, noPart, noPart]{},
		cameraSet[cameraFacingEntity, noPart, noPart, noPart]{},
		cameraSet[cameraFacingPosition, noPart, noPart, noPart]{},
		cameraSet[cameraDefault, noPart, noPart, noPart]{},
		cameraClear{},
		cameraFade[cameraFadeTime, cameraFadeColour]{}, cameraFade[cameraFadeTime, noFade]{},
		cameraFade[cameraFadeColour, noFade]{}, cameraFade[noFade, noFade]{},
		cameraFovSet{}, cameraFovClear{},
	},
}

// The limits of what /camera set takes.
const (
	// cameraPitchMax is the furthest up or down a camera looks, in degrees.
	cameraPitchMax = 90
	// cameraOffsetMax is the furthest an offset moves the view or the entity in it.
	cameraOffsetMax = 64
)

// cameraPreset is the name of a camera, with its namespace.
type cameraPreset string

// Type is the list's name in BDS.
func (cameraPreset) Type() string { return commandenum.CameraPresets }

// Dynamic has the list sent as one that may change, as BDS sends it.
func (cameraPreset) Dynamic() {}

// Options are the names of the cameras there are.
func (cameraPreset) Options(src command.Source) []string {
	h, ok := player.SourceHost(src)
	if !ok {
		return nil
	}
	return h.CameraPresets()
}

// cameraPart is a run of arguments of /camera set, which says one thing of the camera.
type cameraPart interface {
	// instruct adds what the arguments say to the step, or returns false after answering what is
	// wrong with them.
	instruct(src command.Source, set *protocol.CameraInstructionSet, out *command.Output) bool
}

// cameraSet is /camera <players> set <preset> and up to four parts.
type cameraSet[A, B, C, D cameraPart] struct {
	Players command.Targets
	Set     command.Literal `cmd:"set"`
	Preset  cameraPreset
	First   A `cmd:",inline"`
	Second  B `cmd:",inline"`
	Third   C `cmd:",inline"`
	Fourth  D `cmd:",inline"`
}

// Run gives the players the camera.
func (c cameraSet[A, B, C, D]) Run(src command.Source, out *command.Output) {
	list, ok := onlyPlayers(out, c.Players.List)
	if !ok {
		return
	}
	if !slices.Contains(c.Preset.Options(src), string(c.Preset)) {
		out.Fail(messagekey.CommandsCameraUnknownPreset)
		return
	}
	var set protocol.CameraInstructionSet
	for _, part := range []cameraPart{c.First, c.Second, c.Third, c.Fourth} {
		if !part.instruct(src, &set, out) {
			return
		}
	}
	for _, p := range list {
		p.SetCamera(string(c.Preset), set)
	}
	out.Success(messagekey.CommandsCameraSuccess, targetNames(c.Players.List))
}

// noPart is no arguments, for the forms with fewer parts.
type noPart struct{}

// instruct says nothing of the camera.
func (noPart) instruct(command.Source, *protocol.CameraInstructionSet, *command.Output) bool {
	return true
}

// cameraEase is "ease <easeTime> <easeType>": how the camera moves to where it is set.
type cameraEase struct {
	Ease     command.Literal `cmd:"ease"`
	EaseTime float32
	EaseType command.Easing
}

// easingIndex is the number clients know an easing by: its place in the list of them.
func easingIndex(src command.Source, e command.Easing) int {
	h, ok := player.SourceHost(src)
	if !ok {
		return 0
	}
	return max(slices.Index(h.Commands().EnumOptions(e.Type(), src), string(e)), 0)
}

// instruct has the camera move in the time given. A time below 0 has it jump.
func (c cameraEase) instruct(src command.Source, set *protocol.CameraInstructionSet, _ *command.Output) bool {
	if c.EaseTime >= 0 {
		set.Ease = protocol.Option(protocol.CameraEase{Type: uint8(easingIndex(src, c.EaseType)), Duration: c.EaseTime}) //nolint:gosec // a short list
	}
	return true
}

// cameraPos is "pos <position>": where the camera is.
type cameraPos struct {
	Pos      command.Literal `cmd:"pos"`
	Position command.Position
}

// instruct puts the camera at the position.
func (c cameraPos) instruct(src command.Source, set *protocol.CameraInstructionSet, _ *command.Output) bool {
	set.Position = protocol.Option(c.Position.Resolve(src))
	return true
}

// cameraRot is "rot <xRot> <yRot>": the camera's pitch and yaw.
type cameraRot struct {
	Rot  command.Literal `cmd:"rot"`
	XRot command.RelativeFloat
	YRot command.RelativeFloat
}

// instruct turns the camera.
func (c cameraRot) instruct(src command.Source, set *protocol.CameraInstructionSet, out *command.Output) bool {
	yaw, pitch := src.Rotation()
	rot := mgl32.Vec2{c.XRot.Resolve(pitch), c.YRot.Resolve(yaw)}
	if mgl32.Abs(rot[0]) > cameraPitchMax {
		out.Fail(messagekey.CommandsCameraInvalidPitch)
		return false
	}
	set.Rotation = protocol.Option(rot)
	return true
}

// cameraFacingEntity is "facing <lookAtEntity>".
type cameraFacingEntity struct {
	Facing       command.Literal `cmd:"facing"`
	LookAtEntity command.Targets
}

// instruct turns the camera to where the middle of the entity's box is now.
func (c cameraFacingEntity) instruct(src command.Source, set *protocol.CameraInstructionSet, out *command.Output) bool {
	h, ok := player.SourceHost(src)
	if !ok {
		return false
	}
	target, ok := oneTarget(out, c.LookAtEntity.List)
	if !ok {
		return false
	}
	at, ok := h.TargetMiddle(target)
	if ok {
		set.Facing = protocol.Option(at)
	}
	return ok
}

// cameraFacingPosition is "facing <lookAtPosition>".
type cameraFacingPosition struct {
	Facing         command.Literal `cmd:"facing"`
	LookAtPosition command.Position
}

// instruct turns the camera to the position.
func (c cameraFacingPosition) instruct(src command.Source, set *protocol.CameraInstructionSet, _ *command.Output) bool {
	set.Facing = protocol.Option(c.LookAtPosition.Resolve(src))
	return true
}

// cameraViewOffset is "view_offset <xViewOffset> <yViewOffset>".
type cameraViewOffset struct {
	ViewOffset  command.Literal `cmd:"view_offset"`
	XViewOffset float32
	YViewOffset float32
}

// instruct moves what the camera looks at off the middle of the screen.
func (c cameraViewOffset) instruct(_ command.Source, set *protocol.CameraInstructionSet, out *command.Output) bool {
	if !offsetsFit(c.XViewOffset, c.YViewOffset) {
		out.Fail(messagekey.CommandsCameraInvalidViewOffset)
		return false
	}
	set.ViewOffset = protocol.Option(mgl32.Vec2{c.XViewOffset, c.YViewOffset})
	return true
}

// cameraEntityOffset is "entity_offset <xEntityOffset> <yEntityOffset> <zEntityOffset>".
type cameraEntityOffset struct {
	EntityOffset  command.Literal `cmd:"entity_offset"`
	XEntityOffset float32
	YEntityOffset float32
	ZEntityOffset float32
}

// instruct moves the point the camera goes around away from the player.
func (c cameraEntityOffset) instruct(_ command.Source, set *protocol.CameraInstructionSet, out *command.Output) bool {
	if !offsetsFit(c.XEntityOffset, c.YEntityOffset, c.ZEntityOffset) {
		out.Fail(messagekey.CommandsCameraInvalidEntityOffset)
		return false
	}
	set.EntityOffset = protocol.Option(mgl32.Vec3{c.XEntityOffset, c.YEntityOffset, c.ZEntityOffset})
	return true
}

// offsetsFit reports whether no part of an offset is over the limit.
func offsetsFit(parts ...float32) bool {
	return !slices.ContainsFunc(parts, func(v float32) bool { return mgl32.Abs(v) > cameraOffsetMax })
}

// cameraDefault is "[default]": the camera as its preset has it.
type cameraDefault struct {
	Default command.Optional[fixedWord[cameraDefaultKind]]
}

// cameraDefaultKind is the list of the word default.
type cameraDefaultKind struct{}

// enum is the list's name in BDS.
func (cameraDefaultKind) enum() string { return commandword.Default }

// instruct puts the camera back to its preset if the word is there.
func (c cameraDefault) instruct(_ command.Source, set *protocol.CameraInstructionSet, _ *command.Output) bool {
	if c.Default.Set {
		set.Default, set.IgnoreStartingValuesComponent = protocol.Option(true), true
	}
	return true
}
