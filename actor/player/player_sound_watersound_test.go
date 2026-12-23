package player

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
)

// soundsIn returns the level sound events in the log.
func (l *packetLog) soundsIn() []*packet.LevelSoundEvent {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []*packet.LevelSoundEvent
	for _, pk := range l.pks {
		if s, ok := pk.(*packet.LevelSoundEvent); ok {
			out = append(out, s)
		}
	}
	return out
}

// TestWaterSounds checks the player's water sounds against BDS: the splash once its body
// gets into water, the underwater enter and exit sounds when its head goes under or comes
// out, nothing while nothing changes or when only its feet leave, and nothing for a
// spectator. The player hears its own sounds.
func TestWaterSounds(t *testing.T) {
	t.Parallel()
	p := testPlayer(t)
	reg := p.s.reg
	db, err := mcdb.Config{Blocks: reg.Blocks, Upgrader: regtest.Upgrader(t)}.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rng, _ := mcdb.Overworld.Range()
	flat, err := world.ParseFlat("", reg.Blocks, reg.Biomes, rng)
	if err != nil {
		t.Fatal(err)
	}
	conf := world.DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes, conf.Generator = db, reg.Blocks, reg.Biomes, flat
	d, err := world.New(conf)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()

	log := &packetLog{}
	p.viewer = d.AddViewer(log.add, func() {})
	defer p.viewer.Close()
	p.viewer.Move(world.ChunkPos(8, 8), 2)
	waitZone(t, p.viewer)
	eyes := mgl32.Vec3{8.5, -58 + posHeight, 8.5}
	p.entity = d.NewEntity(world.EntityConfig{UniqueID: int64(p.s.runtimeIDs.Add(1)), RuntimeID: p.s.runtimeIDs.Add(1), Pos: eyes, Viewer: p.viewer, Owner: p})
	d.Add(p.entity)
	p.move.velocity = mgl32.Vec3{0, -1, 0}

	center := mgl32.Vec3{8.5, -58 + playerHeight/2, 8.5}
	steps := []struct {
		name                     string
		spectator                bool
		wasIn, in, wasHead, head bool
		want                     []string
	}{
		{name: "feet in", in: true, want: []string{packet.SoundEventSplash}},
		{name: "stays in", wasIn: true, in: true},
		{name: "head under", wasIn: true, in: true, head: true, want: []string{packet.SoundEventAmbientUnderwaterEnter}},
		{name: "stays under", wasIn: true, in: true, wasHead: true, head: true},
		{name: "head out", wasIn: true, in: true, wasHead: true, want: []string{packet.SoundEventAmbientUnderwaterExit}},
		{name: "feet out", wasIn: true},
		{name: "jump out at once", wasIn: true, wasHead: true, want: []string{packet.SoundEventAmbientUnderwaterExit}},
		{name: "dive in at once", in: true, head: true, want: []string{packet.SoundEventSplash, packet.SoundEventAmbientUnderwaterEnter}},
		{name: "spectator dives", spectator: true, in: true, head: true},
	}
	for _, st := range steps {
		before := len(log.soundsIn())
		p.gameMode = GameModeSurvival
		if st.spectator {
			p.gameMode = GameModeSpectator
		}
		done := make(chan struct{})
		d.RunAt(world.ChunkPos(8, 8), func(r *world.Region) {
			p.waterSounds(r, mob.Wet{Water: st.wasIn, Head: st.wasHead}, mob.Wet{Water: st.in, Head: st.head})
			close(done)
		})
		select {
		case <-done:
		case <-time.After(time.Minute):
			t.Fatal("region never ran")
		}
		deadline := time.Now().Add(5 * time.Second)
		for len(log.soundsIn())-before < len(st.want) && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(100 * time.Millisecond)
		got := log.soundsIn()[before:]
		if len(got) != len(st.want) {
			t.Fatalf("%s: %d sounds, want %v", st.name, len(got), st.want)
		}
		for i, s := range got {
			if s.SoundType != st.want[i] || s.Position != center {
				t.Fatalf("%s: sound %d is %q at %v, want %q at %v", st.name, i, s.SoundType, s.Position, st.want[i], center)
			}
			switch s.SoundType {
			case packet.SoundEventSplash:
				if s.ExtraData != mob.SplashData(0, -1, 0) || s.EntityType != "" {
					t.Fatalf("%s: splash data %d type %q", st.name, s.ExtraData, s.EntityType)
				}
			default:
				if s.ExtraData != -1 || s.EntityType != entityname.Player {
					t.Fatalf("%s: %q data %d type %q", st.name, s.SoundType, s.ExtraData, s.EntityType)
				}
			}
		}
	}
}
