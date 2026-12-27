package npc

import "github.com/helix-bedrock/helix/game/dialogue"

// The keys an NPC saves its state under. BDS spells the text's so.
const (
	keyNPCName    = "RawtextName"
	keyNPCText    = "InterativeText"
	keyNPCActions = "Actions"
	keyNPCScene   = "SceneName"
	// keyNPCPlayerScenes is a list with the scene of each player given one of their own.
	keyNPCPlayerScenes = "PlayerSceneMapping"
	keyNPCPlayer       = "PlayerID"
	// keyNPCOldSkin and keyNPCOldPage are what old worlds have: the name of its skin, and the page
	// its one button opened.
	keyNPCOldSkin = "SkinId"
	keyNPCOldPage = "Url"
)

// Field is one value of an NPC's save.
type Field struct {
	// Key is the game's name of the value.
	Key string
	// Save is the value as the game writes it, nil to leave the key out.
	Save func(s *State) any
	// Load puts a saved value back; v is nil when the save has no such key.
	Load func(s *State, v any)
}

// Fields are the values an NPC saves.
var Fields = []Field{
	npcText(keyNPCName, func(v *Saved) *dialogue.Text { return &v.Name }),
	npcText(keyNPCText, func(v *Saved) *dialogue.Text { return &v.Text }),
	{keyNPCActions, func(s *State) any { return s.Saved().Actions.Data() }, func(s *State, v any) {
		text, _ := v.(string)
		s.change(func(v *Saved) { v.Actions = dialogue.SavedActions(text) })
	}},
	{keyNPCScene, func(s *State) any {
		if tag := s.Saved().Scene; tag != "" {
			return tag
		}
		return nil
	}, func(s *State, v any) {
		tag, _ := v.(string)
		s.change(func(v *Saved) { v.Scene = tag })
	}},
	{keyNPCPlayerScenes, func(s *State) any {
		scenes := s.Saved().PlayerScenes
		list := make([]any, 0, len(scenes))
		for id, tag := range scenes {
			list = append(list, map[string]any{keyNPCPlayer: id, keyNPCScene: tag})
		}
		return list
	}, func(s *State, v any) {
		list, _ := v.([]any)
		scenes := map[int64]string{}
		for _, e := range list {
			m, _ := e.(map[string]any)
			id, ok := m[keyNPCPlayer].(int64)
			if tag, _ := m[keyNPCScene].(string); ok {
				scenes[id] = tag
			}
		}
		s.change(func(v *Saved) { v.PlayerScenes = scenes })
	}},
	{keyNPCOldSkin, unsaved, func(s *State, v any) {
		name, _ := v.(string)
		if i, ok := OldSkin(name); ok {
			s.SetSkin(i)
		}
	}},
	{keyNPCOldPage, unsaved, func(s *State, v any) {
		if page, ok := v.(string); ok {
			s.change(func(v *Saved) { v.Actions = append(v.Actions, dialogue.OldPage(page)) })
		}
	}},
}

// unsaved is the value of a key that is only read, from old worlds.
func unsaved(*State) any { return nil }

// npcText is one of an NPC's texts, empty for a save without it.
func npcText(key string, of func(v *Saved) *dialogue.Text) Field {
	return Field{Key: key, Save: func(s *State) any {
		v := s.Saved()
		return string(*of(&v))
	}, Load: func(s *State, v any) {
		text, _ := v.(string)
		s.change(func(v *Saved) { *of(v) = dialogue.Text(text) })
	}}
}

// change changes what is saved of an NPC being loaded.
func (s *State) change(change func(v *Saved)) {
	v := s.Saved()
	change(&v)
	s.Restore(v)
}
