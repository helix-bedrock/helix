package player

import (
	"github.com/helix-bedrock/protocol/packet"
)

// Title is a title shown in the middle of a player's screen, with a subtitle under it.
type Title struct {
	Text, Subtitle string
	// FadeIn, Stay and FadeOut are how many ticks the title takes to come, stays and takes to
	// go. With all three 0 the client keeps the times it has: vanilla's 10, 70 and 20 until a
	// title or ResetTitle changes them.
	FadeIn, Stay, FadeOut int32
}

// ShowTitle shows the player a title, as /title does: the times first, then the subtitle,
// which the title shows with. Runs: the player's region.
func (p *Player) ShowTitle(t Title) {
	if t.FadeIn != 0 || t.Stay != 0 || t.FadeOut != 0 {
		p.send(&packet.SetTitle{ActionType: packet.TitleActionSetDurations, FadeInDuration: t.FadeIn, RemainDuration: t.Stay, FadeOutDuration: t.FadeOut})
	}
	if t.Subtitle != "" {
		p.send(&packet.SetTitle{ActionType: packet.TitleActionSetSubtitle, Text: t.Subtitle})
	}
	p.send(&packet.SetTitle{ActionType: packet.TitleActionSetTitle, Text: t.Text})
	p.flush()
}

// ClearTitle takes the title off the player's screen at once. Runs: the player's region.
func (p *Player) ClearTitle() {
	p.send(&packet.SetTitle{ActionType: packet.TitleActionClear})
	p.flush()
}

// ResetTitle takes the title off the player's screen and gives its times back their vanilla
// values. Runs: the player's region.
func (p *Player) ResetTitle() {
	p.send(&packet.SetTitle{ActionType: packet.TitleActionReset})
	p.flush()
}

// SendActionBar shows text over the player's hotbar for a few seconds, as /title actionbar.
// Runs: the player's region.
func (p *Player) SendActionBar(text string) {
	p.send(&packet.SetTitle{ActionType: packet.TitleActionSetActionBar, Text: text})
	p.flush()
}

// SendPopup shows text over the player's hotbar, where a jukebox names its song. Runs: the
// player's region.
func (p *Player) SendPopup(text string) {
	p.send(&packet.Text{TextType: packet.TextTypePopup, Message: text})
	p.flush()
}

// SendTip shows text in the middle of the player's screen, under where titles go. Runs: the
// player's region.
func (p *Player) SendTip(text string) {
	p.send(&packet.Text{TextType: packet.TextTypeTip, Message: text})
	p.flush()
}

// SendToast shows a notice that slides in at the top of the player's screen, as the game's
// own achievement and invite notices do. Runs: the player's region.
func (p *Player) SendToast(title, message string) {
	p.send(&packet.ToastRequest{Title: title, Message: message})
	p.flush()
}
