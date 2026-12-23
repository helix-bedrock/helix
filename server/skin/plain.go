package skin

import "github.com/helix-bedrock/protocol"

// plainID is the ID of the plain skin.
const plainID = "helix.plain"

// plainSide is the sides of the plain skin.
const plainSide = 64

// rect is an area of the plain skin and its colour.
type rect struct {
	x, y, w, h int
	c          [3]byte
}

// plainParts paint the plain skin: skin-coloured head and hands, a blue shirt, grey legs. They
// are Helix's own, not one of the game's skins.
var plainParts = [...]rect{
	{0, 0, 32, 16, [3]byte{222, 178, 146}},  // head
	{8, 0, 8, 8, [3]byte{92, 66, 48}},       // hair on top
	{24, 8, 8, 8, [3]byte{92, 66, 48}},      // and behind
	{9, 11, 2, 1, [3]byte{60, 60, 70}},      // eyes
	{13, 11, 2, 1, [3]byte{60, 60, 70}},     //
	{16, 16, 24, 16, [3]byte{70, 110, 170}}, // body
	{40, 16, 16, 16, [3]byte{70, 110, 170}}, // right arm
	{40, 28, 16, 4, [3]byte{222, 178, 146}}, // right hand
	{0, 16, 16, 16, [3]byte{80, 84, 96}},    // right leg
	{32, 48, 16, 16, [3]byte{70, 110, 170}}, // left arm
	{32, 60, 16, 4, [3]byte{222, 178, 146}}, // left hand
	{16, 48, 16, 16, [3]byte{80, 84, 96}},   // left leg
}

// Plain is the skin shown in place of one that is refused: a simple player on the model every
// client has.
func Plain() protocol.Skin {
	data := make([]byte, plainSide*plainSide*4)
	for _, r := range plainParts {
		for y := r.y; y < r.y+r.h; y++ {
			for x := r.x; x < r.x+r.w; x++ {
				i := (y*plainSide + x) * 4
				data[i], data[i+1], data[i+2], data[i+3] = r.c[0], r.c[1], r.c[2], 255
			}
		}
	}
	return protocol.Skin{
		SkinID: plainID, FullID: plainID,
		SkinResourcePatch: []byte(`{"geometry":{"default":"` + ModelWide + `"}}`),
		SkinImageWidth:    plainSide, SkinImageHeight: plainSide, SkinData: data,
		ArmSize: protocol.ArmSizeWide, Trusted: true, OverrideAppearance: true,
	}
}
