package gamerule

import "testing"

// TestMobEventsSaveAndLoad checks that the switches come back from their saved form.
func TestMobEventsSaveAndLoad(t *testing.T) {
	e, err := LoadMobEvents(nil)
	if err != nil || !e.Allowed(EnderDragon) || e.Dirty() {
		t.Fatal("a new world has a mob event off", err)
	}
	e.Set(EnderDragon, false)
	e.SetEnabled(false)
	v, err := e.Save()
	if err != nil {
		t.Fatal(err)
	}
	got, err := LoadMobEvents(v)
	if err != nil {
		t.Fatal(err)
	}
	if got.Enabled() || got.On(EnderDragon) || !got.On(WanderingTrader) || got.Allowed(WanderingTrader) {
		t.Error("the switches were not kept")
	}
	got.SetEnabled(true)
	if got.Allowed(EnderDragon) || !got.Allowed(WanderingTrader) || !got.Dirty() {
		t.Error("an event does not follow both switches")
	}
}
