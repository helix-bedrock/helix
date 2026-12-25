package sim_test

import (
	"context"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// TestAimAssistPriorities gives a client that allows it aim assist: it hears what each kind of mob
// counts for, its own category follows what it holds, and each mob carries its number, also one that
// comes later.
func TestAimAssistPriorities(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	w, err := sim.Start(ctx, sim.Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	var lat sim.Latencies
	b, err := sim.NewBot(ctx, w.Memory, "Probe", 1, &lat, packet.IDAddActor, packet.IDSetActorData, packet.IDCameraAimAssist, packet.IDCameraAimAssistActorPriority)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	eventually(t, "the player to be online", func() bool { return len(w.Server.Players()) == 1 })
	// last is the newest value of an actor data key an entity was sent, -1 for none.
	last := func(id uint64, key uint32) int32 {
		value := int32(-1)
		for _, pk := range b.Received(packet.IDSetActorData) {
			if d, ok := pk.(*packet.SetActorData); ok && d.EntityRuntimeID == id {
				if v, ok := d.EntityMetadata[key].(int32); ok {
					value = v
				}
			}
		}
		return value
	}
	// mob summons a mob and returns its runtime ID.
	mob := func(kind string) (id uint64) {
		t.Helper()
		console(w, "execute as Probe at @s run summon "+kind+" ~2 ~ ~2")
		eventually(t, kind, func() bool {
			for _, pk := range b.Received(packet.IDAddActor) {
				if a, ok := pk.(*packet.AddActor); ok && a.EntityType == kind {
					id = a.EntityRuntimeID
				}
			}
			return id != 0
		})
		return id
	}
	cow := mob(entityname.Cow)
	if err := b.Send(&packet.ClientCameraAimAssist{AllowAimAssist: true}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "aim assist", func() bool {
		console(w, "aimassist Probe set")
		return len(b.Received(packet.IDCameraAimAssist)) > 0
	})
	const category, target = protocol.EntityDataKeyAimAssistPriorityCategoryID, protocol.EntityDataKeyAimAssistPriorityActorID
	self := b.RuntimeID
	eventually(t, "the cow's number", func() bool { return last(cow, target) >= 0 })
	eventually(t, "the player's numbers", func() bool { return last(self, target) >= 0 && last(self, category) == 1 })
	console(w, "give Probe "+itemname.Bucket)
	eventually(t, "the bucket's category", func() bool { return last(self, category) == 2 })
	zombie := mob(entityname.Husk)
	eventually(t, "the later mob's number", func() bool { return last(zombie, target) >= 0 })
	eventually(t, "the later mob's priority", func() bool {
		all := b.Received(packet.IDCameraAimAssistActorPriority)
		if len(all) == 0 {
			return false
		}
		pk, ok := all[len(all)-1].(*packet.CameraAimAssistActorPriority)
		if !ok {
			return false
		}
		for _, d := range pk.PriorityData {
			if d.ActorIndex == last(zombie, target) && d.CategoryIndex == 1 {
				return d.Priority == 30
			}
		}
		return false
	})
	if last(cow, target) == last(zombie, target) || last(cow, target) == last(self, target) {
		t.Error("two kinds of target have one number")
	}
}
