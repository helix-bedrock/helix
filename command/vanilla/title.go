package vanilla

import (
	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/protocol/packet"
)

// /title as BDS 1.26.70 has it: /titleraw with plain text, whose selectors read as names.

// titleKey is what /title answers with.
const titleKey = messagekey.CommandsTitleSuccess

// titleDefault is a duration left as the client has it.
const titleDefault = -1

var titleSpec = command.Spec{
	Name: commandname.Title, Permission: command.GameDirectors,
	Overloads: []command.Runnable{titleClear{}, titleReset{}, titleText{}, titleTimes{}},
}

// titlePlace is where /title puts its text.
type titlePlace string

// Type is the enum's name in BDS.
func (titlePlace) Type() string { return commandenum.TitleSet }

// titleClear is /title <player> clear.
type titleClear struct {
	Player command.Targets
	Clear  command.Literal `cmd:"clear"`
}

// titleReset is /title <player> reset.
type titleReset struct {
	Player command.Targets
	Reset  command.Literal `cmd:"reset"`
}

// titleText is /title <player> <title|subtitle|actionbar> <text>.
type titleText struct {
	Player        command.Targets
	TitleLocation titlePlace
	TitleText     command.Text
}

// titleTimes is /title <player> times <fadeIn> <stay> <fadeOut>, in ticks.
type titleTimes struct {
	Player  command.Targets
	Times   command.Literal `cmd:"times"`
	FadeIn  int32
	Stay    int32
	FadeOut int32
}

// titlePacket is a title packet of an action that leaves the durations alone.
func titlePacket(action int32, text string) *packet.SetTitle {
	return &packet.SetTitle{ActionType: action, Text: text, FadeInDuration: titleDefault, RemainDuration: titleDefault, FadeOutDuration: titleDefault}
}

// showTitle sends the players a title packet.
func showTitle(out *command.Output, targets []command.Target, pk *packet.SetTitle) {
	if list, ok := onlyPlayers(out, targets); ok {
		titleEach(out, titleKey, targets[:len(list)], func(*player.Player) packet.Packet { return pk })
	}
}

// Run takes the title off the players' screens.
func (c titleClear) Run(_ command.Source, out *command.Output) {
	showTitle(out, c.Player.List, titlePacket(packet.TitleActionClear, ""))
}

// Run clears the players' titles and puts their timings back to the defaults.
func (c titleReset) Run(_ command.Source, out *command.Output) {
	showTitle(out, c.Player.List, titlePacket(packet.TitleActionReset, ""))
}

// Run shows the players the text.
func (c titleText) Run(src command.Source, out *command.Output) {
	action := int32(packet.TitleActionSetTitle)
	switch c.TitleLocation {
	case commandword.Subtitle:
		action = packet.TitleActionSetSubtitle
	case commandword.Actionbar:
		action = packet.TitleActionSetActionBar
	}
	showTitle(out, c.Player.List, titlePacket(action, messageText(src, string(c.TitleText))))
}

// Run sets how long the players' titles fade in, stay and fade out.
func (c titleTimes) Run(_ command.Source, out *command.Output) {
	pk := titlePacket(packet.TitleActionSetDurations, "")
	pk.FadeInDuration, pk.RemainDuration, pk.FadeOutDuration = c.FadeIn, c.Stay, c.FadeOut
	showTitle(out, c.Player.List, pk)
}
