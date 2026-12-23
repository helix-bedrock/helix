package vanilla

import (
	"encoding/json"
	"strconv"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/protocol/packet"
)

// /gamerule and /daylock as BDS 1.26.70 has them: what they answer is what it answered.

var gameRuleSpec = command.Spec{
	Name: "gamerule", Description: "commands.gamerule.description", Permission: command.GameDirectors,
	Overloads: []command.Runnable{gameRuleList{}, gameRuleWaypoints{}, gameRuleBool{}, gameRuleInt{}},
}

// gameRuleList is /gamerule: every rule and its value.
type gameRuleList struct{}

// Run lists the rules in one line; with cheats off a player sees only those it may change.
func (gameRuleList) Run(src command.Source, out *command.Output) {
	if h, ok := hostOf(src, out); ok {
		out.Print(h.GameRules().List(cheatsAllowed(src)))
	}
}

// waypointsRule is the playerwaypoints rule's name, which takes words for values.
type waypointsRule string

// Type is the enum's name in BDS.
func (waypointsRule) Type() string { return "playerwaypointsRule" }

// Options is the one rule.
func (waypointsRule) Options(command.Source) []string { return []string{"playerwaypoints"} }

// AsTyped keeps the case the rule was typed in, which BDS answers with.
func (waypointsRule) AsTyped() {}

// waypointsValue is what playerwaypoints takes.
type waypointsValue string

// Type is the enum's name in BDS.
func (waypointsValue) Type() string { return "playerwaypointsValues" }

// Options are the values.
func (waypointsValue) Options(command.Source) []string { return []string{"everyone", "off"} }

// gameRuleWaypoints is /gamerule playerwaypoints <everyone|off>.
type gameRuleWaypoints struct {
	Rule  waypointsRule
	Value waypointsValue
}

// Run shows everyone on the locator bar or nobody.
func (c gameRuleWaypoints) Run(src command.Source, out *command.Output) {
	h, ok := hostOf(src, out)
	if !ok {
		return
	}
	h.SetGameRules(func(r *gamerule.Rules) {
		r.PlayerWaypoints = 0
		if c.Value == "everyone" {
			r.PlayerWaypoints = 1
		}
	})
	out.Success("commands.gamerule.success", string(c.Rule), string(c.Value))
}

// gameRuleBool is /gamerule <rule> [true|false].
type gameRuleBool struct {
	Rule  command.BoolGameRule
	Value command.Optional[bool]
}

// Run sets a true or false rule, or tells its value.
func (c gameRuleBool) Run(src command.Source, out *command.Output) {
	h, u := findRule(src, out, string(c.Rule))
	switch {
	case u == nil:
	case !c.Value.Set:
		tellRule(h, u, string(c.Rule), out)
	case ruleAllowed(src, u, string(c.Rule), out):
		h.SetGameRules(func(r *gamerule.Rules) { *u.Bool(r) = c.Value.Value })
		out.Success("commands.gamerule.success", string(c.Rule), strconv.FormatBool(c.Value.Value))
	}
}

// gameRuleInt is /gamerule <rule> [number].
type gameRuleInt struct {
	Rule  command.IntGameRule
	Value command.Optional[int32]
}

// Run sets a number rule within its limits, or tells its value.
func (c gameRuleInt) Run(src command.Source, out *command.Output) {
	h, u := findRule(src, out, string(c.Rule))
	switch {
	case u == nil:
	case !c.Value.Set:
		tellRule(h, u, string(c.Rule), out)
	case ruleAllowed(src, u, string(c.Rule), out) && inRange(out, c.Value.Value, u.Min, u.Max):
		h.SetGameRules(func(r *gamerule.Rules) { *u.Int(r) = c.Value.Value })
		out.Success("commands.gamerule.success", string(c.Rule), strconv.Itoa(int(c.Value.Value)))
	}
}

// cheatsAllowed is whether the source may do what needs cheats: always, but for a player while
// the world's cheats are off.
func cheatsAllowed(src command.Source) bool {
	s, limited := src.(command.CheatSource)
	return !limited || s.CheatsAllowed()
}

// ruleAllowed is whether the source may change the rule, failing with BDS's line when it needs
// cheats and they are off.
func ruleAllowed(src command.Source, u *gamerule.Rule, typed string, out *command.Output) bool {
	if u.Cheat && !cheatsAllowed(src) {
		out.Fail("commands.gamerule.type.nocheatsenabled", typed)
		return false
	}
	return true
}

// findRule is the source's server and the rule by its name; the rule is nil, and the output
// told, when either is missing.
func findRule(src command.Source, out *command.Output, name string) (*player.Host, *gamerule.Rule) {
	h, ok := hostOf(src, out)
	if !ok {
		return nil, nil
	}
	u, ok := gamerule.Find(name)
	if !ok {
		out.Fail("commands.gamerule.type.invalid", name)
		return nil, nil
	}
	return h, u
}

// tellRule answers with a rule's value, the rule named as it was typed.
func tellRule(h *player.Host, u *gamerule.Rule, typed string, out *command.Output) {
	r := h.GameRules()
	out.Print(typed + " = " + u.Text(&r))
}

// hostOf is the source's server; false, with the output told, when it has none.
func hostOf(src command.Source, out *command.Output) (*player.Host, bool) {
	h, ok := player.SourceHost(src)
	if !ok {
		out.Fail("commands.generic.dimension.notFound")
	}
	return h, ok
}

// dayLockTime is the time of day /daylock stops at: noon.
const dayLockTime = 6000

var dayLockSpec = command.Spec{
	Name: "daylock", Aliases: []string{"alwaysday"}, Description: "commands.daylock.description", Permission: command.GameDirectors,
	Overloads: []command.Runnable{dayLock{}},
}

// dayLock is /daylock [true|false].
type dayLock struct {
	Lock command.Optional[bool]
}

// Run moves on to the next noon and stops there, or lets days pass again. BDS answers the player with a text
// object in chat instead of a command's output.
func (c dayLock) Run(src command.Source, out *command.Output) {
	h, clock := worldClock(src, out)
	if h == nil {
		return
	}
	lock, key := !c.Lock.Set || c.Lock.Value, "commands.always.day.unlocked"
	if lock {
		key = "commands.always.day.locked"
		h.SetTime(daytime.NextOccurrence(clock.Time(), dayLockTime))
	}
	h.SetGameRules(func(r *gamerule.Rules) { r.DoDayLightCycle = !lock })
	out.Succeed()
	tellObject(src, key)
}

// tellObject tells the player running a command a translated line as a text object, as BDS
// does for lines that are not a command's output.
func tellObject(src command.Source, key string, params ...string) {
	p, ok := player.SourcePlayer(src)
	if !ok || !p.Host().GameRules().SendCommandFeedback {
		return
	}
	with := map[string]any{"rawtext": nil}
	if len(params) > 0 {
		list := make([]map[string]string, len(params))
		for i, s := range params {
			list[i] = map[string]string{"text": s}
		}
		with["rawtext"] = list
	}
	msg, err := json.Marshal(map[string]any{"rawtext": []any{map[string]any{"translate": key, "with": with}}})
	if err != nil {
		return
	}
	p.Send(&packet.Text{TextType: packet.TextTypeObject, Message: string(msg)})
}
