package commands

import (
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/player"
	"github.com/helix-bedrock/protocol/packet"
)

// /tellraw and /titleraw, matching BDS 1.26.70: a rawtext message ({"rawtext":[...]})
// whose selector and score parts are worked out on the server for each player it goes
// to, so a score of "*" is each reader's own, then sent as a text object.

var tellrawSpec = command.Spec{
	Name: "tellraw", Description: "commands.tellraw.description", Permission: command.GameDirectors,
	Overloads: []command.Runnable{tellraw{}},
}

var titlerawSpec = command.Spec{
	Name: "titleraw", Description: "commands.titleraw.description", Permission: command.GameDirectors,
	Overloads: []command.Runnable{titlerawClear{}, titlerawReset{}, titlerawText{}, titlerawTimes{}},
}

// keyJSONError is a message that is not rawtext JSON.
const keyJSONError = "commands.tellraw.jsonStringParseError"

// tellraw is /tellraw <target> <raw json message>.
type tellraw struct {
	Target  command.Targets `cmd:"target"`
	Message command.JSON    `cmd:"raw json message"`
}

// Run sends each player the message as it reads for them.
func (c tellraw) Run(src command.Source, out *command.Output) {
	msg, ok := parseRawText(string(c.Message))
	if !ok {
		out.Fail(keyJSONError, string(c.Message))
		return
	}
	b := boardOf(src)
	for _, p := range players(c.Target.List) {
		text := rawResolver{src: src, board: b, reader: p}.resolve(msg)
		p.Send(&packet.Text{TextType: packet.TextTypeObject, Message: text})
	}
}

// titleKind is where /titleraw puts its text: title, subtitle or actionbar.
type titleKind string

// Type is the list's name.
func (titleKind) Type() string { return "TitleRawSet" }

// Options are the places.
func (titleKind) Options(command.Source) []string { return []string{"title", "subtitle", "actionbar"} }

// titlerawText is /titleraw <player> <title|subtitle|actionbar> <raw json titleText>.
type titlerawText struct {
	Player  command.Targets `cmd:"player"`
	Kind    titleKind       `cmd:"type"`
	Message command.JSON    `cmd:"raw json titleText"`
}

// Run shows each player the text as it reads for them.
func (c titlerawText) Run(src command.Source, out *command.Output) {
	msg, ok := parseRawText(string(c.Message))
	if !ok {
		out.Fail(keyJSONError, string(c.Message))
		return
	}
	action := int32(packet.TitleActionTitleTextObject)
	switch c.Kind {
	case "subtitle":
		action = packet.TitleActionSubtitleTextObject
	case "actionbar":
		action = packet.TitleActionActionbarTextObject
	}
	b := boardOf(src)
	titleEach(out, c.Player.List, func(p *player.Player) packet.Packet {
		return &packet.SetTitle{ActionType: action, Text: rawResolver{src: src, board: b, reader: p}.resolve(msg)}
	})
}

// titlerawClear is /titleraw <player> clear.
type titlerawClear struct {
	Player command.Targets `cmd:"player"`
	Clear  command.Literal `cmd:"clear"`
}

// Run takes the title off the players' screens.
func (c titlerawClear) Run(_ command.Source, out *command.Output) {
	titleEach(out, c.Player.List, func(*player.Player) packet.Packet { return &packet.SetTitle{ActionType: packet.TitleActionClear} })
}

// titlerawReset is /titleraw <player> reset.
type titlerawReset struct {
	Player command.Targets `cmd:"player"`
	Reset  command.Literal `cmd:"reset"`
}

// Run clears the players' titles and puts their timings back to the defaults.
func (c titlerawReset) Run(_ command.Source, out *command.Output) {
	titleEach(out, c.Player.List, func(*player.Player) packet.Packet { return &packet.SetTitle{ActionType: packet.TitleActionReset} })
}

// titlerawTimes is /titleraw <player> times <fadeIn> <stay> <fadeOut>, in ticks.
type titlerawTimes struct {
	Player  command.Targets `cmd:"player"`
	Times   command.Literal `cmd:"times"`
	FadeIn  int32           `cmd:"fadeIn"`
	Stay    int32           `cmd:"stay"`
	FadeOut int32           `cmd:"fadeOut"`
}

// Run sets how long the players' titles fade in, stay and fade out.
func (c titlerawTimes) Run(_ command.Source, out *command.Output) {
	titleEach(out, c.Player.List, func(*player.Player) packet.Packet {
		return &packet.SetTitle{ActionType: packet.TitleActionSetDurations, FadeInDuration: c.FadeIn, RemainDuration: c.Stay, FadeOutDuration: c.FadeOut}
	})
}

// titleEach sends each player its packet and says the command worked, as BDS does once.
func titleEach(out *command.Output, targets []command.Target, pk func(p *player.Player) packet.Packet) {
	list := players(targets)
	if len(list) == 0 {
		out.Fail(keyNoTarget)
		return
	}
	for _, p := range list {
		p.Send(pk(p))
	}
	out.Success("commands.title.success")
}
