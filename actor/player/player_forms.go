package player

import (
	"maps"
	"slices"

	"github.com/helix-bedrock/helix/server/form"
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

// maxForms is how many forms a player may have waiting for an answer: Helix's own bound, so
// forms sent to a client that never answers cannot pile up.
const maxForms = 64

// pendingForm is a form the player was sent and has not answered.
type pendingForm struct {
	f      form.Form
	answer func(p *Player, r form.Response)
}

// SendForm shows the player a form (form.ActionForm, ModalForm or CustomForm) and calls
// answer on the player's region with the player's answer: the button pressed, the fields filled
// in, or Closed. An answer that does not fit the form counts as closed. It reports false,
// sending nothing, when the form cannot be written or maxForms forms already wait for the
// player. A player who leaves answers none of its forms. Runs: the player's region.
func (p *Player) SendForm(f form.Form, answer func(p *Player, r form.Response)) bool {
	if len(p.forms) >= maxForms {
		return false
	}
	data, err := f.MarshalJSON()
	if err != nil {
		return false
	}
	p.formID++
	if p.forms == nil {
		p.forms = make(map[uint32]pendingForm)
	}
	p.forms[p.formID] = pendingForm{f: f, answer: answer}
	p.send(&packet.ModalFormRequest{FormID: p.formID, FormData: data})
	p.flush()
	return true
}

// CloseForms takes every form off the player's screen, and answers each one waiting as
// closed, in the order they were sent. Runs: the player's region.
func (p *Player) CloseForms() {
	p.send(&packet.ClientBoundCloseForm{})
	p.flush()
	waiting := p.forms
	p.forms = nil
	for _, id := range slices.Sorted(maps.Keys(waiting)) {
		p.answerForm(waiting[id], form.Response{Closed: true})
	}
}

// handleModalFormResponse is the player's answer to a form it was sent, given to the plugin
// that sent it. An answer to no form waiting is dropped.
func handleModalFormResponse(p *Player, pk *packet.ModalFormResponse) {
	w, ok := p.forms[pk.FormID]
	if !ok {
		return
	}
	delete(p.forms, pk.FormID)
	r := form.Response{Closed: true}
	if reason, ok := pk.CancelReason.Value(); ok {
		r.Busy = reason == packet.ModalFormCancelReasonUserBusy
	} else if data, ok := pk.ResponseData.Value(); ok {
		if got, ok := w.f.Read(data); ok {
			r = got
		}
	}
	p.answerForm(w, r)
}

// answerForm calls a form's answer, keeping the player connected if it panics.
func (p *Player) answerForm(w pendingForm, r form.Response) {
	if w.answer == nil {
		return
	}
	defer func() {
		if v := recover(); v != nil {
			p.s.log.Error("A form's answer panicked", "player", p.name, "panic", v)
		}
	}()
	w.answer(p, r)
}
