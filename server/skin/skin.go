// Package skin checks the skins players send before any other client is sent them. A client
// draws what it is given: a model with a bone that is its own parent, or an index outside its
// mesh, can stop every client that sees the player. All of it is Helix's own rule, beyond BDS,
// and every part can be changed, replaced or turned off through the Policy.
//
// The limits sit well above what the game's own skins use, so a real player is not refused; and
// by default a skin that fails is swapped for a plain one, so the player still joins.
//
// API: internal (the checks of a login's skin).
package skin

import (
	"errors"
	"fmt"
	"math"
	"unicode/utf8"

	bedrockskin "github.com/THEBOSS9345/bedrock-skin-go"
	"github.com/helix-bedrock/protocol"
)

// Action is what happens to a skin that fails the checks.
type Action uint8

const (
	// Replace shows the player with a plain skin instead.
	Replace Action = iota
	// Kick disconnects the player. A skin changed while playing is ignored instead.
	Kick
	// Allow uses the skin as it is, unchecked.
	Allow
)

// Policy is what skins are allowed and what happens to the others. Start from DefaultPolicy.
// A Policy must not change once in use; Check may be called from anywhere.
type Policy struct {
	Action Action
	Limits Limits
	// BuiltIn are the models every client has, which a skin may name without sending them.
	BuiltIn []string
	// RejectInvisible refuses skins other players cannot see. Off by default: it is a server's
	// choice, not a danger.
	RejectInvisible bool
	// Extra, if not nil, runs after the checks here pass.
	Extra func(s *protocol.Skin) error
	// Replacement is the skin shown instead; nil is Plain.
	Replacement func() protocol.Skin
}

// Limits bound a skin's parts.
type Limits struct {
	// SkinSide, CapeSide and AnimationSide are the largest image sides.
	SkinSide, CapeSide, AnimationSide uint32
	Animations                        int
	// GeometryBytes is the largest model JSON; GeometryTokens and GeometryDepth its size and nesting.
	GeometryBytes, GeometryTokens, GeometryDepth int
	// Models, Bones, Cubes, Vertices and Corners are totals over all models sent.
	Models, Bones, Cubes, Vertices, Corners int
	// Number is the largest magnitude of any number in a model.
	Number float64
	// TextBytes is the longest string; PatchBytes and AnimationDataBytes the longest of those JSONs.
	TextBytes, PatchBytes, AnimationDataBytes int
	// Pieces is the most persona pieces, and the most tints.
	Pieces int
}

// DefaultPolicy replaces skins that could harm other clients.
func DefaultPolicy() Policy {
	return Policy{
		Limits: Limits{
			SkinSide: 1024, CapeSide: 1024, AnimationSide: 4096, Animations: 16,
			GeometryBytes: 2 << 20, GeometryTokens: 1 << 19, GeometryDepth: 32,
			Models: 64, Bones: 1024, Cubes: 8192, Vertices: 1 << 16, Corners: 1 << 18,
			Number: 1e6, TextBytes: 1024, PatchBytes: 16 << 10, AnimationDataBytes: 256 << 10, Pieces: 128,
		},
		BuiltIn: BuiltInModels(),
	}
}

// Player models every client has.
const (
	// ModelHumanoid is the base every player model builds on.
	ModelHumanoid = "geometry.humanoid"
	// ModelWide is the player with wide arms.
	ModelWide = "geometry.humanoid.custom"
	// ModelSlim is the player with slim arms.
	ModelSlim = "geometry.humanoid.customSlim"
	// ModelCape is the cape.
	ModelCape = "geometry.cape"
)

// BuiltInModels are the player models every client has: those in the game's own skin pack and its
// base humanoid.
func BuiltInModels() []string {
	return []string{ModelHumanoid, ModelWide, ModelSlim, ModelCape}
}

// Apply checks s. It returns the skin to show and why s was not used as it is, if it was not.
// With Kick, refuse is set.
func (p *Policy) Apply(s protocol.Skin) (out protocol.Skin, refuse bool, err error) {
	if p.Action == Allow {
		return s, false, nil
	}
	if err = p.check(&s); err == nil {
		return s, false, nil
	}
	if p.Action == Kick {
		return s, true, err
	}
	if p.Replacement != nil {
		return p.Replacement(), false, err
	}
	return Plain(), false, err
}

// check is Check with a panic, the skin library's or Extra's, made into an error: a skin that
// breaks the checks is not a good one.
func (p *Policy) check(s *protocol.Skin) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("skin: check panicked: %v", v)
		}
	}()
	return p.Check(s)
}

// Check reports what is wrong with s, or nil. Runs: anywhere.
func (p *Policy) Check(s *protocol.Skin) error {
	for _, step := range []func(*protocol.Skin) error{p.checkText, p.checkImages, p.checkAnimations, p.checkModel} {
		if err := step(s); err != nil {
			return fmt.Errorf("skin: %w", err)
		}
	}
	if p.RejectInvisible {
		img, err := bedrockskin.TextureFromRGBA(s.SkinData, int(s.SkinImageWidth), int(s.SkinImageHeight))
		if err != nil {
			return fmt.Errorf("skin: texture: %w", err)
		}
		if bedrockskin.IsSkinInvisible(img) {
			return errors.New("skin: invisible")
		}
	}
	if p.Extra != nil {
		return p.Extra(s)
	}
	return nil
}

func (p *Policy) checkText(s *protocol.Skin) error {
	texts := []string{s.SkinID, s.CapeID, s.FullID, s.ProfileHash, string(s.GeometryDataEngineVersion)}
	if len(s.PersonaPieces) > p.Limits.Pieces || len(s.PieceTintColours) > p.Limits.Pieces {
		return fmt.Errorf("%d persona pieces, %d tints", len(s.PersonaPieces), len(s.PieceTintColours))
	}
	for _, pc := range s.PersonaPieces {
		texts = append(texts, pc.PieceID, pc.ProductID)
	}
	for _, t := range s.PieceTintColours {
		texts = append(texts, t.PieceType)
	}
	for _, t := range texts {
		if len(t) > p.Limits.TextBytes || !utf8.ValidString(t) {
			return fmt.Errorf("text of %d bytes is too long or not UTF-8", len(t))
		}
	}
	if s.SkinID == "" {
		return errors.New("no skin ID")
	}
	if s.ArmSize > protocol.ArmSizeWide {
		return fmt.Errorf("arm size %d", s.ArmSize)
	}
	return nil
}

func (p *Policy) checkImages(s *protocol.Skin) error {
	if err := image("skin", s.SkinImageWidth, s.SkinImageHeight, s.SkinData, p.Limits.SkinSide); err != nil {
		return err
	}
	if len(s.SkinData) == 0 {
		return errors.New("skin image is empty")
	}
	return image("cape", s.CapeImageWidth, s.CapeImageHeight, s.CapeData, p.Limits.CapeSide)
}

// image checks that data is a w by h RGBA image. One with no pixels must have no sides.
func image(what string, w, h uint32, data []byte, side uint32) error {
	if w > side || h > side || uint64(w)*uint64(h)*4 != uint64(len(data)) {
		return fmt.Errorf("%s image is %dx%d with %d bytes", what, w, h, len(data))
	}
	if len(data) == 0 && (w != 0 || h != 0) {
		return fmt.Errorf("%s image is %dx%d and empty", what, w, h)
	}
	return nil
}

func (p *Policy) checkAnimations(s *protocol.Skin) error {
	if len(s.Animations) > p.Limits.Animations {
		return fmt.Errorf("%d animations", len(s.Animations))
	}
	for i := range s.Animations {
		a := &s.Animations[i]
		if err := image("animation", a.ImageWidth, a.ImageHeight, a.ImageData, p.Limits.AnimationSide); err != nil {
			return err
		}
		f := float64(a.FrameCount)
		if math.IsNaN(f) || f < 0 || f > float64(p.Limits.AnimationSide) {
			return fmt.Errorf("animation of %v frames", f)
		}
		if a.AnimationType > protocol.SkinAnimationBody128x128 || a.ExpressionType > protocol.ExpressionTypeBlinking {
			return fmt.Errorf("animation type %d, expression %d", a.AnimationType, a.ExpressionType)
		}
	}
	return nil
}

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
