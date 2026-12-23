package vanilla

import (
	"slices"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
)

// /tag as BDS 1.26.70 has it: words put on players and entities, saved with them, which the
// selector argument tag= looks for.

var tagSpec = command.Spec{
	Name: "tag", Description: "commands.tag.description", Permission: command.GameDirectors,
	Overloads: []command.Runnable{tagChange{}, tagList{}},
}

// tagAction is add or remove.
type tagAction string

// Type is the enum's name in BDS.
func (tagAction) Type() string { return "TagChangeAction" }

// Options are the actions.
func (tagAction) Options(command.Source) []string { return []string{"add", "remove"} }

// tagName is a tag.
type tagName string

// Type is the enum's name in BDS.
func (tagName) Type() string { return "TagValues" }

// Dynamic makes it a list of suggestions: any word is a tag.
func (tagName) Dynamic() {}

// tagChange is /tag <entity> <add|remove> <name>.
type tagChange struct {
	Entity command.ScoreHolders
	Action tagAction
	Name   tagName
}

// tagList is /tag <entity> list.
type tagList struct {
	Entity command.ScoreHolders
	List   command.Literal `cmd:"list"`
}

// Run puts the tag on the targets or takes it off, counting those it changed.
func (c tagChange) Run(_ command.Source, out *command.Output) {
	if len(c.Entity.List) == 0 {
		out.Fail(command.KeyNoTarget)
		return
	}
	var changed []string
	for _, t := range c.Entity.List {
		e := taggedOf(t)
		if e == nil {
			continue
		}
		if c.Action == "add" && e.AddTag(string(c.Name)) || c.Action == "remove" && e.RemoveTag(string(c.Name)) {
			changed = append(changed, t.Name())
		}
	}
	key := "commands.tag." + string(c.Action)
	switch len(changed) {
	case 0:
		out.Fail(key + ".failed")
	case 1:
		out.Success(key+".success.single", string(c.Name), changed[0])
	default:
		out.Success(key+".success.multiple", string(c.Name), strconv.Itoa(len(changed)))
	}
}

// Run lists the tags of one target, or every tag several of them have.
func (c tagList) Run(_ command.Source, out *command.Output) {
	list := c.Entity.List
	if len(list) == 0 {
		out.Fail(command.KeyNoTarget)
		return
	}
	var tags []string
	for _, t := range list {
		if e := taggedOf(t); e != nil {
			tags = append(tags, e.Tags()...)
		}
	}
	seen := make(map[string]bool, len(tags))
	tags = slices.DeleteFunc(tags, func(t string) bool {
		was := seen[t]
		seen[t] = true
		return was
	})
	key, who := "commands.tag.list.single.", list[0].Name()
	if len(list) > 1 {
		key, who = "commands.tag.list.multiple.", strconv.Itoa(len(list))
	}
	if len(tags) == 0 {
		out.Success(key+"empty", who)
		return
	}
	out.Success(key+"success", who, strconv.Itoa(len(tags)), "§a"+strings.Join(tags, "§r, §a")+"§r")
}

// tagged is what has tags.
type tagged interface {
	Tags() []string
	AddTag(tag string) bool
	RemoveTag(tag string) bool
}

// taggedOf is what has a target's tags, nil for nothing in the world.
func taggedOf(t command.Target) tagged {
	switch t := t.(type) {
	case *player.Player:
		if e := t.Entity(); e != nil {
			return e
		}
	case player.EntityTarget:
		return t
	}
	return nil
}
