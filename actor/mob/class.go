package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/entityname"

	"github.com/helix-bedrock/helix/actor/mob/fish"
	"github.com/helix-bedrock/helix/actor/mob/guardian"
	"github.com/helix-bedrock/helix/actor/mob/slime"
	"github.com/helix-bedrock/helix/actor/mob/zombie"
)

// class is what a mob type has from its own class in vanilla's code, which its entity file
// does not say: the points of its body, rules only it follows and the steps it runs beside
// those of every mob. The types are in classes; a type that is not there has plainClass.
type class struct {
	// points are where it looks, breathes and is heard from.
	points bodyPoints

	// before runs before the mob's definition does, and start once the mob is made, with how
	// it came to be; nil for none.
	before func(m *Mob)
	start  func(m *Mob, how definition.InitMethod)
	// tick runs before the mob's state components and lateTick after them, both before the AI.
	tick, lateTick func(m *Mob)
	// preStep runs right before the goals' part of the tick, preTravel right before the body
	// moves, and moved after it moved.
	preStep, preTravel, moved func(m *Mob)
	// think runs with the AI, after the navigation.
	think func(m *Mob)
	// hurt runs before damage lands; true stops the damage. hurtEffects runs once dealt was
	// taken off, and hurtDone last with the same: a hit may land with no damage.
	hurt        func(m *Mob, cause int, amount float32, attacker behavior.Actor) (stop bool)
	hurtEffects func(m *Mob, dealt float32)
	hurtDone    func(m *Mob, attacker behavior.Actor, dealt float32)
	// sitsTamed makes it sit down as it is tamed.
	sitsTamed bool
	// wholeDamage makes each swing's damage a whole number.
	wholeDamage bool
	// struck runs after each of its melee swings, whether it hit or not, and touched for each
	// actor that pushes it.
	struck  func(m *Mob)
	touched func(m *Mob, by behavior.Actor)
	// targeted runs when it takes a new target.
	targeted func(m *Mob)

	// ambientInterval is its own time between ambient sounds in seconds, 0 for none.
	ambientInterval float32
	// shows is actor data it has from the start, before anything changes it.
	shows []DataValue
	// adultSeat is how far an adult sits above the seat it rides on, in blocks.
	adultSeat float32
	// flop is how it throws itself about on dry land.
	flop fish.Flop
	// moveControl is the movement component it has when its file names none, "" for none.
	moveControl string
	// goals are the goals it has that its file does not name, in the order it adds them.
	goals []classGoal
	// zombieAux is the aux value actor data of the zombie class.
	zombieAux int16

	// voidTakes: damage of the void, and self destruction that would not kill it, removes it at once,
	// whatever its damage sensor says.
	voidTakes bool
	// horns: it carries a goat's horns, and may be a screaming goat.
	horns bool
	// horse: it rears up when it throws its rider and when it dies.
	horse bool
	// llama: it is only heard when it throws its rider.
	llama bool
	// tack: /replaceitem puts a saddle or armour on it (NamedSlots), as BDS does for the horses' kind only.
	tack bool
	// chests: it can carry a chest.
	chests bool
	// hears: the engine listens for vibrations for it (HeardNoise).
	hears bool
	// allay: it hears note blocks, dances and doubles (allay.go).
	allay bool
	// monster: it counts as a monster to parrots, conduits and beds.
	monster bool
	// peace is what the peaceful difficulty does with it.
	peace peace
	// parrot: it follows the parrot's rules (families.go).
	parrot bool
	// rolls: it keeps a roll counter, as the panda does.
	rolls bool
	// shulker: it follows the shulker's rules (shulker.go).
	shulker bool
	// guardian: it is a guardian or an elder guardian.
	guardian bool
	// slime: its jumps and landings are shown.
	slime bool
	// litter is what it splits into when it dies.
	litter slime.Litter
	// zombie: it is built on the zombie class.
	zombie bool
	// spawnBonus: one the world spawns gets the random spawn bonus (attrroll.go).
	spawnBonus bool
	// chasesThroughFire: it paths through fire while it has a target.
	chasesThroughFire bool
	// startsAnywhere: its paths may start at any of the six blocks around it.
	startsAnywhere bool
	// sheltersAtNight: move_indoors waits for the dark or rain for it.
	sheltersAtNight bool
	// wither: no block slows it down and it finds paths in the air.
	wither bool

	// autoStep is the highest step it walks up without a jump, 0 for defaultMaxAutoStep.
	autoStep float32

	// lavaSlime, squid, vex and wingFlapDrag are the body's switches of the same names.
	lavaSlime, squid, vex, wingFlapDrag bool
}

// maxAutoStep is the highest step a mob of the class walks up without a jump.
func (c *class) maxAutoStep() float32 {
	if c.autoStep == 0 {
		return defaultMaxAutoStep
	}
	return c.autoStep
}

// The times between ambient sounds, in seconds, of the classes with their own: animals and squids,
// and ghasts.
const (
	animalAmbientInterval = 6
	ghastAmbientInterval  = 4
)

// peace is what the peaceful difficulty does with the mobs of a class. Measured on BDS 1.26.70 with every
// type /summon makes.
type peace uint8

const (
	// peaceByKind: a monster goes and cannot come, any other mob stays.
	peaceByKind peace = iota
	// peaceStays: it stays although it is a monster.
	peaceStays
	// peaceGoes: it goes although it is none.
	peaceGoes
)

// LeavesPeaceful reports the types a world of peaceful difficulty does not hold.
func LeavesPeaceful(typ string) bool {
	c := classOf(typ)
	return c.peace == peaceGoes || c.peace == peaceByKind && c.monster
}

// plainClass is the class of a type without its own.
var plainClass = class{points: basePoints}

// classOf is a mob type's class.
func classOf(typ string) *class {
	if c, ok := classes[typ]; ok {
		return c
	}
	return &plainClass
}

// startVariant gives a mob the variant its class sets before its definition runs.
func startVariant(v int32) func(*Mob) {
	return func(m *Mob) { m.setData(state.DataVariant, v) }
}

// classes are the mob types with a class of their own, by entity type: the one place that says
// which types a rule is for. It only gets read.
var classes = map[string]*class{
	entityname.Allay:     {points: basePoints, startsAnywhere: true, allay: true, tick: (*Mob).allayTick},
	entityname.Armadillo: {points: armadilloPoints},
	entityname.Axolotl:   {points: animalPoints},
	entityname.Bat: {
		points: basePoints,
		start:  (*Mob).startBat, lateTick: (*Mob).batTick, think: (*Mob).batThink, hurt: (*Mob).batHurt,
	},
	entityname.Bee:        {points: animalPoints, startsAnywhere: true},
	entityname.Blaze:      {points: basePoints, preTravel: (*Mob).blazePreTravel, monster: true},
	entityname.Bogged:     {points: basePoints, before: startVariant(boggedVariant), adultSeat: adultSeatOffset, monster: true},
	entityname.Breeze:     {points: breezePoints, monster: true},
	entityname.Camel:      {points: animalPoints, ambientInterval: animalAmbientInterval, lateTick: (*Mob).camelSitTick, tack: true},
	entityname.CamelHusk:  {points: animalPoints, ambientInterval: animalAmbientInterval, lateTick: (*Mob).camelSitTick, tack: true},
	entityname.Cat:        {points: animalPoints, sitsTamed: true},
	entityname.CaveSpider: {points: basePoints, monster: true},
	entityname.Chicken:    {points: animalPoints, wingFlapDrag: true},
	entityname.Cod:        {points: basePoints, preStep: (*Mob).fishPreStep, flop: fish.Usual(), goals: []classGoal{followsFlock(codFlockSpeed)}},
	entityname.Cow:        {points: animalPoints, ambientInterval: animalAmbientInterval},
	entityname.Creaking:   {points: creakingPoints, monster: true},
	entityname.Creeper:    {points: basePoints, tick: (*Mob).creeperTick, monster: true},
	entityname.Dolphin:    {points: basePoints, preStep: (*Mob).fishPreStep, flop: fish.Usual(), moveControl: componentname.MovementDolphin},
	entityname.Donkey:     {points: animalPoints, shows: horseShows, horse: true, tack: true, chests: true, think: (*Mob).horseThink},
	entityname.Drowned: {
		points: basePoints, adultSeat: adultSeatOffset, zombieAux: zombie.Drowned, chasesThroughFire: true, monster: true, spawnBonus: true, zombie: true,
	},
	entityname.ElderGuardian: {
		points: guardianPoints, flop: fish.Flop{Up: guardian.FlopUp, Side: guardian.FlopSide}, guardian: true, monster: true,
		start: (*Mob).markElder, preStep: (*Mob).guardianPreStep,
	},
	entityname.EnderDragon: {points: enderDragonPoints, before: (*Mob).dragonInit, monster: true, peace: peaceStays},
	entityname.Enderman: {
		points: basePoints, monster: true, autoStep: endermanAutoStep,
		tick: (*Mob).endermanTick, hurt: (*Mob).endermanHurt, hurtEffects: (*Mob).endermanHurtEffects,
	},
	entityname.Endermite:        {points: endermitePoints, monster: true},
	entityname.EvocationIllager: {points: basePoints, adultSeat: adultSeatOffset, monster: true},
	entityname.Fox:              {points: animalPoints, ambientInterval: animalAmbientInterval},
	entityname.Frog:             {points: animalPoints},
	entityname.Frostbite: {
		points: basePoints, adultSeat: adultSeatOffset, zombieAux: zombie.Frostbite, chasesThroughFire: true, monster: true, zombie: true,
	},
	entityname.Ghast:     {points: ghastPoints, ambientInterval: ghastAmbientInterval, monster: true},
	entityname.GlowSquid: {points: basePoints, ambientInterval: animalAmbientInterval, squid: true, hurt: (*Mob).squidHurt},
	entityname.Goat:      {points: animalPoints, ambientInterval: animalAmbientInterval, horns: true},
	entityname.Guardian: {
		points: guardianPoints, flop: fish.Flop{Up: guardian.FlopUp, Side: guardian.FlopSide}, guardian: true, monster: true,
		preStep: (*Mob).guardianPreStep,
	},
	entityname.HappyGhast: {points: happyGhastPoints},
	entityname.Horse:      {points: animalPoints, shows: horseShows, horse: true, tack: true, think: (*Mob).horseThink},
	entityname.Husk: {
		points: basePoints, adultSeat: adultSeatOffset, zombieAux: zombie.Husk, chasesThroughFire: true, monster: true, spawnBonus: true, zombie: true,
	},
	entityname.IronGolem:   {points: basePoints, wholeDamage: true, chasesThroughFire: true},
	entityname.Llama:       {points: animalPoints, ambientInterval: animalAmbientInterval, llama: true, tack: true, chests: true},
	entityname.MagmaCube:   {points: basePoints, shows: slimeShows, lavaSlime: true, monster: true, slime: true, litter: slime.SlimeLitter},
	entityname.Mooshroom:   {points: animalPoints, ambientInterval: animalAmbientInterval},
	entityname.Mule:        {points: animalPoints, shows: horseShows, horse: true, tack: true, chests: true, think: (*Mob).horseThink},
	entityname.Nautilus:    {points: nautilusPoints},
	entityname.Ocelot:      {points: animalPoints, ambientInterval: animalAmbientInterval},
	entityname.Npc:         {points: npcPoints, start: (*Mob).startNPC, voidTakes: true},
	entityname.Panda:       {points: pandaPoints, shows: pandaShows, tick: (*Mob).rollTick, rolls: true},
	entityname.Parched:     {points: basePoints, before: startVariant(parchedVariant), adultSeat: adultSeatOffset, monster: true},
	entityname.Parrot:      {points: animalPoints, ambientInterval: animalAmbientInterval, parrot: true, wingFlapDrag: true},
	entityname.Phantom:     {points: basePoints, monster: true},
	entityname.Pig:         {points: animalPoints},
	entityname.Piglin:      {points: basePoints, adultSeat: adultSeatOffset},
	entityname.PiglinBrute: {points: basePoints, adultSeat: adultSeatOffset, peace: peaceGoes},
	entityname.Pillager:    {points: basePoints, adultSeat: adultSeatOffset, monster: true},
	entityname.PolarBear:   {points: animalPoints},
	entityname.Pufferfish:  {points: pufferfishPoints, shows: pufferfishShows, preStep: (*Mob).fishPreStep, flop: fish.Usual()},
	entityname.Rabbit:      {points: animalPoints, ambientInterval: animalAmbientInterval},
	entityname.Ravager:     {points: basePoints, monster: true},
	entityname.Salmon:      {points: basePoints, preStep: (*Mob).fishPreStep, flop: fish.Usual(), goals: []classGoal{followsFlock(salmonFlockSpeed), {name: componentname.RiverFollowing, Priority: riverPriority}}},
	entityname.Sheep:       {points: animalPoints, ambientInterval: animalAmbientInterval},
	entityname.Shulker: {
		points: basePoints, monster: true, peace: peaceStays, shulker: true,
		start: (*Mob).startShulker, tick: (*Mob).shulkerTick, moved: (*Mob).shulkerMoved, hurt: (*Mob).shulkerHurt, hurtEffects: (*Mob).shulkerHurtEffects,
	},
	entityname.Silverfish:    {points: basePoints, monster: true},
	entityname.Skeleton:      {points: basePoints, before: startVariant(skeletonVariant), adultSeat: adultSeatOffset, monster: true},
	entityname.SkeletonHorse: {points: animalPoints, shows: horseShows, horse: true, tack: true, think: (*Mob).horseThink},
	entityname.Slime:         {points: basePoints, shows: slimeShows, monster: true, slime: true, litter: slime.SlimeLitter},
	entityname.Sniffer:       {points: animalPoints, ambientInterval: animalAmbientInterval},
	entityname.Spider:        {points: basePoints, monster: true},
	entityname.Squid:         {points: basePoints, ambientInterval: animalAmbientInterval, squid: true, hurt: (*Mob).squidHurt},
	entityname.Stray:         {points: basePoints, before: startVariant(strayVariant), adultSeat: adultSeatOffset, monster: true},
	entityname.Strider:       {points: animalPoints, ambientInterval: animalAmbientInterval, autoStep: striderAutoStep},
	entityname.SulfurCube:    {points: basePoints, shows: slimeShows, litter: slime.SulfurLitter},
	entityname.Tadpole:       {points: basePoints, preStep: (*Mob).fishPreStep, flop: fish.Tadpole()},
	entityname.TraderLlama:   {points: animalPoints, ambientInterval: animalAmbientInterval, llama: true, tack: true, chests: true},
	entityname.Tropicalfish:  {points: basePoints, preStep: (*Mob).fishPreStep, flop: fish.Usual()},
	entityname.Turtle:        {points: animalPoints, ambientInterval: animalAmbientInterval},
	entityname.Vex: {
		points: basePoints, monster: true, vex: true,
		goals: []classGoal{{name: componentname.BehaviorVexCopyOwnerTarget, Priority: vexTargetPriority}, {name: componentname.BehaviorVexRandomMove, Priority: vexMovePriority}},
	},
	entityname.Villager:        {points: villagerPoints, sheltersAtNight: true},
	entityname.VillagerV2:      {points: villagerPoints, shows: traderShows, sheltersAtNight: true},
	entityname.Vindicator:      {points: basePoints, adultSeat: adultSeatOffset, monster: true},
	entityname.WanderingTrader: {points: basePoints, shows: traderShows},
	entityname.Warden:          {points: basePoints, monster: true, hears: true, hurtDone: (*Mob).wardenHurt, struck: (*Mob).wardenStruck, touched: (*Mob).wardenTouched, targeted: (*Mob).wardenTargeted},
	entityname.Witch:           {points: basePoints, shows: witchShows, monster: true},
	entityname.Wither:          {points: basePoints, monster: true, wither: true},
	entityname.WitherSkeleton:  {points: basePoints, before: startVariant(witherSkeletonVariant), adultSeat: adultSeatOffset, monster: true},
	entityname.Wolf:            {points: animalPoints, lateTick: (*Mob).wolfTick, hurtDone: (*Mob).wolfHurt},
	entityname.Zoglin:          {points: basePoints, monster: true},
	entityname.Zombie:          {points: basePoints, adultSeat: adultSeatOffset, chasesThroughFire: true, monster: true, spawnBonus: true, zombie: true},
	entityname.ZombieHorse:     {points: animalPoints, shows: horseShows, horse: true, tack: true, think: (*Mob).horseThink},
	entityname.ZombiePigman: {
		points: basePoints, zombieAux: zombie.Pigman, adultSeat: adultSeatOffset, chasesThroughFire: true, monster: true, zombie: true,
		tick: (*Mob).pigmanTick, hurtDone: (*Mob).pigmanHurt,
	},
	entityname.ZombieVillager:   {points: basePoints, zombieAux: zombie.Villager, adultSeat: adultSeatOffset, chasesThroughFire: true, monster: true, zombie: true},
	entityname.ZombieVillagerV2: {points: basePoints, zombieAux: zombie.Villager, adultSeat: adultSeatOffset, chasesThroughFire: true, monster: true, zombie: true},
	elderGuardianGhost:          {points: basePoints, monster: true},
}

// elderGuardianGhost is the ghost of an elder guardian a player sees. It has no entity file, so the
// game's list of entity types lacks it.
const elderGuardianGhost = "minecraft:elder_guardian_ghost"
