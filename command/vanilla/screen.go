package vanilla

import (
	"math"

	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// /hud, /camerashake and /playanimation as BDS 1.26.70 has them.

var hudSpec = command.Spec{
	Name: commandname.Hud, Permission: command.GameDirectors,
	Overloads: []command.Runnable{hud{}},
}

// hud is /hud <target> <hide|reset> [element].
type hud struct {
	Target     command.Targets
	Visible    command.HudVisibility
	HudElement command.Optional[command.HudElement] `cmd:"hud_element"`
}

// hudElements are the elements by the name /hud gives them.
var hudElements = map[command.HudElement]player.HUDElement{
	"paperdoll": player.HUDPaperDoll, "armor": player.HUDArmour, "tooltips": player.HUDToolTips,
	"touch_controls": player.HUDTouchControls, "crosshair": player.HUDCrosshair, "hotbar": player.HUDHotBar,
	"health": player.HUDHealth, "progress_bar": player.HUDProgressBar, "hunger": player.HUDHunger,
	"air_bubbles": player.HUDAirBubbles, "horse_health": player.HUDHorseHealth,
	"status_effects": player.HUDStatusEffects, "item_text": player.HUDItemText,
}

// Run hides an element of the players' HUD or shows it again: all of them without one.
func (c hud) Run(_ command.Source, out *command.Output) {
	list, ok := onlyPlayers(out, c.Target.List)
	if !ok {
		return
	}
	var elements []player.HUDElement
	if e, one := hudElements[c.HudElement.Value]; one {
		elements = append(elements, e)
	} else {
		for e := player.HUDPaperDoll; e <= player.HUDItemText; e++ {
			elements = append(elements, e)
		}
	}
	for _, p := range list {
		if c.Visible == commandword.Hide {
			p.HideHUD(elements...)
		} else {
			p.ShowHUD(elements...)
		}
	}
	out.Success(messagekey.CommandsHudSuccess)
}

var cameraShakeSpec = command.Spec{
	Name: commandname.Camerashake, Permission: command.GameDirectors,
	Overloads: []command.Runnable{cameraShake{}, cameraShakeStop{}},
}

// shakeType is how the camera shakes.
type shakeType string

// Type is the enum's name in BDS.
func (shakeType) Type() string { return commandenum.CameraShakeType }

// What /camerashake add takes and does without: half a shake for a second.
const (
	shakeIntensity    = 0.5
	shakeIntensityMax = 4
	shakeSeconds      = 1
	shakeSecondsMin   = 0.01
)

// cameraShake is /camerashake add <player> [intensity] [seconds] [type].
type cameraShake struct {
	Add       command.Literal `cmd:"add"`
	Player    command.Targets
	Intensity command.Optional[float32]
	Seconds   command.Optional[float32]
	ShakeType command.Optional[shakeType]
}

// Run shakes the players' cameras.
func (c cameraShake) Run(_ command.Source, out *command.Output) {
	list, ok := onlyPlayers(out, c.Player.List)
	if !ok {
		return
	}
	intensity, seconds := float32(shakeIntensity), float32(shakeSeconds)
	if c.Intensity.Set {
		intensity = c.Intensity.Value
	}
	if c.Seconds.Set {
		seconds = c.Seconds.Value
	}
	if !floatInRange(out, intensity, 0, shakeIntensityMax) || !floatInRange(out, seconds, shakeSecondsMin, math.MaxFloat32) {
		return
	}
	for _, p := range list {
		p.ShakeCamera(intensity, seconds, c.ShakeType.Value == commandword.Rotational)
	}
	out.Success(messagekey.CommandsScreenshakeSuccess, targetNames(c.Player.List))
}

// cameraShakeStop is /camerashake stop [player].
type cameraShakeStop struct {
	Stop   command.Literal `cmd:"stop"`
	Player command.Optional[command.Targets]
}

// Run stills the players' cameras.
func (c cameraShakeStop) Run(src command.Source, out *command.Output) {
	targets := targetsOr(src, c.Player)
	list, ok := onlyPlayers(out, targets)
	if !ok {
		return
	}
	for _, p := range list {
		p.StopCameraShake()
	}
	out.Success(messagekey.CommandsScreenshakeSuccessStop, targetNames(targets))
}

var playAnimationSpec = command.Spec{
	Name: commandname.Playanimation, Permission: command.GameDirectors,
	Overloads: []command.Runnable{playAnimation{}},
}

// playAnimation is /playanimation <entity> <animation> [next_state] [blend_out_time]
// [stop_expression] [controller].
type playAnimation struct {
	Entity         command.Targets
	Animation      string
	NextState      command.Optional[string]  `cmd:"next_state"`
	BlendOutTime   command.Optional[float32] `cmd:"blend_out_time"`
	StopExpression command.Optional[string]  `cmd:"stop_expression"`
	Controller     command.Optional[string]  `cmd:"controller"`
}

// What /playanimation plays an animation with when nothing else is given.
const (
	// animationNextState is the state the animation controller goes to afterwards.
	animationNextState = "default"
	// animationStopCondition is the expression that ends the animation.
	animationStopCondition = "query.any_animation_finished"
	// animationController is the controller that plays it.
	animationController = "__runtime_controller"
)

// Run plays the animation on the entities, for everyone who sees them.
func (c playAnimation) Run(src command.Source, out *command.Output) {
	h, ok := hostOf(src, out)
	if !ok {
		return
	}
	pk := &packet.AnimateEntity{
		Animation: c.Animation, NextState: animationNextState, StopCondition: animationStopCondition, StopConditionVersion: 1,
		Controller: animationController, BlendOutTime: c.BlendOutTime.Value,
	}
	if c.NextState.Set {
		pk.NextState = c.NextState.Value
	}
	if c.StopExpression.Set {
		pk.StopCondition = c.StopExpression.Value
	}
	if c.Controller.Set {
		pk.Controller = c.Controller.Value
	}
	for _, t := range c.Entity.List {
		// One in a released chunk is on no screen.
		if e, ok := t.(interface{ Entity() *world.Entity }); ok && e.Entity() != nil {
			pk.EntityRuntimeIDs = append(pk.EntityRuntimeIDs, e.Entity().RuntimeID())
		}
	}
	h.Broadcast(pk)
	out.Success(messagekey.CommandsPlayanimationSuccess)
}
