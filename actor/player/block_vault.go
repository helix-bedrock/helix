package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/vault"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	wgrand "github.com/helix-bedrock/worldgen/rand"
)

// Vault is a vault's block entity (BDS's "Vault"): its players, loot rolls and sounds. What it does
// when, and how it is saved, is block/vault. Runs: owner of its chunk.
type Vault struct {
	// s is the server.
	s *Host
	// rules is its state and what it does when.
	rules vault.Vault
	// found is the buffer a player check fills.
	found []int64
	// drops is the buffer loot rolls are made in.
	drops []loot.Drop
}

// newVault is a vault with BDS's defaults.
func (s *Host) newVault() *Vault { return &Vault{s: s, rules: vault.New()} }

// loadVault reads a saved vault.
func (s *Host) loadVault(saved map[string]any) *Vault {
	return &Vault{s: s, rules: vault.Load(saved, s.loadedItem)}
}

// KeepBlockEntity keeps the vault through its changes of state.
func (v *Vault) KeepBlockEntity(block uint32) bool {
	return v.s.reg.Blocks.Name(block) == blockname.Vault
}

// SaveData is the vault as BDS saves it: its config and data.
func (v *Vault) SaveData(pos cube.Pos) map[string]any { return v.rules.Save(pos) }

// NetworkData is what clients get: the shown item, the connected players and the connected
// particle range.
func (v *Vault) NetworkData(pos cube.Pos) map[string]any { return v.rules.Network(pos) }

// vaultState is what the vault block is doing.
func (s *Host) vaultState(block uint32) vault.State {
	name, _ := s.reg.Blocks.States(block)[statename.VaultState].(string)
	return vault.StateOf(name)
}

// TickBlockEntity is BDS's server tick of the vault.
func (v *Vault) TickBlockEntity(r *world.Region, pos cube.Pos) {
	block, ok := r.Block(pos, 0)
	if !ok || v.s.reg.Blocks.Name(block) != blockname.Vault {
		return
	}
	state := v.s.vaultState(block)
	now := r.CurrentTick()
	if vault.DisplayDue(state, now) {
		v.pickDisplay(r, pos)
	}
	if !v.rules.Due(now) {
		return
	}
	next := state
	switch v.rules.Update(state, now) {
	case vault.Look:
		next = v.checkPlayers(r, pos, v.rules.Reach(state))
	case vault.OpenShutter:
		next = vault.Ejecting
	case vault.Throw:
		v.ejectNext(r, pos)
	}
	if next != state {
		v.setState(r, pos, block, state, next)
	}
	r.SaveBlockEntity(pos)
}

// checkPlayers recomputes the connected players within reach and is the state they give:
// active with any, else inactive. Clients are told when the list changes.
func (v *Vault) checkPlayers(r *world.Region, pos cube.Pos, reach float32) vault.State {
	v.found = v.findPlayers(r, blockCenter(pos), reach, v.found[:0])
	state, changed := v.rules.Connect(v.found)
	if changed {
		r.SendBlockEntity(pos)
	}
	return state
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
		if !ok || p.entity == nil || p.dead() || p.spectating() || v.rules.Rewarded(e.UniqueID()) {
			continue
		}
		if e.Position().Sub(centre).LenSqr() <= limit {
			dst = append(dst, e.UniqueID())
		}
	}
	return dst
}

// setState sets the block's vault_state and runs the change's effects; block is its block
// now and from the state it leaves.
func (v *Vault) setState(r *world.Region, pos cube.Pos, block uint32, from, to vault.State) {
	if next := v.s.withState(block, statename.VaultState, to.Value()); next != block {
		r.SetBlock(pos, 0, next)
	}
	if from == vault.Ejecting {
		v.sound(r, pos, blockVec(pos), packet.SoundEventVaultCloseShutter, -1)
	}
	switch to {
	case vault.Inactive:
		v.setDisplay(r, pos, ItemStack{})
		levelEvent(r, pos, blockVec(pos), packet.LevelEventAnimationVaultDeactivate, 0)
	case vault.Active:
		if v.rules.Display().Empty() {
			v.pickDisplay(r, pos)
		}
		levelEvent(r, pos, blockVec(pos), packet.LevelEventAnimationVaultActivate, 0)
	case vault.Unlocking:
		v.sound(r, pos, blockVec(pos), packet.SoundEventVaultInsertItem, -1)
	case vault.Ejecting:
		v.sound(r, pos, blockVec(pos), packet.SoundEventVaultOpenShutter, -1)
	}
}

// sound plays a vault sound at at, near the vault at pos, with data extra (-1 for none).
func (v *Vault) sound(r *world.Region, pos cube.Pos, at mgl32.Vec3, name string, extra int32) {
	playSound(r, pos, soundEvent{name: name, pos: at, extra: extra}, nil)
}

// setDisplay sets the shown item, telling clients when it changes.
func (v *Vault) setDisplay(r *world.Region, pos cube.Pos, it ItemStack) {
	if v.rules.SetDisplay(it) {
		r.SendBlockEntity(pos)
	}
}

// pickDisplay shows one stack of a roll of the display table (the loot table when none is
// set), with the level random, no luck and no player; none without a config or with an
// empty roll.
func (v *Vault) pickDisplay(r *world.Region, pos cube.Pos) {
	var it ItemStack
	if v.rules.Configured() {
		rnd := rolls{r.Rand()}
		c := v.s.lootContext(rnd)
		if items := v.roll(v.rules.DisplayTable(), c); len(items) > 0 {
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
	it, next, progress := v.rules.Eject()
	at := blockVec(pos).Add(mgl32.Vec3{0.5, vault.EjectUp, 0.5})
	v.s.spawnItemFor(r, it, at, vault.EjectVelocity(rolls{r.Rand()}), 0, 0)
	v.sound(r, pos, blockVec(pos).Add(mgl32.Vec3{0.5, vault.EjectSoundUp, 0.5}), packet.SoundEventVaultEjectItem, int32(progress*vault.ProgressScale))
	v.setDisplay(r, pos, next)
	levelEvent(r, pos, blockVec(pos), packet.LevelEventAnimationVaultEjectItem, 0)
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
	if held.Empty() || p.s.vaultState(u.Block) != vault.Active {
		return false
	}
	v, ok := VaultAt(r, u.Pos)
	if !ok || !v.rules.Configured() {
		return false
	}
	now := r.CurrentTick()
	id := p.entity.UniqueID()
	if fits := v.rules.KeyFits(held); !fits || v.rules.Rewarded(id) {
		name := packet.SoundEventVaultRejectRewardedPlayer
		if !fits {
			name = packet.SoundEventVaultInsertItemFail
		}
		if v.rules.RejectAllowed(now) {
			v.sound(r, u.Pos, blockVec(u.Pos), name, -1)
		}
		return true
	}
	// The player is the roll's entity: their luck counts.
	c := p.s.lootContext(containerLootRandom{wgrand.NewMT(vault.LootSeed(p.s.level.Seed, u.Pos, id))})
	c.Luck = p.attributes.get(attrLuck)
	if !v.rules.Open(id, now, v.roll(v.rules.LootTable(), c)) {
		return true
	}
	if it, ok := p.s.reg.Items.ByName(held.Name); ok {
		p.sendFact(&protocol.ItemUsedEvent{ItemID: it.ID, ItemAux: int32(held.Meta), UseMethod: useMethodOpenedVault, UseCount: int32(v.rules.Key().Count)})
	}
	if !p.creative() {
		p.useHeldCount(v.rules.Key().Count)
	}
	v.setState(r, u.Pos, u.Block, vault.Active, vault.Unlocking)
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
