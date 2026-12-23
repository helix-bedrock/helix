package sim_test

import (
	"context"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/protocol/packet"
)

// A bot asked to record a packet keeps every one the server sends it, in order, and a bot
// not asked keeps none.
func TestBotRecords(t *testing.T) {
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
	rec, err := sim.NewBot(ctx, w.Memory, "rec", 1, &lat, packet.IDSetTitle)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rec.Close() }()
	plain, err := sim.NewBot(ctx, w.Memory, "plain", 2, &lat)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = plain.Close() }()
	eventually(t, "both players online", func() bool { return len(w.Server.Players()) == 2 })
	for _, p := range w.Server.Players() {
		p.Send(&packet.SetTitle{ActionType: packet.TitleActionSetTitle, Text: "one"}, &packet.SetTitle{ActionType: packet.TitleActionSetTitle, Text: "two"})
	}
	eventually(t, "both titles", func() bool { return len(rec.Received(packet.IDSetTitle)) == 2 })
	got := rec.Received(packet.IDSetTitle)
	if a, ok := got[0].(*packet.SetTitle); !ok || a.Text != "one" {
		t.Errorf("first title %#v, want one", got[0])
	}
	if b, ok := got[1].(*packet.SetTitle); !ok || b.Text != "two" {
		t.Errorf("second title %#v, want two", got[1])
	}
	if n := len(rec.Received(packet.IDText)); n != 0 {
		t.Errorf("%d Text packets recorded without asking, want 0", n)
	}
	if n := len(plain.Received(packet.IDSetTitle)); n != 0 {
		t.Errorf("the plain bot recorded %d titles, want 0", n)
	}
}
