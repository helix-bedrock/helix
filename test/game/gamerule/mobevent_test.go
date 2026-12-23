package gamerule_test

import (
	"testing"

	"github.com/helix-bedrock/helix/game/gamerule"
)

// TestMobEventsSaveAndLoad checks that the switches come back from their saved form.
func TestMobEventsSaveAndLoad(t *testing.T) {
	e, err := gamerule.LoadMobEvents(nil)
	if err != nil || !e.Allowed(gamerule.EnderDragon) || e.Dirty() {
		t.Fatal("a new world has a mob event off", err)
	}
	e.Set(gamerule.EnderDragon, false)
	e.SetEnabled(false)
	v, err := e.Save()
	if err != nil {
		t.Fatal(err)
	}
	got, err := gamerule.LoadMobEvents(v)
	if err != nil {
		t.Fatal(err)
	}
	if got.Enabled() || got.On(gamerule.EnderDragon) || !got.On(gamerule.WanderingTrader) || got.Allowed(gamerule.WanderingTrader) {
		t.Error("the switches were not kept")
	}
	got.SetEnabled(true)
	if got.Allowed(gamerule.EnderDragon) || !got.Allowed(gamerule.WanderingTrader) || !got.Dirty() {
		t.Error("an event does not follow both switches")
	}
}
