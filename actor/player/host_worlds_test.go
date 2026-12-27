package player

import "testing"

// TestGameplayOfTwoWorlds checks that two worlds of one Setup hear their own events and keep their own changes, while
// a plugin turned off is silent in both.
func TestGameplayOfTwoWorlds(t *testing.T) {
	setup, err := NewSetup(nil)
	if err != nil {
		t.Fatal(err)
	}
	const owner = "shop"
	shop := setup.As(owner)
	custom := NewEvent[int]()
	var here, global, customGlobal int
	if err := OnEmote(shop, func(*EmoteEvent) { here++ }, Normal); err != nil {
		t.Fatal(err)
	}
	if err := OnEmote(shop, func(*EmoteEvent) { global++ }, Normal, Global()); err != nil {
		t.Fatal(err)
	}
	if err := Listen(shop, custom, func(*int) { customGlobal++ }, Normal, Global()); err != nil {
		t.Fatal(err)
	}
	var worlds [2]*Host
	var loops [2]*testQueue
	for i := range worlds {
		g, err := setup.freezeGameplay()
		if err != nil {
			t.Fatal(err)
		}
		q := &testQueue{globalQueue: g.toGlobal}
		q.start(func(fn func()) { q.waiting = append(q.waiting, fn) })
		worlds[i], loops[i] = &Host{game: g}, q
		for _, c := range g.changes() {
			c.Run()
		}
	}
	for i, h := range worlds {
		h.game.emoteEv.fire(&EmoteEvent{})
		n := 0
		custom.Fire(h, &n)
		if other := loops[1-i]; len(other.waiting) != 0 {
			t.Fatalf("an event of world %d went to the loop of the other", i)
		}
		loops[i].tick()
		if here != i+1 || global != i+1 || customGlobal != i+1 {
			t.Fatalf("after world %d: %d, %d and %d heard, want %d each", i, here, global, customGlobal, i+1)
		}
	}

	const lifetime = 100
	worlds[1].game.itemLifetime.Set(setup.Owners().Get(owner), nil, func(v *int32) { *v = lifetime })
	if a, b := *worlds[0].game.itemLifetime.Load(), *worlds[1].game.itemLifetime.Load(); a != itemLifetime || b != lifetime {
		t.Fatalf("items last %d and %d, want %d and %d", a, b, itemLifetime, lifetime)
	}
	if worlds[0].game.gameTables != worlds[1].game.gameTables {
		t.Error("the worlds loaded the game's tables twice")
	}

	setup.Owners().SetEnabled(owner, false)
	for i, h := range worlds {
		h.game.refreshPlugins()
		if h.game.emoteEv.Has() || custom.Has(h) {
			t.Errorf("world %d still hears for a plugin that is off", i)
		}
	}
	if v := *worlds[1].game.itemLifetime.Load(); v != itemLifetime {
		t.Errorf("items last %d after the plugin went off, want %d", v, itemLifetime)
	}
}
