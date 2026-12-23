package vanilla

import (
	"strconv"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
)

// /playsound and /stopsound as BDS 1.26.70 has them.

var playSoundSpec = command.Spec{
	Name: commandname.Playsound, Permission: command.GameDirectors,
	Overloads: []command.Runnable{playSound{}},
}

var stopSoundSpec = command.Spec{
	Name: commandname.Stopsound, Permission: command.GameDirectors,
	Overloads: []command.Runnable{stopSound{}},
}

const (
	// soundRange is how far a sound of volume 1 or less is heard, and what each step of a
	// higher volume adds.
	soundRange = 16
	// soundPull is how far from the player's eyes a sound out of range is heard, toward where
	// it plays, when it has a minimum volume.
	soundPull = 2
)

// playSound is /playsound <sound> [player] [position] [volume] [pitch] [minimumVolume].
type playSound struct {
	Sound         string
	Player        command.Optional[command.Targets]
	Position      command.Optional[command.Position]
	Volume        command.Optional[float32]
	Pitch         command.Optional[float32]
	MinimumVolume command.Optional[float32]
}

// Run plays the sound to the players in range of it; those out of range hear it beside them at
// the minimum volume, if there is one. Without a position each hears it at its own eyes.
func (c playSound) Run(src command.Source, out *command.Output) {
	list, ok := onlyPlayers(out, targetsOr(src, c.Player))
	if !ok {
		return
	}
	volume, pitch := float32(1), float32(1)
	if c.Volume.Set {
		volume = c.Volume.Value
	}
	if c.Pitch.Set {
		pitch = c.Pitch.Value
	}
	reach := float32(soundRange) * max(volume, 1)
	var heard []string
	for _, p := range list {
		st := p.State()
		eyes := st.Position.Add(mgl32.Vec3{0, st.EyeHeight, 0})
		at, loud := eyes, volume
		if c.Position.Set {
			at = c.Position.Value.Resolve(src)
			if away := at.Sub(eyes); away.Len() > reach {
				if c.MinimumVolume.Value <= 0 {
					continue
				}
				at, loud = eyes.Add(away.Normalize().Mul(soundPull)), c.MinimumVolume.Value
			}
		}
		heard = append(heard, p.Name())
		p.Run(func(p *player.Player) { p.PlaySound(c.Sound, at, loud, pitch) })
	}
	switch len(heard) {
	case 0:
		out.Fail(messagekey.CommandsPlaysoundFailed)
	case 1:
		out.Success(messagekey.CommandsPlaysoundSuccessSingle, c.Sound, heard[0])
	default:
		out.Success(messagekey.CommandsPlaysoundSuccessMultiple, c.Sound, strconv.Itoa(len(heard)))
	}
}

// stopSound is /stopsound <player> [sound].
type stopSound struct {
	Player command.Targets
	Sound  command.Optional[string]
}

// Run stops the sound, or every sound without one, for the players.
func (c stopSound) Run(_ command.Source, out *command.Output) {
	list, ok := onlyPlayers(out, c.Player.List)
	if !ok {
		return
	}
	for _, p := range list {
		p.Run(func(p *player.Player) {
			if c.Sound.Value == "" {
				p.StopAllSounds()
			} else {
				p.StopSound(c.Sound.Value)
			}
		})
	}
	if c.Sound.Value == "" {
		out.Success(messagekey.CommandsStopsoundSuccessAll)
		return
	}
	out.Success(messagekey.CommandsStopsoundSuccess, c.Sound.Value)
}
