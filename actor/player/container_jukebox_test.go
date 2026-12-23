package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

func TestJukeboxPlaysAndEjects(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	var err error
	if p.s.discs, err = loadDiscs(); err != nil {
		t.Fatal(err)
	}
	var y int
	onRegion(d, func(r *world.Region) {
		y = surface(r, p.s.reg.Blocks.Air(), 3, 3)
		setNamed(t, p, r, cube.Pos{3, y, 3}, blockname.Jukebox, nil)
	})
	at := cube.Pos{3, y, 3}
	var e *jukeboxEntity
	waitRegion(t, d, func(r *world.Region) bool {
		be, ok := r.BlockEntity(at)
		if ok {
			e, ok = be.(*jukeboxEntity)
		}
		return ok
	})
	onRegion(d, func(r *world.Region) {
		e.insert(r, at, ItemStack{Name: "minecraft:music_disc_cat", Count: 2})
		if e.record.Count != 1 || e.ComparatorSignal(r, at) != 2 {
			t.Errorf("record %+v signal %d", e.record, e.ComparatorSignal(r, at))
		}
		if e.handle == 0 || e.hearing == nil {
			t.Errorf("song has no handle or listeners: %v handle %d", e.hearing, e.handle)
		}
		m := e.NetworkData(at)
		if m[finishedTag] != uint8(0) || m[recordItemTag] == nil {
			t.Errorf("network %v", m)
		}
		if _, sent := e.SaveData(at)[finishedTag]; sent {
			t.Error("finished is not saved")
		}
	})
	waitRegion(t, d, func(*world.Region) bool { return e.ticks > 0 })
	onRegion(d, func(*world.Region) {
		e.ticks = 185*20 + 1
		e.sinceNote = jukeboxNoteTicks
	})
	waitRegion(t, d, func(*world.Region) bool { return e.finished })
	onRegion(d, func(r *world.Region) {
		if e.hearing != nil {
			t.Errorf("song over but still heard by %v", e.hearing)
		}
		e.eject(r, at)
		if !e.record.Empty() || e.ComparatorSignal(r, at) != 0 {
			t.Errorf("still holds %+v", e.record)
		}
	})
}

func TestDiscTable(t *testing.T) {
	discs, err := loadDiscs()
	if err != nil {
		t.Fatal(err)
	}
	if len(discs) != 23 {
		t.Fatalf("%d discs", len(discs))
	}
	if d := discs["minecraft:music_disc_flurry"]; d.Signal != 7 || d.Seconds != 154 {
		t.Fatalf("flurry %+v", d)
	}
	if d := discs["minecraft:music_disc_5"]; d.Signal != 15 || d.Seconds != 178 {
		t.Fatalf("disc 5 %+v", d)
	}
}

// One who comes late is sent the song from where it has got to, and one too far away is not.
func TestJukeboxSongForLateAndFar(t *testing.T) {
	e := &jukeboxEntity{handle: 7, ticks: 200}
	centre := mgl32.Vec3{0.5, 0.5, 0.5}
	late := e.songPacket("record.cat", centre, false)
	if v, ok := late.PlaybackPositionSeconds.Value(); !ok || v != 10 {
		t.Errorf("late start %v %v", v, ok)
	}
	if h, ok := late.Handle.Value(); !ok || h != 7 {
		t.Errorf("handle %v %v", h, ok)
	}
	if _, ok := e.songPacket("record.cat", centre, true).PlaybackPositionSeconds.Value(); ok {
		t.Error("from the start has a start position")
	}
}

// A player in reach is sent the song once, and it stops with the disc.
func TestJukeboxReachesPlayer(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	var err error
	if p.s.discs, err = loadDiscs(); err != nil {
		t.Fatal(err)
	}
	at := cube.Pos{3, 0, 3}
	p.flush = func() {}
	p.entity = d.NewEntity(world.EntityConfig{UniqueID: 2, RuntimeID: p.s.runtimeIDs.Add(1), Pos: mgl32.Vec3{4, 0, 5}, Owner: p})
	d.Add(p.entity)
	waitRegion(t, d, func(*world.Region) bool { return p.entity.Region() != nil })
	onRegion(d, func(r *world.Region) {
		e := &jukeboxEntity{s: p.s}
		e.insert(r, at, ItemStack{Name: "minecraft:music_disc_cat", Count: 1})
		if _, heard := e.hearing[p]; !heard {
			t.Errorf("player in reach not sent the song: %v", e.hearing)
		}
		e.ticks = 40
		e.updateHearing(r, at)
		if len(e.hearing) != 1 {
			t.Errorf("listeners %v", e.hearing)
		}
		e.stopSong(r)
		if e.hearing != nil {
			t.Errorf("still hearing: %v", e.hearing)
		}
	})
}

// A chest on top is a playlist: discs are swapped in one after another, the finished one
// going back into the slot the next came from, and after a round the jukebox waits.
func TestJukeboxPlaylist(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	var err error
	if p.s.discs, err = loadDiscs(); err != nil {
		t.Fatal(err)
	}
	var y int
	onRegion(d, func(r *world.Region) {
		y = surface(r, p.s.reg.Blocks.Air(), 3, 3)
		setNamed(t, p, r, cube.Pos{3, y, 3}, blockname.Jukebox, nil)
		setNamed(t, p, r, cube.Pos{3, y + 1, 3}, "minecraft:chest", nil)
	})
	at, top := cube.Pos{3, y, 3}, cube.Pos{3, y + 1, 3}
	var e *jukeboxEntity
	waitRegion(t, d, func(r *world.Region) bool {
		be, ok := r.BlockEntity(at)
		if ok {
			e, ok = be.(*jukeboxEntity)
		}
		return ok && p.s.chestAt(r, top) != nil
	})
	cat, thirteen := ItemStack{Name: "minecraft:music_disc_cat", Count: 1}, ItemStack{Name: "minecraft:music_disc_13", Count: 1}
	onRegion(d, func(r *world.Region) {
		inv := p.s.chestAt(r, top).Inventory(r)
		inv.SetItem(0, cat)
		inv.SetItem(2, thirteen)
		e.playlistTick(r, at)
		if e.record.Name != cat.Name || !inv.Item(0).Empty() || e.list.position != 0 || e.list.total != 2 {
			t.Errorf("first: record %q slot0 %q list %+v", e.record.Name, inv.Item(0).Name, e.list)
			return
		}
		e.finished = true
		e.playlistTick(r, at)
		if e.record.Name != thirteen.Name || inv.Item(2).Name != cat.Name || e.list.position != 2 {
			t.Errorf("second: record %q slot2 %q list %+v", e.record.Name, inv.Item(2).Name, e.list)
			return
		}
		if e.list.wait != playlistWaitTicks || e.list.snapshot == nil || e.list.discs != nil {
			t.Errorf("round over but no wait or report: %+v", e.list)
			return
		}
		e.finished = true
		e.playlistTick(r, at)
		if e.record.Name != thirteen.Name || e.list.wait != playlistWaitTicks-1 {
			t.Errorf("did not wait: record %q list %+v", e.record.Name, e.list)
			return
		}
		inv.SetItem(5, ItemStack{Name: "minecraft:music_disc_far", Count: 1})
		e.playlistTick(r, at)
		if e.record.Name != "minecraft:music_disc_far" || inv.Item(5).Name != thirteen.Name {
			t.Errorf("a changed chest should start at once: record %q", e.record.Name)
			return
		}
		if got := e.SaveData(at)[playlistPositionTag]; got != int32(5) {
			t.Errorf("saved position %v", got)
			return
		}
		if l := p.s.loadJukebox(e.SaveData(at)); !l.list.has || l.list.position != 5 {
			t.Errorf("loaded list %+v", l.list)
			return
		}
	})
}

// The end of a round reports each disc played, at most 28, by its sound's name; half of
// a double chest is no playlist; with nothing left to play the jukebox reports and stops.
func TestJukeboxPlaylistReport(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	var err error
	if p.s.discs, err = loadDiscs(); err != nil {
		t.Fatal(err)
	}
	e := &jukeboxEntity{s: p.s}
	if e.playlistReport() != nil {
		t.Error("report with no discs played")
	}
	for range 30 {
		e.list.discs = append(e.list.discs, ItemStack{Name: "minecraft:music_disc_cat", Count: 1})
	}
	pk := e.playlistReport()
	if pk == nil || len(pk.Failures) != playlistReportCap {
		t.Fatalf("report %+v", pk)
	}
	if f := pk.Failures[0]; f.State != packet.MusicPlaybackStatePending || f.Description != "record.cat" {
		t.Errorf("entry %+v", f)
	}

	var y int
	onRegion(d, func(r *world.Region) {
		y = surface(r, p.s.reg.Blocks.Air(), 3, 3)
		setNamed(t, p, r, cube.Pos{3, y, 3}, blockname.Jukebox, nil)
		setNamed(t, p, r, cube.Pos{3, y + 1, 3}, "minecraft:chest", nil)
	})
	at, top := cube.Pos{3, y, 3}, cube.Pos{3, y + 1, 3}
	waitRegion(t, d, func(r *world.Region) bool {
		be, ok := r.BlockEntity(at)
		if ok {
			e, ok = be.(*jukeboxEntity)
		}
		return ok && p.s.chestAt(r, top) != nil
	})
	onRegion(d, func(r *world.Region) {
		c := p.s.chestAt(r, top)
		c.Inventory(r).SetItem(0, ItemStack{Name: "minecraft:music_disc_cat", Count: 1})
		c.paired = true
		if e.playlistSource(r, at) != nil {
			t.Error("half of a double chest used as a playlist")
		}
		c.paired = false
		e.playlistTick(r, at)
		if e.record.Name != "minecraft:music_disc_cat" || len(e.list.discs) != 0 {
			t.Errorf("single disc round: record %q list %+v", e.record.Name, e.list)
			return
		}
		// The round of one ended; empty the chest and the finished disc replays, a new
		// round of one that is reported at once.
		c.Inventory(r).SetItem(0, ItemStack{})
		e.list.snapshot = nil
		e.finished = true
		e.playlistTick(r, at)
		if e.record.Name != "minecraft:music_disc_cat" || e.finished || len(e.list.discs) != 0 || e.list.wait != playlistWaitTicks {
			t.Errorf("replay: record %q finished %v list %+v", e.record.Name, e.finished, e.list)
		}
	})
}
