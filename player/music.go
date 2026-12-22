package player

// The events clients are told music by.
const (
	levelEventQueueMusic     = 1900
	levelEventPlayMusic      = 1901
	levelEventStopMusic      = 1902
	levelEventSetMusicVolume = 1903
)

// The fields of the music events.
const (
	musicFadeTag   = "fadeSeconds"
	musicRepeatTag = "repeatMode"
	musicTrackTag  = "trackName"
	musicVolumeTag = "volume"
)

// Music is a track clients play as music, over the game's own.
type Music struct {
	// Track is the track's name in the clients' music definitions, such as "music.game".
	Track string
	// Volume is from 0.01 to 1, FadeSeconds how long the music before it takes to fade out.
	Volume, FadeSeconds float32
	// Loop plays the track again and again.
	Loop bool
}

// PlayMusic plays a track to every player online, now. Runs: anywhere.
func (h *Host) PlayMusic(m Music) { h.sendMusic(levelEventPlayMusic, m.tags()) }

// QueueMusic plays a track to every player online once the one playing ends. Runs: anywhere.
func (h *Host) QueueMusic(m Music) { h.sendMusic(levelEventQueueMusic, m.tags()) }

// StopMusic ends the music PlayMusic and QueueMusic started. Runs: anywhere.
func (h *Host) StopMusic(fadeSeconds float32) {
	h.sendMusic(levelEventStopMusic, map[string]any{musicFadeTag: fadeSeconds})
}

// SetMusicVolume changes how loud the music PlayMusic and QueueMusic started is, 0 to 1. Runs:
// anywhere.
func (h *Host) SetMusicVolume(volume float32) {
	h.sendMusic(levelEventSetMusicVolume, map[string]any{musicVolumeTag: volume})
}

// tags is the track as clients are told it.
func (m Music) tags() map[string]any {
	repeat := uint8(0)
	if m.Loop {
		repeat = 1
	}
	return map[string]any{musicFadeTag: m.FadeSeconds, musicRepeatTag: repeat, musicTrackTag: m.Track, musicVolumeTag: m.Volume}
}

// sendMusic tells every player online a music event.
func (h *Host) sendMusic(event int32, tags map[string]any) {
	if pk := levelEventGeneric(event, tags); pk != nil {
		h.Broadcast(pk)
	}
}
