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
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"
	"unicode/utf8"

	bedrockskin "github.com/THEBOSS9345/bedrock-skin-go"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/login"
)

// Action is what happens to a skin that fails the checks.
type Action uint8

const (
	// Replace shows the player with a plain skin instead, as BDS does with one changed to while
	// playing: the player sees itself in it too.
	Replace Action = iota
	// Kick disconnects the player. For a skin changed to while playing it stays, in the skin it
	// had, and is shown that one again.
	Kick
	// Allow uses the skin as it is, unchecked.
	Allow
)

// Policy is what skins are allowed and what happens to the others. Start from DefaultPolicy.
// A Policy must not change once in use; Check may be called from anywhere.
type Policy struct {
	// Action is what happens to a skin that fails the checks.
	Action Action
	// Limits are the sizes allowed.
	Limits Limits
	// Pace is how fast skins may change while playing.
	Pace Pace
	// BuiltIn are the models every client has, which a skin may name without sending them.
	BuiltIn []string
	// Sold reports whether sum is the sum of a model the game sells, taken over its GameText. A bought
	// skin with such a model is trusted; nil trusts none that brings its own.
	Sold func(sum [sha512.Size]byte) bool
	// TrustedOnly refuses every skin that is not the game's own (ErrCustom), also with Allow. Off by
	// default.
	TrustedOnly bool
	// RejectInvisible refuses skins other players cannot see. Off by default: it is a server's
	// choice, not a danger.
	RejectInvisible bool
	// Extra, if not nil, runs after the checks here pass.
	Extra func(s *protocol.Skin) error
	// Replacement is the skin shown instead; nil is Plain.
	Replacement func() protocol.Skin
	// Notice is the line of chat a player gets whose skin is refused, for the reason err; nil or an
	// empty line says nothing. The log always has the reason.
	Notice func(err error) string
}

// Limits bound a skin's parts.
type Limits struct {
	// Kilobytes is the largest skin in all, in KiB: every picture, model and text together (Size).
	// Everyone who sees the player is sent that much.
	Kilobytes int
	// SkinSide, CapeSide and AnimationSide are the largest image sides. SkinSide is for persona
	// skins; any other has one of the game's own sizes.
	SkinSide, CapeSide, AnimationSide uint32
	// Animations is the most animated pictures.
	Animations int
	// GeometryBytes is the largest model JSON; GeometryTokens and GeometryDepth its size and nesting.
	GeometryBytes, GeometryTokens, GeometryDepth int
	// Models, Bones, Cubes, Vertices and Corners are totals over all models sent.
	Models, Bones, Cubes, Vertices, Corners int
	// Number is the largest magnitude of any number in a model.
	Number float64
	// TextBytes is the longest string; PatchBytes and AnimationDataBytes the longest of those JSONs.
	TextBytes, PatchBytes, AnimationDataBytes int
	// Pieces is the most persona pieces. There are never more tints than pieces.
	Pieces int
}

// Bytes is Kilobytes in bytes: the most that skins sent together may have too.
func (l Limits) Bytes() int { return l.Kilobytes * kilobyte }

// Pace bounds what skins changed while playing cost the players who are sent them.
type Pace struct {
	// Interval is the least time between two changes of one player. Faster ones are not lost: the
	// last is shown when the time is up.
	Interval time.Duration
	// KilobytesPerSecond is how many KiB of changed skins each player is sent a second at most.
	// The changes of all players wait in one line for it, one place for each player.
	KilobytesPerSecond int
}

// Time is how long a skin of so many bytes keeps the line busy.
func (p Pace) Time(bytes int) time.Duration {
	if p.KilobytesPerSecond <= 0 {
		return 0
	}
	return time.Duration(float64(bytes) / float64(p.KilobytesPerSecond*kilobyte) * float64(time.Second))
}

// kilobyte is the bytes of a KiB.
const kilobyte = 1 << 10

// Defaults a server owner may change in the settings file.
const (
	// DefaultKilobytes leaves room for a persona picture of 512x512 and a megabyte for the rest. A
	// skin whose pictures cannot be compressed still arrives in one piece: over RakNet a client puts
	// together no more than 2048 parts, about 2300 KiB.
	DefaultKilobytes = 2 << 10
	// DefaultInterval is a change a second.
	DefaultInterval = time.Second
	// DefaultKilobytesPerSecond is up to 20 classic skins a second, or a large persona every two.
	DefaultKilobytesPerSecond = 512
)

// DefaultPolicy replaces skins that could harm other clients.
func DefaultPolicy() Policy {
	return Policy{
		Limits: Limits{
			Kilobytes: DefaultKilobytes, SkinSide: 1024, CapeSide: 1024, AnimationSide: 4096, Animations: 16,
			GeometryBytes: 2 << 20, GeometryTokens: 1 << 19, GeometryDepth: 32,
			Models: 64, Bones: 1024, Cubes: 8192, Vertices: 1 << 16, Corners: 1 << 18,
			Number: 1e6, TextBytes: 1024, PatchBytes: 16 << 10, AnimationDataBytes: 256 << 10, Pieces: 29,
		},
		Pace:    Pace{Interval: DefaultInterval, KilobytesPerSecond: DefaultKilobytesPerSecond},
		BuiltIn: BuiltInModels(),
		Sold:    data.SoldSkinModel,
		Notice:  Notice,
	}
}

// Lines of chat for a player whose skin is refused.
const (
	// noticeRefused is for a skin that fails the checks.
	noticeRefused = "§eYour skin cannot be used on this server, so another one is shown. Tell the server's owner if you think this is a mistake."
	// noticeCustom is for one refused with ErrCustom.
	noticeCustom = "§eThis server only shows skins made in the character creator or sold in the store, so another one is shown."
)

// Notice is the default of Policy.Notice.
func Notice(err error) string {
	if errors.Is(err, ErrCustom) {
		return noticeCustom
	}
	return noticeRefused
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

// Login is Apply for the skin a client logs in with. One that cannot even be read is refused, with
// Allow too.
func (p *Policy) Login(d *login.ClientData) (out protocol.Skin, refuse bool, err error) {
	s, err := p.FromLogin(d)
	if err != nil {
		return p.refused(s, err)
	}
	return p.Apply(s)
}

// FromLogin reads the skin a client logs in with. One over Limits.Kilobytes is not even decoded,
// unless every skin is allowed.
func (p *Policy) FromLogin(d *login.ClientData) (protocol.Skin, error) {
	size := len(d.SkinData) + len(d.CapeData) + len(d.SkinGeometry) + len(d.SkinResourcePatch) + len(d.SkinAnimationData)
	for i := range d.AnimatedImageData {
		size += len(d.AnimatedImageData[i].Image)
	}
	if size = base64.StdEncoding.DecodedLen(size); p.Action != Allow && size > p.Limits.Bytes() {
		return protocol.Skin{}, fmt.Errorf("skin: about %d bytes", size)
	}
	s, err := d.Skin()
	// A login has no ID for the whole skin; BDS makes this one.
	s.FullID = s.SkinID + s.CapeID
	return s, err
}

// noModel is the model text of a skin that brings no model of its own, as the game writes it.
var noModel = []byte("null\n")

// fillModel gives a skin without a model of its own the text that says so: the game reads an empty
// text as a broken packet.
func fillModel(s *protocol.Skin) {
	if bedrockskin.IsEmpty(s.SkinGeometry) {
		s.SkinGeometry = noModel
	}
}

// Size is how many bytes a skin's pictures, models and texts have together.
func Size(s *protocol.Skin) int {
	n := len(s.SkinID) + len(s.SkinResourcePatch) + len(s.SkinData) + len(s.CapeData) + len(s.SkinGeometry) +
		len(s.AnimationData) + len(s.GeometryDataEngineVersion) + len(s.CapeID) + len(s.FullID) + len(s.ProfileHash)
	for i := range s.Animations {
		n += len(s.Animations[i].ImageData)
	}
	for i := range s.PersonaPieces {
		n += len(s.PersonaPieces[i].PieceID) + len(s.PersonaPieces[i].ProductID)
	}
	for i := range s.PieceTintColours {
		n += len(s.PieceTintColours[i].PieceType)
	}
	return n
}

// Cost is the bytes a change to s may send each player: at least a plain skin, shown in place of
// one that is refused.
func Cost(s *protocol.Skin) int { return max(Size(s), plainSide*plainSide*4) }

// trust sets whether a skin is the game's own, which is all that clients set to show only trusted
// skins draw. The client's own word on that is not asked, as in BDS: a persona is, and a bought skin
// on a model every client has or one the game sells (Sold). That it is a persona or bought is the
// client's word, in BDS too. A sold model is passed on in the text its sum was taken over, so that
// nobody is sent anything else in its name.
func (p *Policy) trust(s *protocol.Skin) {
	s.Trusted = s.PersonaSkin || s.PremiumSkin && bedrockskin.IsEmpty(s.SkinGeometry)
	if s.Trusted || !s.PremiumSkin {
		return
	}
	if text, ok := p.known(s.SkinGeometry); ok {
		s.SkinGeometry, s.Trusted = text, true
	}
}

// ErrCustom is why a skin that is not the game's own is refused with Policy.TrustedOnly.
var ErrCustom = errors.New("skin: custom skins are off")

// Apply checks s. It returns the skin to show and why s was not used as it is, if it was not.
// With Kick, refuse is set. Whether the skin is trusted is decided here.
func (p *Policy) Apply(s protocol.Skin) (out protocol.Skin, refuse bool, err error) {
	p.trust(&s)
	fillModel(&s)
	if p.TrustedOnly && !s.Trusted {
		err = ErrCustom
	} else if p.Action != Allow {
		err = p.check(&s)
	}
	if err == nil {
		return s, false, nil
	}
	return p.refused(s, err)
}

// refused is what Apply returns for the skin s, refused for the reason err.
func (p *Policy) refused(s protocol.Skin, err error) (out protocol.Skin, refuse bool, reason error) {
	if p.Action == Kick {
		return s, true, err
	}
	if p.Replacement != nil {
		return p.Replacement(), false, err
	}
	return Plain(), false, err
}

// Vet makes a skin of a plugin ready to be shown, or reports why it may not be. Unlike Apply it leaves whether the
// skin is trusted to the plugin.
func (p *Policy) Vet(s *protocol.Skin) error {
	fillModel(s)
	if p.Action == Allow {
		return nil
	}
	return p.check(s)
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
	for _, step := range []func(*protocol.Skin) error{p.checkSize, p.checkText, p.checkImages, p.checkAnimations, p.checkModel} {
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

// checkSize checks the whole skin's size, before anything of it is read.
func (p *Policy) checkSize(s *protocol.Skin) error {
	if n := Size(s); n > p.Limits.Bytes() {
		return fmt.Errorf("%d bytes", n)
	}
	return nil
}

// checkText checks the texts, the persona pieces and the arms.
func (p *Policy) checkText(s *protocol.Skin) error {
	texts := []string{s.SkinID, s.CapeID, s.FullID, s.ProfileHash, string(s.GeometryDataEngineVersion)}
	if len(s.PersonaPieces) > p.Limits.Pieces || len(s.PieceTintColours) > len(s.PersonaPieces) {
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

// size is the sides of a picture in pixels.
type size struct{ w, h uint32 }

// classicSizes are the pictures the game takes for a skin that is not a persona: the old one
// without its own left limbs, today's, and the high resolution one.
var classicSizes = [...]size{{64, 32}, {64, 64}, {128, 128}}

// smallest is the smallest picture a model's texture areas fit on, and the size of a cape.
var smallest = classicSizes[0]

// checkImages checks the pictures of the skin and its cape.
func (p *Policy) checkImages(s *protocol.Skin) error {
	if err := image("skin", s.SkinImageWidth, s.SkinImageHeight, s.SkinData, p.Limits.SkinSide); err != nil {
		return err
	}
	if at := (size{s.SkinImageWidth, s.SkinImageHeight}); !s.PersonaSkin && !slices.Contains(classicSizes[:], at) || at.w < smallest.w || at.h < smallest.h {
		return fmt.Errorf("skin image is %dx%d, not a size of the game", at.w, at.h)
	}
	if err := image("cape", s.CapeImageWidth, s.CapeImageHeight, s.CapeData, p.Limits.CapeSide); err != nil {
		return err
	}
	if len(s.CapeData) != 0 && (s.CapeImageWidth < smallest.w || s.CapeImageHeight < smallest.h) {
		return fmt.Errorf("cape image is %dx%d, too small for a cape", s.CapeImageWidth, s.CapeImageHeight)
	}
	return nil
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

// frameSides are the sides of one frame of each kind of animation.
var frameSides = map[uint32]uint32{
	protocol.SkinAnimationHead: 32, protocol.SkinAnimationBody32x32: 32, protocol.SkinAnimationBody128x128: 128,
}

// checkAnimations checks the animated pictures: each is made of whole frames of its kind, and has
// as many as it says.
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
		side, ok := frameSides[a.AnimationType]
		if !ok || a.ExpressionType > protocol.ExpressionTypeBlinking {
			return fmt.Errorf("animation type %d, expression %d", a.AnimationType, a.ExpressionType)
		}
		if frames := (a.ImageWidth / side) * (a.ImageHeight / side); a.ImageWidth%side != 0 || a.ImageHeight%side != 0 || float64(frames) < max(f, 1) {
			return fmt.Errorf("animation of type %d is %dx%d for %v frames", a.AnimationType, a.ImageWidth, a.ImageHeight, f)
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
		SkinImageWidth:    plainSide, SkinImageHeight: plainSide, SkinData: data, SkinGeometry: noModel,
		ArmSize: protocol.ArmSizeWide, Trusted: true, OverrideAppearance: true,
	}
}
