// Package dialogue holds what NPCs say: the scenes of a world's behaviour packs, and the buttons and
// commands of a scene or of an NPC of its own.
//
// API: advanced. It follows the game's own files and rules.
package dialogue

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// Where scenes are in a pack.
const (
	// folder holds a pack's dialogue files.
	folder = "dialogue"
	// suffix ends the name of a dialogue file.
	suffix = ".json"
)

// byteOrderMark may stand at the start of a file and is no part of it.
var byteOrderMark = []byte("\xEF\xBB\xBF")

// Text is something a dialogue shows: plain text, or a raw text message, kept as JSON and a line break
// as the game keeps it.
type Text string

// UnmarshalJSON reads both ways a file writes a text.
func (t *Text) UnmarshalJSON(b []byte) error {
	var plain string
	if json.Unmarshal(b, &plain) == nil {
		*t = Text(plain)
		return nil
	}
	var raw bytes.Buffer
	if err := json.Compact(&raw, b); err != nil {
		return err
	}
	raw.WriteByte('\n')
	*t = Text(raw.String())
	return nil
}

// Scene is one dialogue of a pack.
type Scene struct {
	// Tag is what commands name it by.
	Tag string
	// NPCName is what the NPC is called in it, empty to leave its own name.
	NPCName Text
	// Text is what the NPC says.
	Text Text
	// Actions are its buttons, then what runs when it opens, then what runs when it closes.
	Actions Actions
}

// Library is the scenes of a world. It does not change once loaded, so it may be read anywhere.
type Library struct {
	// byTag are the scenes by tag.
	byTag map[string]*Scene
}

// Find is the scene of a tag.
func (l *Library) Find(tag string) (*Scene, bool) {
	if l == nil {
		return nil, false
	}
	s, ok := l.byTag[tag]
	return s, ok
}

// file is a dialogue file.
type file struct {
	// Dialogue is all it holds.
	Dialogue struct {
		// Scenes are its scenes.
		Scenes []sceneFile `json:"scenes"`
	} `json:"minecraft:npc_dialogue"`
}

// sceneFile is a scene as a file writes it.
type sceneFile struct {
	// Tag is the scene's.
	Tag string `json:"scene_tag"`
	// NPCName is the NPC's name in it.
	NPCName Text `json:"npc_name"`
	// Text is what the NPC says.
	Text Text `json:"text"`
	// OnOpen and OnClose are the commands that run when it opens and closes.
	OnOpen  []string `json:"on_open_commands"`
	OnClose []string `json:"on_close_commands"`
	// Buttons are its buttons.
	Buttons []struct {
		// Name is what the button says.
		Name Text `json:"name"`
		// Commands run when it is pressed.
		Commands []string `json:"commands"`
	} `json:"buttons"`
}

// scene is the scene the file describes.
func (f sceneFile) scene() *Scene {
	s := &Scene{Tag: f.Tag, NPCName: f.NPCName, Text: f.Text}
	for _, b := range f.Buttons {
		s.Actions = append(s.Actions, newAction(ModeButton, string(b.Name), b.Commands))
	}
	if len(f.OnOpen) > 0 {
		s.Actions = append(s.Actions, newAction(ModeOpen, "", f.OnOpen))
	}
	if len(f.OnClose) > 0 {
		s.Actions = append(s.Actions, newAction(ModeClose, "", f.OnClose))
	}
	return s
}

// Load reads the scenes of packs, the topmost first: of two scenes of one tag the topmost pack's counts.
// It returns what loaded together with what was wrong with the rest.
func Load(packs []fs.FS) (*Library, []error) {
	l := &Library{byTag: map[string]*Scene{}}
	var problems []error
	for _, files := range packs {
		err := fs.WalkDir(files, folder, func(name string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || !strings.EqualFold(path.Ext(name), suffix) {
				return err
			}
			if err := l.read(files, name); err != nil {
				problems = append(problems, fmt.Errorf("dialogue: %s: %w", name, err))
			}
			return nil
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			problems = append(problems, fmt.Errorf("dialogue: %w", err))
		}
	}
	return l, problems
}

// read adds the scenes of one file.
func (l *Library) read(files fs.FS, name string) error {
	raw, err := fs.ReadFile(files, name)
	if err != nil {
		return err
	}
	var f file
	if err := json.Unmarshal(bytes.TrimPrefix(raw, byteOrderMark), &f); err != nil {
		return err
	}
	for _, s := range f.Dialogue.Scenes {
		if _, taken := l.byTag[s.Tag]; !taken && s.Tag != "" {
			l.byTag[s.Tag] = s.scene()
		}
	}
	return nil
}
