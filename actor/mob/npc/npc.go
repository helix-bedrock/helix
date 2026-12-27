// Package npc is what an NPC says and looks like, and what players may change of it.
//
// API: advanced. It follows the game's own rules, measured on BDS 1.26.70.
package npc

import (
	"bytes"
	"encoding/json"
	"maps"
	"regexp"
	"strconv"
	"sync"

	"github.com/helix-bedrock/helix/game/dialogue"
	"github.com/helix-bedrock/protocol"
)

// The actor data an NPC is shown by.
const (
	// dataHas is 1 for an actor that is an NPC.
	dataHas = protocol.EntityDataKeyHasNPC
	// dataLook is the npc_data of its definition: the skins to pick from and how the client's window
	// shows them.
	dataLook = protocol.EntityDataKeyNPCData
	// dataActions is its own actions.
	dataActions = protocol.EntityDataKeyActions
	// dataText is what it says.
	dataText = protocol.EntityDataKeyInteractText
	// dataName is what it is called in its dialogue.
	dataName = protocol.EntityDataKeyNameRawText
	// dataVariant is its skin.
	dataVariant = protocol.EntityDataKeyVariant
)

// What the player is told a click on an NPC does.
const (
	// KeyTalk is for those who may only talk to it.
	KeyTalk = "action.interact.talk"
	// KeyEdit is for those who may change it.
	KeyEdit = "action.interact.edit"
)

// KeyEggRefused tells a player that they may not make an NPC with its spawn egg.
const KeyEggRefused = "item.spawn_egg.entity.npc.failed"

// component is minecraft:npc as a definition writes it.
type component struct {
	// Data is what clients are sent as it stands.
	Data json.RawMessage `json:"npc_data"`
}

// look is the part of npc_data the server reads.
type look struct {
	// Skins are the skins a player may pick, by index.
	Skins []struct {
		// Variant is the actor's variant with that skin.
		Variant int32 `json:"variant"`
	} `json:"skin_list"`
}

// fraction is a number with a fraction, which the game writes with a zero after it.
var fraction = regexp.MustCompile(`\d\.\d+`)

// State is all of an NPC but its body: name, text, actions and skin. Every change goes to the actor data
// clients see. Runs: all of it on the mob's region, but for PlayerScene.
type State struct {
	// mu guards saved.PlayerScenes, which is read from other regions too.
	mu sync.Mutex
	// set writes one value of the mob's actor data.
	set func(key int, value any)
	// skins are the variants a player may pick.
	skins []int32
	// saved is all of it that is saved.
	saved Saved
}

// Saved is what an NPC keeps in the world's save.
type Saved struct {
	// Name is what it is called in its dialogue, which need not be its name tag.
	Name dialogue.Text
	// Text is what it says.
	Text dialogue.Text
	// Actions are its own buttons and what runs when its dialogue opens and closes.
	Actions dialogue.Actions
	// Scene is the tag of the scene it was given for everybody, "" for none.
	Scene string
	// PlayerScenes are the tags of the scenes given for single players, by their unique ID.
	PlayerScenes map[int64]string
}

// New is the state of an NPC just made, called name, from its minecraft:npc component; set writes the mob's
// actor data.
func New(raw json.RawMessage, name string, set func(key int, value any)) *State {
	s := &State{set: set, saved: Saved{Name: dialogue.Text(name)}}
	var c component
	var l look
	if json.Unmarshal(raw, &c) == nil && json.Unmarshal(c.Data, &l) == nil {
		var line bytes.Buffer
		_ = json.Compact(&line, c.Data) // it was read just now
		set(dataLook, fraction.ReplaceAllString(line.String(), "${0}0")+"\n")
	}
	for _, skin := range l.Skins {
		s.skins = append(s.skins, skin.Variant)
	}
	set(dataHas, uint8(1))
	set(dataVariant, int32(0))
	s.show()
	return s
}

// show writes what may change to the actor data.
func (s *State) show() {
	s.set(dataActions, s.saved.Actions.Data())
	s.set(dataText, string(s.saved.Text))
	s.set(dataName, string(s.saved.Name))
}

// Saved is what is saved of the NPC.
func (s *State) Saved() Saved {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.saved
	v.PlayerScenes = maps.Clone(v.PlayerScenes)
	return v
}

// Restore puts back what was saved.
func (s *State) Restore(v Saved) {
	s.mu.Lock()
	s.saved = v
	s.mu.Unlock()
	s.show()
}

// SetName changes what the NPC is called in its dialogue; its name tag stays.
func (s *State) SetName(name string) {
	s.saved.Name = dialogue.Text(name)
	s.show()
}

// SetText changes what the NPC says.
func (s *State) SetText(text string) {
	s.saved.Text = dialogue.Text(text)
	s.show()
}

// SetActions changes the NPC's own actions.
func (s *State) SetActions(l dialogue.Actions) {
	s.saved.Actions = l
	s.show()
}

// SetSkin gives the NPC a skin of its list; an index outside it changes nothing.
func (s *State) SetSkin(index int) {
	if index >= 0 && index < len(s.skins) {
		s.set(dataVariant, s.skins[index])
	}
}

// SetScene gives the NPC a scene for everybody: its text, its actions and its name, if the scene has one.
// Scenes given for single players are gone then.
func (s *State) SetScene(sc *dialogue.Scene) {
	if sc.NPCName != "" {
		s.saved.Name = sc.NPCName
	}
	s.saved.Text, s.saved.Actions, s.saved.Scene = sc.Text, sc.Actions, sc.Tag
	s.mu.Lock()
	s.saved.PlayerScenes = nil
	s.mu.Unlock()
	s.show()
}

// SetPlayerScene gives the NPC a scene for one player alone, by their unique ID.
func (s *State) SetPlayerScene(player int64, sc *dialogue.Scene) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.saved.PlayerScenes == nil {
		s.saved.PlayerScenes = map[int64]string{}
	}
	s.saved.PlayerScenes[player] = sc.Tag
}

// PlayerScene is the tag of the scene given for a player alone, "" for none. Runs: anywhere.
func (s *State) PlayerScene(player int64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saved.PlayerScenes[player]
}

// Actions are the actions a player sees who was shown the scene of a tag: the scene's, or the NPC's own if
// there is no such scene.
func (s *State) Actions(l *dialogue.Library, tag string) dialogue.Actions {
	if sc, ok := l.Find(tag); ok {
		return sc.Actions
	}
	return s.saved.Actions
}

// The families of skins, as old worlds name them.
const (
	skinVillagers    = "npc"
	skinScientists   = "npc_scientist"
	skinBeekeepers   = "npc_apiary"
	skinTeachers     = "npc_teacher"
	skinConstruction = "npc_construction"
	skinAgriculture  = "npc_Agriculture"
	skinBusiness     = "npc_EverydayBusiness"
	skinBusinessMobs = "npc_BusinessMobs"
	skinKiosk        = "npc_Kiosk"
)

// oldSkins are the families of skins in the order of the skin list, with how many each has. A skin's name in
// an old world is its family's and its number in it, from 1.
var oldSkins = []struct {
	family string
	count  int
}{
	{skinVillagers, 10}, {skinScientists, 10}, {skinBeekeepers, 5}, {skinTeachers, 5}, {skinConstruction, 5},
	{skinAgriculture, 10}, {skinBusiness, 5}, {skinBusinessMobs, 5}, {skinKiosk, 5},
}

// OldSkin is the index in the skin list of a skin by the name old worlds have, false for no such name.
func OldSkin(name string) (int, bool) {
	first := 0
	for _, f := range oldSkins {
		for n := range f.count {
			if name == f.family+"_"+strconv.Itoa(n+1) {
				return first + n, true
			}
		}
		first += f.count
	}
	return 0, false
}
