package world

import (
	"maps"
	"slices"
	"sync/atomic"

	"github.com/helix-bedrock/world/chunk"
)

// tagsKey is where BDS saves an actor's tags: a list of strings, newest first here.
const tagsKey = "Tags"

// Tags are the tags /tag put on the entity; read only. Runs: anywhere.
func (e *Entity) Tags() []string {
	if t := e.tags.Load(); t != nil {
		return *t
	}
	return nil
}

// HasTag reports whether the entity has a tag. Case matters. Runs: anywhere.
func (e *Entity) HasTag(tag string) bool { return slices.Contains(e.Tags(), tag) }

// SetTags replaces the entity's tags; the slice must not be changed afterwards. Runs: anywhere.
func (e *Entity) SetTags(tags []string) { e.tags.Store(&tags) }

// AddTag puts a tag on the entity; false if it has it already. Runs: anywhere.
func (e *Entity) AddTag(tag string) bool { return addTag(&e.tags, tag) }

// addTag puts a tag in tags; false if it is there already.
func addTag(tags *atomic.Pointer[[]string], tag string) bool {
	for {
		old := tags.Load()
		var next []string
		if old != nil {
			if slices.Contains(*old, tag) {
				return false
			}
			next = *old
		}
		next = append([]string{tag}, next...)
		if tags.CompareAndSwap(old, &next) {
			return true
		}
	}
}

// RemoveTag takes a tag off the entity; false if it does not have it. Runs: anywhere.
func (e *Entity) RemoveTag(tag string) bool { return removeTag(&e.tags, tag) }

// removeTag takes a tag out of tags; false if it is not there.
func removeTag(tags *atomic.Pointer[[]string], tag string) bool {
	for {
		old := tags.Load()
		if old == nil || !slices.Contains(*old, tag) {
			return false
		}
		next := slices.DeleteFunc(slices.Clone(*old), func(t string) bool { return t == tag })
		if tags.CompareAndSwap(old, &next) {
			return true
		}
	}
}

// LoadTags reads the tags saved in an actor's data.
func LoadTags(data map[string]any) []string {
	switch v := data[tagsKey].(type) {
	case []string:
		return slices.Clone(v)
	case []any:
		var out []string
		for _, t := range v {
			if s, ok := t.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// SaveTags puts the entity's tags into its saved data, which must be the caller's own.
func (e *Entity) SaveTags(data map[string]any) {
	if tags := e.Tags(); len(tags) > 0 {
		data[tagsKey] = tags
	} else {
		delete(data, tagsKey)
	}
}

// save is the entity's save with its tags.
func (e *Entity) save() (chunk.Entity, bool) {
	s, ok := e.conf.Save(e)
	if !ok {
		return s, false
	}
	if _, had := s.Data[tagsKey]; had || len(e.Tags()) > 0 {
		s.Data = maps.Clone(s.Data)
		e.SaveTags(s.Data)
	}
	return s, true
}
