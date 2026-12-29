package main

import (
	"errors"
	"strings"
	"sync/atomic"

	"github.com/helix-bedrock/helix-data/commandword"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/debug/playback"
	"github.com/helix-bedrock/protocol/packet"
)

// playbackCommand records the world and plays the recording forward and backward (debug/playback). Helix's own; BDS
// has no such command. Only with -testcmds.
const playbackCommand = "playback"

// playbackFolder is the folder of a world its saved recordings are in.
const playbackFolder = "playback"

// playbackSaved and playbackName are the arguments of the orders about a saved recording: which, and its name.
const (
	playbackSaved = "saved"
	playbackName  = "name"
)

// playbackLimits is what /playback does not do yet, told when a recording starts.
const playbackLimits = "§7Not exact yet: parts of the world that join or split, and chunks changed and unloaded meanwhile. " +
	"A player joining or leaving ends the recording. Backwards jumps from copy to copy (playback-copy-distance)."

// playbackOrders are the orders by the word typed for each.
var playbackOrders = map[string]playback.Order{
	wordRecord: playback.Record, wordRewind: playback.Rewind, wordForward: playback.Forward, wordBackwards: playback.Backward, commandword.Stop: playback.Stop,
}

// playbackWords are the words of playbackOrders in the order they are offered.
func playbackWords() []string {
	return []string{wordRecord, wordRewind, wordBackwards, wordForward, commandword.Stop}
}

// playbackNamed are the orders about a saved recording by the word typed for each, before its name.
var playbackNamed = map[string]func(rec *playback.Recorder, p *player.Player, name string) (string, error){
	wordSave: func(rec *playback.Recorder, p *player.Player, name string) (string, error) { return rec.Save(p, name) },
	wordReplay: func(rec *playback.Recorder, p *player.Player, name string) (string, error) {
		return rec.Replay(p, name, false)
	},
	wordLoad: func(rec *playback.Recorder, p *player.Player, name string) (string, error) {
		return rec.Replay(p, name, true)
	},
	wordDelete: func(rec *playback.Recorder, _ *player.Player, name string) (string, error) { return rec.Delete(name) },
}

// playbackNamedWords are the words of playbackNamed in the order they are offered.
func playbackNamedWords() []string { return []string{wordSave, wordReplay, wordLoad, wordDelete} }

// playbackControl is /playback, and /tick while a recording exists.
type playbackControl struct {
	conf playback.Config
	rec  atomic.Pointer[playback.Recorder]
}

// registerPlayback puts /playback on the server, for operators.
func registerPlayback(setup *player.Setup, limits playback.Config) error {
	c := &playbackControl{conf: limits}
	cmd, err := testCommand(playbackCommand, "Records the whole world and plays the recording (test command): record, rewind, backwards, forward, stop; save, replay, load and delete with a name.",
		command.GameDirectors, []testForm{
			form(command.Choice("action", playbackWords()...)),
			form(command.Choice(playbackSaved, playbackNamedWords()...), word(playbackName)),
		}, c.run)
	if err != nil {
		return err
	}
	player.Commands(setup).Register(testOwner, cmd)
	return nil
}

// recorder returns the recorder of the world of p, made the first time.
func (c *playbackControl) recorder(p *player.Player) *playback.Recorder {
	if rec := c.rec.Load(); rec != nil {
		return rec
	}
	c.rec.CompareAndSwap(nil, playback.New(p.Host(), c.conf, c.takes, p.Host().Dimensions()...))
	return c.rec.Load()
}

// run is /playback. The answer comes later: the recording is started and moved on a goroutine that may wait for the
// world, which the caller's region may not.
func (c *playbackControl) run(p *player.Player, args []string) string {
	if named, ok := playbackNamed[args[0]]; ok && len(args) == 2 {
		rec := c.recorder(p)
		go func() {
			said, err := named(rec, p, args[1])
			playbackAnswer(p, said, err)
		}()
		return ""
	}
	order, ok := playbackOrders[args[0]]
	if !ok {
		return "Use: /playback record, rewind, backwards, forward or stop; /playback save, replay, load or delete <name>. While there is a recording, /tick freeze, unfreeze and step [time] stand it still, let it go on and move it; step -20 goes back."
	}
	rec := c.recorder(p)
	go func() {
		fresh := !rec.Active()
		said, err := rec.Do(order)
		if err == nil && fresh {
			said += "\n" + playbackLimits
		}
		playbackAnswer(p, said, err)
	}()
	return ""
}

// tick is /tick while a recording exists.
func (c *playbackControl) tick(p *player.Player, args []string) string {
	rec := c.recorder(p)
	do := func(fn func() (string, error)) string {
		go func() {
			said, err := fn()
			playbackAnswer(p, said, err)
		}()
		return ""
	}
	switch {
	case len(args) == 0:
	case args[0] == wordFreeze:
		return do(func() (string, error) { return rec.Do(playback.Pause) })
	case args[0] == wordUnfreeze:
		return do(func() (string, error) { return rec.Do(playback.Resume) })
	case args[0] == wordStep:
		n := int64(1)
		if len(args) > 1 {
			// Only a recording goes back: "-20", "-1s".
			time, back := strings.CutPrefix(args[1], "-")
			var ok bool
			if n, ok = parseTickTime(time); !ok {
				return tickUsage
			}
			if back {
				n = -n
			}
		}
		return do(func() (string, error) { return rec.Step(int(n)) })
	}
	return "§cWhile there is a recording only /tick freeze, unfreeze and step [time] work; /playback stop ends it."
}

// takes answers the commands that steer the recording before the world gets them, so they are never part of it
// (playback.New).
func (c *playbackControl) takes(p *player.Player, pk packet.Packet) bool {
	words, ok := playback.Ordered(pk, playbackCommand, tickCommand)
	if !ok {
		return false
	}
	if p.CommandPermission() < command.GameDirectors {
		return true
	}
	run := c.tick
	if words[0] == playbackCommand {
		run = c.run
		if len(words) == 1 {
			words = append(words, "")
		}
	}
	if said := run(p, words[1:]); said != "" {
		p.Message(said)
	}
	return true
}

// playbackAnswer tells p what became of an order.
func playbackAnswer(p *player.Player, said string, err error) {
	switch {
	case errors.Is(err, playback.ErrNoRecording):
		said = "§cNothing is recorded. /playback record starts."
	case err != nil:
		said = "§c" + err.Error()
	}
	p.Message(said)
}
