package player

import (
	"maps"
	"slices"

	"github.com/helix-bedrock/helix/server/form"
	"github.com/helix-bedrock/protocol/packet"
)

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
