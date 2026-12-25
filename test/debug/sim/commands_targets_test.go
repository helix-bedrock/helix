package sim_test

import (
	"context"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/protocol/packet"
)

// damageCommand runs /damage against the answers a running BDS gave.
func damageCommand(t *testing.T, w *sim.World) {
	t.Helper()
	runCommandCasesIn(t, w, []commandCase{
		{"tp @s 0 100 0", ""},
		{"gamemode survival", ""},
		{"gamerule falldamage false", ""},
		{"effect @s slow_falling 1000 0 true", ""},
		{"damage @s -1", `-generic.num.tooSmall ["-1" "0"]`},
		{"damage nobody -1", `-generic.noTargetMatch`},
		{"damage @s 1 suicide", `-generic.syntax ["mage @s 1 " "suicide" ""]`},
		{"damage @s 1 all", `-generic.syntax ["mage @s 1 " "all" ""]`},
		{"damage @s 0", `+damage.success ["Probe"]`},
		{"damage @s 1 fall", `-damage.failed ["Probe"]`},
		{"damage @s 1 drowning", `+damage.success ["Probe"]`},
		{"damage @s 1 projectile entity @s", `+damage.success ["Probe"]`},
		{"gamerule firedamage false", ""},
		{"damage @s 1 fire", `-damage.failed ["Probe"]`},
		{"gamerule firedamage true", ""},
		{"damage @s 1 fire", `+damage.success ["Probe"]`},
		{"effect @s fire_resistance 100 1", ""},
		{"damage @s 1 fire", `-damage.failed ["Probe"]`},
		{"effect @s resistance 100 4", ""},
		{"damage @s 1", `+damage.success ["Probe"]`},
		{"gamemode creative", ""},
		{"damage @s 0", `+damage.success ["Probe"]`},
		{"damage @s 100 void", `-damage.failed ["Probe"]`},
		{"summon cow 3 -60 3", ""},
		{"testfor @e[type=cow]", until + `+testfor.success ["Cow"]`}, // it is there from the next tick on
		{"damage @e[type=cow] 0", `+damage.success ["Cow"]`},
		{"damage @e[type=cow] 1", `+damage.success ["Cow"]`},
		{"damage @e[type=cow] 1 entity_attack entity @e[type=cow]", `+damage.success ["Cow"]`},
		{"damage @e[type=cow] 1 entity_attack entity nobody", `-generic.noTargetMatch`},
		{"damage @e[type=cow] 1 entity_attack entity @e", `-damage.tooManySources`},
		{"damage @e 1", `+damage.success ["Cow"] | -damage.failed ["Probe"]`},
		{"damage @e[type=cow] 1000", `+damage.success ["Cow"]`},
		{"summon armor_stand 1 100 0", ""},
		{"testfor @e[type=armor_stand]", until + `+testfor.success ["Armor Stand"]`}, // it is there from the next tick on
		{"damage @e[type=armor_stand] 1", `-damage.failed ["Armor Stand"]`},
		{"damage @e[type=armor_stand] 5 block_explosion", `+damage.success ["Armor Stand"]`},
		{"testfor @e[type=armor_stand]", `-generic.noTargetMatch`},
		{"summon villager 3 -60 3", ""},
		{"testfor @e[type=villager]", until + `+testfor.success ["Villager"]`},
		{"testfor @e[type=villager_v2]", `+testfor.success ["Villager"]`},
	})
}

// replaceItemCommand runs /replaceitem against the answers a running BDS gave.
func replaceItemCommand(t *testing.T, w *sim.World) {
	t.Helper()
	runCommandCasesIn(t, w, []commandCase{
		{"tp @s 0 100 0", ""},
		{"clear @s", ""},
		{"replaceitem entity @s slot.hotbar 0 stone 5", `+replaceitem.success.entity ["slot.hotbar" "0" "Probe" "5" "Stone"]`},
		{"replaceitem entity @s slot.hotbar 0 ender_pearl 20", `+replaceitem.success.entity ["slot.hotbar" "0" "Probe" "20" "Ender Pearl"]`},
		{"testfor @s[hasitem={item=ender_pearl,quantity=16}]", `+testfor.success ["Probe"]`},
		{"replaceitem entity @s slot.hotbar 0 stone 1 1", `+replaceitem.success.entity ["slot.hotbar" "0" "Probe" "1" "Granite"]`},
		{"replaceitem entity @s slot.hotbar 0 wool 1 3", `+replaceitem.success.entity ["slot.hotbar" "0" "Probe" "1" "Light Blue Wool"]`},
		{"give @s white_wool 2 1", `+give.success ["Orange Wool" "2" "Probe"]`},
		{"replaceitem entity @s slot.hotbar 9 stone", `-replaceitem.badSlotNumber ["9" "0" "8"]`},
		{"replaceitem entity @s slot.hotbar -1 stone", `-replaceitem.badSlotNumber ["-1" "0" "8"]`},
		{"replaceitem entity @s slot.inventory 27 stone", `-replaceitem.badSlotNumber ["27" "0" "26"]`},
		{"replaceitem entity @s slot.enderchest 27 stone", `-replaceitem.badSlotNumber ["27" "0" "26"]`},
		{"replaceitem entity @s slot.enderchest 3 stone 3", `+replaceitem.success.entity ["slot.enderchest" "3" "Probe" "3" "Stone"]`},
		{"replaceitem entity @s slot.armor.head 0 stone", `+replaceitem.success.entity ["slot.armor.head" "0" "Probe" "1" "Stone"]`},
		{"replaceitem entity @s slot.weapon.mainhand 0 stone 65", `-generic.num.tooBig ["65" "64"]`},
		{"replaceitem entity @s slot.weapon.mainhand 0 stone 0", `-generic.num.tooSmall ["0" "1"]`},
		{"replaceitem entity @s slot.weapon.mainhand 0 keep dirt", `-replaceitem.failed ["slot.weapon.mainhand" "0" "1" "Dirt"]`},
		{"replaceitem entity @s slot.weapon.mainhand -1 destroy dirt", `+replaceitem.success.entity ["slot.weapon.mainhand" "-1" "Probe" "1" "Dirt"]`},
		{"replaceitem entity @s slot.weapon.mainhand 0 air", `+replaceitem.success.entity ["slot.weapon.mainhand" "0" "Probe" "1" "Air"]`},
		{"replaceitem entity @s slot.weapon.mainhand 0 keep dirt", `+replaceitem.success.entity ["slot.weapon.mainhand" "0" "Probe" "1" "Dirt"]`},
		{"replaceitem entity @s slot.chest 0 stone", `-generic.exception`},
		{"replaceitem entity @s slot.hotbar 0 diamond_sword 2", `+replaceitem.success.entity ["slot.hotbar" "0" "Probe" "2" "Diamond Sword"]`},
		{"replaceitem entity @s slot.hotbar 0 stone 1 40000", `+replaceitem.success.entity ["slot.hotbar" "0" "Probe" "1" "Stone"]`},
		{`replaceitem entity @s slot.hotbar 0 diamond_sword 1 5 {"minecraft:keep_on_death":{}}`, `+replaceitem.success.entity ["slot.hotbar" "0" "Probe" "1" "Diamond Sword"]`},
		{`replaceitem entity @s slot.hotbar 0 diamond_sword 1 0 {"nosuch":{}}`, `-Component 'nosuch' is not a supported component.`},
		{"replaceitem entity @s slot.hotbar 0 nosuch", `-generic.syntax [".hotbar 0 " "nosuch" ""]`},
		{"summon zombie 0 100 0", ""},
		{"testfor @e[type=zombie]", until + `+testfor.success ["Zombie"]`}, // it is there from the next tick on
		{"replaceitem entity @e[type=zombie] slot.weapon.mainhand 5 iron_sword", `+replaceitem.success.entity ["slot.weapon.mainhand" "5" "Zombie" "1" "Iron Sword"]`},
		{"replaceitem entity @e[type=zombie] slot.weapon.mainhand 0 keep dirt", `-replaceitem.failed ["slot.weapon.mainhand" "0" "1" "Dirt"]`},
		{"replaceitem entity @e[type=zombie] slot.hotbar 0 stone", `-generic.exception`},
		{"replaceitem entity @e[type=zombie] slot.saddle 0 saddle", `-generic.exception`},
		{"setblock 3 100 3 chest", ""},
		{"replaceitem block 3 100 3 slot.container 0 stone 5", `+replaceitem.success ["slot.container" "0" "5" "Stone"]`},
		{"replaceitem block 3 100 3 slot.container 27 stone 5", `-replaceitem.badSlotNumber ["27" "0" "26"]`},
		{"replaceitem block 3 100 3 slot.container 0 keep stone 5", `-replaceitem.failed ["none" "0" "5" "Stone"]`},
		{"replaceitem block 3 100 3 slot.container 0 destroy dirt 5", `+replaceitem.success ["slot.container" "0" "5" "Dirt"]`},
		{"replaceitem block 5000 100 3 slot.container 0 stone 5", `-replaceitem.noContainer ["Pos(5000,100,3)"]`},
		{"setblock 3 100 3 furnace", ""},
		{"replaceitem block 3 100 3 slot.container 3 stone", `-replaceitem.badSlotNumber ["3" "0" "2"]`},
		{"replaceitem block 3 100 3 slot.container 0 stone 65", `-generic.num.tooBig ["65" "64"]`},
		{"replaceitem block 3 100 3 slot.hotbar 0 stone", `-generic.syntax ["k 3 100 3 " "slot.hotbar" " 0 stone"]`},
		{"setblock 3 100 3 jukebox", ""},
		{"replaceitem block 3 100 3 slot.container 0 stone", `+replaceitem.success ["slot.container" "0" "1" "Stone"]`},
		{"setblock 3 100 3 ender_chest", ""},
		{"replaceitem block 3 100 3 slot.container 0 stone", `-replaceitem.noContainer ["Pos(3,100,3)"]`},
		{"setblock 3 100 3 lectern", ""},
		{"replaceitem block 3 100 3 slot.container 0 stone", `+replaceitem.success ["slot.container" "0" "1" "Stone"]`},
		{"replaceitem block 3 100 3 slot.container 0 keep dirt", `-replaceitem.failed ["none" "0" "1" "Dirt"]`},
		{"setblock 3 100 3 chiseled_bookshelf", ""},
		{"replaceitem block 3 100 3 slot.container 0 stone", `+replaceitem.success ["slot.container" "0" "1" "Stone"]`},
		{"setblock 3 100 3 decorated_pot", ""},
		{"replaceitem block 3 100 3 slot.container 0 stone", `-replaceitem.noContainer ["Pos(3,100,3)"]`},
		{"setblock 3 100 3 brewing_stand", ""},
		{"replaceitem block 3 100 3 slot.container 5 stone", `-replaceitem.badSlotNumber ["5" "0" "4"]`},
		{"setblock 3 100 3 crafter", ""},
		{"replaceitem block 3 100 3 slot.container 9 stone", `-replaceitem.badSlotNumber ["9" "0" "8"]`},
	})
}

// TestInputPermissionCommand runs /inputpermission against the answers a running BDS gave.
func TestInputPermissionCommand(t *testing.T) {
	t.Parallel()
	runCommandCases(t, []commandCase{
		{"summon cow 3 -60 3", ""},
		{"testfor @e[type=cow]", until + `+testfor.success ["Cow"]`}, // it is there from the next tick on
		{"inputpermission set @s jump disabled", `+Jump input disabled for Probe   ["1"]`},
		{"inputpermission set @s jump disabled", `+Jump input disabled for Probe   ["1"]`},
		{"inputpermission query @s jump", `+<Jump>: 0 enabled | 1 disabled [""]`},
		{"inputpermission query @s jump enabled", `+<Jump>: 0 enabled [""]`},
		{"inputpermission query @s jump disabled", `+<Jump>: 1 disabled ["Probe"]`},
		{"inputpermission query @s movement", `+<Movement>: 1 enabled | 0 disabled ["Probe"]`},
		{"inputpermission query @s lateral_movement", `+<Lateral Movement >: 1 enabled | 0 disabled ["Probe"]`},
		{"inputpermission set @s dismount disabled", `+Dismount  input disabled for Probe   ["1"]`},
		{"inputpermission set @s jump enabled", `+Jump input enabled for Probe   ["1"]`},
		{"inputpermission query @s jump", `+<Jump>: 1 enabled | 0 disabled ["Probe"]`},
		{"inputpermission set nobody jump enabled", `-generic.noTargetMatch`},
		{"inputpermission set @e jump disabled", `-generic.targetNotPlayer`},
		{"inputpermission query @e jump", `-generic.targetNotPlayer`},
		{"inputpermission set @s nosuch enabled", `-generic.syntax ["on set @s " "nosuch" " enabled"]`},
	})
}

// TestTransferCommand runs /transfer from the console against the answers a running BDS gave.
func TestTransferCommand(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	w, err := sim.Start(ctx, sim.Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	var lat sim.Latencies
	b, err := sim.NewBot(ctx, w.Memory, "Probe", 1, &lat, packet.IDTransfer)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	eventually(t, "the player online", func() bool { return len(w.Server.Players()) == 1 })
	for _, c := range []struct{ line, want string }{
		{"transfer nobody 1.2.3.4 99999", "commands.generic.player.notFound"},
		{"transfer Probe 127.0.0.1 70000", "commands.transferserver.invalid.port"},
		{"transfer Probe 127.0.0.1 -1", "commands.transferserver.invalid.port"},
		{"transfer probe 127.0.0.1", "commands.transferserver.successful"},
	} {
		got := w.Host.RunConsole(c.line).Messages()
		if len(got) != 1 || got[0].Text != c.want {
			t.Errorf("/%s gave %v, want %s", c.line, got, c.want)
		}
	}
	eventually(t, "the transfer", func() bool { return len(b.Received(packet.IDTransfer)) == 1 })
	if pk, ok := b.Received(packet.IDTransfer)[0].(*packet.Transfer); !ok || pk.Address != "127.0.0.1" || pk.Port != 0 {
		t.Errorf("sent %+v", pk)
	}
}
