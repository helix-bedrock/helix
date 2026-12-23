package sim_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/server/form"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// titles are the SetTitle packets the bot got, oldest first.
func titles(b *sim.Bot) []*packet.SetTitle {
	var out []*packet.SetTitle
	for _, pk := range b.Received(packet.IDSetTitle) {
		if t, ok := pk.(*packet.SetTitle); ok {
			out = append(out, t)
		}
	}
	return out
}

// formRequests are the forms the bot was sent, oldest first.
func formRequests(b *sim.Bot) []*packet.ModalFormRequest {
	var out []*packet.ModalFormRequest
	for _, pk := range b.Received(packet.IDModalFormRequest) {
		if f, ok := pk.(*packet.ModalFormRequest); ok {
			out = append(out, f)
		}
	}
	return out
}

// textOfType reports whether the bot got a Text of the type with the message.
func textOfType(b *sim.Bot, typ byte, msg string) bool {
	for _, tx := range b.Texts() {
		if tx.TextType == typ && tx.Message == msg {
			return true
		}
	}
	return false
}

// A plugin shows a player titles, the action bar, popups, tips and toasts, plays and stops
// sounds for it alone or for everyone near a place, and sends it forms, whose answers come back
// read against the form: one that does not fit, or comes for no form, is never given out.
func TestScreenAndForms(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	w, err := sim.Start(ctx, sim.Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat sim.Latencies
	join := func(name string) *sim.Bot {
		t.Helper()
		b, err := sim.NewBot(ctx, w.Memory, name, 1, &lat, packet.IDSetTitle, packet.IDToastRequest, packet.IDPlaySound,
			packet.IDStopSound, packet.IDModalFormRequest, packet.IDClientBoundCloseForm)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = b.Close() })
		return b
	}
	alpha, bravo := join("alpha"), join("bravo")
	on := func(fn func(p *player.Player)) { t.Helper(); onPlayer(ctx, t, w, alpha, fn) }

	// Titles: the times, the subtitle and the title, in that order; a plain title alone.
	on(func(p *player.Player) {
		p.ShowTitle(player.Title{Text: "Welcome", Subtitle: "to Helix", FadeIn: 5, Stay: 40, FadeOut: 10})
		p.ShowTitle(player.Title{Text: "Plain"})
		p.SendActionBar("Coins: 5")
		p.ClearTitle()
		p.ResetTitle()
		p.SendPopup("popup")
		p.SendTip("tip")
		p.SendToast("Quest", "Done!")
	})
	eventually(t, "the titles", func() bool { return len(titles(alpha)) == 7 })
	type title struct {
		action                int32
		text                  string
		fadeIn, stay, fadeOut int32
	}
	shown := titles(alpha)
	got := make([]title, 0, len(shown))
	for _, tl := range shown {
		got = append(got, title{tl.ActionType, tl.Text, tl.FadeInDuration, tl.RemainDuration, tl.FadeOutDuration})
	}
	want := []title{
		{packet.TitleActionSetDurations, "", 5, 40, 10}, {packet.TitleActionSetSubtitle, "to Helix", 0, 0, 0},
		{packet.TitleActionSetTitle, "Welcome", 0, 0, 0}, {packet.TitleActionSetTitle, "Plain", 0, 0, 0},
		{packet.TitleActionSetActionBar, "Coins: 5", 0, 0, 0}, {packet.TitleActionClear, "", 0, 0, 0}, {packet.TitleActionReset, "", 0, 0, 0},
	}
	if !slices.Equal(got, want) {
		t.Errorf("titles\n%v, want\n%v", got, want)
	}
	eventually(t, "the popup, tip and toast", func() bool {
		toast, ok := last(alpha, packet.IDToastRequest).(*packet.ToastRequest)
		return textOfType(alpha, packet.TextTypePopup, "popup") && textOfType(alpha, packet.TextTypeTip, "tip") &&
			ok && toast.Title == "Quest" && toast.Message == "Done!"
	})
	if len(titles(bravo)) != 0 || textOfType(bravo, packet.TextTypePopup, "popup") {
		t.Error("bravo was shown alpha's screen")
	}

	// Sounds: alpha's own, stopped by name and all; one at a place, heard by both.
	at := alpha.Feet().Add(mgl32.Vec3{1, 1, 1})
	on(func(p *player.Player) {
		p.PlaySound("random.levelup", at, 0.5, 1.5)
		p.StopSound("random.levelup")
		p.StopAllSounds()
		p.Entity().Region().PlaySound("note.harp", at, 1, 2)
	})
	eventually(t, "the sounds", func() bool {
		return len(alpha.Received(packet.IDPlaySound)) == 2 && len(alpha.Received(packet.IDStopSound)) == 2 && len(bravo.Received(packet.IDPlaySound)) == 1
	})
	if s := alpha.Received(packet.IDPlaySound)[0].(*packet.PlaySound); s.SoundName != "random.levelup" || s.Volume != 0.5 || s.Pitch != 1.5 || s.Position.Sub(at).Len() > 0.2 {
		t.Errorf("alpha's own sound %+v", s)
	}
	stops := alpha.Received(packet.IDStopSound)
	if s1, s2 := stops[0].(*packet.StopSound), stops[1].(*packet.StopSound); s1.SoundName != "random.levelup" || s1.StopAll || !s2.StopAll {
		t.Errorf("stops %+v %+v", s1, s2)
	}
	if s := bravo.Received(packet.IDPlaySound)[0].(*packet.PlaySound); s.SoundName != "note.harp" || s.Pitch != 2 {
		t.Errorf("the sound at a place %+v", s)
	}

	// Forms.
	var mu sync.Mutex
	var answers []form.Response
	record := func(_ *player.Player, r form.Response) { mu.Lock(); answers = append(answers, r); mu.Unlock() }
	waitAnswers := func(n int) []form.Response {
		t.Helper()
		eventually(t, "the form answers", func() bool { mu.Lock(); defer mu.Unlock(); return len(answers) == n })
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(answers)
	}
	send := func(f form.Form, answer func(*player.Player, form.Response)) uint32 {
		t.Helper()
		before := len(formRequests(alpha))
		on(func(p *player.Player) {
			if !p.SendForm(f, answer) {
				t.Error("form not sent")
			}
		})
		eventually(t, "the form", func() bool { return len(formRequests(alpha)) == before+1 })
		req := formRequests(alpha)[before]
		if js, _ := f.MarshalJSON(); string(req.FormData) != string(js) {
			t.Errorf("form sent as %s, want %s", req.FormData, js)
		}
		return req.FormID
	}
	reply := func(id uint32, data string) {
		t.Helper()
		if err := alpha.Send(&packet.ModalFormResponse{FormID: id, ResponseData: protocol.Option([]byte(data))}); err != nil {
			t.Fatal(err)
		}
	}
	menu := form.ActionForm{Title: "Warps", Buttons: []form.Button{{Text: "Spawn"}, {Text: "Shop", Image: "textures/items/emerald"}}}
	id := send(menu, record)
	reply(id, "1")
	if r := waitAnswers(1)[0]; r.Closed || r.Button != 1 {
		t.Errorf("the button answer %+v", r)
	}
	// Answered once only; an answer for no form is dropped.
	reply(id, "0")
	reply(id+100, "0")
	time.Sleep(300 * time.Millisecond)
	if n := len(waitAnswers(1)); n != 1 {
		t.Errorf("%d answers after answering twice and for no form", n)
	}

	// A button the form does not have counts as closed; so does a busy client.
	reply(send(menu, record), "7")
	if r := waitAnswers(2)[1]; !r.Closed || r.Busy {
		t.Errorf("a button out of range answered %+v, want closed", r)
	}
	busy := send(form.ModalForm{Title: "Sure?", Yes: "Yes", No: "No"}, record)
	if err := alpha.Send(&packet.ModalFormResponse{FormID: busy, CancelReason: protocol.Option[uint8](packet.ModalFormCancelReasonUserBusy)}); err != nil {
		t.Fatal(err)
	}
	if r := waitAnswers(3)[2]; !r.Closed || !r.Busy {
		t.Errorf("a busy client answered %+v", r)
	}

	// The fields, read by index.
	custom := form.CustomForm{Title: "Profile", Elements: []form.Element{
		form.Label{Text: "Tell us"}, form.Input{Text: "Name"}, form.Toggle{Text: "Public"},
		form.Slider{Text: "Age", Min: 1, Max: 99, Step: 1}, form.Dropdown{Text: "Team", Options: []string{"Red", "Blue"}},
	}}
	reply(send(custom, record), `[null,"Steve",true,30,1]`)
	if r := waitAnswers(4)[3]; r.Closed || r.Text(1) != "Steve" || !r.Bool(2) || r.Number(3) != 30 || r.Choice(4) != 1 {
		t.Errorf("the fields answered %+v", r)
	}

	// A panicking answer leaves the player on, and forms working.
	reply(send(menu, func(*player.Player, form.Response) { panic("a plugin's bug") }), "0")
	reply(send(form.ModalForm{Yes: "a", No: "b"}, record), "false")
	if r := waitAnswers(5)[4]; r.Closed || r.Button != 1 {
		t.Errorf("the No answer %+v", r)
	}

	// Up to 64 wait at once; closing them answers each as closed, in order, and later answers
	// to them are dropped.
	ids := make([]uint32, 0, 64)
	before := len(formRequests(alpha))
	on(func(p *player.Player) {
		for i := range 65 {
			sent := p.SendForm(form.ActionForm{Title: string(rune('a' + i%26)), Buttons: []form.Button{{Text: "x"}}}, record)
			if sent != (i < 64) {
				t.Errorf("form %d sent %v", i, sent)
			}
		}
	})
	eventually(t, "64 forms", func() bool { return len(formRequests(alpha)) == before+64 })
	for _, req := range formRequests(alpha)[before:] {
		ids = append(ids, req.FormID)
	}
	on(func(p *player.Player) { p.CloseForms() })
	all := waitAnswers(5 + 64)
	for i, r := range all[5:] {
		if !r.Closed {
			t.Errorf("closed form %d answered %+v", i, r)
		}
	}
	eventually(t, "the close", func() bool { return len(alpha.Received(packet.IDClientBoundCloseForm)) == 1 })
	reply(ids[0], "0")
	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	n := len(answers)
	mu.Unlock()
	if n != 5+64 {
		t.Errorf("%d answers after a closed form was answered, want %d", n, 5+64)
	}
	if _, ok := w.Host.FindName("alpha"); !ok {
		t.Error("alpha was disconnected")
	}
}
