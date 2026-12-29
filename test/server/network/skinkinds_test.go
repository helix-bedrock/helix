package network_test

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/helix-bedrock/helix/server/network"
	"github.com/helix-bedrock/helix/server/skin"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/login"
	"github.com/helix-bedrock/protocol/packet"
)

// engineVersion is the geometry engine version of the skins here.
const engineVersion = "1.14.0"

// noise is a picture of w by h that cannot be compressed, the worst there is.
func noise(w, h int) []byte {
	r := rand.New(rand.NewPCG(uint64(w), uint64(h))) //nolint:gosec // only noise, of small sides
	out := make([]byte, w*h*4)
	for i := range out {
		out[i] = byte(r.Uint32()) //nolint:gosec // the lowest bits
	}
	return out
}

// b64 writes b as the login does.
func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

// model is a model file with one model called id for each id, of a mesh with so many corners.
func model(corners int, ids ...string) string {
	points := strings.TrimSuffix(strings.Repeat("[0.123456,12.5,-3.75],", corners), ",")
	uvs := strings.TrimSuffix(strings.Repeat("[0.015625,0.984375],", corners), ",")
	polys := make([]string, 0, corners/4)
	for i := 0; i+3 < corners; i += 4 {
		polys = append(polys, fmt.Sprintf("[[%d,%d,%d],[%d,%d,%d],[%d,%d,%d],[%d,%d,%d]]", i, i, i, i+1, i+1, i+1, i+2, i+2, i+2, i+3, i+3, i+3))
	}
	models := make([]string, 0, len(ids))
	for _, id := range ids {
		models = append(models, fmt.Sprintf(`{"description":{"identifier":%q,"texture_width":256,"texture_height":256},"bones":[
			{"name":"root","pivot":[0,0,0]},{"name":"waist","parent":"root","pivot":[0,12,0]},{"name":"body","parent":"waist","pivot":[0,24,0],
			"poly_mesh":{"normalized_uvs":true,"positions":[%s],"normals":[%[2]s],"uvs":[%s],"polys":[%s]}}]}`, id, points, uvs, strings.Join(polys, ",")))
	}
	return `{"format_version":"` + engineVersion + `","minecraft:geometry":[` + strings.Join(models, ",") + `]}`
}

// skinKinds are the kinds of skins players have, each a change to a wide classic skin.
func skinKinds() map[string]func(d *login.ClientData) {
	picture := func(d *login.ClientData, side int) {
		d.SkinImageWidth, d.SkinImageHeight, d.SkinData = side, side, b64(noise(side, side))
	}
	own := func(d *login.ClientData, model, patch string) {
		d.SkinGeometry, d.SkinResourcePatch = b64([]byte(model)), b64([]byte(patch))
	}
	cape := func(d *login.ClientData) {
		d.CapeID, d.CapeImageWidth, d.CapeImageHeight, d.CapeData = "cape", 64, 32, b64(noise(64, 32))
	}
	persona := func(d *login.ClientData, side int) {
		picture(d, side)
		d.PersonaSkin, d.ArmSize = true, "slim"
		own(d, model(2000, "geometry.persona_1"), `{"geometry":{"default":"geometry.persona_1"}}`)
		d.PersonaPieces = []login.PersonaPiece{{PieceType: "persona_body", PieceID: "1", PackID: "1", Default: true}, {PieceType: "persona_eyes", PieceID: "2", PackID: "2", ProductID: "3"}}
		d.PieceTintColours = []login.PersonaPieceTintColour{{PieceType: "persona_eyes", Colours: [4]string{"#ff236224", "#ffeb964b", "#ffffffff", "#0"}}}
	}
	return map[string]func(d *login.ClientData){
		"classic, wide": func(*login.ClientData) {},
		"classic, slim": func(d *login.ClientData) {
			d.ArmSize = "slim"
			d.SkinResourcePatch = b64([]byte(`{"geometry":{"default":"geometry.humanoid.customSlim"}}`))
		},
		"classic, old picture": func(d *login.ClientData) { d.SkinImageHeight, d.SkinData = 32, b64(noise(64, 32)) },
		"high resolution":      func(d *login.ClientData) { picture(d, 128) },
		"classic, with a cape": func(d *login.ClientData) { cape(d); d.CapeOnClassicSkin = true },
		"no model text":        func(d *login.ClientData) { d.SkinGeometry = "" },
		"own model of a pack": func(d *login.ClientData) {
			own(d, `{"format_version":"1.8.0","geometry.pack.one:geometry.humanoid":{"texturewidth":64,"textureheight":64,"bones":[{"name":"head","cubes":[{"origin":[-4,24,-4],"size":[8,8,8],"uv":[0,0]}]}]}}`,
				`{"geometry":{"default":"geometry.pack.one"}}`)
		},
		"sold": func(d *login.ClientData) {
			d.PremiumSkin = true
			d.SkinAnimationData = b64([]byte(`{"format_version":"1.8.0","animations":{"move.arms":"animation.player.move.arms.stationary"}}`))
		},
		"sold, own model": func(d *login.ClientData) {
			d.PremiumSkin = true
			own(d, model(400, "geometry.sold"), `{"geometry":{"default":"geometry.sold"}}`)
		},
		"character creator": func(d *login.ClientData) { persona(d, 256) },
		"character creator, cape and moving parts": func(d *login.ClientData) {
			persona(d, 256)
			cape(d)
			ids := []string{"geometry.persona_1", "geometry.animated_face_1", "geometry.animated_32x32_1", "geometry.animated_128x128_1"}
			own(d, model(2000, ids...), fmt.Sprintf(`{"geometry":{"animated_128x128":%q,"animated_32x32":%q,"animated_face":%q,"default":%q}}`, ids[3], ids[2], ids[1], ids[0]))
			for i, side := range []int{32, 32, 128} {
				const frames = 2
				d.AnimatedImageData = append(d.AnimatedImageData, login.SkinAnimation{
					Type: protocol.SkinAnimationHead + i, Frames: frames, ImageWidth: side, ImageHeight: side * frames, Image: b64(noise(side, side*frames)),
					AnimationExpression: protocol.ExpressionTypeBlinking,
				})
			}
		},
	}
}

// TestSkinKinds checks that a skin of every kind the game has comes through whole, when a player joins with it and
// when it changes to it: a player must not get the plain skin by mistake.
func TestSkinKinds(t *testing.T) {
	for name, change := range skinKinds() {
		t.Run(name, func(t *testing.T) {
			d := login.ClientData{
				DeviceOS: 7, GameVersion: protocol.CurrentVersion, LanguageCode: "en_US", ServerAddress: "127.0.0.1:19132", SkinID: name, ArmSize: "wide",
				SkinImageWidth: 64, SkinImageHeight: 64, SkinData: b64(noise(64, 64)), SkinColour: "#ffb37b62", SkinGeometry: b64([]byte("null\n")),
				SkinResourcePatch: b64([]byte(`{"geometry":{"default":"geometry.humanoid.custom"}}`)), SkinGeometryVersion: b64([]byte(engineVersion)),
			}
			change(&d)
			want, err := d.Skin()
			if err != nil {
				t.Fatal(err)
			}
			check := func(how string, got protocol.Skin, refused error) {
				t.Helper()
				switch {
				case refused != nil:
					t.Errorf("%s: refused: %v", how, refused)
				case got.SkinID != name || got.ArmSize != want.ArmSize || string(got.GeometryDataEngineVersion) != engineVersion:
					t.Errorf("%s: skin %q, arms %d, model of version %q", how, got.SkinID, got.ArmSize, got.GeometryDataEngineVersion)
				case !bytes.Equal(got.SkinData, want.SkinData) || !bytes.Equal(got.CapeData, want.CapeData) || len(got.Animations) != len(want.Animations):
					t.Errorf("%s: a picture is missing", how)
				case len(want.SkinGeometry) > 0 && !bytes.Equal(got.SkinGeometry, want.SkinGeometry):
					t.Errorf("%s: another model", how)
				case want.PersonaSkin && !got.Trusted:
					t.Errorf("%s: not trusted", how)
				}
			}
			l, tr := listen(t, network.DefaultConfig())
			cl := newClient(t, dialMemory(t, tr))
			cl.requestSettings(protocol.CurrentProtocol)
			cl.loginWith(d)
			cl.encrypt()
			read[*packet.PlayStatus](cl)
			cl.packs()
			c := accept(t, l)
			joined, refused := c.Skin()
			check("joined", joined, refused)
			t.Logf("%d KiB", skin.Size(&joined)>>10)

			sent := make(chan error, 1)
			go func() {
				err := cl.c.WritePacket(&packet.PlayerSkin{Skin: joined})
				if err == nil {
					err = cl.c.Flush()
				}
				sent <- err
			}()
			for {
				pk, err := c.ReadPacket()
				if err != nil {
					t.Fatalf("read the change: %v", err)
				}
				if ps, ok := pk.(*packet.PlayerSkin); ok {
					changed, _, refused := c.Skins().Apply(ps.Skin)
					check("changed", changed, refused)
					break
				}
			}
			if err := <-sent; err != nil {
				t.Fatal(err)
			}
		})
	}
}
