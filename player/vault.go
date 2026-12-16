package player

import (
	"maps"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// Vaults, as BDS (helix-memory research note "vault"). The block's vault_state runs
// inactive, active, unlocking, ejecting; its ominous flag only picks the look and, through
// the trial chamber template, the key and loot table. Each tick:
//
//   - Every 20 ticks while active the shown item is a random item of the loot table.
//   - Nothing more happens before the saved resume tick. Inactive and active look for
//     players (not spectating, not yet rewarded, creative counts) within 4 (inactive) or
//     4.5 (active) blocks of the centre every 20 ticks: any found makes it active.
//   - A player using the right key on an active vault rolls the loot table: a non-empty
//     roll takes the key (not in creative), unlocks for 14 ticks, then one item is thrown
//     out every 20 ticks, last first; 20 ticks after the last it looks for players again.
//   - A wrong key, too few keys or an already rewarded player plays the reject sound, at
//     most once per 15 ticks. Up to 128 rewarded players are kept, the oldest dropped.
//
// Not checked against BDS (the research note read these in an older build only): every
// number above in 1.26.70, the outer saved tag names (config, shared_data, server_data),
// the phase of the 20-tick display cycle (game tick divisible by 20 here), how a display
// item is picked from the table (one random item of one roll here), the loot roll's luck,
// the thrown item's velocity, the level event positions (the block's corner here), which
// player position is measured (the feet here) and which fields clients get (config and
// shared data here).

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
	// vaultRejectInterval is the least ticks between two reject sounds.
	vaultRejectInterval = 15
	// vaultMaxRewarded is how many rewarded players a vault keeps; the oldest goes first.
	vaultMaxRewarded = 128
	// vaultDefaultLoot is the loot table a vault starts with.
	vaultDefaultLoot = "loot_tables/chests/trial_chambers/reward.json"
	// vaultEjectUp is the height above the block's bottom items are thrown out at.
	vaultEjectUp = 1.2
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

// The saved keys of a vault.
const (
	vaultKeyConfig       = "config"
	vaultKeyKeyItem      = "key_item"
	vaultKeyLootTable    = "loot_table"
	vaultKeyActivation   = "activation_range"
	vaultKeyDeactivation = "deactivation_range"
	vaultKeyShared       = "shared_data"
	vaultKeyDisplayItem  = "display_item"
	vaultKeyConnected    = "connected_players"
	vaultKeyServer       = "server_data"
	vaultKeyResumesAt    = "state_updating_resumes_at"
	vaultKeyToEject      = "items_to_eject"
	vaultKeyRewarded     = "rewarded_players"
	vaultKeyTotalEject   = "total_ejections_needed"
)

// Vault is a vault's block entity (BDS's "Vault"). Runs: owner of its chunk.
type Vault struct {
	// s is the server.
	s *Host
	// key is the item (name, aux and least count) that opens the vault.
	key ItemStack
	// lootTable is the reward table, a Bedrock path; "" for none.
	lootTable string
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
	totalEject int32
	// lastReject is the game tick of the last reject sound; not saved, as in BDS.
	lastReject int64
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
		lastReject:   -vaultRejectInterval,
	}
}

// loadVault reads a saved vault; a trial chamber template's vault gives only its config.
func (s *Host) loadVault(saved map[string]any) *Vault {
	v := s.newVault()
	v.saved = maps.Clone(saved)
	if c, ok := saved[vaultKeyConfig].(map[string]any); ok {
		if m, ok := c[vaultKeyKeyItem].(map[string]any); ok {
			v.key = itemFromNBT(m)
		}
		if lt, ok := c[vaultKeyLootTable].(string); ok {
			v.lootTable = trialLootPath(lt)
		}
		if f, ok := c[vaultKeyActivation].(float32); ok {
			v.activation = f
		}
		if f, ok := c[vaultKeyDeactivation].(float32); ok {
			v.deactivation = f
		}
	}
	if sd, ok := saved[vaultKeyShared].(map[string]any); ok {
		if m, ok := sd[vaultKeyDisplayItem].(map[string]any); ok {
			v.display = s.loadedItem(m)
		}
		v.connected = readVaultIDs(sd[vaultKeyConnected])
	}
	if sv, ok := saved[vaultKeyServer].(map[string]any); ok {
		v.resumeAt, _ = sv[vaultKeyResumesAt].(int64)
		v.totalEject, _ = sv[vaultKeyTotalEject].(int32)
		v.rewarded = readVaultIDs(sv[vaultKeyRewarded])
		l, _ := sv[vaultKeyToEject].([]any)
		for _, e := range l {
			if m, ok := e.(map[string]any); ok {
				if it := s.loadedItem(m); !it.Empty() {
					v.toEject = append(v.toEject, it)
				}
			}
		}
	}
	return v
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

// configData is the vault's config as saved, keeping fields it does not run.
func (v *Vault) configData() map[string]any {
	c, _ := v.saved[vaultKeyConfig].(map[string]any)
	c = maps.Clone(c)
	if c == nil {
		c = map[string]any{}
	}
	c[vaultKeyKeyItem] = v.key.nbt(0, false)
	c[vaultKeyLootTable] = v.lootTable
	c[vaultKeyActivation] = v.activation
	c[vaultKeyDeactivation] = v.deactivation
	return c
}

// sharedData is the part clients get: the shown item and the connected players.
func (v *Vault) sharedData(display map[string]any) map[string]any {
	return map[string]any{vaultKeyDisplayItem: display, vaultKeyConnected: vaultIDList(v.connected)}
}

// SaveData is the vault as BDS saves it.
func (v *Vault) SaveData(pos cube.Pos) map[string]any {
	data := maps.Clone(v.saved)
	if data == nil {
		data = map[string]any{nbtkey.IsMovable: uint8(1)}
	}
	data[nbtkey.ID] = nbtkey.BlockEntityVault
	data[nbtkey.X], data[nbtkey.Y], data[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	data[vaultKeyConfig] = v.configData()
	data[vaultKeyShared] = v.sharedData(v.display.nbt(0, false))
	eject := make([]any, len(v.toEject))
	for i, it := range v.toEject {
		eject[i] = it.nbt(0, false)
	}
	data[vaultKeyServer] = map[string]any{
		vaultKeyResumesAt:  v.resumeAt,
		vaultKeyToEject:    eject,
		vaultKeyRewarded:   vaultIDList(v.rewarded),
		vaultKeyTotalEject: v.totalEject,
	}
	return data
}

// NetworkData is what clients get: the config and the shared data, the item as shown.
func (v *Vault) NetworkData(pos cube.Pos) map[string]any {
	return map[string]any{
		nbtkey.ID: nbtkey.BlockEntityVault,
		nbtkey.X:  int32(pos[0]), nbtkey.Y: int32(pos[1]), nbtkey.Z: int32(pos[2]), //nolint:gosec // block coordinates fit int32
		nbtkey.IsMovable: uint8(1),
		vaultKeyConfig:   v.configData(),
		vaultKeyShared:   v.sharedData(v.display.shownNBT()),
	}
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
		v.sound(r, pos, packet.SoundEventVaultCloseShutter, -1)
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
		v.sound(r, pos, packet.SoundEventVaultInsertItem, -1)
	case vaultEjecting:
		v.sound(r, pos, packet.SoundEventVaultOpenShutter, -1)
	}
}

// sound plays a vault sound at the block's centre with data extra (-1 for none).
func (v *Vault) sound(r *world.Region, pos cube.Pos, name string, extra int32) {
	playSound(r, pos, soundEvent{name: name, pos: blockCenter(pos), extra: extra}, nil)
}

// setDisplay sets the shown item, telling clients when it changes.
func (v *Vault) setDisplay(r *world.Region, pos cube.Pos, it ItemStack) {
	if it.Empty() && v.display.Empty() || it.stacksWith(v.display) && it.Count == v.display.Count {
		return
	}
	v.display = it
	r.SendBlockEntity(pos)
}

// pickDisplay shows a random item of one roll of the loot table; none without a config or
// with an empty roll.
func (v *Vault) pickDisplay(r *world.Region, pos cube.Pos) {
	var it ItemStack
	if v.configured() {
		if items := v.roll(nil); len(items) > 0 {
			it = items[rand.IntN(len(items))] //nolint:gosec // gameplay randomness
		}
	}
	v.setDisplay(r, pos, it)
}

// roll is one roll of the loot table as stacks; nil without loot tables loaded.
func (v *Vault) roll(c *loot.EntityContext) []ItemStack {
	s := v.s
	if s.entityLoot == nil || !s.entityLoot.Has(v.lootTable) {
		return nil
	}
	if c == nil {
		c = &loot.EntityContext{Random: lootRandom{}, Difficulty: s.Difficulty()}
	}
	v.drops = s.entityLoot.Roll(v.lootTable, c, v.drops[:0])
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
	vel := mgl32.Vec3{rand.Float32()*0.2 - 0.1, 0.2, rand.Float32()*0.2 - 0.1} //nolint:gosec // gameplay randomness
	v.s.spawnItemFor(r, it, at, vel, dropPickupDelay, 0)
	v.sound(r, pos, packet.SoundEventVaultEjectItem, int32(progress*vaultProgressScale))
	next := ItemStack{}
	if n := len(v.toEject); n > 0 {
		next = v.toEject[n-1]
	}
	v.setDisplay(r, pos, next)
	levelEvent(r, pos, blockVec(pos), packet.LevelEventAnimationVaultEjectItem, 0)
}

// popEject takes the last item to throw out and the progress after it: 1 less the share
// of the open roll still left.
func (v *Vault) popEject() (ItemStack, float32) {
	n := len(v.toEject)
	if n == 0 {
		return ItemStack{}, 1
	}
	it := v.toEject[n-1]
	v.toEject = v.toEject[:n-1]
	progress := float32(1)
	if v.totalEject > 0 {
		progress = 1 - float32(n-1)/float32(v.totalEject)
	}
	return it, progress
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
	v.totalEject = int32(len(roll)) //nolint:gosec // a loot roll's stacks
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
// key from a player not yet rewarded opens it when the roll gives something; anything else
// plays the reject sound, at most once per 15 ticks.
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
	if !v.keyFits(held) || v.wasRewarded(id) {
		if now-v.lastReject >= vaultRejectInterval {
			v.lastReject = now
			v.sound(r, u.Pos, packet.SoundEventVaultInsertItemFail, -1)
		}
		return true
	}
	c := &loot.EntityContext{Random: lootRandom{}, Difficulty: p.s.Difficulty()}
	if !v.open(id, now, v.roll(c)) {
		return true
	}
	if !p.creative() {
		p.useHeldCount(v.key.Count)
	}
	v.setState(r, u.Pos, u.Block, vaultActive, vaultUnlocking)
	r.SendBlockEntity(u.Pos)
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
