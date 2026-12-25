package player

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/helix-bedrock/helix/debug/view"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/world/cube"
)

// Saved NBT (/nbt, like /data get): the saved data of what the player looks at, holds or is,
// encoded exactly as the world writes it to disk, so what is shown is the save itself, not a
// rebuilt subset of it.

// What SavedNBT reads.
const (
	// NBTLook is the first entity or block entity the player's look meets (lookAt).
	NBTLook = ""
	// NBTHand is the item in the player's hand.
	NBTHand = "hand"
	// NBTBlock is the block entity the player looks at, even with an entity in front of it.
	NBTBlock = "block"
	// NBTSelf is the player's own saved data.
	NBTSelf = "self"
)

// nbtReach is how far SavedNBT's look reaches, in blocks.
const nbtReach = 16

// SavedNBT is the saved data of what target names (NBTLook, NBTHand, NBTBlock or NBTSelf),
// encoded as the world saves it (little-endian NBT, the disk encoding), and a short label of
// what it is ("Zombie #-12", "Chest at 1, 64, 2"). It returns an error when there is nothing
// to read: nothing looked at, an empty hand, an entity that is not saved. Runs: the player's
// region.
func (p *Player) SavedNBT(target string) ([]byte, string, error) {
	if p.entity == nil {
		return nil, "", errors.New("you are not in a world")
	}
	r := p.entity.Region()
	if r == nil {
		return nil, "", errors.New("your region is not reachable")
	}
	var (
		data  map[string]any
		label string
	)
	switch target {
	case NBTSelf:
		data, label = p.saveCopy(p.entity.Position(), p.entity.Rotation()), "Player "+p.name
	case NBTHand:
		held := p.Held()
		if held.Empty() {
			return nil, "", errors.New("your hand is empty")
		}
		data, label = held.NBT(0, false), "Held item"
	case NBTBlock:
		pos, b, _, ok := p.s.lookBlock(r, p.entity.Position(), p.entity.Rotation().Direction(), nbtReach)
		if !ok {
			return nil, "", errors.New("you are not looking at a block")
		}
		if data, label = p.blockEntityNBT(r, pos, b); data == nil {
			return nil, "", errors.New("the block you look at has no block entity")
		}
	case NBTLook:
		var hit lookHit
		hit, _ = p.lookAt(r, nbtReach, nil)
		switch {
		case hit.entity != nil:
			var err error
			if data, label, err = entityNBT(hit.entity); err != nil {
				return nil, "", err
			}
		case hit.isBlock:
			if data, label = p.blockEntityNBT(r, hit.pos, hit.block); data == nil {
				return nil, "", errors.New("the block you look at has no block entity")
			}
		default:
			return nil, "", errors.New("you are not looking at an entity or a block entity")
		}
	default:
		return nil, "", fmt.Errorf("unknown target %q", target)
	}
	raw, err := nbt.MarshalEncoding(data, nbt.LittleEndian)
	if err != nil {
		return nil, "", fmt.Errorf("encode %s: %w", label, err)
	}
	return raw, label, nil
}

// blockEntityNBT is the save of the block entity at pos, whose block is b, and its label; nil
// for a block without one.
func (p *Player) blockEntityNBT(r *world.Region, pos cube.Pos, b uint32) (map[string]any, string) {
	be, ok := r.BlockEntity(pos)
	if !ok {
		return nil, ""
	}
	label := view.Title(p.s.reg.Blocks.Name(b)) + " at " + strconv.Itoa(pos[0]) + ", " + strconv.Itoa(pos[1]) + ", " + strconv.Itoa(pos[2])
	return be.SaveData(pos), label
}

// entityNBT is an entity's save, as its chunk would save it now, and its label. Another
// player is not saved with a chunk: its own saved data is shown instead.
func entityNBT(e *world.Entity) (map[string]any, string, error) {
	label := "Entity #" + strconv.FormatInt(e.UniqueID(), 10)
	if o, ok := e.Owner().(*Player); ok {
		return o.saveCopy(e.Position(), e.Rotation()), "Player " + o.name, nil
	}
	if id := entityTypeID(e.Owner()); id != "" {
		label = view.Title(id) + " #" + strconv.FormatInt(e.UniqueID(), 10)
	}
	saved, ok := e.Saved()
	if !ok || saved.Data == nil {
		return nil, "", errors.New(label + " is not saved")
	}
	return saved.Data, label, nil
}
