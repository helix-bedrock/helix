package sim_test

import (
	"context"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// dialogueFile is the scene file of functionWorld's pack.
const dialogueFile = `{"format_version": "1.17", "minecraft:npc_dialogue": {"scenes": [
	{"scene_tag": "s1", "npc_name": "Bob", "text": "Hello", "on_open_commands": ["/scoreboard players add opened n 1"],
	 "on_close_commands": ["/scoreboard players add closed n 1"], "buttons": [
		{"name": "One", "commands": ["/scoreboard players add @initiator n 1", "/scoreboard players add @s n 5"]},
		{"name": "Two", "commands": ["/dialogue open @s @initiator s2"]}]},
	{"scene_tag": "s2", "text": "Second"}]}}`

// TestDialogueCommand checks /dialogue against answers recorded from BDS 1.26.70.
func TestDialogueCommand(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	w := functionServer(ctx, t, functionWorld(t))
	defer func() { _ = w.Close() }()
	const invalid, tooMany = `-dialogue.invalidScene`, `-dialogue.tooManyNPCs`
	runCommandCasesIn(t, w, []commandCase{
		{"summon npc ~2 ~ ~2", ""},
		{"dialogue open @e[type=npc] @s", `+dialogue.success ["Probe"]`},
		{"dialogue open @e[type=npc] @s s1", `+dialogue.success ["Probe"]`},
		{"dialogue open @e[type=npc] @s nosuch", invalid},
		{"dialogue open @s @s s1", `-dialogue.noNpcComponent`},
		{"dialogue open @e[type=npc] nosuch s1", `-generic.noTargetMatch`},
		{"dialogue open @e @s s1", tooMany},
		{"dialogue change @e[type=npc] nosuch", invalid},
		{`dialogue change @e[type=npc] ""`, invalid},
		{"dialogue change @e[type=npc] s2 @s", `+dialogue.changePerPlayerSuccess ["Probe"]`},
		{"dialogue change @e[type=npc] s1", `+dialogue.changeSuccess`},
		{"dialogue change @s s1", `-dialogue.noNpcComponent`},
		{"tp @e[type=npc] ~66 ~ ~", ""},
		{"dialogue open @e[type=npc] @s s1", until + `-dialogue.npcNotInRange ["Probe"]`},
		{"summon npc ~2 ~ ~2", ""},
		{"dialogue change @e[type=npc] s1", tooMany},
	})
}

// TestDialogueButtons presses an NPC's buttons as a client does: their commands run as the NPC with the
// player as @initiator, and the dialogue closes after them unless they opened another.
func TestDialogueButtons(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	w := functionServer(ctx, t, functionWorld(t))
	defer func() { _ = w.Close() }()
	var lat sim.Latencies
	b, err := sim.NewBot(ctx, w.Memory, "Probe", 1, &lat, packet.IDAddActor, packet.IDNPCDialogue, packet.IDSetActorData)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	eventually(t, "the player to be online", func() bool { return len(w.Server.Players()) == 1 })
	console(w, "scoreboard objectives add n dummy")
	console(w, "execute as Probe at @s run summon npc ~2 ~ ~2")
	var id uint64
	eventually(t, "the NPC", func() bool {
		for _, pk := range b.Received(packet.IDAddActor) {
			if a, ok := pk.(*packet.AddActor); ok && a.EntityType == entityname.Npc {
				id = a.EntityRuntimeID
			}
		}
		return id != 0
	})
	send := func(kind, button byte, scene string) {
		t.Helper()
		if err := b.Send(&packet.NPCRequest{EntityRuntimeID: id, RequestType: kind, ActionType: button, SceneName: scene}); err != nil {
			t.Fatal(err)
		}
	}
	windows := func() (list []*packet.NPCDialogue) {
		for _, pk := range b.Received(packet.IDNPCDialogue) {
			if d, ok := pk.(*packet.NPCDialogue); ok {
				list = append(list, d)
			}
		}
		return list
	}
	// next waits for the n-th window to be opened or closed.
	next := func(n int, action int32, scene string) {
		t.Helper()
		eventually(t, "the next window", func() bool { return len(windows()) >= n })
		if d := windows()[n-1]; d.ActionType != action || d.SceneName != scene {
			t.Fatalf("window %d is %+v, want action %d of scene %q", n, d, action, scene)
		}
	}
	console(w, "dialogue open @e[type=npc] Probe s1")
	next(1, packet.NPCDialogueActionOpen, "s1")
	send(packet.NPCRequestActionExecuteOpeningCommands, 0, "s1")
	scoreIs(t, w, "opened", "1 1")
	send(packet.NPCRequestActionExecuteAction, 0, "s1")
	scoreIs(t, w, "Probe", "1 1")
	scoreIs(t, w, "@e[type=npc]", "5 5")
	next(2, packet.NPCDialogueActionClose, "")
	send(packet.NPCRequestActionExecuteAction, 1, "s1")
	next(3, packet.NPCDialogueActionOpen, "s2")
	send(packet.NPCRequestActionExecuteClosingCommands, 0, "s1")
	scoreIs(t, w, "closed", "1 1")
	if n := len(windows()); n != 3 {
		t.Errorf("%d windows opened or closed, want 3: the button that opened another dialogue closes none", n)
	}
	// says waits until the NPC says something.
	says := func(want string) {
		t.Helper()
		eventually(t, "the NPC to say "+want, func() bool {
			for _, pk := range b.Received(packet.IDSetActorData) {
				if d, ok := pk.(*packet.SetActorData); ok && d.EntityRuntimeID == id && d.EntityMetadata[protocol.EntityDataKeyInteractText] == want {
					return true
				}
			}
			return false
		})
	}
	console(w, "dialogue change @e[type=npc] s2")
	says("Second")
	// Only an operator in creative mode may edit it.
	edit := func(text string) {
		t.Helper()
		if err := b.Send(&packet.NPCRequest{EntityRuntimeID: id, RequestType: packet.NPCRequestActionSetInteractText, CommandString: text}); err != nil {
			t.Fatal(err)
		}
	}
	console(w, "gamemode survival Probe")
	console(w, "op Probe")
	edit("Refused")
	send(packet.NPCRequestActionExecuteOpeningCommands, 0, "s1")
	scoreIs(t, w, "opened", "2 2")
	console(w, "gamemode creative Probe")
	edit("Edited")
	says("Edited")
	for _, pk := range b.Received(packet.IDSetActorData) {
		if d, ok := pk.(*packet.SetActorData); ok && d.EntityMetadata[protocol.EntityDataKeyInteractText] == "Refused" {
			t.Error("a player in survival mode changed what the NPC says")
		}
	}
}

// TestClickNPC clicks an NPC as a client does: its dialogue opens, and while the crosshair is on it the player
// is told what a click does. Damage of the void takes it away.
func TestClickNPC(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	w := functionServer(ctx, t, functionWorld(t))
	defer func() { _ = w.Close() }()
	var lat sim.Latencies
	b, err := sim.NewBot(ctx, w.Memory, "Probe", 1, &lat, packet.IDAddActor, packet.IDNPCDialogue, packet.IDSetActorData, packet.IDRemoveActor)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	eventually(t, "the player to be online", func() bool { return len(w.Server.Players()) == 1 })
	console(w, "execute as Probe at @s run summon npc ~2 ~ ~2")
	var npc *packet.AddActor
	eventually(t, "the NPC", func() bool {
		for _, pk := range b.Received(packet.IDAddActor) {
			if a, ok := pk.(*packet.AddActor); ok && a.EntityType == entityname.Npc {
				npc = a
			}
		}
		return npc != nil
	})
	// told waits until the player is told what a click does.
	told := func(want string) {
		t.Helper()
		eventually(t, "the words "+want, func() bool {
			for _, pk := range b.Received(packet.IDSetActorData) {
				if d, ok := pk.(*packet.SetActorData); ok && d.EntityRuntimeID != npc.EntityRuntimeID && d.EntityMetadata[protocol.EntityDataKeyInteractText] == want {
					return true
				}
			}
			return false
		})
	}
	send := func(pk packet.Packet) {
		t.Helper()
		if err := b.Send(pk); err != nil {
			t.Fatal(err)
		}
	}
	console(w, "gamemode survival Probe")
	send(&packet.Interact{ActionType: packet.InteractActionMouseOverEntity, TargetEntityRuntimeID: npc.EntityRuntimeID})
	told("action.interact.talk")
	send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemOnEntityTransactionData{
		TargetEntityRuntimeID: npc.EntityRuntimeID, ActionType: protocol.UseItemOnEntityActionInteract, Position: npc.Position,
	}})
	eventually(t, "the dialogue", func() bool {
		for _, pk := range b.Received(packet.IDNPCDialogue) {
			if d, ok := pk.(*packet.NPCDialogue); ok && d.ActionType == packet.NPCDialogueActionOpen && d.EntityUniqueID == uint64(npc.EntityUniqueID) { //nolint:gosec // the ID's bits
				return true
			}
		}
		return false
	})
	console(w, "damage @e[type=npc] 1 void")
	eventually(t, "the NPC to be gone", func() bool {
		for _, pk := range b.Received(packet.IDRemoveActor) {
			if r, ok := pk.(*packet.RemoveActor); ok && r.EntityUniqueID == npc.EntityUniqueID {
				return true
			}
		}
		return false
	})
}
