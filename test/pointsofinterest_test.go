package test

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/dbkey"
	"github.com/helix-bedrock/world/mcdb"
)

// poiAnswer is what /locate poi says when it finds what at x, 100, z.
func poiAnswer(what string, x, z, away int) command.Message {
	return command.Message{Success: true, Translate: true, Text: messagekey.CommandsLocatePoiSuccess,
		Params: []string{what, strconv.Itoa(x), "100", strconv.Itoa(z), strconv.Itoa(away)}}
}

// noPOI is what it says when it finds none, calling it what.
func noPOI(what string) command.Message {
	return command.Message{Translate: true, Text: messagekey.CommandsLocatePoiNotFound, Params: []string{what}}
}

// TestPointsOfInterest builds blocks that are points of interest and takes them away in every way a
// command can, and checks /locate poi after each and again once the world was closed and opened, with
// nothing loaded. The rules were measured on BDS 1.26.70.
func TestPointsOfInterest(t *testing.T) {
	conf := testConfig(t)
	s, stop := runServer(t, conf)
	defer func() { stop() }()
	hold := s.Host().Overworld().KeepLoaded(world.Radius(0, 0, 48), true)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	for !s.RunCommandAndWait("setblock 0 100 0 smithing_table").Messages()[0].Success {
		if ctx.Err() != nil {
			t.Fatal("the ground never came")
		}
		time.Sleep(20 * time.Millisecond)
	}
	for _, line := range []string{
		"setblock 12 100 0 lodestone", "setblock 24 100 0 waxed_oxidized_lightning_rod", "setblock 0 100 24 lit_blast_furnace",
		"setblock 40 100 0 bee_nest", "fill 6 100 4 8 100 4 loom", "clone 6 100 4 8 100 4 6 100 8", "setblock 6 100 4 air", "fill 7 100 4 7 100 4 stone",
		"setblock 8 100 4 grindstone", "setblock 7 100 8 air destroy", "setblock 0 100 12 lightning_rod", "setblock 0 100 12 exposed_lightning_rod",
	} {
		if out := s.RunCommandAndWait(line); !out.Messages()[0].Success {
			t.Fatalf("%s: %+v", line, out.Messages())
		}
	}
	check := func() {
		t.Helper()
		for _, c := range []struct {
			// at is where it is asked and word for what.
			at, word string
			want     command.Message
		}{
			{"0 100 0", "minecraft:toolsmith", poiAnswer("minecraft:toolsmith", 0, 0, 0)},
			{"0 100 0", "minecraft:lodestone", poiAnswer("minecraft:lodestone", 12, 0, 12)},
			{"268 100 0", "minecraft:lodestone", poiAnswer("minecraft:lodestone", 12, 0, 256)},
			{"269 100 0", "minecraft:lodestone", noPOI("minecraft:lodestone")},
			{"12 -156 0", "minecraft:lodestone", poiAnswer("minecraft:lodestone", 12, 0, 256)},
			{"212 260 200", "minecraft:lodestone", noPOI("minecraft:lodestone")},
			{"0 100 0", "minecraft:lightning_rod", poiAnswer("minecraft:lightning_rod", 0, 12, 12)},
			{"0 100 0", "minecraft:armorer", noPOI("minecraft:armorer")},
			{"6 100 4", "minecraft:shepherd", poiAnswer("minecraft:shepherd", 6, 8, 4)},
			{"8 100 4", "minecraft:weaponsmith", poiAnswer("minecraft:weaponsmith", 8, 4, 0)},
			{"0 100 0", "#minecraft:village", poiAnswer("#minecraft:village (minecraft:toolsmith)", 0, 0, 0)},
			{"0 100 0", "#minecraft:bee_home", poiAnswer("#minecraft:bee_home (minecraft:bee_nest)", 40, 0, 40)},
			{"0 100 0", "lodestone", noPOI("[Unknown Type]")},
			{"0 100 0", "#village", noPOI("#[Unknown Tag]")},
		} {
			out := s.RunCommandAndWait("execute positioned " + c.at + " run locate poi " + c.word)
			if out == nil || len(out.Messages()) == 0 {
				t.Fatalf("%s from %s: no answer", c.word, c.at)
			}
			if got := out.Messages()[0]; got.Success != c.want.Success || got.Text != c.want.Text || !slices.Equal(got.Params, c.want.Params) {
				t.Errorf("%s from %s: got %+v, want %+v", c.word, c.at, got, c.want)
			}
		}
	}
	check()
	hold.Release()
	stop()

	s, stop = runServer(t, conf)
	check()
	for _, key := range []string{dbkey.POITypes, mcdb.LevelKeyPOIRegions(mcdb.Overworld), mcdb.LevelKeyPOIRegion(mcdb.Overworld, 0, 0)} {
		if _, err := s.Host().Overworld().Store().LoadLevel(key); err != nil {
			t.Errorf("%s: %v", key, err)
		}
	}
}
