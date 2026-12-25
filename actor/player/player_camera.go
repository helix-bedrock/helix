package player

import (
	"slices"
	"sync"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// A player's camera as /camera moves it. The client is told each step once and draws it alone; the
// server only remembers which preset was set last, as some steps need the free camera.

// FreeCamera is the preset of the camera that stands on its own in the world, the only one that can
// look at an entity or follow a spline.
const FreeCamera = "minecraft:free"

// cameraState is what the server remembers of a player's camera.
type cameraState struct {
	// mu guards the fields.
	mu sync.Mutex
	// preset is the camera SetCamera gave last, "" while the player has its own view.
	preset string
	// wanted is the control scheme asked for last; it comes back with each camera that takes it.
	wanted byte
	// scheme is the control scheme the client was told last.
	scheme byte
}

// cameraPreset is a camera preset's place in the list clients are sent, which is what they know it by.
func (s *Host) cameraPreset(name string) (uint32, bool) {
	i := slices.IndexFunc(s.reg.CameraPresets.Presets, func(c protocol.CameraPreset) bool { return c.Name == name })
	return uint32(max(i, 0)), i >= 0 //nolint:gosec // few presets
}

// CameraPresets are the names of the cameras SetCamera takes, in the order clients know them. Runs:
// anywhere.
func (s *Host) CameraPresets() []string {
	names := make([]string, len(s.reg.CameraPresets.Presets))
	for i, c := range s.reg.CameraPresets.Presets {
		names[i] = c.Name
	}
	return names
}

// HasCameraSpline reports whether there is a camera spline of that name. Runs: anywhere.
func (s *Host) HasCameraSpline(name string) bool {
	return slices.ContainsFunc(s.reg.CameraSplines.Splines, func(d protocol.CameraSplineDefinition) bool { return d.Name == name })
}

// SetCamera gives the player the camera of a preset, placed and turned as set says (its Preset is
// filled in here); false if there is no such preset. It lasts until ClearCamera or the player leaves.
// Runs: anywhere.
func (p *Player) SetCamera(preset string, set protocol.CameraInstructionSet) bool {
	i, ok := p.s.cameraPreset(preset)
	if !ok {
		return false
	}
	set.Preset = i
	p.changeCamera(preset, &packet.CameraInstruction{Set: protocol.Option(set)})
	return true
}

// changeCamera sends the step that gives the player another camera, and the control scheme if that
// changes with it.
func (p *Player) changeCamera(preset string, step *packet.CameraInstruction) {
	c := &p.camera
	c.mu.Lock()
	defer c.mu.Unlock()
	c.preset = preset
	p.instructCamera(step)
	scheme := byte(packet.ControlSchemeLockedPlayerRelativeStrafe)
	if data.CameraTakesScheme(preset, c.wanted) {
		scheme = c.wanted
	}
	if scheme != c.scheme {
		p.sendControlScheme(scheme)
	}
}

// SetControlScheme has the player move by a control scheme, one of packet.ControlScheme*, with this
// camera and each later one that takes it; false if the camera the player has now does not. Runs:
// anywhere.
func (p *Player) SetControlScheme(scheme byte) bool {
	c := &p.camera
	c.mu.Lock()
	defer c.mu.Unlock()
	if !data.CameraTakesScheme(c.preset, scheme) {
		return false
	}
	c.wanted = scheme
	p.sendControlScheme(scheme)
	return true
}

// ClearControlScheme has the player move as usual again. Runs: anywhere.
func (p *Player) ClearControlScheme() {
	p.SetControlScheme(packet.ControlSchemeLockedPlayerRelativeStrafe)
}

// sendControlScheme tells the client its control scheme; p.camera.mu is held.
func (p *Player) sendControlScheme(scheme byte) {
	p.camera.scheme = scheme
	p.sendNow(&packet.ClientBoundControlSchemeSet{ControlScheme: scheme})
}

// Camera is the preset SetCamera gave the player last, "" while it has its own view. Runs: anywhere.
func (p *Player) Camera() string {
	p.camera.mu.Lock()
	defer p.camera.mu.Unlock()
	return p.camera.preset
}

// ClearCamera gives the player its own view back. Runs: anywhere.
func (p *Player) ClearCamera() {
	p.changeCamera("", &packet.CameraInstruction{Clear: protocol.Option(true)})
}

// FadeCamera has the player's screen fade to a colour and back. Runs: anywhere.
func (p *Player) FadeCamera(fade protocol.CameraInstructionFade) {
	p.instructCamera(&packet.CameraInstruction{Fade: protocol.Option(fade)})
}

// SetFieldOfView widens or narrows the player's view, or gives it its own back with Clear. Runs:
// anywhere.
func (p *Player) SetFieldOfView(fov protocol.CameraInstructionFieldOfView) {
	p.instructCamera(&packet.CameraInstruction{FieldOfView: protocol.Option(fov)})
}

// TargetCamera keeps the player's free camera turned to an entity until UntargetCamera. Runs: anywhere.
func (p *Player) TargetCamera(target protocol.CameraInstructionTarget) {
	p.instructCamera(&packet.CameraInstruction{Target: protocol.Option(target)})
}

// UntargetCamera ends TargetCamera. Runs: anywhere.
func (p *Player) UntargetCamera() {
	p.instructCamera(&packet.CameraInstruction{RemoveTarget: protocol.Option(true)})
}

// AttachCamera has the player's camera go along with the entity of a unique ID until DetachCamera.
// Runs: anywhere.
func (p *Player) AttachCamera(uniqueID int64) {
	p.instructCamera(&packet.CameraInstruction{AttachToEntity: protocol.Option(uniqueID)})
}

// DetachCamera ends AttachCamera. Runs: anywhere.
func (p *Player) DetachCamera() {
	p.instructCamera(&packet.CameraInstruction{DetachFromEntity: protocol.Option(true)})
}

// PlayCameraSpline moves the player's free camera along a spline the client was sent on joining; false
// if there is none of that name. Runs: anywhere.
func (p *Player) PlayCameraSpline(name string) bool {
	if !p.s.HasCameraSpline(name) {
		return false
	}
	p.instructCamera(&packet.CameraInstruction{Spline: protocol.Option(protocol.CameraSplineInstruction{SplineIdentifier: name, LoadFromJson: true})})
	return true
}

// TargetUniqueID is a selected player's or entity's unique ID. Runs: anywhere.
func TargetUniqueID(t command.Target) (int64, bool) {
	switch e := t.(type) {
	case *Player:
		return e.RideID(), true
	case EntityTarget:
		return e.UniqueID(), true
	}
	return 0, false
}

// instructCamera sends one step to the player's client.
func (p *Player) instructCamera(step *packet.CameraInstruction) { p.sendNow(step) }

// Aim assist as /aimassist gives it. The client does the aiming; it tells the server whether its
// device and settings allow it, and only then is it given one.

// AimAssist is how a player's aim is helped.
type AimAssist struct {
	// Preset is the full name of the preset that says what is aimed at.
	Preset string
	// Angle is how far to the sides and up or down of the view targets are looked for, in degrees.
	Angle mgl32.Vec2
	// Distance is how far away a target may be, in blocks.
	Distance float32
	// Mode is protocol.AimAssistTargetModeAngle or protocol.AimAssistTargetModeDistance.
	Mode byte
}

// DefaultAimAssist is the help BDS gives when nothing more is said.
func DefaultAimAssist() AimAssist {
	return AimAssist{Preset: data.DefaultAimAssistPreset, Angle: mgl32.Vec2{50, 50}, Distance: 8.5, Mode: protocol.AimAssistTargetModeAngle}
}

// noAimAssist is what BDS sends beside the word that the help ends.
func noAimAssist() AimAssist {
	return AimAssist{Angle: mgl32.Vec2{30, 45}, Distance: 5.7, Mode: protocol.AimAssistTargetModeAngle}
}

// HasAimAssistPreset reports whether there is an aim assist preset of that full name. Runs: anywhere.
func (s *Host) HasAimAssistPreset(name string) bool {
	return slices.ContainsFunc(s.reg.CameraAimAssist.Presets, func(p protocol.CameraAimAssistPreset) bool { return p.Identifier == name })
}

// SetAimAssist helps the player's aim until ClearAimAssist; false if the client does not allow it.
// Runs: anywhere.
func (p *Player) SetAimAssist(a AimAssist) bool {
	if !p.aimAssistAllowed.Load() {
		return false
	}
	p.sendAimAssist(a, packet.CameraAimAssistActionSet)
	return true
}

// ClearAimAssist ends the help SetAimAssist gave. Runs: anywhere.
func (p *Player) ClearAimAssist() {
	p.sendAimAssist(noAimAssist(), packet.CameraAimAssistActionClear)
}

// sendAimAssist tells the client of a change of its aim assist.
func (p *Player) sendAimAssist(a AimAssist, action byte) {
	p.sendNow(&packet.CameraAimAssist{Preset: a.Preset, Angle: a.Angle, Distance: a.Distance, TargetMode: a.Mode, Action: action})
}

// handleAimAssist keeps whether the client allows aim assist, and ends it when the client asks.
func handleAimAssist(p *Player, pk *packet.ClientCameraAimAssist) {
	p.aimAssistAllowed.Store(pk.AllowAimAssist)
	if pk.Action == packet.ClientCameraAimAssistActionClear {
		p.ClearAimAssist()
	}
}
