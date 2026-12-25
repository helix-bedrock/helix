package vanilla

import (
	"image/color"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// The forms of /camera other than set: what the camera follows, fades and the field of view.

// cameraFadeMax is the longest part of a fade, in seconds.
const cameraFadeMax = 10

// eachCamera runs fn on every player among the targets and answers that it did.
func eachCamera(out *command.Output, players command.Targets, fn func(p *player.Player)) {
	list, ok := onlyPlayers(out, players.List)
	if !ok {
		return
	}
	for _, p := range list {
		fn(p)
	}
	out.Success(messagekey.CommandsCameraSuccess, targetNames(players.List))
}

// freeCameras reports whether all the players among the targets have the free camera, or answers
// that they need it.
func freeCameras(out *command.Output, players command.Targets) bool {
	list, ok := onlyPlayers(out, players.List)
	if !ok {
		return false
	}
	for _, p := range list {
		if p.Camera() != player.FreeCamera {
			out.Fail(messagekey.CommandsGenericWrongTargetCamera)
			return false
		}
	}
	return true
}

// cameraAttach is /camera <players> attach_to_entity <entity>.
type cameraAttach struct {
	Players command.Targets
	Attach  command.Literal `cmd:"attach_to_entity"`
	Entity  command.Targets
}

// Run has the cameras go along with the entity.
func (c cameraAttach) Run(_ command.Source, out *command.Output) {
	if id, ok := oneUniqueID(out, c.Entity.List); ok {
		eachCamera(out, c.Players, func(p *player.Player) { p.AttachCamera(id) })
	}
}

// oneUniqueID is the unique ID of the only target of a list, or false after answering why there is none.
func oneUniqueID(out *command.Output, list []command.Target) (int64, bool) {
	t, ok := oneTarget(out, list)
	if !ok {
		return 0, false
	}
	id, ok := player.TargetUniqueID(t)
	if !ok {
		out.Fail(command.KeyNoTarget)
	}
	return id, ok
}

// cameraDetach is /camera <players> detach_from_entity.
type cameraDetach struct {
	Players command.Targets
	Detach  command.Literal `cmd:"detach_from_entity"`
}

// Run has the cameras stay behind.
func (c cameraDetach) Run(_ command.Source, out *command.Output) {
	eachCamera(out, c.Players, (*player.Player).DetachCamera)
}

// cameraPlaySpline is /camera <players> play_spline <name>.
type cameraPlaySpline struct {
	Players command.Targets
	Play    command.Literal `cmd:"play_spline"`
	Name    string
}

// Run moves the cameras along a spline.
func (c cameraPlaySpline) Run(src command.Source, out *command.Output) {
	if !freeCameras(out, c.Players) {
		return
	}
	if h, ok := player.SourceHost(src); !ok || !h.HasCameraSpline(c.Name) {
		out.Fail(messagekey.CommandsCameraInvalid)
		return
	}
	eachCamera(out, c.Players, func(p *player.Player) { p.PlayCameraSpline(c.Name) })
}

type (
	// cameraTargetKind, cameraOffsetKind and cameraUntargetKind are the lists of the one word each
	// that BDS gives an argument of another name.
	cameraTargetKind   struct{}
	cameraOffsetKind   struct{}
	cameraUntargetKind struct{}
)

func (cameraTargetKind) enum() string   { return commandword.TargetEntity }
func (cameraOffsetKind) enum() string   { return commandword.TargetCenterOffset }
func (cameraUntargetKind) enum() string { return commandword.RemoveTarget }

// cameraTargeting is what may follow the entity of /camera target_entity.
type cameraTargeting interface {
	// aim adds what the arguments say to the target.
	aim(target *protocol.CameraInstructionTarget)
}

// noOffset is no arguments: the camera looks at the entity's middle.
type noOffset struct{}

// aim leaves the target as it is.
func (noOffset) aim(*protocol.CameraInstructionTarget) {}

// cameraTargetOffset is "target_center_offset <x> <y> <z>".
type cameraTargetOffset struct {
	TargetCenterOffset  fixedWord[cameraOffsetKind]
	XTargetCenterOffset float32
	YTargetCenterOffset float32
	ZTargetCenterOffset float32
}

// aim has the camera look beside the entity's middle.
func (o cameraTargetOffset) aim(target *protocol.CameraInstructionTarget) {
	target.CenterOffset = protocol.Option(mgl32.Vec3{o.XTargetCenterOffset, o.YTargetCenterOffset, o.ZTargetCenterOffset})
}

// cameraTarget is /camera <players> target_entity <entity> and an offset. Which camera the players
// have is looked at before there being such an entity.
type cameraTarget[O cameraTargeting] struct {
	Players      command.Targets
	TargetEntity fixedWord[cameraTargetKind]
	Entity       command.TargetsOrNone
	Offset       O `cmd:",inline"`
}

// Run keeps the free cameras turned to the entity.
func (c cameraTarget[O]) Run(_ command.Source, out *command.Output) {
	if !freeCameras(out, c.Players) {
		return
	}
	id, ok := oneUniqueID(out, c.Entity.List)
	if !ok {
		return
	}
	target := protocol.CameraInstructionTarget{EntityUniqueID: id}
	c.Offset.aim(&target)
	eachCamera(out, c.Players, func(p *player.Player) { p.TargetCamera(target) })
}

// cameraRemoveTarget is /camera <players> remove_target.
type cameraRemoveTarget struct {
	Players      command.Targets
	RemoveTarget fixedWord[cameraUntargetKind]
}

// Run has the cameras look at nothing in particular again.
func (c cameraRemoveTarget) Run(_ command.Source, out *command.Output) {
	eachCamera(out, c.Players, (*player.Player).UntargetCamera)
}

// cameraClear is /camera <players> clear.
type cameraClear struct {
	Players command.Targets
	Clear   command.Literal `cmd:"clear"`
}

// Run gives the players their own view back.
func (c cameraClear) Run(_ command.Source, out *command.Output) {
	eachCamera(out, c.Players, (*player.Player).ClearCamera)
}

// fadePart is a run of arguments of /camera fade.
type fadePart interface {
	// fade adds what the arguments say, or returns false after answering what is wrong with them.
	fade(f *protocol.CameraInstructionFade, out *command.Output) bool
}

// noFade is no arguments, for the forms with fewer parts.
type noFade struct{}

// fade leaves the client's own time and colour.
func (noFade) fade(*protocol.CameraInstructionFade, *command.Output) bool { return true }

// cameraFadeTime is "time <fadeInSeconds> <holdSeconds> <fadeOutSeconds>".
type cameraFadeTime struct {
	Time           command.Literal `cmd:"time"`
	FadeInSeconds  float32
	HoldSeconds    float32
	FadeOutSeconds float32
}

// fade sets how long the parts of the fade take.
func (c cameraFadeTime) fade(f *protocol.CameraInstructionFade, out *command.Output) bool {
	for _, v := range []float32{c.FadeInSeconds, c.HoldSeconds, c.FadeOutSeconds} {
		if v < 0 || v > cameraFadeMax {
			out.Fail(messagekey.CommandsCameraInvalidTime)
			return false
		}
	}
	f.TimeData = protocol.Option(protocol.CameraFadeTimeData{FadeInDuration: c.FadeInSeconds, WaitDuration: c.HoldSeconds, FadeOutDuration: c.FadeOutSeconds})
	return true
}

// cameraFadeColour is "color <red> <green> <blue>".
type cameraFadeColour struct {
	Color command.Literal `cmd:"color"`
	Red   int32
	Green int32
	Blue  int32
}

// fade sets the colour the screen fades to.
func (c cameraFadeColour) fade(f *protocol.CameraInstructionFade, out *command.Output) bool {
	for _, v := range []int32{c.Red, c.Green, c.Blue} {
		if v < 0 || v > math.MaxUint8 {
			out.Fail(messagekey.CommandsCameraInvalidColor)
			return false
		}
	}
	f.Colour = protocol.Option(color.RGBA{R: uint8(c.Red), G: uint8(c.Green), B: uint8(c.Blue), A: math.MaxUint8}) //nolint:gosec // checked above
	return true
}

// cameraFade is /camera <players> fade with its time, colour, both or neither.
type cameraFade[A, B fadePart] struct {
	Players command.Targets
	Fade    command.Literal `cmd:"fade"`
	First   A               `cmd:",inline"`
	Second  B               `cmd:",inline"`
}

// Run fades the players' screens.
func (c cameraFade[A, B]) Run(_ command.Source, out *command.Output) {
	var f protocol.CameraInstructionFade
	if c.First.fade(&f, out) && c.Second.fade(&f, out) {
		eachCamera(out, c.Players, func(p *player.Player) { p.FadeCamera(f) })
	}
}

// cameraFovEase is "[fovEaseTime] [fovEaseType]": how the field of view changes.
type cameraFovEase struct {
	FovEaseTime command.Optional[float32]
	FovEaseType command.Optional[command.Easing]
}

// fieldOfView is the change of the field of view in that time; a time below 0 is none.
func (e cameraFovEase) fieldOfView(src command.Source) protocol.CameraInstructionFieldOfView {
	return protocol.CameraInstructionFieldOfView{
		EaseTime: max(e.FovEaseTime.Value, 0),
		EaseType: int32(easingIndex(src, e.FovEaseType.Value)), //nolint:gosec // a short list
	}
}

// cameraFovSet is /camera <players> fov_set <fov_value> and an easing.
type cameraFovSet struct {
	Players  command.Targets
	FovSet   command.Literal `cmd:"fov_set"`
	FovValue float32         `cmd:"fov_value"`
	Ease     cameraFovEase   `cmd:",inline"`
}

// Run sets the players' field of view, in degrees.
func (c cameraFovSet) Run(src command.Source, out *command.Output) {
	fov := c.Ease.fieldOfView(src)
	fov.FieldOfView = c.FovValue
	eachCamera(out, c.Players, func(p *player.Player) { p.SetFieldOfView(fov) })
}

// cameraFovClear is /camera <players> fov_clear and an easing.
type cameraFovClear struct {
	Players  command.Targets
	FovClear command.Literal `cmd:"fov_clear"`
	Ease     cameraFovEase   `cmd:",inline"`
}

// Run gives the players their own field of view back.
func (c cameraFovClear) Run(src command.Source, out *command.Output) {
	fov := c.Ease.fieldOfView(src)
	fov.Clear = true
	eachCamera(out, c.Players, func(p *player.Player) { p.SetFieldOfView(fov) })
}

// controlSchemeSpec is /controlscheme as BDS 1.26.70 has it.
var controlSchemeSpec = command.Spec{
	Name: commandname.Controlscheme, Permission: command.GameDirectors,
	Overloads: []command.Runnable{controlSchemeSet{}, controlSchemeClear{}},
}

// controlScheme is how a player's keys move it while a camera is set.
type controlScheme string

// Type is the enum's name in BDS.
func (controlScheme) Type() string { return commandenum.Controlscheme }

// controlSchemes are the words as clients know them.
var controlSchemes = map[controlScheme]byte{
	commandword.LockedPlayerRelativeStrafe: packet.ControlSchemeLockedPlayerRelativeStrafe,
	commandword.CameraRelative:             packet.ControlSchemeCameraRelative,
	commandword.CameraRelativeStrafe:       packet.ControlSchemeCameraRelativeStrafe,
	commandword.PlayerRelative:             packet.ControlSchemePlayerRelative,
	commandword.PlayerRelativeStrafe:       packet.ControlSchemePlayerRelativeStrafe,
}

// controlSchemeSet is /controlscheme <players> set <control scheme>.
type controlSchemeSet struct {
	Players command.Targets
	Set     command.Literal `cmd:"set"`
	Scheme  controlScheme   `cmd:"control scheme"`
}

// Run gives the scheme to the players whose cameras take it, and answers for the others apart.
func (c controlSchemeSet) Run(_ command.Source, out *command.Output) {
	list, ok := onlyPlayers(out, c.Players.List)
	if !ok {
		return
	}
	var done, failed []command.Target
	for _, p := range list {
		if p.SetControlScheme(controlSchemes[c.Scheme]) {
			done = append(done, p)
		} else {
			failed = append(failed, p)
		}
	}
	if len(done) > 0 {
		out.Success(messagekey.CommandsControlschemeSuccess, targetNames(done))
	}
	if len(failed) > 0 {
		out.Fail(messagekey.CommandsControlschemeFailed, targetNames(failed))
	}
}

// controlSchemeClear is /controlscheme <players> clear.
type controlSchemeClear struct {
	Players command.Targets
	Clear   command.Literal `cmd:"clear"`
}

// Run has the players move as usual again.
func (c controlSchemeClear) Run(_ command.Source, out *command.Output) {
	list, ok := onlyPlayers(out, c.Players.List)
	if !ok {
		return
	}
	for _, p := range list {
		p.ClearControlScheme()
	}
	out.Success(messagekey.CommandsControlschemeSuccess, targetNames(c.Players.List))
}
