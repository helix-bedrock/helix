package registry_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/helix-bedrock/helix/game/crafting"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/server/registry"

	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/entityname"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
)

func vanilla(t *testing.T) *registry.Setup {
	t.Helper()
	s := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(s); err != nil {
		t.Fatal(err)
	}
	return s
}

// TestVanilla checks the vanilla table against helix-data's counts and a
// few values BDS holds.
func TestVanilla(t *testing.T) {
	r, err := vanilla(t).Freeze()
	if err != nil {
		t.Fatal(err)
	}
	b := r.Blocks
	types := map[string]bool{}
	for id := range uint32(b.Count()) { //nolint:gosec // far below 2^32 states
		types[b.Name(id)] = true
	}
	if b.Count() != 25047 || len(types) != 1507 {
		t.Fatalf("%d states of %d blocks, want 25047 of 1507", b.Count(), len(types))
	}
	if b.Name(b.Air()) != registry.Air || b.Name(b.Unknown()) != registry.Unknown {
		t.Fatal("air or unknown has the wrong ID")
	}
	stone, _ := b.Block(blockname.Stone)
	if p := b.Properties(stone); p.LightDampening != 15 || p.DestroyTime != 1.5 {
		t.Fatalf("stone: %+v", p)
	}
	for id := range uint32(b.Count()) { //nolint:gosec // test
		name, states, _ := b.RuntimeIDToState(id)
		if got, ok := b.StateID(name, states); !ok || got != id {
			t.Fatalf("state %d %s %v comes back as %d", id, name, states, got)
		}
		if got, _ := b.HashToRuntimeID(b.Hash(id)); got != id {
			t.Fatalf("hash of state %d comes back as %d", id, got)
		}
	}
	if id, _ := b.StateToRuntimeID("minecraft:no_such_block", nil); id != b.Unknown() {
		t.Fatalf("unknown block loads as %s", b.Name(id))
	}
}

// TestDeleteAndReplace checks deleting, replacing and freezing.
func TestDeleteAndReplace(t *testing.T) {
	s := vanilla(t)
	if err := s.DeleteBlock(registry.Air, ""); err == nil {
		t.Fatal("air was deleted")
	}
	plugin := s.As("plugin")
	if err := plugin.DeleteBlock(blockname.DiamondOre, blockname.Stone); err != nil {
		t.Fatal(err)
	}
	if err := plugin.DeleteBlock(blockname.EmeraldOre, ""); err != nil {
		t.Fatal(err)
	}
	if err := plugin.RegisterBlock(registry.BlockType{Name: "plugin:glow", States: []registry.BlockState{{Properties: registry.Properties{LightEmission: 15}}}}); err != nil {
		t.Fatal(err)
	}
	r, err := s.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	b := r.Blocks
	if !errors.Is(s.RegisterBlock(registry.BlockType{}), registry.ErrFrozen) {
		t.Fatal("register after freeze")
	}
	stone, _ := b.Block(blockname.Stone)
	if id, _ := b.StateToRuntimeID(blockname.DiamondOre, map[string]any{}); id != stone {
		t.Fatalf("deleted diamond ore loads as %s", b.Name(id))
	}
	if id, _ := b.StateToRuntimeID(blockname.EmeraldOre, map[string]any{}); id != b.Unknown() {
		t.Fatalf("deleted emerald ore loads as %s", b.Name(id))
	}
	glow, ok := b.Block("plugin:glow")
	if !ok || b.LightBlock(glow) != 15 {
		t.Fatal("custom block missing")
	}
}

// TestUpdateProperties checks that a live change is seen and old tables
// stay as they were.
func TestUpdateProperties(t *testing.T) {
	r, err := vanilla(t).Freeze()
	if err != nil {
		t.Fatal(err)
	}
	b := r.Blocks
	stone, _ := b.Block(blockname.Stone)
	before := b.PropertyTable()
	b.UpdateProperties(func(table []registry.Properties) { table[stone].Friction = 0.98 })
	if b.Properties(stone).Friction != 0.98 || before[stone].Friction == 0.98 {
		t.Fatal("update not applied or old table changed")
	}
}

func BenchmarkFilteringBlock(b *testing.B) {
	r, err := registry.NewSetup(nil, "minecraft").Freeze()
	if err == nil || r != nil {
		b.Fatal("empty setup froze")
	}
	s := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(s); err != nil {
		b.Fatal(err)
	}
	r, err = s.Freeze()
	if err != nil {
		b.Fatal(err)
	}
	blocks := r.Blocks
	b.ReportAllocs()
	b.ResetTimer()
	var sum int
	for i := range b.N {
		sum += int(blocks.FilteringBlock(uint32(i % blocks.Count()))) //nolint:gosec // bench
	}
	_ = sum
}

// TestItems checks the vanilla item table and custom item IDs.
func TestItems(t *testing.T) {
	s := vanilla(t)
	if err := s.As("plugin").RegisterItem(registry.ItemType{Name: "plugin:wand", MaxStack: 1}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteItem(itemname.Stick); err != nil {
		t.Fatal(err)
	}
	r, err := s.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	it := r.Items
	if it.Count() != 2109 {
		t.Fatalf("%d items, want 2109 (BDS 1.26.70's 2,109 less stick plus wand)", it.Count())
	}
	if _, ok := it.ByName(itemname.Stick); ok {
		t.Fatal("deleted stick still registered")
	}
	boat, ok := it.ByName(itemname.AcaciaBoat)
	if !ok || boat.MaxStack != 1 {
		t.Fatalf("acacia boat: %+v", boat)
	}
	wand, _ := it.ByName("plugin:wand")
	if got, ok := it.ByID(wand.ID); !ok || got.Name != "plugin:wand" || wand.ID <= 0 {
		t.Fatalf("wand ID %d", wand.ID)
	}
	if len(it.RegistryPacket().Items) != it.Count() {
		t.Fatal("registry packet is missing items")
	}
}

// encode returns a packet's payload bytes.
func encode(t *testing.T, pk packet.Packet) []byte {
	t.Helper()
	var buf bytes.Buffer
	pk.Marshal(protocol.NewWriter(&buf, 0))
	return buf.Bytes()
}

// TestRebuiltPacketsMatchBDS checks that the packets the registry builds
// from its own tables, as it does once a plugin changes something, are
// byte for byte BDS's when nothing was changed.
func TestRebuiltPacketsMatchBDS(t *testing.T) {
	s := vanilla(t)
	r, err := s.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	in := s.Inside(inside.Open())
	if !bytes.Equal(encode(t, in.BuildBiomes(r.Biomes)), encode(t, in.VanillaBiomes)) {
		t.Fatal("rebuilt BiomeDefinitionList differs from BDS's")
	}
	s2 := vanilla(t)
	in = s2.Inside(inside.Open())
	*in.EntitiesChanged = true
	r2, err := s2.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(r2.EntityTypes.IdentifiersPacket().SerialisedEntityIdentifiers, in.VanillaEntities.SerialisedEntityIdentifiers) {
		t.Fatal("rebuilt AvailableActorIdentifiers differs from BDS's")
	}
}

// TestBiomesAndEntities checks custom and deleted biomes and entity types.
func TestBiomesAndEntities(t *testing.T) {
	s := vanilla(t)
	p := s.As("plugin")
	if err := p.RegisterBiome(registry.Biome{Name: "plugin:glow_fields", ID: -1, Temperature: 0.5, Rain: true, Tags: []string{"overworld"}}); err != nil {
		t.Fatal(err)
	}
	if err := p.DeleteBiome("minecraft:desert", ""); err != nil {
		t.Fatal(err)
	}
	if err := p.RegisterEntityType(registry.EntityType{Name: "plugin:ghost", BaseID: "minecraft:"}); err != nil {
		t.Fatal(err)
	}
	if err := p.DeleteEntityType(registry.Player); err == nil {
		t.Fatal("player was deleted")
	}
	r, err := s.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	plains, _ := r.Biomes.ByName(registry.Plains)
	desert := int16(2) // BDS's ID
	if got := r.Biomes.Resolve(desert); got != plains.ID {
		t.Fatalf("deleted desert loads as %d, want plains %d", got, plains.ID)
	}
	glow, ok := r.Biomes.ByName("plugin:glow_fields")
	if !ok || glow.ID < 0 || glow.ID == desert {
		t.Fatalf("custom biome ID %d", glow.ID)
	}
	if n := len(r.Biomes.DefinitionPacket().BiomeDefinitions); n != 90 {
		t.Fatalf("%d biome definitions, want 90", n)
	}
	ghost, ok := r.EntityTypes.ByName("plugin:ghost")
	if !ok || ghost.RuntimeID <= 0 {
		t.Fatalf("custom entity runtime ID %d", ghost.RuntimeID)
	}
	if zombie, _ := r.EntityTypes.ByName(entityname.Zombie); len(zombie.Definition) == 0 {
		t.Fatal("zombie has no definition")
	}
}

// TestLive checks live updates and their listeners.
func TestLive(t *testing.T) {
	r, err := vanilla(t).Freeze()
	if err != nil {
		t.Fatal(err)
	}
	before := r.Crafting.Packet()
	n := len(before.ShapedRecipes)
	heard := 0
	remove := r.Crafting.OnChange(func(p *packet.CraftingData) { heard = len(p.ShapedRecipes) })
	r.Crafting.Update(func(p *packet.CraftingData) { p.ShapedRecipes = p.ShapedRecipes[:n-1] })
	remove()
	r.Crafting.Update(func(p *packet.CraftingData) { p.ShapedRecipes = nil })
	if heard != n-1 || len(before.ShapedRecipes) != n || len(r.Crafting.Packet().ShapedRecipes) != 0 {
		t.Fatalf("heard %d, old packet %d, new %d", heard, len(before.ShapedRecipes), len(r.Crafting.Packet().ShapedRecipes))
	}
	if len(r.Creative.Packet().Items) == 0 {
		t.Fatal("no creative items")
	}
}

// TestBlockDefinitions checks that vanilla carries BDS's StartGame block
// definitions in BDS's order.
func TestBlockDefinitions(t *testing.T) {
	r, err := vanilla(t).Freeze()
	if err != nil {
		t.Fatal(err)
	}
	want, err := data.BlockDefinitions()
	if err != nil {
		t.Fatal(err)
	}
	got := r.Blocks.Definitions()
	if len(got) != len(want) {
		t.Fatalf("%d definitions, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Name != want[i].Name {
			t.Fatalf("definition %d is %s, want %s", i, got[i].Name, want[i].Name)
		}
	}
}

// TestCollision checks that states get BDS's collision data.
func TestCollision(t *testing.T) {
	r, err := vanilla(t).Freeze()
	if err != nil {
		t.Fatal(err)
	}
	b := r.Blocks
	stone, _ := b.Block(blockname.Stone)
	stairs, _ := b.Block(blockname.OakStairs)
	if p := b.Properties(stone); len(p.Collision) != 1 || p.Collision[0] != (registry.Box{0, 0, 0, 1, 1, 1}) || p.CollisionComputed {
		t.Fatalf("stone: %+v", p)
	}
	if p := b.Properties(b.Air()); len(p.Collision) != 0 {
		t.Fatalf("air collides: %+v", p)
	}
	if p := b.Properties(stairs); p.CollisionComputed || len(p.Collision) != 2 {
		t.Fatalf("stairs: %+v", p)
	}
	door, _ := b.Block(blockname.WoodenDoor)
	if !b.Properties(door).CollisionComputed {
		t.Fatal("door not marked computed")
	}
}

// TestSlabShapes checks every slab of the data in both halves: a single one is the half its
// state names, a double one of any material a full block.
func TestSlabShapes(t *testing.T) {
	r, err := vanilla(t).Freeze()
	if err != nil {
		t.Fatal(err)
	}
	const double = "double_"
	halves := map[any]registry.Box{
		statename.ValueBottom: {0, 0, 0, 1, 0.5, 1},
		statename.ValueTop:    {0, 0.5, 0, 1, 1, 1},
	}
	singles, doubles := 0, 0
	for id := uint32(0); int(id) < r.Blocks.Count(); id++ {
		name := r.Blocks.Name(id)
		if !blockfamily.Slab.Has(name) {
			continue
		}
		isDouble := strings.Contains(name, double)
		want := registry.Box{0, 0, 0, 1, 1, 1}
		if isDouble {
			doubles++
		} else {
			singles++
			want = halves[r.Blocks.States(id)[statename.VerticalHalf]]
		}
		p := r.Blocks.Properties(id)
		if len(p.Collision) != 1 || p.Collision[0] != want || p.CollisionComputed {
			t.Errorf("%s %v collides as %v, want %v", name, r.Blocks.States(id), p.Collision, want)
		}
		if p.HalfSlab == isDouble {
			t.Errorf("%s: half slab %v", name, p.HalfSlab)
		}
	}
	if doubles == 0 || doubles != singles {
		t.Errorf("%d states of double slabs, %d of single ones: each single slab has its double", doubles, singles)
	}
}

// TestShapeRules checks a few rules against BDS.
func TestShapeRules(t *testing.T) {
	st := registry.StairsShape("", map[string]any{statename.UpsideDownBit: uint8(0), statename.WeirdoDirection: int32(0), statename.Corner: statename.ValueInnerLeft})
	want := []registry.Box{{0, 0, 0, 1, 0.5, 1}, {0.5, 0.5, 0, 1, 1, 1}, {0, 0.5, 0, 0.5, 1, 0.5}}
	if len(st) != 3 || st[0] != want[0] || st[1] != want[1] || st[2] != want[2] {
		t.Fatalf("stairs: %v", st)
	}
	lower := map[string]any{statename.CardinalDirection: statename.ValueSouth, statename.OpenBit: uint8(0)}
	if d := registry.Door(lower, map[string]any{statename.DoorHingeBit: uint8(0)}); d != (registry.Box{0, 0, 0, 0.1825, 1, 1}) {
		t.Fatalf("door: %v", d)
	}
	if f := registry.FenceShape("", map[string]any{statename.ConnectionNorth: uint8(1)}); len(f) != 1 || f[0] != (registry.Box{0.375, 0, 0, 0.625, 1.5, 0.625}) {
		t.Fatalf("fence: %v", f)
	}
}

// TestCollisionComputed checks that only shapes needing the world, a block
// entity or the colliding entity are left to compute.
func TestCollisionComputed(t *testing.T) {
	r, err := vanilla(t).Freeze()
	if err != nil {
		t.Fatal(err)
	}
	left := map[string]bool{}
	for id, p := range r.Blocks.PropertyTable() {
		if p.CollisionComputed {
			left[r.Blocks.Name(uint32(id))] = true
		}
	}
	for n := range left {
		door := strings.HasSuffix(n, "door") && !strings.HasSuffix(n, "trapdoor")
		if !door && !strings.Contains(n, "shulker_box") && n != blockname.PowderSnow &&
			n != blockname.EndGateway && n != blockname.Scaffolding && !strings.Contains(n, "piston_arm") &&
			n != blockname.MovingBlock {
			t.Errorf("%s left to compute", n)
		}
	}
}

// TestEditSmithingAtBoot checks a boot edit runs on vanilla's recipes, and that a bad
// one stops the server starting.
func TestEditSmithingAtBoot(t *testing.T) {
	setup := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(setup); err != nil {
		t.Fatal(err)
	}
	if err := setup.EditSmithing(func(s *registry.Smithing) error {
		if n := len(s.Recipes()); n == 0 {
			t.Error("vanilla's recipes are not there")
		}
		s.Clear()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	r, err := setup.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	if p := r.Crafting.Packet(); len(p.SmithingTransformRecipes) != 0 || len(p.SmithingTrimRecipes) != 0 {
		t.Error("clear at boot left recipes")
	}

	bad := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(bad); err != nil {
		t.Fatal(err)
	}
	if err := bad.EditSmithing(func(s *registry.Smithing) error { return s.Set(registry.SmithingRecipe{ID: "x"}) }); err != nil {
		t.Fatal(err)
	}
	if _, err := bad.Freeze(); err == nil {
		t.Error("a bad edit did not stop the freeze")
	}
}

// TestEditedRecipesEncode checks recipes a plugin wrote go out and come back as a
// client would read them.
func TestEditedRecipesEncode(t *testing.T) {
	setup := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(setup); err != nil {
		t.Fatal(err)
	}
	r, err := setup.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.EditRecipes(func(s *registry.Recipes) error {
		s.Clear()
		return s.Set(registry.Recipe{
			ID: "test:shaped", Shaped: true, Width: 2, Height: 1, Mirrored: true,
			Input:  []crafting.Ingredient{crafting.Tagged("minecraft:planks"), {}},
			Output: []registry.RecipeItem{{Name: blockname.OakPlanks, Count: 2}},
		})
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.EditSmithing(func(s *registry.Smithing) error {
		return s.Set(registry.SmithingRecipe{ID: "test:smith", Base: crafting.AnyVariant(itemname.Stick), Addition: crafting.AnyVariant(itemname.Apple), Result: itemname.Diamond})
	}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	r.Crafting.Packet().Marshal(protocol.NewWriter(&buf, 0))
	var got packet.CraftingData
	got.Marshal(protocol.NewReader(bytes.NewReader(buf.Bytes()), 0, false))
	if len(got.ShapedRecipes) != 1 || got.ShapedRecipes[0].RecipeID != "test:shaped" || len(got.SmithingTransformRecipes) != 1 || got.SmithingTransformRecipes[0].RecipeID != "test:smith" {
		t.Errorf("read back %d shaped, %d smithing", len(got.ShapedRecipes), len(got.SmithingTransformRecipes))
	}
}
