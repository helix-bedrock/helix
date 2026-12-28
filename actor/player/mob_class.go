package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/mob/wither"
	"github.com/helix-bedrock/helix/world"
)

// mobClass is what one mob type does by itself, beside what its definition file says. The zero
// value is a mob with nothing of its own. Callers ask the mob ([Mob.class]) and never compare
// its type.
type mobClass struct {
	// dropChances are how likely what a slot holds drops when no equipment table says so; nil is
	// defaultDropChance for every slot.
	dropChances *[mob.EquipSlots]float32
	// firesFromDrop makes shots start at the drop attach point, not at the eyes.
	firesFromDrop bool
	// refusesArrowEffects keeps the effects of tipped arrows away.
	refusesArrowEffects bool
	// stopsShields makes every hit put a shield on cooldown, as an axe's does.
	stopsShields bool
	// ownArmor is armour points of its own, added to the armour worn, which then counts up
	// to ownArmorCap.
	ownArmor float32
	// witchArmour replaces the protection enchantments' share by the witch's own reduction.
	witchArmour bool
	// componentsOnly leaves a right click to the components: no trade, gift or container.
	componentsOnly bool
	// skeleton marks the skeletons whose death by a far arrow counts for the achievement.
	skeleton bool
	// explosion is the kind of its explosion, [ExplosionPlugin] unless set.
	explosion ExplosionKind
	// sparesEggs keeps it from trampling turtle eggs.
	sparesEggs bool
	// berriesSpare keeps berry bushes from hurting it.
	berriesSpare bool
	// eyeblossomPoisons makes an open eyeblossom it touches poison it.
	eyeblossomPoisons bool
	// landed is its own landing from a fall, nil for the usual one ([Host.landed]).
	landed func(s *Host, r *world.Region, l Living, feet, from mgl32.Vec3, distance float32, typ string)
	// boatLeash is how far a boat on its lead hangs back, nil for the usual distances.
	boatLeash *leashReach
}

// leashReach is the distances of a lead in blocks: past soft it pulls a little, past hard with
// force.
type leashReach struct{ soft, hard float32 }

// evenDrops is the same drop chance for every equipment slot.
func evenDrops(chance float32) (c [mob.EquipSlots]float32) {
	for i := range c {
		c[i] = chance
	}
	return c
}

// The drop chances of the types that have their own.
var (
	// usualDrops is a mob's default.
	usualDrops = evenDrops(defaultDropChance)
	// endermanDrops always drops what it holds (its carried block), unworn.
	endermanDrops = evenDrops(math.MaxFloat32)
	// vexDrops never drops what it spawned holding.
	vexDrops = func() [mob.EquipSlots]float32 {
		c := usualDrops
		c[mob.EquipMainhand], c[mob.EquipOffhand] = 0, 0
		return c
	}()
)

// mobClasses are the vanilla types with something of their own.
var mobClasses = map[string]mobClass{
	entityname.Enderman:         {dropChances: &endermanDrops, refusesArrowEffects: true},
	entityname.Vex:              {dropChances: &vexDrops},
	entityname.Witch:            {firesFromDrop: true, witchArmour: true},
	entityname.EvocationIllager: {ownArmor: bareArmor},
	entityname.Zombie:           {ownArmor: bareArmor},
	entityname.ZombieVillager:   {ownArmor: bareArmor},
	entityname.ZombieVillagerV2: {ownArmor: bareArmor},
	entityname.Frostbite:        {ownArmor: bareArmor},
	entityname.Husk:             {ownArmor: bareArmor},
	entityname.Drowned:          {ownArmor: bareArmor},
	entityname.ZombiePigman:     {ownArmor: bareArmor},
	entityname.Wither:           {ownArmor: wither.Armor},
	entityname.Warden:           {stopsShields: true},
	entityname.Piglin:           {componentsOnly: true},
	entityname.PiglinBrute:      {componentsOnly: true},
	entityname.Creeper:          {explosion: ExplosionCreeper},
	entityname.Fox:              {berriesSpare: true},
	entityname.Bee:              {eyeblossomPoisons: true},
	entityname.Turtle:           {sparesEggs: true},
	entityname.HappyGhast:       {boatLeash: &leashReach{soft: boatLeashGhastSoft, hard: boatLeashGhastHard}},
	entityname.Llama:            {landed: (*Host).llamaLanded},
	entityname.TraderLlama:      {landed: (*Host).llamaLanded},
	entityname.Horse:            {landed: (*Host).horseLanded},
	entityname.Donkey:           {landed: (*Host).horseLanded},
	entityname.Mule:             {landed: (*Host).horseLanded},
	entityname.SkeletonHorse:    {landed: (*Host).horseLanded},
	entityname.ZombieHorse:      {landed: (*Host).horseLanded},
	entityname.Skeleton:         {skeleton: true},
	entityname.Stray:            {skeleton: true},
	entityname.WitherSkeleton:   {skeleton: true},
	entityname.Bogged:           {skeleton: true},
	entityname.Parched:          {skeleton: true},
}

// class is what the mob's type does by itself.
func (m *Mob) class() mobClass { return mobClasses[m.m.Type()] }

// isDragon reports the ender dragon, the one mob with a fight, a boss bar and a slow death.
func (m *Mob) isDragon() bool { return m.m.Type() == entityname.EnderDragon }

// typeDropChances is each equipment slot's drop chance of the type before any equipment table.
func typeDropChances(typ string) [mob.EquipSlots]float32 {
	if c := mobClasses[typ].dropChances; c != nil {
		return *c
	}
	return usualDrops
}
