package vanilla

import (
	"strings"

	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/protocol"
)

// aimAssistSpec is /aimassist as BDS 1.26.70 has it.
var aimAssistSpec = command.Spec{
	Name: commandname.Aimassist, Permission: command.GameDirectors,
	Overloads: []command.Runnable{aimAssistSet{}, aimAssistClear{}},
}

// The limits of what /aimassist takes: angles in degrees and the distance in blocks.
const (
	aimAngleMin    = 10
	aimAngleMax    = 90
	aimDistanceMin = 1
	aimDistanceMax = 16
)

// aimTargetMode is what makes one target better than another.
type aimTargetMode string

// Type is the enum's name in BDS.
func (aimTargetMode) Type() string { return commandenum.AimAssistTargetMode }

// mode is the word as clients know it.
func (m aimTargetMode) mode() byte {
	if m == commandword.Distance {
		return protocol.AimAssistTargetModeDistance
	}
	return protocol.AimAssistTargetModeAngle
}

// aimAssistSet is /aimassist <players> set [x angle] [y angle] [max distance] [target mode] [preset id].
type aimAssistSet struct {
	Players     command.Targets
	Set         command.Literal                 `cmd:"set"`
	XAngle      command.Optional[float32]       `cmd:"x angle"`
	YAngle      command.Optional[float32]       `cmd:"y angle"`
	MaxDistance command.Optional[float32]       `cmd:"max distance"`
	TargetMode  command.Optional[aimTargetMode] `cmd:"target mode"`
	PresetID    command.Optional[string]        `cmd:"preset id"`
}

// assist is the help the arguments ask for, or false after answering what is wrong with them.
func (c aimAssistSet) assist(src command.Source, out *command.Output) (player.AimAssist, bool) {
	a := player.DefaultAimAssist()
	for _, v := range []struct {
		arg      command.Optional[float32]
		to       *float32
		min, max float32
		wrong    string
	}{
		{c.XAngle, &a.Angle[0], aimAngleMin, aimAngleMax, messagekey.CommandsAimassistInvalidxangle},
		{c.YAngle, &a.Angle[1], aimAngleMin, aimAngleMax, messagekey.CommandsAimassistInvalidyangle},
		{c.MaxDistance, &a.Distance, aimDistanceMin, aimDistanceMax, messagekey.CommandsAimassistInvaliddistance},
	} {
		if !v.arg.Set {
			continue
		}
		if v.arg.Value < v.min || v.arg.Value > v.max {
			out.Fail(v.wrong)
			return a, false
		}
		*v.to = v.arg.Value
	}
	if c.TargetMode.Set {
		a.Mode = c.TargetMode.Value.mode()
	}
	if c.PresetID.Set {
		if strings.Count(c.PresetID.Value, ":") > 1 {
			out.Fail(messagekey.CommandsAimassistErrorInvalidNamespace, c.PresetID.Value)
			return a, false
		}
		a.Preset = identifier.Full(c.PresetID.Value)
		if h, ok := player.SourceHost(src); !ok || !h.HasAimAssistPreset(a.Preset) {
			out.Fail(messagekey.CommandsAimassistErrorUnknownPreset, a.Preset)
			return a, false
		}
	}
	return a, true
}

// Run helps the players whose clients allow it, and answers for the others apart.
func (c aimAssistSet) Run(src command.Source, out *command.Output) {
	a, ok := c.assist(src, out)
	if !ok {
		return
	}
	list, ok := onlyPlayers(out, c.Players.List)
	if !ok {
		return
	}
	var helped []command.Target
	for _, p := range list {
		if p.SetAimAssist(a) {
			helped = append(helped, p)
		}
	}
	if len(helped) > 0 {
		out.Success(messagekey.CommandsAimassistSuccess, targetNames(helped))
	}
	if len(helped) < len(list) {
		out.Success(messagekey.CommandsAimassistUnsupportedCameraType)
	}
}

// aimAssistClear is /aimassist <players> clear.
type aimAssistClear struct {
	Players command.Targets
	Clear   command.Literal `cmd:"clear"`
}

// Run ends the players' aim assist.
func (c aimAssistClear) Run(_ command.Source, out *command.Output) {
	list, ok := onlyPlayers(out, c.Players.List)
	if !ok {
		return
	}
	for _, p := range list {
		p.ClearAimAssist()
	}
	out.Success(messagekey.CommandsAimassistSuccess, targetNames(c.Players.List))
}
