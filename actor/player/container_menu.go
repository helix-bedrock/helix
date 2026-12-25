package player

import (
	"sync/atomic"

	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"

	"github.com/helix-bedrock/helix-data/blockname"
)

// Menus are container windows no block holds, for plugins' shops, kits and settings. The
// client opens a container's screen only at a block it has, so the player is shown a
// stand-in (a chest, two paired chests, a hopper or a dispenser, named as the menu) above its
// head while the menu is open, and the world's blocks there again once it closes. A double
// chest's window opens a few ticks after its stand-ins, once the client has paired them.

// MenuKind is the screen a menu shows.
type MenuKind uint8

// The kinds of menu.
const (
	// MenuChest is a chest's 27 slots.
	MenuChest MenuKind = iota
	// MenuDoubleChest is a double chest's 54.
	MenuDoubleChest
	// MenuHopper is a hopper's 5.
	MenuHopper
	// MenuDispenser is a dispenser's 9.
	MenuDispenser
)

// The menus' numbers.
const (
	// menuAbove is how far above the block of the player's eyes the stand-in goes.
	menuAbove = 2
	// menuPairTicks is how long a double chest's window waits for the client to pair its
	// stand-ins.
	menuPairTicks = 3
)

// size is how many slots the kind has.
func (k MenuKind) size() int {
	switch k {
	case MenuDoubleChest:
		return 2 * chestSize
	case MenuHopper:
		return 5
	case MenuDispenser:
		return 9
	}
	return chestSize
}

// halves is how many stand-in blocks the kind shows.
func (k MenuKind) halves() int {
	if k == MenuDoubleChest {
		return 2
	}
	return 1
}

// container is the kind of container the menu's slots are.
func (k MenuKind) container() ContainerKind {
	switch k {
	case MenuHopper:
		return ContainerHopper
	case MenuDispenser:
		return ContainerDispenser
	}
	return ContainerChest
}

// window is the screen the client is told to open.
func (k MenuKind) window() byte {
	switch k {
	case MenuHopper:
		return byte(protocol.ContainerTypeHopper)
	case MenuDispenser:
		return byte(protocol.ContainerTypeDispenser)
	}
	return byte(protocol.ContainerTypeContainer)
}

// stand is the stand-in block's name and its block entity's ID.
func (k MenuKind) stand() (block, entity string) {
	switch k {
	case MenuHopper:
		return blockname.Hopper, nbtkey.BlockEntityHopper
	case MenuDispenser:
		return blockname.Dispenser, nbtkey.BlockEntityDispenser
	}
	return blockname.Chest, nbtkey.BlockEntityChest
}

// Menu is a container window no block holds: slots a plugin fills, shown to one player at a
// time. ContainerItemEvent hears each change the player asks for in its slots, with Menu
// set: cancel it to keep the slots as they are, as for a button, or let it through to let
// the player take and put items. ContainerCloseEvent hears it close, with Menu set. Change
// its slots on the region of the player who has it open, or anywhere while no one has.
type Menu struct {
	s     *Host
	kind  MenuKind
	title string
	inv   *Inventory
	// viewer is the player who has it open, nil for none.
	viewer atomic.Pointer[Player]
	// at is where its stand-ins are shown, the lead's first.
	at [2]cube.Pos
}

// NewMenu makes an empty menu of kind with title, shown at the top of its window (the
// kind's own name when empty). Runs: anywhere.
func (s *Host) NewMenu(kind MenuKind, title string) *Menu {
	if kind > MenuDispenser {
		kind = MenuChest
	}
	m := &Menu{s: s, kind: kind, title: title}
	slots := make([]ItemStack, kind.size())
	parts := [2][]ItemStack{slots}
	if kind == MenuDoubleChest {
		parts = [2][]ItemStack{slots[:chestSize], slots[chestSize:]}
	}
	m.inv = container.New(inventoryConfig{Server: slotServer{s}, Kind: kind.container(), Slots: parts, Holder: menuHolder{m}})
	return m
}

// Kind is the menu's screen.
func (m *Menu) Kind() MenuKind { return m.kind }

// Title is the name shown at the top of its window.
func (m *Menu) Title() string { return m.title }

// Inventory is the menu's slots.
func (m *Menu) Inventory() *Inventory { return m.inv }

// Viewer is the player who has the menu open, nil for none. Runs: anywhere.
func (m *Menu) Viewer() *Player { return m.viewer.Load() }

// menuHolder shows a menu's slots to the player who has it open.
type menuHolder struct{ m *Menu }

func (h menuHolder) Viewers() []*Player {
	if p := h.m.viewer.Load(); p != nil {
		return []*Player{p}
	}
	return nil
}

func (menuHolder) Changed(int) {}

// OpenMenu opens m for the player, firing no ContainerOpenEvent: false if the player is not in
// the world or has a window open, or someone else has m open. Close it with CloseWindow.
// Runs: the player's region.
func (p *Player) OpenMenu(m *Menu) bool {
	if m == nil || p.entity == nil || p.window.open {
		return false
	}
	r := p.entity.Region()
	if r == nil || !m.viewer.CompareAndSwap(nil, p) {
		return false
	}
	m.at = p.menuSpot(r)
	p.showStandIns(m)
	o := windowOpening{kind: m.inv.Kind(), window: m.kind.window(), pos: m.at[0], entity: -1, inv: m.inv}
	if m.kind == MenuDoubleChest {
		// The client pairs the stand-ins on its own ticks: the window opens on the player's
		// tick once they have had the time (tickMenu).
		p.openWindowState(r, &o)
		p.window.menu, p.window.menuOpenIn = m, menuPairTicks
		p.flush()
		return true
	}
	p.showWindow(r, &o)
	p.window.menu = m
	return true
}

// menuSpot is where a menu's stand-ins go: above the player's head, or under its feet at the
// top of the world.
func (p *Player) menuSpot(r *world.Region) [2]cube.Pos {
	eyes := world.BlockAt(p.entity.Position())
	at := eyes.Add(cube.Pos{0, menuAbove, 0})
	if top := r.Dimension().Range()[1]; at[1] > top {
		at[1] = eyes[1] - menuAbove - 1
	}
	return [2]cube.Pos{at, at.Side(cube.FaceEast)}
}

// showStandIns shows the player m's stand-in blocks, named and, for a double chest, paired.
func (p *Player) showStandIns(m *Menu) {
	name, id := m.kind.stand()
	block, ok := p.s.reg.Blocks.Block(name)
	if !ok {
		return
	}
	hash := p.s.reg.Blocks.Hash(block)
	for i := range m.kind.halves() {
		pos := m.at[i]
		data := map[string]any{nbtkey.ID: id, nbtkey.IsMovable: uint8(0)}
		data[nbtkey.X], data[nbtkey.Y], data[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
		if m.title != "" {
			data[nbtkey.CustomName] = m.title
		}
		if m.kind == MenuDoubleChest {
			other := m.at[1-i]
			data[nbtkey.PairLead] = nbtnum.Bool(i == 0)
			data[nbtkey.PairX], data[nbtkey.PairZ] = int32(other[0]), int32(other[2]) //nolint:gosec // block coordinates fit int32
		}
		p.send(&packet.UpdateBlock{Position: blockPos(pos), NewBlockRuntimeID: hash, Flags: world.UpdateBlockFlags},
			&packet.BlockActorData{Position: blockPos(pos), NBTData: data})
	}
}

// tickMenu opens a double chest's window once the client has had the time to pair its
// stand-ins. Runs: the player's region, once a tick.
func (p *Player) tickMenu() {
	w := &p.window
	if w.menu == nil || w.menuOpenIn == 0 {
		return
	}
	if w.menuOpenIn--; w.menuOpenIn > 0 {
		return
	}
	p.send(&packet.ContainerOpen{WindowID: w.id, ContainerType: w.window, ContainerPosition: blockPos(w.pos), ContainerEntityUniqueID: -1})
	w.inv.SendAll(p, false)
	p.flush()
}

// leaveMenu forgets m once its window closed: the player is shown the world's blocks where
// the stand-ins were, with r, and m is free to open again.
func (p *Player) leaveMenu(r *world.Region, m *Menu) {
	if r != nil {
		for i := range m.kind.halves() {
			if _, ok := r.Block(m.at[i], 0); ok {
				p.sendBlock(r, m.at[i])
			}
		}
	}
	m.viewer.CompareAndSwap(p, nil)
}
