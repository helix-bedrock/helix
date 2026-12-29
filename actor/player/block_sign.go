package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/block/sign"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// Signs and hanging signs as BDS 1.26.60 runs them: who edits one and what using an item on one
// does. What they hold and how they turn is in block/sign.

// noSignEditor is BDS's empty actor ID in LockedForEditingBy.
const noSignEditor int64 = -1

// SignSide is one side of a sign; see sign.Side.
type SignSide = sign.Side

// Sign is what a sign shows on both sides; see sign.Sign.
type Sign = sign.Sign

// signEntity is a sign's or hanging sign's block entity.
type signEntity struct {
	sign.Entity
	// editor is the player who has the sign open, nil for none; BDS keeps its actor ID.
	editor *Player
}

// NetworkData is the save with who has it open, as BDS sends a sign.
func (e *signEntity) NetworkData(pos cube.Pos) map[string]any {
	m := e.SaveData(pos)
	m[nbtkey.LockedForEditingBy] = e.editorID()
	return m
}

// editorID is BDS's LockedForEditingBy: the editor's unique ID, or none.
func (e *signEntity) editorID() int64 {
	if e.editor == nil {
		return noSignEditor
	}
	return e.editor.uniqueID
}

// editing reports whether someone still in the world has the sign open, as BDS looks the
// editor up; an editor who left no longer holds it.
func (e *signEntity) editing() bool {
	if e.editor != nil && (e.editor.entity == nil || e.editor.entity.Region() == nil) {
		e.editor = nil
	}
	return e.editor != nil
}

// placeSign is SignItem's useOn: never on a block's underside; a replaceable block clicked is
// built over with a standing sign; standing on top, else on the side clicked.
func (p *Player) placeSign(r *world.Region, clicked cube.Pos, face int32, held ItemStack) bool {
	f := cube.Face(face)
	if f == cube.FaceDown || !p.inReach(clicked) {
		return false
	}
	blocks := p.s.reg.Blocks
	pair, _ := p.s.game.signs.Placed(held.Name)
	pos := clicked.Side(f)
	placed, _ := blocks.Block(pair.Standing)
	if c, ok := r.Block(clicked, 0); ok && p.s.game.replaceable(p, r, clicked, c, placed) {
		pos, f = clicked, cube.FaceUp
	}
	var state uint32
	var ok bool
	if f == cube.FaceUp {
		state, ok = blocks.StateID(pair.Standing, sign.StandingStates(p.entity.Rotation().Yaw))
	} else {
		state, ok = blocks.StateID(pair.Wall, sign.WallStates(f))
	}
	if !ok {
		return false
	}
	return p.putSign(r, pos, state, f)
}

// placeHangingSign is HangingSignItem's useOn: under a block the sign is attached when the player
// sneaks or the block above has no full underside; sign.HangingStates has the rest.
func (p *Player) placeHangingSign(r *world.Region, clicked cube.Pos, face int32, held ItemStack) bool {
	f := cube.Face(face)
	if f < cube.FaceDown || f > cube.FaceEast || !p.inReach(clicked) {
		return false
	}
	pos := clicked.Side(f)
	placed, _ := p.s.reg.Blocks.Block(held.Name)
	if c, ok := r.Block(clicked, 0); ok && p.s.game.replaceable(p, r, clicked, c, placed) {
		pos = clicked
	}
	attached := false
	if f == cube.FaceDown {
		above, ok := r.Block(pos.Side(cube.FaceUp), 0)
		attached = p.Moving(MoveSneaking) || ok && !p.s.attach.Supports(above, cube.FaceDown)
	}
	state, ok := p.s.reg.Blocks.StateID(held.Name, sign.HangingStates(p.entity.Rotation().Yaw, f, attached))
	if !ok {
		return false
	}
	return p.putSign(r, pos, state, f)
}

// putSign is SignItem's placing once the state is chosen: BDS's checks, the block, the
// sound, the item used up, then the editor opened on the front.
func (p *Player) putSign(r *world.Region, pos cube.Pos, state uint32, f cube.Face) bool {
	if b, okAt := r.Block(pos, 0); !okAt || !p.s.game.replaceable(p, r, pos, b, state) || !p.s.attach.MayPlace(r, pos, state, f) || p.inside(pos, state) {
		return false
	}
	if g := p.s.game; g.placeEv.Has() {
		e := BlockPlaceEvent{Player: p, Pos: pos, Block: state}
		g.placeEv.fire(&e)
		if e.Cancelled() {
			return false
		}
	}
	if !r.SetBlock(pos, 0, state) {
		return false
	}
	r.UpdateNeighbours(pos)
	playSound(r, pos, p.s.blockSound(packet.SoundEventPlace, blockCenter(pos), state), nil)
	if !p.creative() {
		p.useHeld()
	}
	p.openSign(r, pos, true)
	return true
}

// signAt is the sign block entity at pos.
func signAt(r *world.Region, pos cube.Pos) (*signEntity, bool) {
	be, ok := r.BlockEntity(pos)
	if !ok {
		return nil, false
	}
	e, isSign := be.(*signEntity)
	return e, isSign
}

// SignAt returns what the sign at pos shows. Runs: owner of the region.
func SignAt(r *world.Region, pos cube.Pos) (Sign, bool) {
	e, ok := signAt(r, pos)
	if !ok {
		return Sign{}, false
	}
	return e.Sign, true
}

// SetSignAt changes what the sign at pos shows and shows it to everyone; false if there is
// none. Runs: owner of the region.
func SetSignAt(r *world.Region, pos cube.Pos, s Sign) bool {
	e, ok := signAt(r, pos)
	if !ok {
		return false
	}
	e.Sign = s
	r.SaveBlockEntity(pos)
	r.SendBlockEntity(pos)
	return true
}

// openSign is the player's openSign: the sign is locked to it, sent, then its editor opened.
// False if there is no sign at pos or another player edits it.
func (p *Player) openSign(r *world.Region, pos cube.Pos, front bool) bool {
	e, ok := signAt(r, pos)
	if !ok || e.editing() && e.editor != p {
		return false
	}
	e.editor = p
	r.SendBlockEntity(pos)
	p.send(&packet.OpenSign{Position: blockPos(pos), FrontSide: front})
	return true
}

// useSign is SignBlock's use listener: a waxed sign only plays its sound; honeycomb waxes it,
// a glow ink sac makes the side seen glow, an ink sac takes the glow away, a dye colours the
// text; anything else, or one of these with nothing to change, opens the side seen for
// editing. False leaves the click to the held item.
func (p *Player) useSign(r *world.Region, u *BlockUse) bool {
	e, ok := signAt(r, u.Pos)
	if !ok {
		return false
	}
	if e.Hanging && blockfamily.HangingSign.Has(u.Item.Name) {
		return false
	}
	if p.mode() == GameModeAdventure || e.editing() {
		return false
	}
	if e.Waxed {
		playSound(r, u.Pos, soundEvent{name: packet.SoundEventWaxedSignInteractFail, pos: blockVec(u.Pos), extra: -1}, nil)
		return true
	}
	blocks := p.s.reg.Blocks
	back := sign.BackFaces(blocks.Name(u.Block), blocks.States(u.Block), u.Pos, p.entity.Position())
	side := e.Side(back)
	switch held := u.Item.Name; held {
	case itemname.Honeycomb:
		e.Waxed = true
		p.signItemUsed(r, u.Pos, packet.LevelEventWaxOn, blockCenter(u.Pos))
		return true
	case itemname.GlowInkSac, itemname.InkSac:
		if side.Glow(held == itemname.GlowInkSac) {
			p.signItemUsed(r, u.Pos, packet.LevelEventSoundInkSacUsed, blockVec(u.Pos))
			return true
		}
	default:
		if dye, isDye := p.s.banners().Dyes[held]; isDye && side.Dye(int(dye)) {
			p.signItemUsed(r, u.Pos, packet.LevelEventSoundDyeUsed, blockVec(u.Pos))
			return true
		}
	}
	p.openSign(r, u.Pos, !back)
	return true
}

// signItemUsed finishes a change made with an item: the item used up outside creative, the
// sign saved and shown, and BDS's level event.
func (p *Player) signItemUsed(r *world.Region, pos cube.Pos, event int32, at mgl32.Vec3) {
	if !p.creative() {
		p.useHeld()
	}
	r.SaveBlockEntity(pos)
	r.SendBlockEntity(pos)
	levelEvent(r, pos, at, event, 0)
}

// handleBlockActorData is a client sending a sign it edited, BDS's onUpdatePacket: each side
// whose text changed is taken whole and owned by the editor, then the sign is unlocked. BDS's
// packet handler before it was not read; Helix takes the edit only from the player editing.
func handleBlockActorData(p *Player, pk *packet.BlockActorData) {
	if p.entity == nil {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	pos := toCube(pk.Position)
	e, ok := signAt(r, pos)
	if !ok || !e.editing() || e.editor != p {
		return
	}
	if !sign.EditFits(pk.NBTData[nbtkey.FrontText]) || !sign.EditFits(pk.NBTData[nbtkey.BackText]) {
		// Its client shows what it wrote until it is sent the sign as it is.
		e.editor = nil
		r.SendBlockEntity(pos)
		return
	}
	front, back := e.Front, e.Back
	front.Edit(pk.NBTData[nbtkey.FrontText], p.XUID())
	back.Edit(pk.NBTData[nbtkey.BackText], p.XUID())
	e.editor = nil
	if ev := &p.s.game.signEditEv; ev.Has() {
		se := SignEditEvent{Player: p, Pos: pos, Front: front, Back: back}
		ev.fire(&se)
		if se.Cancelled() {
			// The client shows what it wrote until it is sent the sign as it is.
			r.SendBlockEntity(pos)
			return
		}
		front, back = se.Front, se.Back
	}
	e.Front, e.Back = front, back
	r.SaveBlockEntity(pos)
	r.SendBlockEntity(pos)
}

// SignEditEvent fires when a player is done editing a sign, before what it wrote is kept.
// Front and Back are the sides as they will be: a side whose text the player changed is its
// own, the other as it was. Cancelled, the sign keeps what it showed and the player is shown
// it again; a listener may change Front and Back. Runs: the player's region.
type SignEditEvent struct {
	Cancellable
	Player      *Player
	Pos         cube.Pos
	Front, Back SignSide
}

// OnSignEdit listens to players editing signs.
func OnSignEdit(s *Setup, fn func(e *SignEditEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.signEditEv, fn, p, opts...)
}

// OpenSign opens the sign editor on the sign at pos, its front or back, as placing a sign
// does: the sign is the player's to edit until it is done, and what it writes is kept as any
// edit. False if there is no sign there in the player's region, or another player edits it.
// Runs: the player's region.
func (p *Player) OpenSign(pos cube.Pos, front bool) bool {
	if p.entity == nil {
		return false
	}
	r := p.entity.Region()
	if r == nil || !p.openSign(r, pos, front) {
		return false
	}
	p.flush()
	return true
}
