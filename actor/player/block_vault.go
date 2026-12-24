package player

import (
	"maps"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
	wgrand "github.com/helix-bedrock/worldgen/rand"
)

// Vaults, as BDS (helix-memory research note "vault"). The block's vault_state runs
// inactive, active, unlocking, ejecting; its ominous flag only picks the look and, through
// the trial chamber template, the key and loot table. Each tick:
//
//   - On game ticks divisible by 20 while active the shown item is re-rolled: one roll of
//     the display table (or the loot table) with the level random, no luck and no player,
//     one of its stacks picked at random.
//   - Nothing more happens before the saved resume tick. Inactive and active look for
//     players (not spectating, not yet rewarded, creative counts) within 4 (inactive) or
//     4.5 (active) blocks of the centre every 20 ticks: any found makes it active.
//   - A player using the right key on an active vault rolls the loot table with their luck
//     and a random seeded from the world seed, the block and the player, so the same player
//     always gets the same roll. A non-empty roll takes the key (not in creative), unlocks
//     for 14 ticks, then one item is thrown out every 20 ticks, last first; 20 ticks after
//     the last it looks for players again. Thrown items can be picked up at once.
//   - A wrong key or too few keys plays the fail sound, an already rewarded player the
//     reject sound; either plays only 15 ticks past the stored time, which is then set 15
//     ticks ahead, so once per 30 ticks. Up to 128 rewarded players are kept, the oldest
//     dropped.

// Vault values (BDS).
const (
	// vaultActivationRange is the default range, in blocks from the centre, that turns an
	// inactive vault active.
	vaultActivationRange = 4.0
	// vaultDeactivationRange is the default range, in blocks from the centre, an active vault
	// keeps players connected in.
	vaultDeactivationRange = 4.5
	// vaultCheckInterval is the ticks between two state updates (player checks, ejections).
	vaultCheckInterval = 20
	// vaultUnlockTicks is the ticks from a key going in to the vault starting to eject.
	vaultUnlockTicks = 14
	// vaultDisplayInterval is the ticks between two shown items while active.
	vaultDisplayInterval = 20
	// vaultRejectDelay is how far ahead a reject sound stores its time, and how far past
	// that time the next one may play.
	vaultRejectDelay = 15
	// vaultMaxRewarded is how many rewarded players a vault keeps; the oldest goes first.
	vaultMaxRewarded = 128
	// vaultDefaultLoot is the loot table a vault starts with.
	vaultDefaultLoot = "loot_tables/chests/trial_chambers/reward.json"
	// vaultEjectUp is the height above the block's bottom items are thrown out at.
	vaultEjectUp = 1.075
	// vaultEjectSoundUp is the height above the block's bottom the eject sound plays at.
	vaultEjectSoundUp = 1.2
	// vaultEjectSpread scales the difference of two random numbers into a thrown item's
	// speed along each axis.
	vaultEjectSpread = 0.034455
	// vaultEjectLift is the upward speed added to a thrown item.
	vaultEjectLift = 0.2
	// vaultParticleRange is the connected particle range clients get.
	vaultParticleRange float32 = 4.5
	// vaultLootSalt is the text mixed into the seed of a key's loot roll.
	vaultLootSalt = "minecraft:vault_loot"
	// vaultProgressScale turns the ejection progress (0 to 1) into the eject sound's data.
	vaultProgressScale = 1000
)

// The vault's states (its vault_state, saved as a string on the block).
const (
	vaultInactive int32 = iota
	vaultActive
	vaultUnlocking
	vaultEjecting
)

// vaultStateName is a state's vault_state value.
func vaultStateName(state int32) string {
	switch state {
	case vaultActive:
		return statename.ValueActive
	case vaultUnlocking:
		return statename.ValueUnlocking
	case vaultEjecting:
		return statename.ValueEjecting
	}
	return statename.ValueInactive
}

// The saved keys of a vault. shared_data and server_data are only read, from vaults an
// older Helix saved.
const (
	vaultKeyConfig        = "config"
	vaultKeyKeyItem       = "key_item"
	vaultKeyLootTable     = "loot_table"
	vaultKeyActivation    = "activation_range"
	vaultKeyDeactivation  = "deactivation_range"
	vaultKeyDisplayLoot   = "override_loot_table_to_display"
	vaultKeyData          = "data"
	vaultKeyShared        = "shared_data"
	vaultKeyDisplayItem   = "display_item"
	vaultKeyConnected     = "connected_players"
	vaultKeyParticleRange = "connected_particle_range"
	vaultKeyServer        = "server_data"
	vaultKeyResumesAt     = "state_updating_resumes_at"
	vaultKeyToEject       = "items_to_eject"
	vaultKeyRewarded      = "rewarded_players"
	vaultKeyTotalEject    = "total_ejections_needed"
)

// Vault is a vault's block entity (BDS's "Vault"). Runs: owner of its chunk.
type Vault struct {
	// s is the server.
	s *Host
	// key is the item (name, aux and least count) that opens the vault.
	key ItemStack
	// lootTable is the reward table, a Bedrock path; "" for none.
	lootTable string
	// displayLoot is the table the shown item is rolled from, a Bedrock path; "" uses
	// lootTable.
	displayLoot string
	// activation is the range, in blocks from the centre, that turns it active.
	activation float32
	// deactivation is the range, in blocks from the centre, that keeps it active.
	deactivation float32
	// display is the item shown spinning inside; empty for none.
	display ItemStack
	// connected are the unique IDs of the players in range, sent to clients for particles.
	connected []int64
	// found is the buffer a player check fills before it is compared with connected.
	found []int64
	// resumeAt is the game tick the state updates resume at.
	resumeAt int64
	// toEject are the items still to throw out; the last goes first.
	toEject []ItemStack
	// rewarded are the unique IDs of players who opened it, oldest first, at most 128.
	rewarded []int64
	// totalEject is how many items the open roll gave, for the eject sound's progress.
	totalEject int64
	// rejectAt is the stored reject time: the tick of the last reject sound plus 15. Not
	// saved, as in BDS.
	rejectAt int64
	// drops is the buffer loot rolls are made in.
	drops []loot.Drop
	// saved is the data it was loaded with, written back for the fields not run here.
	saved map[string]any
}

// newVault is a vault with BDS's defaults: a trial key and the trial chamber reward table.
func (s *Host) newVault() *Vault {
	return &Vault{
		s:            s,
		key:          ItemStack{Name: itemname.TrialKey, Count: 1},
		lootTable:    vaultDefaultLoot,
		activation:   vaultActivationRange,
		deactivation: vaultDeactivationRange,
		rejectAt:     -2 * vaultRejectDelay,
	}
}

// loadVault reads a saved vault; a trial chamber template's vault gives only its config.
// The data of vaults an older Helix saved, under shared_data and server_data, loads too.
func (s *Host) loadVault(saved map[string]any) *Vault {
	v := s.newVault()
	v.saved = maps.Clone(saved)
	delete(v.saved, vaultKeyShared)
	delete(v.saved, vaultKeyServer)
	if c, ok := saved[vaultKeyConfig].(map[string]any); ok {
		if m, ok := c[vaultKeyKeyItem].(map[string]any); ok {
			v.key = item.FromNBT(m)
		}
		if lt, ok := c[vaultKeyLootTable].(string); ok {
			v.lootTable = loot.Path(lt)
		}
		if f, ok := c[vaultKeyActivation].(float32); ok {
			v.activation = f
		}
		if f, ok := c[vaultKeyDeactivation].(float32); ok {
			v.deactivation = f
		}
		if lt, ok := c[vaultKeyDisplayLoot].(string); ok {
			v.displayLoot = loot.Path(lt)
		}
	}
	if sd, ok := saved[vaultKeyShared].(map[string]any); ok {
		v.loadData(sd)
	}
	if sv, ok := saved[vaultKeyServer].(map[string]any); ok {
		v.loadData(sv)
	}
	if d, ok := saved[vaultKeyData].(map[string]any); ok {
		v.loadData(d)
	}
	return v
}

// loadData reads the vault's data fields found in d.
func (v *Vault) loadData(d map[string]any) {
	if m, ok := d[vaultKeyDisplayItem].(map[string]any); ok {
		v.display = v.s.loadedItem(m)
	}
	if t, ok := d[vaultKeyResumesAt].(int64); ok {
		v.resumeAt = t
	}
	switch n := d[vaultKeyTotalEject].(type) {
	case int64:
		v.totalEject = n
	case int32:
		v.totalEject = int64(n)
	}
	if _, ok := d[vaultKeyRewarded]; ok {
		v.rewarded = readVaultIDs(d[vaultKeyRewarded])
	}
	if l, ok := d[vaultKeyToEject].([]any); ok {
		v.toEject = v.toEject[:0]
		for _, e := range l {
			if m, ok := e.(map[string]any); ok {
				if it := v.s.loadedItem(m); !it.Empty() {
					v.toEject = append(v.toEject, it)
				}
			}
		}
	}
}

// readVaultIDs reads a list of unique IDs.
func readVaultIDs(v any) []int64 {
	l, _ := v.([]any)
	var out []int64
	for _, e := range l {
		if id, ok := e.(int64); ok {
			out = append(out, id)
		}
	}
	return out
}

// vaultIDList is ids as a saved list.
func vaultIDList(ids []int64) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}

// KeepBlockEntity keeps the vault through its changes of state.
func (v *Vault) KeepBlockEntity(block uint32) bool {
	return v.s.reg.Blocks.Name(block) == blockname.Vault
}

// configData is the vault's config as BDS saves it: the key only when set.
func (v *Vault) configData() map[string]any {
	c := map[string]any{
		vaultKeyLootTable:    v.lootTable,
		vaultKeyActivation:   v.activation,
		vaultKeyDeactivation: v.deactivation,
		vaultKeyDisplayLoot:  v.displayLoot,
	}
	if !v.key.Empty() {
		c[vaultKeyKeyItem] = v.key.NBT(0, false)
	}
	return c
}

// saveData is the vault's data as BDS saves it: the shown item only when there is one,
// the ejection count only above 0; the connected players are not saved.
func (v *Vault) saveData() map[string]any {
	eject := make([]any, len(v.toEject))
	for i, it := range v.toEject {
		eject[i] = it.NBT(0, false)
	}
	d := map[string]any{
		vaultKeyResumesAt: v.resumeAt,
		vaultKeyToEject:   eject,
		vaultKeyRewarded:  vaultIDList(v.rewarded),
	}
	if !v.display.Empty() {
		d[vaultKeyDisplayItem] = v.display.NBT(0, false)
	}
	if v.totalEject > 0 {
		d[vaultKeyTotalEject] = v.totalEject
	}
	return d
}

// SaveData is the vault as BDS saves it: its config and data.
func (v *Vault) SaveData(pos cube.Pos) map[string]any {
	data := maps.Clone(v.saved)
	if data == nil {
		data = map[string]any{nbtkey.IsMovable: uint8(1)}
	}
	data[nbtkey.ID] = nbtkey.BlockEntityVault
	data[nbtkey.X], data[nbtkey.Y], data[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	data[vaultKeyConfig] = v.configData()
	data[vaultKeyData] = v.saveData()
	return data
}

// NetworkData is what clients get, as BDS sends it: the shown item (only when there is
// one), the connected players and the connected particle range.
func (v *Vault) NetworkData(pos cube.Pos) map[string]any {
	data := map[string]any{
		nbtkey.ID: nbtkey.BlockEntityVault,
		nbtkey.X:  int32(pos[0]), nbtkey.Y: int32(pos[1]), nbtkey.Z: int32(pos[2]), //nolint:gosec // block coordinates fit int32
		nbtkey.IsMovable:      uint8(1),
		vaultKeyConnected:     vaultIDList(v.connected),
		vaultKeyParticleRange: vaultParticleRange,
	}
	if !v.display.Empty() {
		data[vaultKeyDisplayItem] = v.display.ShownNBT()
	}
	return data
}

// vaultState is the vault block's vault_state as a number.
func (s *Host) vaultState(block uint32) int32 {
	name, _ := s.reg.Blocks.States(block)[statename.VaultState].(string)
	for st := vaultInactive; st <= vaultEjecting; st++ {
		if vaultStateName(st) == name {
			return st
		}
	}
	return vaultInactive
}

// configured reports a key and a loot table set, which opening and the display need.
func (v *Vault) configured() bool { return !v.key.Empty() && v.lootTable != "" }

// TickBlockEntity is BDS's server tick of the vault.
func (v *Vault) TickBlockEntity(r *world.Region, pos cube.Pos) {
	block, ok := r.Block(pos, 0)
	if !ok || v.s.reg.Blocks.Name(block) != blockname.Vault {
		return
	}
	state := v.s.vaultState(block)
	now := r.CurrentTick()
	if state == vaultActive && now%vaultDisplayInterval == 0 {
		v.pickDisplay(r, pos)
	}
	if now < v.resumeAt {
		return
	}
	next := state
	switch state {
	case vaultInactive, vaultActive:
		reach := v.activation
		if state == vaultActive {
			reach = v.deactivation
		}
		next = v.checkPlayers(r, pos, reach)
	case vaultUnlocking:
		next = vaultEjecting
	case vaultEjecting:
		if len(v.toEject) == 0 {
			v.totalEject = 0
			next = v.checkPlayers(r, pos, v.deactivation)
		} else {
			v.ejectNext(r, pos)
		}
	}
	v.resumeAt = now + vaultCheckInterval
	if next != state {
		v.setState(r, pos, block, state, next)
	}
	r.SaveBlockEntity(pos)
}

// checkPlayers recomputes the connected players within reach and is the state they give:
// active with any, else inactive. Clients are told when the list changes.
func (v *Vault) checkPlayers(r *world.Region, pos cube.Pos, reach float32) int32 {
	v.found = v.findPlayers(r, blockCenter(pos), reach, v.found[:0])
	slices.Sort(v.found)
	if !sameIDs(v.found, v.connected) {
		v.connected, v.found = v.found, v.connected
		r.SendBlockEntity(pos)
	}
	if len(v.connected) > 0 {
		return vaultActive
	}
	return vaultInactive
}

// findPlayers appends to dst the players within reach of centre: alive, not spectating and
// not yet rewarded. Creative players count.
func (v *Vault) findPlayers(r *world.Region, centre mgl32.Vec3, reach float32, dst []int64) []int64 {
	limit := reach * reach
	sc := v.s.scratch()
	defer sc.done()
	sc.list = r.AppendPlayers(sc.list)
	for _, e := range sc.list {
		p, ok := e.Owner().(*Player)
		if !ok || p.entity == nil || p.dead() || p.spectating() || v.wasRewarded(e.UniqueID()) {
			continue
		}
		if e.Position().Sub(centre).LenSqr() <= limit {
			dst = append(dst, e.UniqueID())
		}
	}
	return dst
}

// sameIDs reports two ID lists equal in order.
func sameIDs(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// wasRewarded reports a player who already opened the vault.
func (v *Vault) wasRewarded(id int64) bool {
	for _, r := range v.rewarded {
		if r == id {
			return true
		}
	}
	return false
}

// addRewarded records a player who opened the vault, dropping the oldest past 128.
func (v *Vault) addRewarded(id int64) {
	v.rewarded = append(v.rewarded, id)
	if over := len(v.rewarded) - vaultMaxRewarded; over > 0 {
		v.rewarded = append(v.rewarded[:0], v.rewarded[over:]...)
	}
}

// setState sets the block's vault_state and runs the change's effects; block is its block
// now and from the state it leaves.
func (v *Vault) setState(r *world.Region, pos cube.Pos, block uint32, from, to int32) {
	if next := v.s.withState(block, statename.VaultState, vaultStateName(to)); next != block {
		r.SetBlock(pos, 0, next)
	}
	if from == vaultEjecting {
		v.sound(r, pos, blockVec(pos), packet.SoundEventVaultCloseShutter, -1)
	}
	switch to {
	case vaultInactive:
		v.setDisplay(r, pos, ItemStack{})
		levelEvent(r, pos, blockVec(pos), packet.LevelEventAnimationVaultDeactivate, 0)
	case vaultActive:
		if v.display.Empty() {
			v.pickDisplay(r, pos)
		}
		levelEvent(r, pos, blockVec(pos), packet.LevelEventAnimationVaultActivate, 0)
	case vaultUnlocking:
		v.sound(r, pos, blockVec(pos), packet.SoundEventVaultInsertItem, -1)
	case vaultEjecting:
		v.sound(r, pos, blockVec(pos), packet.SoundEventVaultOpenShutter, -1)
	}
}

// sound plays a vault sound at at, near the vault at pos, with data extra (-1 for none).
func (v *Vault) sound(r *world.Region, pos cube.Pos, at mgl32.Vec3, name string, extra int32) {
	playSound(r, pos, soundEvent{name: name, pos: at, extra: extra}, nil)
}

// setDisplay sets the shown item, telling clients when it changes.
func (v *Vault) setDisplay(r *world.Region, pos cube.Pos, it ItemStack) {
	if it.Empty() && v.display.Empty() || it.StacksWith(v.display) && it.Count == v.display.Count {
		return
	}
	v.display = it
	r.SendBlockEntity(pos)
}

// pickDisplay shows one stack of a roll of the display table (the loot table when none is
// set), with the level random, no luck and no player; none without a config or with an
// empty roll.
func (v *Vault) pickDisplay(r *world.Region, pos cube.Pos) {
	var it ItemStack
	if v.configured() {
		table := v.displayLoot
		if table == "" {
			table = v.lootTable
		}
		rnd := lootRandom{}
		c := &loot.EntityContext{Random: rnd, Difficulty: v.s.Difficulty()}
		if items := v.roll(table, c); len(items) > 0 {
			it = items[rnd.Intn(int32(len(items)))] //nolint:gosec // a loot roll's stacks
		}
	}
	v.setDisplay(r, pos, it)
}

// roll is one roll of table as stacks; nil without loot tables loaded.
func (v *Vault) roll(table string, c *loot.EntityContext) []ItemStack {
	s := v.s
	if s.entityLoot == nil || !s.entityLoot.Has(table) {
		return nil
	}
	v.drops = s.entityLoot.Roll(table, c, v.drops[:0])
	var out []ItemStack
	for _, d := range v.drops {
		out = append(out, s.lootStacks(d)...)
	}
	return out
}

// ejectNext throws out the last item left, with the eject sound telling the progress, and
// shows the next one.
func (v *Vault) ejectNext(r *world.Region, pos cube.Pos) {
	it, progress := v.popEject()
	at := blockVec(pos).Add(mgl32.Vec3{0.5, vaultEjectUp, 0.5})
	rnd := lootRandom{}
	// BDS draws a speed first and multiplies it away on every axis; the draw is kept so the
	// spread draws that follow come from the same point in the random stream.
	_ = rnd.Float()
	vel := mgl32.Vec3{
		(rnd.Float() - rnd.Float()) * vaultEjectSpread,
		(rnd.Float()-rnd.Float())*vaultEjectSpread + vaultEjectLift,
		(rnd.Float() - rnd.Float()) * vaultEjectSpread,
	}
	v.s.spawnItemFor(r, it, at, vel, 0, 0)
	v.sound(r, pos, blockVec(pos).Add(mgl32.Vec3{0.5, vaultEjectSoundUp, 0.5}), packet.SoundEventVaultEjectItem, int32(progress*vaultProgressScale))
	next := ItemStack{}
	if n := len(v.toEject); n > 0 {
		next = v.toEject[n-1]
	}
	v.setDisplay(r, pos, next)
	levelEvent(r, pos, blockVec(pos), packet.LevelEventAnimationVaultEjectItem, 0)
}

// popEject takes the last item to throw out and the progress, from the count before the
// take: 1 - (left - 1) / (total - 1), so 0 for the first item and 1 for the last (1 when
// the roll gave one item).
func (v *Vault) popEject() (ItemStack, float32) {
	n := len(v.toEject)
	if n == 0 {
		return ItemStack{}, 1
	}
	it := v.toEject[n-1]
	v.toEject = v.toEject[:n-1]
	progress := float32(1)
	if v.totalEject > 1 {
		progress = 1 - float32(n-1)/float32(v.totalEject-1)
	}
	return it, progress
}

// vaultLootSeed is the seed of a key's loot roll, as BDS builds it: a Xoroshiro128++ from the
// world seed forks a factory, the MD5 of "minecraft:vault_loot" picks a generator from it, its
// next two outputs XORed with the player's unique ID seed a second generator, that one forks a
// second factory, the block position picks a generator from that, and the low 32 bits of its
// first output are the Mersenne Twister seed. One player always gets the same roll from one
// vault.
func vaultLootSeed(worldSeed int64, pos cube.Pos, player int64) uint32 {
	world := wgrand.NewXoroshiro(wgrand.Seed128(worldSeed))
	named := world.Fork().FromHash(vaultLootSalt)
	id := uint64(player) //nolint:gosec // the ID's bits
	perPlayer := wgrand.NewXoroshiro(named.Uint64()^id, named.Uint64()^id)
	at := perPlayer.Fork().At(int32(pos[0]), int32(pos[1]), int32(pos[2])) //nolint:gosec // block coordinates fit
	return uint32(at.Uint64())                                             //nolint:gosec // truncated to the MT seed size
}

// keyFits reports held as the vault's key: the same item and aux, at least the key's count.
func (v *Vault) keyFits(held ItemStack) bool {
	return !held.Empty() && held.Name == v.key.Name && held.Meta == v.key.Meta && held.Count >= v.key.Count
}

// open starts the unlocking for a player whose key fitted, with roll as the reward: false
// (nothing changes) for an empty roll.
func (v *Vault) open(id, now int64, roll []ItemStack) bool {
	if len(roll) == 0 {
		return false
	}
	v.toEject = roll
	v.totalEject = int64(len(roll))
	v.display = roll[len(roll)-1]
	v.resumeAt = now + vaultUnlockTicks
	v.addRewarded(id)
	return true
}

// VaultAt returns the vault block entity at pos, if there is one.
func VaultAt(r *world.Region, pos cube.Pos) (*Vault, bool) {
	be, ok := r.BlockEntity(pos)
	if !ok {
		return nil, false
	}
	v, ok := be.(*Vault)
	return v, ok
}

// useVault is a click on a vault: only an active vault and a held item take it. The right
// key from a player not yet rewarded opens it when the roll gives something. A wrong key or
// too few plays the fail sound, a rewarded player the reject sound, both throttled.
func (p *Player) useVault(r *world.Region, u *BlockUse) bool {
	held := p.inventory.Held()
	if held.Empty() || p.s.vaultState(u.Block) != vaultActive {
		return false
	}
	v, ok := VaultAt(r, u.Pos)
	if !ok || !v.configured() {
		return false
	}
	now := r.CurrentTick()
	id := p.entity.UniqueID()
	if fits := v.keyFits(held); !fits || v.wasRewarded(id) {
		name := packet.SoundEventVaultRejectRewardedPlayer
		if !fits {
			name = packet.SoundEventVaultInsertItemFail
		}
		if v.rejectAllowed(now) {
			v.sound(r, u.Pos, blockVec(u.Pos), name, -1)
		}
		return true
	}
	// The player is the roll's entity: their luck counts.
	c := &loot.EntityContext{
		Random:     containerLootRandom{wgrand.NewMT(vaultLootSeed(p.s.level.Seed, u.Pos, id))},
		Difficulty: p.s.Difficulty(),
		Luck:       p.attributes.get(attrLuck),
	}
	if !v.open(id, now, v.roll(v.lootTable, c)) {
		return true
	}
	if it, ok := p.s.reg.Items.ByName(held.Name); ok {
		p.sendFact(&protocol.ItemUsedEvent{ItemID: it.ID, ItemAux: int32(held.Meta), UseMethod: useMethodOpenedVault, UseCount: int32(v.key.Count)})
	}
	if !p.creative() {
		p.useHeldCount(v.key.Count)
	}
	v.setState(r, u.Pos, u.Block, vaultActive, vaultUnlocking)
	r.SendBlockEntity(u.Pos)
	return true
}

// rejectAllowed reports a reject sound may play at now: 15 ticks past the stored time,
// which it then sets to now + 15.
func (v *Vault) rejectAllowed(now int64) bool {
	if now < v.rejectAt+vaultRejectDelay {
		return false
	}
	v.rejectAt = now + vaultRejectDelay
	return true
}

// useHeldCount takes n items from the held stack and tells the client.
func (p *Player) useHeldCount(n uint8) {
	inv := &p.inventory
	s := &inv.main[inv.held]
	s.Count -= min(s.Count, n)
	if s.Count == 0 {
		*s = ItemStack{}
	}
	p.sendHeld()
	p.sendEquipment()
	p.flush()
}
