package commandblock

import (
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
)

// seargeLines is how many seargeSays.searge lines the "help" easter egg picks from.
const seargeLines = 12

// The easter eggs of a command block, by the command written in it.
const (
	// seargeWord gives seargeAnswer.
	seargeWord   = "searge"
	seargeAnswer = "#itzlipofutzli"
	// seargeHelp gives one of the lines clients have by the key seargeLine and a number from 1.
	seargeHelp = "help"
	seargeLine = "seargeSays.searge"
)

// Base is what a command block and a command block minecart have in common: the command, its settings
// and what its last run gave. Set fields only on the owner of its region.
type Base struct {
	// saved keeps the saved keys Helix does not read, written back as they were.
	saved map[string]any
	// Command is the command text, trimmed when set from the editor; "" runs nothing.
	Command string
	// CustomName is the name set in the editor, "" for none: the name the command runs as.
	CustomName string
	// LastOutput is the first line of the last run's output (a translation key or text),
	// with LastOutputParams its parameters; kept only while TrackOutput is on.
	LastOutput       string
	LastOutputParams []string
	// TrackOutput keeps the last output for the editor's Previous Output box; on by default.
	TrackOutput bool
	// SuccessCount is the last run's success count, 0 for a failure or no run: what a
	// comparator reads (at most 15) and what a conditional block in front checks.
	SuccessCount int32
	// TickDelay is the delay in ticks: before a run when power arrives (unless
	// ExecuteOnFirstTick), between a repeating block's runs, and before a chain block's run.
	TickDelay int32
	// ExecuteOnFirstTick runs on the next tick when power arrives, not after TickDelay.
	ExecuteOnFirstTick bool
	// Version is BDS's command version, 57 for anything typed now.
	Version int32
	// LastExecution is the world tick of the last run, BDS's guard against a block running
	// twice in one tick.
	LastExecution int64
	// dirty marks a change not yet saved and sent.
	dirty bool
}

// setSuccess sets the success count, marking the block changed when it differs.
func (c *Base) setSuccess(n int32) {
	if c.SuccessCount != n {
		c.SuccessCount, c.dirty = n, true
	}
}

// clearOutput drops the last output and its parameters.
func (c *Base) clearOutput() {
	if c.LastOutput != "" || len(c.LastOutputParams) != 0 {
		c.LastOutput, c.LastOutputParams, c.dirty = "", nil, true
	}
}

// setOutput keeps a run's first output line when TrackOutput is on, and clears it when off, as BDS.
func (c *Base) setOutput(text string, params []string) {
	if !c.TrackOutput {
		c.clearOutput()
		return
	}
	if c.LastOutput != text || !slices.Equal(c.LastOutputParams, params) {
		c.LastOutput, c.LastOutputParams, c.dirty = text, params, true
	}
}

// delay is the wait before a run that power or Always Active starts: none with
// ExecuteOnFirstTick, else TickDelay.
func (c *Base) delay() int32 {
	if c.ExecuteOnFirstTick {
		return 0
	}
	return c.TickDelay
}

// runName is the name the command runs as: the custom name, else "!", ending in a colour reset.
func (c *Base) runName() string {
	name := c.CustomName
	if name == "" {
		name = noName
	}
	return name + nameEnd
}

// ShownOutput is the last output as one text, for clients that are not told its parameters apart.
func (c *Base) ShownOutput() string {
	return strings.TrimSpace(c.LastOutput + " " + strings.Join(c.LastOutputParams, " "))
}

// edit takes over what the editor asks of the command and its settings, in BDS's order: the command is
// trimmed and a new text resets the version, the success count goes to 0, then output tracking, delay,
// first-tick and name. Turning output tracking off clears the last output, a
// command that does not read says so there.
func (c *Base) edit(e Edit) {
	c.dirty = true
	if text := strings.TrimSpace(e.Command); text != c.Command {
		c.Command, c.Version = text, version
	}
	c.SuccessCount = 0
	c.TrackOutput = e.TrackOutput
	if !c.TrackOutput {
		c.clearOutput()
	}
	if e.Problem != nil {
		c.setOutput(e.Problem.Text, e.Problem.Params)
	}
	c.TickDelay = e.TickDelay
	c.ExecuteOnFirstTick = e.ExecuteOnFirstTick
	c.CustomName = e.Name
}

// perform runs the command as BDS: refused (ran is false) when the commandblocksenabled rule is off
// (success count 0) or it already ran this tick. An empty command counts as a run with success count 0.
// "searge" and "help" are BDS's easter eggs. Otherwise do runs the text under the name, its success count
// is kept and its first output line becomes LastOutput while TrackOutput is on. output reports that the
// run set the last output. Runs: owner of the region.
func (c *Base) perform(r *world.Region, rules *gamerule.Rules, do func(name, text string) (uint32, command.Message)) (ran, output bool) {
	if !rules.CommandBlocksEnabled {
		c.setSuccess(0)
		return false, false
	}
	now := r.CurrentTick()
	if c.LastExecution == now {
		return false, false
	}
	c.LastExecution = now
	text := strings.TrimSpace(c.Command)
	switch strings.ToLower(text) {
	case "":
		c.setSuccess(0)
		return true, false
	case seargeWord:
		c.setSuccess(1)
		c.setOutput(seargeAnswer, nil)
	case seargeHelp:
		c.setSuccess(1)
		c.setOutput(seargeLine+strconv.Itoa(1+r.Rand().IntN(seargeLines)), nil)
	default:
		successes, first := do(c.runName(), text)
		c.setSuccess(int32(min(successes, math.MaxInt32))) //nolint:gosec // held to int32
		c.setOutput(first.Text, first.Params)
	}
	return true, true
}

// load reads the saved keys as BDS does: missing keys keep what c has, LastOutput is read only while
// TrackOutput is on, and without Version it gets 2 if it is from the CommandJSON days, else today's.
func (c *Base) load(saved map[string]any) {
	c.saved = maps.Clone(saved)
	c.Command, _ = saved[keyCommand].(string)
	c.CustomName, _ = saved[keyCustomName].(string)
	if v, ok := saved[keyTrackOutput].(uint8); ok {
		c.TrackOutput = v != 0
	}
	if c.TrackOutput {
		c.LastOutput, _ = saved[keyLastOutput].(string)
	}
	if list, ok := saved[keyLastOutputParams].([]any); ok {
		c.LastOutputParams = make([]string, 0, len(list))
		for _, v := range list {
			if p, ok := v.(string); ok {
				c.LastOutputParams = append(c.LastOutputParams, p)
			}
		}
	}
	c.SuccessCount, _ = saved[keySuccessCount].(int32)
	if v, ok := saved[keyTickDelay].(int32); ok {
		c.TickDelay = v
	}
	if _, ok := saved[keyExecuteOnFirstTick]; ok {
		c.ExecuteOnFirstTick = flag(saved, keyExecuteOnFirstTick)
	}
	if v, ok := saved[keyVersion].(int32); ok {
		c.Version = v
	} else if _, old := saved[keyCommandJSON]; old {
		c.Version = versionJSON
	}
	c.LastExecution, _ = saved[keyLastExecution].(int64)
	for _, k := range baseKeys {
		delete(c.saved, k)
	}
}

// save writes the saved keys into m.
func (c *Base) save(m map[string]any) {
	m[keyCommand] = c.Command
	m[keyCustomName] = c.CustomName
	if c.CustomName != "" {
		m[keyFilteredName] = c.CustomName
	}
	m[keyRawOutput] = nbtnum.Bool(false)
	m[keyLastOutput] = truncateOutput(c.LastOutput)
	params := make([]any, len(c.LastOutputParams))
	for i, p := range c.LastOutputParams {
		params[i] = p
	}
	m[keyLastOutputParams] = params
	m[keyTrackOutput] = nbtnum.Bool(c.TrackOutput)
	m[keySuccessCount] = c.SuccessCount
	m[keyTickDelay] = c.TickDelay
	m[keyExecuteOnFirstTick] = nbtnum.Bool(c.ExecuteOnFirstTick)
	m[keyVersion] = c.Version
	m[keyLastExecution] = c.LastExecution
}
