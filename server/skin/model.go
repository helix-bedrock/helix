package skin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"

	bedrockskin "github.com/THEBOSS9345/bedrock-skin-go"
	"github.com/helix-bedrock/protocol"
)

// model is one model of a skin as sent, in either of the game's two formats.
type model struct {
	id    string
	base  string
	bones []bedrockskin.Bone
}

// checkModel checks the model, the patch that names it and the animation data.
func (p *Policy) checkModel(s *protocol.Skin) error {
	l := &p.Limits
	if len(s.AnimationData) > l.AnimationDataBytes {
		return fmt.Errorf("animation data of %d bytes", len(s.AnimationData))
	}
	if !bedrockskin.IsEmpty(s.AnimationData) {
		if err := walk(s.AnimationData, l); err != nil {
			return fmt.Errorf("animation data: %w", err)
		}
	}
	models, err := p.Models(s.SkinGeometry)
	if err != nil {
		return fmt.Errorf("geometry: %w", err)
	}
	if err := p.checkPatch(s.SkinResourcePatch, models); err != nil {
		return fmt.Errorf("resource patch: %w", err)
	}
	return nil
}

// checkPatch checks that the patch names a model the skin or every client has.
func (p *Policy) checkPatch(raw []byte, models []model) error {
	if len(raw) > p.Limits.PatchBytes {
		return fmt.Errorf("%d bytes", len(raw))
	}
	if err := walk(raw, &p.Limits); err != nil {
		return err
	}
	patch, err := bedrockskin.ParseResourcePatch(raw)
	if err != nil {
		return err
	}
	if !p.has(patch.Default, models) {
		return fmt.Errorf("model %.64q is neither sent nor built in", patch.Default)
	}
	return nil
}

// has reports whether a model is sent or built into every client.
func (p *Policy) has(id string, models []model) bool {
	for _, m := range models {
		if m.id == id {
			return true
		}
	}
	return p.builtIn(id)
}

func (p *Policy) builtIn(id string) bool {
	for _, b := range p.BuiltIn {
		if b == id {
			return true
		}
	}
	return false
}

// Models reads and checks every model sent. The skin library reads what it can and leaves out the
// rest, which is right for drawing one; here each must be read whole, or a client could be sent
// one that was never checked.
func (p *Policy) Models(raw []byte) ([]model, error) {
	l := &p.Limits
	if len(raw) > l.GeometryBytes {
		return nil, fmt.Errorf("%d bytes", len(raw))
	}
	if bedrockskin.IsEmpty(raw) {
		return nil, nil
	}
	if err := walk(raw, l); err != nil {
		return nil, err
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, err
	}
	models, err := readModels(top, l.Models)
	if err != nil {
		return nil, err
	}
	var n counts
	for i := range models {
		if err := n.checkModel(&models[i], l); err != nil {
			return nil, fmt.Errorf("model %.64q: %w", models[i].id, err)
		}
	}
	return models, p.checkBases(models)
}

type description struct {
	Identifier    string   `json:"identifier"`
	TextureWidth  *float64 `json:"texture_width"`
	TextureHeight *float64 `json:"texture_height"`
}

type legacyModel struct {
	TextureWidth  *float64           `json:"texturewidth"`
	TextureHeight *float64           `json:"textureheight"`
	Bones         []bedrockskin.Bone `json:"bones"`
}

// readModels reads every model under top: a "minecraft:geometry" list, or one model for each
// "geometry." key. More than most is an error.
func readModels(top map[string]json.RawMessage, most int) ([]model, error) {
	var out []model
	add := func(id, base string, bones []bedrockskin.Bone, sides ...*float64) error {
		for _, s := range sides {
			if s != nil && (*s < 1 || *s > 1<<14) {
				return fmt.Errorf("model %.64q: texture side %v", id, *s)
			}
		}
		if id == "" {
			return errors.New("a model has no identifier")
		}
		// Before the look for a second one below, which takes longer with each model.
		if len(out) == most {
			return fmt.Errorf("more than %d models", most)
		}
		for _, m := range out {
			if m.id == id {
				return fmt.Errorf("model %.64q is there twice", id)
			}
		}
		out = append(out, model{id: id, base: base, bones: bones})
		return nil
	}
	if raw, ok := top[keyGeometry]; ok {
		var list []struct {
			Description description        `json:"description"`
			Bones       []bedrockskin.Bone `json:"bones"`
		}
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, err
		}
		for _, m := range list {
			if err := add(m.Description.Identifier, "", m.Bones, m.Description.TextureWidth, m.Description.TextureHeight); err != nil {
				return nil, err
			}
		}
	}
	for key, raw := range top {
		if key == keyFormat || key == keyGeometry {
			continue
		}
		if len(out) > 0 && top[keyGeometry] != nil {
			return nil, errors.New("models of both formats")
		}
		var m legacyModel
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, fmt.Errorf("%.64q: %w", key, err)
		}
		id, base, _ := strings.Cut(key, ":")
		if err := add(id, base, m.Bones, m.TextureWidth, m.TextureHeight); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// checkBases checks that models inherit from ones that exist, and never from themselves.
func (p *Policy) checkBases(models []model) error {
	base := make(map[string]string, len(models))
	for _, m := range models {
		if m.base == "" {
			continue
		}
		if !p.has(m.base, models) {
			return fmt.Errorf("model %.64q inherits from unknown %.64q", m.id, m.base)
		}
		base[m.id] = m.base
	}
	for id := range base {
		n := 0
		for at := id; base[at] != ""; at = base[at] {
			if n++; n > len(base) {
				return fmt.Errorf("model %.64q inherits from itself", id)
			}
		}
	}
	return nil
}

// counts adds up the parts of all a skin's models.
type counts struct{ bones, cubes, vertices, corners int }

func (n *counts) checkModel(m *model, l *Limits) error {
	if n.bones += len(m.bones); n.bones > l.Bones {
		return fmt.Errorf("more than %d bones", l.Bones)
	}
	for i := range m.bones {
		if err := n.checkBone(&m.bones[i], l); err != nil {
			return fmt.Errorf("bone %.64q: %w", m.bones[i].Name, err)
		}
	}
	return checkParents(m)
}

func (n *counts) checkBone(b *bedrockskin.Bone, l *Limits) error {
	if b.Name == "" {
		return errors.New("no name")
	}
	if !vectors(3, b.Pivot, b.Rotation, b.BindPoseRotation) {
		return errors.New("a vector is not 3 numbers")
	}
	if n.cubes += len(b.Cubes); n.cubes > l.Cubes {
		return fmt.Errorf("more than %d cubes", l.Cubes)
	}
	for i := range b.Cubes {
		c := &b.Cubes[i]
		if !vectors(3, c.Origin, c.Size, c.Rotation, c.Pivot) {
			return errors.New("a cube's vector is not 3 numbers")
		}
		if err := checkUV(c); err != nil {
			return err
		}
	}
	return n.checkMesh(b, l)
}

// checkUV checks a cube's texture area: a pair, an area for each face, or none.
func checkUV(c *bedrockskin.Cube) error {
	if bedrockskin.IsEmpty(c.UV) {
		return nil
	}
	if c.UV[0] == '[' {
		var pair []float64
		if err := json.Unmarshal(c.UV, &pair); err != nil || len(pair) != 2 {
			return errors.New("a cube's uv is not 2 numbers")
		}
		return nil
	}
	var faces map[string]bedrockskin.FaceUV
	if err := json.Unmarshal(c.UV, &faces); err != nil {
		return fmt.Errorf("a cube's uv: %w", err)
	}
	for _, f := range faces {
		if !vectors(2, f.UV, f.UVSize) {
			return errors.New("a face's uv is not 2 numbers")
		}
	}
	return nil
}

// checkMesh checks that a mesh's corners all point inside it.
func (n *counts) checkMesh(b *bedrockskin.Bone, l *Limits) error {
	if bedrockskin.IsEmpty(b.PolyMesh) {
		return nil
	}
	var m bedrockskin.PolyMesh
	if err := json.Unmarshal(b.PolyMesh, &m); err != nil {
		return fmt.Errorf("mesh: %w", err)
	}
	if n.vertices += len(m.Positions) + len(m.Normals) + len(m.UVs); n.vertices > l.Vertices {
		return fmt.Errorf("more than %d mesh vertices", l.Vertices)
	}
	for _, list := range []struct {
		v    [][]float64
		size int
	}{{m.Positions, 3}, {m.Normals, 3}, {m.UVs, 2}} {
		for _, v := range list.v {
			if len(v) != list.size {
				return errors.New("mesh vertex of the wrong size")
			}
		}
	}
	if bedrockskin.IsEmpty(m.Polys) {
		return nil
	}
	if m.Polys[0] == '"' {
		return checkList(&m)
	}
	var polys [][][]float64
	if err := json.Unmarshal(m.Polys, &polys); err != nil {
		return fmt.Errorf("mesh polygons: %w", err)
	}
	for _, poly := range polys {
		if n.corners += len(poly); n.corners > l.Corners {
			return fmt.Errorf("more than %d mesh corners", l.Corners)
		}
		if len(poly) < 3 {
			return errors.New("mesh polygon with fewer than 3 corners")
		}
		for _, c := range poly {
			if len(c) != 3 || !index(c[0], m.Positions) || !index(c[1], m.Normals) || !index(c[2], m.UVs) {
				return errors.New("mesh corner points outside the mesh")
			}
		}
	}
	return nil
}

// checkList checks a mesh whose corners are its vertices in order.
func checkList(m *bedrockskin.PolyMesh) error {
	var mode string
	if err := json.Unmarshal(m.Polys, &mode); err != nil {
		return err
	}
	if mode != polysTriangles && mode != polysQuads {
		return fmt.Errorf("mesh of kind %.32q", mode)
	}
	if len(m.Normals) < len(m.Positions) || len(m.UVs) < len(m.Positions) {
		return errors.New("mesh has too few normals or uvs")
	}
	return nil
}

// index reports whether v is a place in list.
func index(v float64, list [][]float64) bool {
	return v >= 0 && v < float64(len(list)) && v == math.Trunc(v)
}

// checkParents checks that no bone is its own ancestor.
func checkParents(m *model) error {
	parents := make(map[string][]string, len(m.bones))
	for i := range m.bones {
		if b := &m.bones[i]; b.Parent != "" {
			// Clients may tell names apart only without their case.
			k := strings.ToLower(b.Name)
			parents[k] = append(parents[k], strings.ToLower(b.Parent))
		}
	}

	const visiting, done = 1, 2
	state := make(map[string]int, len(parents))
	var visit func(string) bool
	visit = func(name string) bool {
		switch state[name] {
		case visiting:
			return false
		case done:
			return true
		}
		state[name] = visiting
		for _, p := range parents[name] {
			if !visit(p) {
				return false
			}
		}
		state[name] = done
		return true
	}
	for name := range parents {
		if !visit(name) {
			return fmt.Errorf("bone %.64q is its own ancestor", name)
		}
	}
	return nil
}

// vectors reports whether each v is absent or has n numbers.
func vectors(n int, vs ...[]float64) bool {
	for _, v := range vs {
		if len(v) != 0 && len(v) != n {
			return false
		}
	}
	return true
}

// Keys of a model file read one by one.
const (
	// keyGeometry holds the list of models of a file of today's format.
	keyGeometry = "minecraft:geometry"
	// keyFormat holds the version of the file's format, beside the models.
	keyFormat = "format_version"
)

// Words a mesh has for its polygons, when its corners are its vertices in order.
const (
	// polysTriangles makes a triangle of every three.
	polysTriangles = "tri_list"
	// polysQuads makes a quad of every four.
	polysQuads = "quad_list"
)

// schema are the keys read by name here. Reading them ignores their case, and a client does not,
// so one key in two spellings could show the checks one model and clients another.
var schema = []string{
	keyGeometry, "description", "identifier", "texture_width", "texture_height", "texturewidth",
	"textureheight", "bones", "name", "parent", "pivot", "rotation", "bind_pose_rotation", "cubes", "origin", "size",
	"uv", "uv_size", "poly_mesh", "positions", "normals", "uvs", "polys", "texture_meshes", "geometry", "default",
}

// walk reads raw as JSON, checking its nesting and size, every number and string, and that no
// object has a key twice: readers differ in which of two they take.
func walk(raw []byte, l *Limits) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	type level struct {
		keys   map[string]struct{} // nil for a list
		isKey  bool
		object bool
	}
	var stack []level
	for tokens := 0; ; tokens++ {
		t, err := d.Token()
		if err == io.EOF {
			if tokens == 0 {
				return errors.New("no JSON")
			}
			return nil
		}
		if err != nil {
			return err
		}
		if tokens > l.GeometryTokens {
			return fmt.Errorf("more than %d JSON values", l.GeometryTokens)
		}
		var top *level
		if len(stack) > 0 {
			top = &stack[len(stack)-1]
		}
		if top == nil && tokens > 0 {
			return errors.New("more than one JSON value")
		}
		if s, ok := t.(string); ok && top != nil && top.object && top.isKey {
			if err := addKey(top.keys, s, l); err != nil {
				return err
			}
			top.isKey = false
			continue
		}
		switch t := t.(type) {
		case json.Delim:
			if t == '}' || t == ']' {
				stack = stack[:len(stack)-1]
				continue
			}
			if len(stack) >= l.GeometryDepth {
				return fmt.Errorf("JSON nested deeper than %d", l.GeometryDepth)
			}
			if top != nil && top.object {
				top.isKey = true
			}
			stack = append(stack, level{keys: map[string]struct{}{}, object: t == '{', isKey: t == '{'})
			continue
		case json.Number:
			f, err := t.Float64()
			if err != nil || math.Abs(f) > l.Number {
				return fmt.Errorf("number %.32s is out of range", t)
			}
		case string:
			if len(t) > l.TextBytes {
				return fmt.Errorf("string of %d bytes", len(t))
			}
		}
		if top != nil && top.object {
			top.isKey = true
		}
	}
}

func addKey(keys map[string]struct{}, k string, l *Limits) error {
	if len(k) > l.TextBytes {
		return fmt.Errorf("key of %d bytes", len(k))
	}
	if _, twice := keys[k]; twice {
		return fmt.Errorf("key %.64q is there twice", k)
	}
	keys[k] = struct{}{}
	for _, s := range schema {
		if k != s && strings.EqualFold(k, s) {
			return fmt.Errorf("key %.64q is not spelled %q", k, s)
		}
	}
	return nil
}
