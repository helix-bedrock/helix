package player

import (
	"bytes"
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/helix-bedrock/entity/component"
	"github.com/helix-bedrock/entity/jsonkey"
	"github.com/helix-bedrock/helix-data/identifier"
)

// Goal text of the path view (debug_pathview.go): above each mob, its running goals in green with
// their priority, each with a white line of its parameters from the mob's definition, then,
// after a blank line, the goals that stopped lately in gold with how long ago. A first line
// names the mob: its type, name tag and unique ID. Colours
// are § codes in the text, as in name tags. The text is rebuilt into a reused buffer each
// refresh and made a string only when it reads differently; ages go in half-second steps, so
// an idle mob's text changes at most twice a second.

const (
	// goalTextLines is how many lines the goal text has at most; what does not fit is
	// counted in a last "+N more" line.
	goalTextLines = 8
	// goalHistoryMax is how many stopped goals a mob's text lists at most, newest first.
	goalHistoryMax = 4
	// goalHistoryTicks is how long a stopped goal stays listed, in ticks (10 s).
	goalHistoryTicks = 200
	// goalTicksPerSecond turns ticks into the seconds shown (a tick is 1/20 s).
	goalTicksPerSecond = 20
	// goalAgeStep is the step ages are shown in, in ticks (half a second).
	goalAgeStep = goalTicksPerSecond / 2
	// goalParamsMax is how many parameters a goal's line shows at most.
	goalParamsMax = 4
	// goalStringMax is the longest string parameter shown, in bytes; longer ones are left
	// out.
	goalStringMax = 16
	// goalNameColour, goalIDColour, goalRunColour, goalParamColour and goalStopColour are the
	// § colour codes of the mob's name (aqua), its ID (yellow), running goals (green), their
	// parameters (white) and stopped goals (gold): all bright, since grey is hard to read
	// against the sky and the ground.
	goalNameColour  = "§b"
	goalIDColour    = "§e"
	goalRunColour   = "§a"
	goalParamColour = "§f"
	goalStopColour  = "§6"
)

// goalRun is one running goal.
type goalRun struct {
	// name is the goal's component name, such as "minecraft:behavior.random_stroll".
	name string
	// priority is its priority in the mob's definition (lower runs first).
	priority int32
}

// goalStopped is one goal that stopped running.
type goalStopped struct {
	// name is the goal's component name.
	name string
	// at is the manager tick it was first seen stopped.
	at uint64
}

// addRunning records one running goal into v.running; it is given to Mob.EachRunningGoal.
func (v *pathView) addRunning(name string, priority int32) {
	v.running = append(v.running, goalRun{name: name, priority: priority})
}

// goalText builds the mob's goal text into v.text, and, for a mob already shown, records
// the goals that stopped since its last refresh.
func (v *pathView) goalText(s *pathShown, o *Mob) {
	v.running = v.running[:0]
	o.m.EachRunningGoal(v.addRunning)
	slices.SortStableFunc(v.running, goalFirst)
	if s != nil {
		s.noteStopped(v.running, v.now)
	}
	v.text = v.text[:0]
	lines := 0
	// The mob's type, its name tag if it has one, and its unique ID.
	v.line(&lines)
	v.text = append(v.text, goalNameColour...)
	v.text = append(v.text, v.typeTitle(o.Type())...)
	if tag := o.NameTag(); tag != "" {
		v.text = append(v.text, goalParamColour+" \""...)
		v.text = append(v.text, tag...)
		v.text = append(v.text, '"')
	}
	if o.entity != nil {
		v.text = append(v.text, goalIDColour+" #"...)
		v.text = strconv.AppendInt(v.text, o.entity.UniqueID(), 10)
	}
	for i, g := range v.running {
		label := v.goalLabel(o, g.name)
		need := 1
		if label.params != "" {
			need = 2
		}
		left := len(v.running) - i - 1
		if lines+need > goalTextLines || left > 0 && lines+need > goalTextLines-1 {
			v.line(&lines)
			v.text = append(v.text, goalIDColour+"+"...)
			v.text = strconv.AppendInt(v.text, int64(left+1), 10)
			v.text = append(v.text, " more"...)
			return
		}
		v.line(&lines)
		v.text = append(v.text, goalRunColour...)
		v.text = append(v.text, label.title...)
		v.text = append(v.text, goalParamColour+" ("...)
		v.text = strconv.AppendInt(v.text, int64(g.priority), 10)
		v.text = append(v.text, ')')
		if label.params != "" {
			v.line(&lines)
			v.text = append(v.text, goalParamColour+"  "...)
			v.text = append(v.text, label.params...)
		}
	}
	if s == nil || len(s.history) == 0 || lines > goalTextLines-2 {
		return
	}
	if lines > 0 {
		// A blank line between running and stopped goals.
		v.line(&lines)
	}
	for _, h := range s.history {
		if lines >= goalTextLines {
			break
		}
		v.line(&lines)
		v.text = append(v.text, goalStopColour...)
		v.text = append(v.text, v.goalLabel(o, h.name).title...)
		v.text = append(v.text, ' ')
		steps := (v.now - h.at) / goalAgeStep
		v.text = strconv.AppendUint(v.text, steps/2, 10)
		if steps%2 == 0 {
			v.text = append(v.text, ".0s ago"...)
		} else {
			v.text = append(v.text, ".5s ago"...)
		}
	}
}

// line starts a new line of v.text (no break before the first) and counts it.
func (v *pathView) line(lines *int) {
	if *lines > 0 {
		v.text = append(v.text, '\n')
	}
	*lines++
}

// noteStopped records the goals of s.running not in running as stopped at now, forgets
// stopped goals that run again or are older than goalHistoryTicks, and keeps running.
func (s *pathShown) noteStopped(running []goalRun, now uint64) {
	for _, old := range s.running {
		if !goalIn(running, old.name) {
			// Newest first; the oldest past goalHistoryMax falls off.
			if len(s.history) < goalHistoryMax {
				s.history = append(s.history, goalStopped{})
			}
			copy(s.history[1:], s.history)
			s.history[0] = goalStopped{name: old.name, at: now}
		}
	}
	s.history = slices.DeleteFunc(s.history, func(h goalStopped) bool {
		return now-h.at > goalHistoryTicks || goalIn(running, h.name)
	})
	s.running = append(s.running[:0], running...)
}

// goalIn reports whether the named goal is in running.
func goalIn(running []goalRun, name string) bool {
	for _, g := range running {
		if g.name == name {
			return true
		}
	}
	return false
}

// goalFirst orders goals by priority, lowest (first to run) first.
func goalFirst(a, b goalRun) int { return cmp.Compare(a.priority, b.priority) }

// goalLabelText is what the goal text shows for one goal component.
type goalLabelText struct {
	// title is the goal's clean name, such as "Random Stroll"; params its parameter line,
	// such as "speed 1 · interval 120", "" with none.
	title, params string
}

// goalLabel is the goal's title and parameter line for the mob, worked out once for each
// goal name and each distinct parameter JSON.
func (v *pathView) goalLabel(o *Mob, name string) goalLabelText {
	if v.titles == nil {
		v.titles, v.params = map[string]string{}, map[string]string{}
	}
	title, ok := v.titles[name]
	if !ok {
		title = goalTitle(name)
		v.titles[name] = title
	}
	raw := o.m.GoalComponent(name)
	// Looking up string(raw) does not copy it; only a new JSON is stored.
	params, ok := v.params[string(raw)]
	if !ok {
		params = goalParams(raw)
		v.params[string(raw)] = params
	}
	return goalLabelText{title: title, params: params}
}

// goalTitle is a goal component's clean name: "minecraft:behavior.random_stroll" is
// "Random Stroll".
func goalTitle(name string) string {
	if i := strings.IndexByte(name, ':'); i >= 0 {
		name = name[i+1:]
	}
	name = strings.TrimPrefix(name, identifier.Short(component.BehaviorPrefix))
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '_' || r == '.' })
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// goalParams is the parameter line of a goal component's JSON: its numbers, true/false
// values and short strings, by key, skipping priority and nested objects and lists.
func goalParams(raw json.RawMessage) string {
	var fields map[string]any
	if len(bytes.TrimSpace(raw)) == 0 || json.Unmarshal(raw, &fields) != nil {
		return ""
	}
	parts := make([]string, 0, goalParamsMax)
	for _, k := range slices.Sorted(maps.Keys(fields)) {
		if k == jsonkey.Priority || len(parts) == goalParamsMax {
			continue
		}
		var val string
		switch x := fields[k].(type) {
		case float64:
			val = strconv.FormatFloat(x, 'f', -1, 64)
		case bool:
			val = strconv.FormatBool(x)
		case string:
			if len(x) > goalStringMax {
				continue
			}
			val = x
		default:
			continue
		}
		parts = append(parts, goalParamName(k)+" "+val)
	}
	return strings.Join(parts, " · ")
}

// goalParamName shortens a parameter's key for the line: "speed_multiplier" is "speed",
// "within_radius" is "radius", other underscores become spaces.
func goalParamName(k string) string {
	k = strings.TrimSuffix(k, "_multiplier")
	k = strings.TrimPrefix(k, "within_")
	return strings.ReplaceAll(k, "_", " ")
}

// typeTitle is the mob type's clean name, such as "Cow" for "minecraft:cow", worked out once
// for each type.
func (v *pathView) typeTitle(typ string) string {
	if v.titles == nil {
		v.titles, v.params = map[string]string{}, map[string]string{}
	}
	title, ok := v.titles[typ]
	if !ok {
		title = goalTitle(typ)
		v.titles[typ] = title
	}
	return title
}
