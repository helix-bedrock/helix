package skin_test

import (
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/server/skin"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/login"
)

func with(patch, geometry string) protocol.Skin {
	s := skin.Plain()
	s.SkinResourcePatch = []byte(`{"geometry":{"default":"` + patch + `"}}`)
	s.SkinGeometry = []byte(geometry)
	return s
}

func bones(b string) string {
	return `{"format_version":"1.12.0","minecraft:geometry":[{"description":{"identifier":"geometry.a","texture_width":64,"texture_height":64},"bones":[` + b + `]}]}`
}

func TestGood(t *testing.T) {
	p := skin.DefaultPolicy()
	for name, s := range map[string]protocol.Skin{
		"plain": skin.Plain(), "built in null": with("geometry.humanoid.customSlim", "null"), "humanoid": with("geometry.humanoid", ""),
		"own":    with("geometry.a", bones(`{"name":"x","parent":"root","pivot":[0,0,0],"cubes":[{"origin":[0,0,0],"size":[1,1,1],"uv":[0,0]}]}`)),
		"legacy": with("geometry.a", `{"format_version":"1.8.0","geometry.a:geometry.humanoid":{"bones":[{"name":"x"}]}}`),
		"mesh":   with("geometry.a", bones(`{"name":"x","poly_mesh":{"positions":[[0,0,0]],"normals":[[0,0,1]],"uvs":[[0,0]],"polys":[[[0,0,0],[0,0,0],[0,0,0]]]}}`)),
	} {
		if err := p.Check(&s); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestCaptures checks real skins, when HELIX_SKIN_CAPTURES names a folder of them.
func TestCaptures(t *testing.T) {
	dir := os.Getenv("HELIX_SKIN_CAPTURES")
	if dir == "" {
		t.Skip("no captures")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*", "geometry.json"))
	p := skin.DefaultPolicy()
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		m, err := p.Models(raw)
		if err != nil || len(m) == 0 {
			t.Errorf("%s: %d models, %v", f, len(m), err)
		}
	}
	t.Logf("%d captures", len(files))
}

func TestBad(t *testing.T) {
	cases := map[string]protocol.Skin{
		"unknown model":  with("geometry.nope", ""),
		"own parent":     with("geometry.a", bones(`{"name":"x","parent":"X"}`)),
		"cycle":          with("geometry.a", bones(`{"name":"x","parent":"y"},{"name":"y","parent":"x"}`)),
		"mesh index":     with("geometry.a", bones(`{"name":"x","poly_mesh":{"positions":[[0,0,0]],"normals":[],"uvs":[[0,0]],"polys":[[[9,0,0],[0,0,0],[0,0,0]]]}}`)),
		"short vector":   with("geometry.a", bones(`{"name":"x","pivot":[0]}`)),
		"huge number":    with("geometry.a", bones(`{"name":"x","pivot":[0,1e300,0]}`)),
		"two spellings":  with("geometry.a", strings.Replace(bones(`{"name":"x"}`), `"bones"`, `"Bones":[],"bones"`, 1)),
		"key twice":      with("geometry.a", strings.Replace(bones(`{"name":"x"}`), `"bones"`, `"bones":[],"bones"`, 1)),
		"hidden type":    with("geometry.humanoid.custom", `{"minecraft:geometry":[{"bones":[{"name":7}]}]}`),
		"deep":           with("geometry.a", strings.Repeat("[", 5000)+strings.Repeat("]", 5000)),
		"inherits self":  with("geometry.a", `{"geometry.a:geometry.a":{"bones":[]}}`),
		"no name":        with("geometry.a", bones(`{"cubes":[]}`)),
		"negative sides": with("geometry.a", strings.Replace(bones(""), `"texture_width":64`, `"texture_width":0`, 1)),
	}
	many := make([]string, 2000)
	for i := range many {
		many[i] = fmt.Sprintf(`{"name":"b%d"}`, i)
	}
	cases["many bones"] = with("geometry.a", bones(strings.Join(many, ",")))
	over := skin.Plain()
	over.SkinImageWidth, over.SkinImageHeight, over.SkinData = 1<<31, 1<<31, nil
	cases["overflow"] = over
	empty := skin.Plain()
	empty.SkinImageWidth, empty.SkinImageHeight, empty.SkinData = 0, 0, nil
	cases["no image"] = empty
	p := skin.DefaultPolicy()
	for name, s := range cases {
		if err := p.Check(&s); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if out, refuse, _ := p.Apply(s); refuse || p.Check(&out) != nil {
			t.Errorf("%s: no good replacement", name)
		}
	}
}

// picture gives s a picture of w by h.
func picture(s protocol.Skin, w, h uint32) protocol.Skin {
	s.SkinImageWidth, s.SkinImageHeight, s.SkinData = w, h, make([]byte, w*h*4)
	return s
}

// persona is a skin of the character creator with a picture of w by h and one animation.
func persona(w, h uint32, a protocol.SkinAnimation) protocol.Skin {
	s := picture(skin.Plain(), w, h)
	s.PersonaSkin = true
	s.PersonaPieces = []protocol.PersonaPiece{{PieceID: "a", PieceType: protocol.PieceTypeEyes}}
	s.PieceTintColours = []protocol.PersonaPieceTintColour{{PieceType: "persona_eyes"}}
	a.ImageData = make([]byte, a.ImageWidth*a.ImageHeight*4)
	s.Animations = []protocol.SkinAnimation{a}
	return s
}

// face is a face animation of w by h.
func face(w, h uint32, frames float32) protocol.SkinAnimation {
	return protocol.SkinAnimation{AnimationType: protocol.SkinAnimationHead, ImageWidth: w, ImageHeight: h, FrameCount: frames, ExpressionType: protocol.ExpressionTypeBlinking}
}

// cape is the plain skin with a cape of w by h.
func cape(w, h uint32) protocol.Skin {
	s := skin.Plain()
	s.CapeID, s.CapeImageWidth, s.CapeImageHeight, s.CapeData = "cape", w, h, make([]byte, w*h*4)
	return s
}

// TestSizes checks that every size the game uses passes, and those too small, of an odd size or
// too large in all do not.
func TestSizes(t *testing.T) {
	p := skin.DefaultPolicy()
	body := func(side uint32) protocol.SkinAnimation {
		kind := uint32(protocol.SkinAnimationBody32x32)
		if side == 128 {
			kind = protocol.SkinAnimationBody128x128
		}
		return protocol.SkinAnimation{AnimationType: kind, ImageWidth: side, ImageHeight: side, FrameCount: 1}
	}
	for name, s := range map[string]protocol.Skin{
		"old": picture(skin.Plain(), 64, 32), "classic": picture(skin.Plain(), 64, 64), "high resolution": picture(skin.Plain(), 128, 128),
		"persona": persona(64, 64, face(32, 64, 2)), "large persona": persona(512, 512, body(32)), "largest persona": persona(1024, 480, body(128)),
		"cape": cape(64, 32),
	} {
		if err := p.Check(&s); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	heavy := persona(512, 512, face(32, 64, 2))
	big := protocol.SkinAnimation{AnimationType: protocol.SkinAnimationBody128x128, ImageWidth: 1024, ImageHeight: 1024, FrameCount: 1, ImageData: make([]byte, 4<<20)}
	heavy.Animations = append(heavy.Animations, big)
	tints := persona(64, 64, face(32, 32, 1))
	tints.PersonaPieces = nil
	pieces := skin.Plain()
	pieces.PersonaPieces = make([]protocol.PersonaPiece, 30)
	for name, s := range map[string]protocol.Skin{
		"1x1": picture(skin.Plain(), 1, 1), "32x32": picture(skin.Plain(), 32, 32), "wide": picture(skin.Plain(), 128, 64), "256x256 without a persona": picture(skin.Plain(), 256, 256),
		"flat": picture(skin.Plain(), 4096, 4), "tiny persona": persona(1, 1, face(32, 32, 1)), "huge persona": persona(2048, 64, face(32, 32, 1)),
		"tiny cape": cape(1, 1), "half a frame": persona(64, 64, face(32, 16, 1)), "tiny animation": persona(64, 64, face(1, 1, 1)),
		"missing frames": persona(64, 64, face(32, 32, 2)), "small body": persona(64, 64, protocol.SkinAnimation{AnimationType: protocol.SkinAnimationBody128x128, ImageWidth: 32, ImageHeight: 32}),
		"no kind of animation": persona(64, 64, protocol.SkinAnimation{ImageWidth: 32, ImageHeight: 32}), "empty animation": persona(64, 64, face(0, 0, 0)),
		"NaN frames": persona(64, 64, face(32, 32, float32(math.NaN()))), "negative frames": persona(64, 64, face(32, 32, -1)),
		"too large in all": heavy, "tints of no piece": tints, "many pieces": pieces,
	} {
		if p.Check(&s) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// TestTrusted checks that what a client says does not make its skin trusted.
func TestTrusted(t *testing.T) {
	p := skin.DefaultPolicy()
	claims, bought, bent := skin.Plain(), skin.Plain(), with("geometry.a", bones(`{"name":"x"}`))
	claims.SkinID = "claims"
	bought.PremiumSkin, bought.Trusted = true, false
	bent.PremiumSkin, bent.Trusted = true, true
	for _, c := range []struct {
		name string
		s    protocol.Skin
		want bool
	}{{"its own word", claims, false}, {"persona", persona(64, 64, face(32, 64, 2)), true}, {"bought", bought, true}, {"bought with its own model", bent, false}} {
		out, _, err := p.Apply(c.s)
		if err != nil || out.Trusted != c.want {
			t.Errorf("%s: trusted %v, %v", c.name, out.Trusted, err)
		}
	}
}

// TestFromLogin checks that a login's skin is refused for its size before it is decoded.
// With custom skins off only the game's own are shown, whatever the client says and also when nothing
// else is checked.
func TestTrustedOnly(t *testing.T) {
	model := bones(`{"name":"x"}`)
	claims := skin.Plain()
	claims.Trusted = true
	sold := skin.Plain()
	sold.PremiumSkin = true
	soldOwn := with("geometry.a", model)
	soldOwn.PremiumSkin = true
	for name, c := range map[string]struct {
		s   protocol.Skin
		let bool
	}{
		"persona": {persona(64, 64, face(32, 32, 1)), true}, "sold": {sold, true},
		"classic": {skin.Plain(), false}, "says trusted": {claims, false}, "own model": {with("geometry.a", model), false}, "sold with an unknown model": {soldOwn, false},
	} {
		c.s.SkinID = name
		for _, action := range []skin.Action{skin.Replace, skin.Allow} {
			p := skin.DefaultPolicy()
			p.Action, p.TrustedOnly = action, true
			out, refuse, err := p.Apply(c.s)
			if refuse || errors.Is(err, skin.ErrCustom) == c.let || (out.SkinID == name) != c.let {
				t.Errorf("%s, action %d: shown %q, refuse %v, %v", name, action, out.SkinID, refuse, err)
			}
		}
	}
}

func TestFromLogin(t *testing.T) {
	p := skin.DefaultPolicy()
	// Not base64 at all, so decoding it would give another error.
	d := login.ClientData{SkinID: "x", SkinData: strings.Repeat("!", 8<<20)}
	if _, err := p.FromLogin(&d); err == nil || strings.Contains(err.Error(), "illegal") {
		t.Errorf("error %v", err)
	}
	d.SkinData = base64.StdEncoding.EncodeToString(skin.Plain().SkinData)
	d.CapeID = "y"
	if s, err := p.FromLogin(&d); err != nil || s.FullID != "xy" || len(s.SkinData) != len(skin.Plain().SkinData) {
		t.Errorf("%d bytes, %v", len(s.SkinData), err)
	}
}

// TestNoEmptyModel checks that a skin without its own model says so in every way in: the game takes
// an empty text for a broken packet.
func TestNoEmptyModel(t *testing.T) {
	p := skin.DefaultPolicy()
	bare := skin.Plain()
	bare.SkinGeometry = nil
	applied, _, err := p.Apply(bare)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Vet(&bare); err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]protocol.Skin{"plain": skin.Plain(), "applied": applied, "a plugin's": bare} {
		if len(s.SkinGeometry) == 0 {
			t.Errorf("%s: empty", name)
		}
	}
}

// TestPace checks how long a skin keeps the line of changes busy.
func TestPace(t *testing.T) {
	if d := (skin.Pace{KilobytesPerSecond: 512}).Time(1 << 20); d != 2*time.Second {
		t.Errorf("a megabyte takes %v", d)
	}
	if d := (skin.Pace{}).Time(1 << 20); d != 0 {
		t.Errorf("without a limit it takes %v", d)
	}
}

// TestCheckTime checks that a model file made of nothing but small parts is refused quickly.
func TestCheckTime(t *testing.T) {
	p := skin.DefaultPolicy()
	list := make([]string, 60000)
	for i := range list {
		list[i] = fmt.Sprintf(`{"description":{"identifier":"%05d"}}`, i)
	}
	models := with("00000", `{"minecraft:geometry":[`+strings.Join(list, ",")+`]}`)
	cubes := with("geometry.a", bones(`{"name":"x","cubes":[`+strings.Repeat("{},", 250000)+`{}]}`))
	for name, s := range map[string]protocol.Skin{"models": models, "cubes": cubes} {
		at := time.Now()
		if p.Check(&s) == nil {
			t.Errorf("%s: accepted", name)
		}
		if d := time.Since(at); d > 5*time.Second {
			t.Errorf("%s: took %v", name, d)
		}
	}
}

func FuzzModels(f *testing.F) {
	f.Add([]byte(bones(`{"name":"x"}`)))
	f.Add([]byte(bones(`{"name":"x","poly_mesh":{"positions":[[0,0,0]],"normals":[[0,0,1]],"uvs":[[0,0]],"polys":"tri_list"}}`)))
	f.Add([]byte(`{"geometry.a:geometry.humanoid":{"bones":[{"name":"x","cubes":[{"uv":{"north":{"uv":[0,0]}}}]}]}}`))
	f.Fuzz(func(_ *testing.T, raw []byte) {
		p := skin.DefaultPolicy()
		s := with("geometry.a", string(raw))
		_ = p.Check(&s)
	})
}

// FuzzSkin checks that whatever is let through has the pictures it says and a size within the
// limits, and that what is shown in place of the rest is good itself.
func FuzzSkin(f *testing.F) {
	f.Add(uint32(64), uint32(64), 64*64*4, uint32(64), uint32(32), 64*32*4, uint32(1), uint32(32), uint32(64), 32*64*4, float32(2), true, "id", []byte(`{"geometry":{"default":"geometry.humanoid.custom"}}`))
	f.Add(uint32(1), uint32(1), 4, uint32(0), uint32(0), 0, uint32(9), uint32(1<<31), uint32(2), 0, float32(math.Inf(1)), false, "", []byte(`{}`))
	f.Fuzz(func(t *testing.T, w, h uint32, n int, cw, ch uint32, cn int, kind, aw, ah uint32, an int, frames float32, avatar bool, id string, patch []byte) {
		data := func(n int) []byte { return make([]byte, min(max(n, 0), 1<<20)) }
		s := protocol.Skin{
			SkinID: id, SkinResourcePatch: patch, PersonaSkin: avatar, SkinImageWidth: w, SkinImageHeight: h, SkinData: data(n),
			CapeImageWidth: cw, CapeImageHeight: ch, CapeData: data(cn),
			Animations: []protocol.SkinAnimation{{AnimationType: kind, ImageWidth: aw, ImageHeight: ah, ImageData: data(an), FrameCount: frames}},
		}
		p := skin.DefaultPolicy()
		out, refuse, err := p.Apply(s)
		if refuse || p.Check(&out) != nil {
			t.Fatalf("shown a bad skin in place of one refused for %v", err)
		}
		if uint64(len(out.SkinData)) != uint64(out.SkinImageWidth)*uint64(out.SkinImageHeight)*4 || out.SkinImageWidth < 64 || out.SkinImageHeight < 32 {
			t.Fatalf("shown %dx%d with %d bytes", out.SkinImageWidth, out.SkinImageHeight, len(out.SkinData))
		}
	})
}
