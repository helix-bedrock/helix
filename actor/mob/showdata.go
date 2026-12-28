package mob

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/helix-bedrock/entity/sensor"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/protocol"
)

// This file writes the actor data that only tells clients what a mob's components are: how it is
// clicked, how it floats, whether falls hurt it. Compared on 1.26.70 in the AddActor of every mob type.

// containerTypeNone is the container type of an inventory whose component names no window.
const containerTypeNone = byte(256 - 9)

// The actor data mob classes start with besides what every mob has: a horse's state, use and rider's
// base, a slime's and a witch's use, a pufferfish's puff, how far a panda sits and lies, and whom a
// trader trades with.
var (
	horseShows = []DataValue{
		{Key: protocol.EntityDataKeyHorseFlags, Value: int64(0)},
		{Key: protocol.EntityDataKeyUnknownHorseInteger25, Value: int32(0)},
		{Key: protocol.EntityDataKeyBaseRuntimeID, Value: ""},
	}
	slimeShows      = []DataValue{{Key: protocol.EntityDataKeyClientEvent, Value: byte(0)}}
	witchShows      = []DataValue{{Key: protocol.EntityDataKeyUsingItem, Value: byte(0)}}
	pufferfishShows = []DataValue{{Key: protocol.EntityDataKeyPuffedState, Value: byte(0)}}
	pandaShows      = []DataValue{
		{Key: dataSitAmount, Value: float32(0)}, {Key: dataSitAmountPrev, Value: float32(0)},
		{Key: dataLayAmount, Value: float32(0)}, {Key: dataLayAmountPrev, Value: float32(0)},
	}
	traderShows = []DataValue{{Key: DataTradeTarget, Value: int64(0)}}
)

// showComponents writes the actor data of the mob's sensors, hit boxes, buoyancy and steps.
// Runs: rebuild, once they are all read.
func (m *Mob) showComponents() {
	s := m.states
	if s == nil {
		return
	}
	steps, floats, falls := float32(1), "", float32(1)
	if s.MovementSoundOffset != nil {
		steps = s.MovementSoundOffset.Value
	}
	if s.Buoyant != nil {
		floats = BuoyancyData(s.Buoyant.Config())
	}
	if m.RefusesFalls() {
		falls = 0
	}
	m.showUnless(protocol.EntityDataKeyMovementSoundDistanceOffset, steps, float32(1))
	m.showUnless(protocol.EntityDataKeyIsBuoyant, flagByte(s.Buoyant != nil), flagByte(false))
	m.showUnless(protocol.EntityDataKeyBuoyancyData, floats, "")
	m.showUnless(protocol.EntityDataKeyFallDamageMultiplier, falls, float32(1))
	m.hitBoxes = nil
	if s.CustomHitTest != nil {
		m.hitBoxes = hitBoxData(s.CustomHitTest.HitBoxes)
	}
}

// showUnless writes a key that starts as usual for every mob: one that never differed is not
// written, as the spawn packet has it anyway.
func (m *Mob) showUnless(key int, v, usual any) {
	if v != usual || slices.ContainsFunc(m.data, func(d DataValue) bool { return d.Key == key }) {
		m.setData(key, v)
	}
}

// HitBoxes is the boxes clients click the mob by as its actor data carries them, nil for a mob
// that is clicked by its own box. The map must not be written to. Runs: as ActorData.
func (m *Mob) HitBoxes() map[string]any { return m.hitBoxes }

// RefusesFalls reports a damage sensor that takes no fall, whoever is hurt. Runs: as ActorData.
func (m *Mob) RefusesFalls() bool {
	return m.sensors != nil && m.sensors.Damage != nil && refusesFalls(m.sensors.Damage.Config())
}

// refusesFalls reports a damage sensor that takes no fall, whoever is hurt.
func refusesFalls(c sensor.DamageSensorConfig) bool {
	for i := range c.Triggers {
		if t := &c.Triggers[i]; t.Cause == CauseFall && t.OnDamage == nil {
			return t.DealsDamage == sensor.DealsNo
		}
	}
	return false
}

// The keys of the hit boxes as clients read them: the list, and of each box its corners and what it
// turns around, all from the mob's place.
const (
	hitBoxList   = "Hitboxes"
	hitBoxMinX   = "MinX"
	hitBoxMinY   = "MinY"
	hitBoxMinZ   = "MinZ"
	hitBoxMaxX   = "MaxX"
	hitBoxMaxY   = "MaxY"
	hitBoxMaxZ   = "MaxZ"
	hitBoxPivotX = "PivotX"
	hitBoxPivotY = "PivotY"
	hitBoxPivotZ = "PivotZ"
)

// hitBoxData is the hit boxes as the client reads them: their corners from the mob's place, and
// what they turn around.
func hitBoxData(boxes []state.HitBox) map[string]any {
	list := make([]any, len(boxes))
	for i, b := range boxes {
		p, side, up := b.Pivot, b.Width/2, b.Height/2
		list[i] = map[string]any{
			hitBoxMinX: p.X - side, hitBoxMinY: p.Y - up, hitBoxMinZ: p.Z - side,
			hitBoxMaxX: p.X + side, hitBoxMaxY: p.Y + up, hitBoxMaxZ: p.Z + side,
			hitBoxPivotX: p.X, hitBoxPivotY: p.Y, hitBoxPivotZ: p.Z,
		}
	}
	return map[string]any{hitBoxList: list}
}

// BuoyancyData is minecraft:buoyant as actor data: what a client floats the actor by.
func BuoyancyData(c state.BuoyantConfig) string {
	data, err := json.Marshal(struct {
		ApplyGravity bool     `json:"apply_gravity"`
		Base         decimal  `json:"base_buoyancy"`
		WaveChance   decimal  `json:"big_wave_probability"`
		WaveSpeed    decimal  `json:"big_wave_speed"`
		AutoStep     bool     `json:"can_auto_step_from_liquid"`
		DragDown     decimal  `json:"drag_down_on_buoyancy_removed"`
		Liquids      []string `json:"liquid_blocks"`
		Movement     string   `json:"movement_type"`
	}{
		ApplyGravity: c.ApplyGravity, Base: decimal(c.BaseBuoyancy),
		WaveChance: decimal(c.BigWaveProbability), WaveSpeed: decimal(c.BigWaveSpeed),
		AutoStep: c.CanAutoStepFromLiquid, DragDown: decimal(c.DragDownOnRemoved),
		Liquids: c.LiquidBlocks, Movement: state.BuoyancyMovementNames()[c.Movement],
	})
	if err != nil {
		return ""
	}
	return string(data)
}

// decimal is a number the client's JSON always has a point in.
type decimal float32

// MarshalJSON writes the number with its point.
func (d decimal) MarshalJSON() ([]byte, error) {
	s := strconv.FormatFloat(float64(d), 'g', 16, 64)
	if !strings.ContainsAny(s, ".e") {
		s += ".0"
	}
	return []byte(s), nil
}
