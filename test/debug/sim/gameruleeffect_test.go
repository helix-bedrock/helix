package sim_test

import (
	"strings"
	"testing"

	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/protocol/packet"
)

// TestRuleEntityDrops has a broken armour stand drop what it holds only with doentitydrops on.
func TestRuleEntityDrops(t *testing.T) {
	t.Parallel()
	stand := []commandCase{
		{"summon armor_stand 3 -60 3", `+summon.success`},
		{"testfor @e[type=armor_stand]", until + `+testfor.success ["Armor Stand"]`},
		{"replaceitem entity @e[type=armor_stand] slot.weapon.mainhand 0 stone", ""},
		{"damage @e[type=armor_stand] 5 block_explosion", `+damage.success ["Armor Stand"]`},
		{"testfor @e[type=armor_stand]", until + `-generic.noTargetMatch`},
	}
	cases := []commandCase{{"gamerule domobspawning false", ""}, {"tp @s 0 -60 0", ""}, {"kill @e[type=!player]", ""}, {"gamerule doentitydrops false", ""}}
	cases = append(append(cases, stand...), commandCase{"testfor @e[type=item]", `-generic.noTargetMatch`}, commandCase{"gamerule doentitydrops true", ""})
	runCommandCases(t, append(append(cases, stand...), commandCase{"testfor @e[type=item,c=1]", until + `+testfor.success ["Stone"]`}))
}

// TestRuleShowDeathMessages has a death told in chat only with showdeathmessages on.
func TestRuleShowDeathMessages(t *testing.T) {
	t.Parallel()
	for _, on := range []string{"false", "true"} {
		t.Run(on, func(t *testing.T) {
			t.Parallel()
			told := false
			for _, pk := range runCommandCasesKeeping(t, []commandCase{{"gamemode survival @s", ""}, {"gamerule showdeathmessages " + on, ""}, {"kill @s", ""}}, func(*sim.World) {}, packet.IDText) {
				tx, ok := pk.(*packet.Text)
				told = told || ok && strings.HasPrefix(tx.Message, "death.")
			}
			if told != (on == "true") {
				t.Errorf("showdeathmessages %s: death told in chat is %v", on, told)
			}
		})
	}
}
