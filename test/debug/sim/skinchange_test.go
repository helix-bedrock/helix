package sim_test

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/server/skin"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// lastSkin is the skin b was shown last of the player with the UUID id.
func lastSkin(b *sim.Bot, id uuid.UUID) (s protocol.Skin) {
	for _, pk := range b.Received(packet.IDPlayerSkin) {
		if ps := pk.(*packet.PlayerSkin); ps.UUID == id {
			s = ps.Skin
		}
	}
	return s
}

// A skin changed while playing is shown to everyone and to those who join later, whoever the packet
// names; a refused one is shown to nobody, everyone sees the plain one instead; and of many
// changes at once the last is shown.
func TestSkinChange(t *testing.T) {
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
		b, err := sim.NewBot(ctx, w.Memory, name, 1, &lat, packet.IDPlayerSkin, packet.IDPlayerList)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = b.Close() })
		return b
	}
	alpha, bravo := join("alpha"), join("bravo")
	var id, other uuid.UUID
	onPlayer(ctx, t, w, alpha, func(p *player.Player) { id = p.UUID() })
	onPlayer(ctx, t, w, bravo, func(p *player.Player) { other = p.UUID() })
	send := func(as uuid.UUID, name string, change func(s *protocol.Skin)) {
		t.Helper()
		s := skin.Plain()
		s.SkinID, s.Trusted = name, true
		if change != nil {
			change(&s)
		}
		if err := alpha.Send(&packet.PlayerSkin{UUID: as, Skin: s}); err != nil {
			t.Fatal(err)
		}
	}
	shown := func(name string) {
		t.Helper()
		eventually(t, "both shown "+name, func() bool { return lastSkin(alpha, id).SkinID == name && lastSkin(bravo, id).SkinID == name })
	}

	send(id, "fresh", nil)
	shown("fresh")
	if lastSkin(bravo, id).Trusted {
		t.Error("a client's own word made its skin trusted")
	}
	eventually(t, "bravo told", func() bool { return len(textsOf(bravo, player.SkinMessage)) == 1 })
	send(id, "avatar", func(s *protocol.Skin) { s.PersonaSkin = true })
	shown("avatar")
	eventually(t, "bravo told of the persona", func() bool { return len(textsOf(bravo, player.PersonaMessage)) == 1 })
	if n := len(textsOf(alpha, player.SkinMessage)) + len(textsOf(alpha, player.PersonaMessage)); n != 0 {
		t.Errorf("alpha told %d times of its own skins", n)
	}

	// Another's UUID changes the sender's own skin and never the other's.
	send(other, "as bravo", nil)
	shown("as bravo")
	if s := lastSkin(alpha, other); s.SkinID != "" {
		t.Errorf("bravo is shown in %q", s.SkinID)
	}

	plain := skin.Plain().SkinID
	refused := map[string]func(s *protocol.Skin){
		"tiny":        func(s *protocol.Skin) { s.SkinImageWidth, s.SkinImageHeight, s.SkinData = 1, 1, make([]byte, 4) },
		"wrong model": func(s *protocol.Skin) { s.SkinResourcePatch = []byte(`{"geometry":{"default":"geometry.nope"}}`) },
	}
	told := len(textsOf(bravo, player.SkinMessage))
	policy := skin.DefaultPolicy()
	notices := func(b *sim.Bot) int { return len(textsOf(b, policy.Notice(nil))) }
	// Both joined without any picture.
	eventually(t, "both told that the skin they joined with is refused", func() bool { return notices(alpha) == 1 && notices(bravo) == 1 })
	for name, change := range refused {
		send(id, "good before "+name, nil)
		shown("good before " + name)
		told++
		send(id, name, change)
		shown(plain)
	}
	eventually(t, "alpha is told of each refused skin", func() bool { return notices(alpha) == 1+len(refused) })
	if n := notices(bravo) - 1; n != 0 {
		t.Errorf("bravo is told %d times that alpha's skin was refused", n)
	}
	if n := len(textsOf(bravo, player.SkinMessage)); n != told {
		t.Errorf("bravo told of %d skins, want %d", n, told)
	}

	const many = 20
	before := len(bravo.Received(packet.IDPlayerSkin))
	for i := range many {
		send(id, fmt.Sprint("fast ", i), nil)
	}
	shown(fmt.Sprint("fast ", many-1))
	if n := len(bravo.Received(packet.IDPlayerSkin)) - before; n > 3 {
		t.Errorf("%d of %d changes at once were shown", n, many)
	}

	// A plugin cannot show a bad skin either.
	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		s := skin.Plain()
		s.SkinData = nil
		if p.SetSkin(s) == nil {
			t.Error("a broken skin was set")
		}
	})
	late := join("late")
	for _, pk := range late.Received(packet.IDPlayerList) {
		for _, e := range pk.(*packet.PlayerList).Entries {
			if e.UUID == id && (e.Skin.SkinID != fmt.Sprint("fast ", many-1) || !bytes.Equal(e.Skin.SkinData, skin.Plain().SkinData)) {
				t.Errorf("late is shown alpha in %q", e.Skin.SkinID)
			}
		}
	}
	for _, b := range []*sim.Bot{alpha, bravo} {
		for _, pk := range b.Received(packet.IDPlayerSkin) {
			if _, bad := refused[pk.(*packet.PlayerSkin).Skin.SkinID]; bad {
				t.Errorf("shown the refused skin %q", pk.(*packet.PlayerSkin).Skin.SkinID)
			}
		}
	}
}
