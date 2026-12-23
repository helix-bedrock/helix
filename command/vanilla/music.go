package vanilla

import (
	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
)

// musicSpec is /music.
var musicSpec = command.Spec{
	Name: commandname.Music, Permission: command.GameDirectors,
	Overloads: []command.Runnable{musicQueue{}, musicPlay{}, musicStop{}, musicVolume{}},
}

const (
	// quietestTrack is the lowest volume a track may be started at.
	quietestTrack = 0.01
	// loudestMusic is the highest volume of music.
	loudestMusic = 1
	// longestFade is the most seconds music may fade for.
	longestFade = 10
)

// musicRepeat is BDS's MusicRepeatMode list.
type musicRepeat string

// repeatLoop plays a track again and again.
const repeatLoop musicRepeat = commandword.Loop

// Type is the list's name in BDS.
func (musicRepeat) Type() string { return commandenum.MusicRepeatMode }

// musicQueue is /music queue <trackName> [volume] [fadeSeconds] [repeatMode].
type musicQueue struct {
	Action      command.Literal `cmd:"queue"`
	TrackName   string          `cmd:"trackName"`
	Volume      command.Optional[float32]
	FadeSeconds command.Optional[float32]     `cmd:"fadeSeconds"`
	RepeatMode  command.Optional[musicRepeat] `cmd:"repeatMode"`
}

// musicPlay is /music play <trackName> [volume] [fadeSeconds] [repeatMode].
type musicPlay struct {
	Action      command.Literal `cmd:"play"`
	TrackName   string          `cmd:"trackName"`
	Volume      command.Optional[float32]
	FadeSeconds command.Optional[float32]     `cmd:"fadeSeconds"`
	RepeatMode  command.Optional[musicRepeat] `cmd:"repeatMode"`
}

// musicStop is /music stop [fadeSeconds].
type musicStop struct {
	Action      command.Literal           `cmd:"stop"`
	FadeSeconds command.Optional[float32] `cmd:"fadeSeconds"`
}

// musicVolume is /music volume <volume>.
type musicVolume struct {
	Action command.Literal `cmd:"volume"`
	Volume float32
}

// Run plays the track to everyone once the one playing ends.
func (c musicQueue) Run(src command.Source, out *command.Output) {
	c.start(src, out, (*player.Host).QueueMusic, messagekey.CommandsMusicSuccessQueueAction)
}

// Run plays the track to everyone now.
func (c musicPlay) Run(src command.Source, out *command.Output) {
	musicQueue(c).start(src, out, (*player.Host).PlayMusic, messagekey.CommandsMusicSuccessPlayAction)
}

// start checks the track and hands it to fn. Whether clients have the track is not known here.
func (c musicQueue) start(src command.Source, out *command.Output, fn func(h *player.Host, m player.Music), key string) {
	h, ok := hostOf(src, out)
	if !ok {
		return
	}
	if c.TrackName == "" {
		out.Fail(messagekey.CommandsMusicFailureEmptyTrackName)
		return
	}
	m := player.Music{Track: c.TrackName, Volume: loudestMusic, FadeSeconds: c.FadeSeconds.Value, Loop: c.RepeatMode.Value == repeatLoop}
	if c.Volume.Set {
		m.Volume = c.Volume.Value
	}
	if !floatInRange(out, m.Volume, quietestTrack, loudestMusic) || !floatInRange(out, m.FadeSeconds, 0, longestFade) {
		return
	}
	fn(h, m)
	out.Success(key, c.TrackName)
}

// Run ends the music the command started, for everyone.
func (c musicStop) Run(src command.Source, out *command.Output) {
	if h, ok := hostOf(src, out); ok && floatInRange(out, c.FadeSeconds.Value, 0, longestFade) {
		h.StopMusic(c.FadeSeconds.Value)
		out.Success(messagekey.CommandsMusicSuccessStopAction)
	}
}

// Run changes how loud the music the command started is, for everyone.
func (c musicVolume) Run(src command.Source, out *command.Output) {
	if h, ok := hostOf(src, out); ok && floatInRange(out, c.Volume, 0, loudestMusic) {
		h.SetMusicVolume(c.Volume)
		out.Success(messagekey.CommandsMusicSuccessVolumeAction, twoDecimals(c.Volume))
	}
}
