package vanilla

import (
	"slices"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
)

// /tag as BDS 1.26.70 has it: words put on players and entities, saved with them, which the
// selector argument tag= looks for.

var tagSpec = command.Spec{
	Name: commandname.Tag, Permission: command.GameDirectors,
	Overloads: []command.Runnable{tagChange{}, tagList{}},
}

// tagAction is add or remove.
type tagAction string

// Type is the enum's name in BDS.
func (tagAction) Type() string { return commandenum.TagChangeAction }

// tagLines are the answers to a change of tags, by the action: when no target changed, when one
// did and when more did.
var tagLines = map[tagAction]struct{ failed, one, more string }{
	commandword.Add:    {messagekey.CommandsTagAddFailed, messagekey.CommandsTagAddSuccessSingle, messagekey.CommandsTagAddSuccessMultiple},
	commandword.Remove: {messagekey.CommandsTagRemoveFailed, messagekey.CommandsTagRemoveSuccessSingle, messagekey.CommandsTagRemoveSuccessMultiple},
}

// tagName is a tag.
type tagName string

// Type is the enum's name in BDS.
func (tagName) Type() string { return commandenum.TagValues }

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
		if c.Action == commandword.Add && e.AddTag(string(c.Name)) || c.Action == commandword.Remove && e.RemoveTag(string(c.Name)) {
			changed = append(changed, t.Name())
		}
	}
	lines := tagLines[c.Action]
	switch len(changed) {
	case 0:
		out.Fail(lines.failed)
	case 1:
		out.Success(lines.one, string(c.Name), changed[0])
	default:
		out.Success(lines.more, string(c.Name), strconv.Itoa(len(changed)))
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
	none, some, who := messagekey.CommandsTagListSingleEmpty, messagekey.CommandsTagListSingleSuccess, list[0].Name()
	if len(list) > 1 {
		none, some, who = messagekey.CommandsTagListMultipleEmpty, messagekey.CommandsTagListMultipleSuccess, strconv.Itoa(len(list))
	}
	if len(tags) == 0 {
		out.Success(none, who)
		return
	}
	out.Success(some, who, strconv.Itoa(len(tags)), listColour+strings.Join(tags, "§r, "+listColour)+"§r")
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
