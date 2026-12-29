// Package sign is what signs and hanging signs hold and how they are placed: the two sides with their
// text, colour and glow, what a save keeps of them (Entity), what a client's edit, a dye or ink
// changes, which item belongs to which blocks (Table), the states a placed sign takes and which side
// someone sees. Who edits a sign and what using an item on one costs is in the player package.
//
// API: advanced (the rules follow Minecraft versions).
package sign

import (
	"maps"

	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

const (
	// TextTag is the saved text of a side.
	TextTag = "Text"
	// FilteredTag is the saved text of a side after the chat filter.
	FilteredTag = "FilteredText"
	// black is the colour a new side's text has, opaque black as ARGB.
	black int32 = -0x1000000
)

// dyeColors is BDS's dye colour table for sign text, RGB by dye colour index
// (black 0 to white 15); black is pure black.
var dyeColors = [16]int32{
	0x000000, 0xb02e26, 0x5e7c16, 0x835432, 0x3c44aa, 0x8932b8, 0x169c9c, 0x9d9d97,
	0x474f52, 0xf38baa, 0x80c71f, 0xfed83d, 0x3ab3da, 0xc74ebd, 0xf9801d, 0xf0f0f0,
}

// Side is one side of a sign.
type Side struct {
	// Text is what is written on it, FilteredText the same after the chat filter, Owner the XUID of
	// who wrote it.
	Text, FilteredText, Owner string
	// Color is the text's colour as ARGB.
	Color int32
	// Glowing makes the text glow; HideGlowOutline leaves out the outline of glowing text.
	Glowing, HideGlowOutline bool
	// PersistFormatting keeps the text's formatting codes.
	PersistFormatting bool
}

// NewSide is a side as BDS makes one: black text that keeps its formatting.
func NewSide() Side { return Side{Color: black, PersistFormatting: true} }

// Sign is what a sign shows on both sides, and whether it is waxed so no one changes it.
type Sign struct {
	// Front and Back are the two sides.
	Front, Back Side
	// Waxed keeps anyone from changing the sign.
	Waxed bool
}

// Side is the front or the back.
func (s *Sign) Side(back bool) *Side {
	if back {
		return &s.Back
	}
	return &s.Front
}

// Glow makes the side's text glow or takes the glow away, false when there is nothing to change.
func (side *Side) Glow(on bool) bool {
	if side.Glowing == on || side.Text == "" {
		return false
	}
	side.Glowing, side.HideGlowOutline = on, false
	return true
}

// Dye gives the side's text the colour of a dye, by its colour index; false when there is nothing to
// change.
func (side *Side) Dye(dye int) bool {
	if dye < 0 || dye >= len(dyeColors) {
		return false
	}
	color := black | dyeColors[dye]
	if side.Color == color || side.Text == "" {
		return false
	}
	side.Color, side.HideGlowOutline = color, false
	return true
}

// Entity is a sign's or hanging sign's block entity as it is saved.
type Entity struct {
	Sign
	// Hanging is a hanging sign.
	Hanging bool
	// saved are the other values it was loaded with.
	saved map[string]any
}

// New is a sign with nothing written on it.
func New(hanging bool) Entity {
	return Entity{Hanging: hanging, Sign: Sign{Front: NewSide(), Back: NewSide()}}
}

// SaveData is what BDS's sign saves: both sides and IsWaxed.
func (e *Entity) SaveData(pos cube.Pos) map[string]any {
	m := maps.Clone(e.saved)
	if m == nil {
		m = map[string]any{nbtkey.IsMovable: uint8(1)}
	}
	m[nbtkey.ID] = nbtkey.BlockEntitySign
	if e.Hanging {
		m[nbtkey.ID] = nbtkey.BlockEntityHangingSign
	}
	m[nbtkey.X], m[nbtkey.Y], m[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	m[nbtkey.FrontText] = e.Front.save()
	m[nbtkey.BackText] = e.Back.save()
	m[nbtkey.IsWaxed] = nbtnum.Bool(e.Waxed)
	return m
}

// LoadEntity brings back a saved sign. Signs saved before 1.20's two sides (Text, Text1..4)
// are not read.
func LoadEntity(saved map[string]any) Entity {
	id, _ := saved[nbtkey.ID].(string)
	e := New(id == nbtkey.BlockEntityHangingSign)
	e.saved = maps.Clone(saved)
	e.Front = loadSide(saved[nbtkey.FrontText])
	e.Back = loadSide(saved[nbtkey.BackText])
	if b, ok := saved[nbtkey.IsWaxed].(uint8); ok {
		e.Waxed = b != 0
	}
	for _, k := range [...]string{nbtkey.FrontText, nbtkey.BackText, nbtkey.IsWaxed, nbtkey.LockedForEditingBy} {
		delete(e.saved, k)
	}
	return e
}

// save is a side as BDS saves one.
func (s Side) save() map[string]any {
	return map[string]any{
		nbtkey.IgnoreLighting: nbtnum.Bool(s.Glowing), nbtkey.HideGlowOutline: nbtnum.Bool(s.HideGlowOutline),
		nbtkey.SignTextColor: s.Color, nbtkey.PersistFormatting: nbtnum.Bool(s.PersistFormatting),
		nbtkey.TextOwner: s.Owner, TextTag: s.Text, FilteredTag: s.FilteredText,
	}
}

// loadSide reads a side as BDS's modern format has it; what is missing keeps a new
// side's value.
func loadSide(v any) Side {
	s := NewSide()
	m, ok := v.(map[string]any)
	if !ok {
		return s
	}
	if b, has := m[nbtkey.IgnoreLighting].(uint8); has {
		s.Glowing = b != 0
	}
	if b, has := m[nbtkey.HideGlowOutline].(uint8); has {
		s.HideGlowOutline = b != 0
	}
	if c, has := m[nbtkey.SignTextColor].(int32); has {
		s.Color = c
	}
	if b, has := m[nbtkey.PersistFormatting].(uint8); has {
		s.PersistFormatting = b != 0
	}
	s.Owner, _ = m[nbtkey.TextOwner].(string)
	s.Text, _ = m[TextTag].(string)
	s.FilteredText, _ = m[FilteredTag].(string)
	return s
}

// Edit takes the text of a side the client sent when it changed, owned by owner.
// BDS takes the whole side, so a client could also set any colour and make the text glow
// with no dye or glow ink. Helix's own rule, beyond BDS: only the text is taken; the colour
// and glow stay what the server has, which only dyes and ink change.
func (side *Side) Edit(sent any, owner string) {
	if _, ok := sent.(map[string]any); !ok {
		return
	}
	got := loadSide(sent)
	if got.Text == side.Text {
		return
	}
	side.Text, side.FilteredText, side.Owner = got.Text, got.FilteredText, owner
}

// maxTextBytes is the longest text a client may write on one side of a sign. Helix's own
// rule, beyond BDS: far above what the sign screen lets anyone type, and below what a world can
// save (32,767). Everyone who sees the sign is sent its text.
const maxTextBytes = 4096

// EditFits reports whether the texts of a side sent by a client are within
// maxTextBytes.
func EditFits(sent any) bool {
	got := loadSide(sent)
	return len(got.Text) <= maxTextBytes && len(got.FilteredText) <= maxTextBytes
}
