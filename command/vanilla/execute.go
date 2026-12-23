package vanilla

import (
	"math"
	"strconv"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// BDS 1.26.70's /execute: chained subcommands that change who runs a command, where,
// facing which way and in which dimension, test conditions, and run a command for every
// context left. Each subcommand hands each of its contexts to the next one in turn, depth
// first, as BDS does. The client is sent BDS's chained overloads and words.
//
// if|unless score is in executescore.go.
//
// Not built: if|unless block with block states
// (no block state argument yet), comparing block entities in if|unless blocks, the eye height
// of entities other than players, and BDS's commands.execute.failed line for executors whose
// command failed.

var executeSpec = command.Spec{
	Name: "execute", Description: "commands.execute.description", Permission: command.GameDirectors,
	Overloads: []command.Runnable{
		executeAs{}, executeAt{}, executeIn{}, ExecutePositioned{}, executePositionedAs{},
		ExecuteRotated{}, executeRotatedAs{}, ExecuteFacing{}, executeFacingEntity{},
		ExecuteAlign{}, ExecuteAnchored{}, executeIfBlockStates{}, executeIfBlock{}, executeIfBlocks{}, executeIfEntity{},
		executeIfScore{}, executeIfScoreMatches{}, executeRun{},
	},
}

// execWordList is a fixed list of words /execute sends as one of BDS's enums.
type execWordList interface {
	// enum is the enum's name in BDS.
	enum() string
	// words are its options.
	words() []string
}

// execWord is a word from one of /execute's lists, L.
type execWord[L execWordList] string

// Type is the list's name in BDS.
func (execWord[L]) Type() string {
	var l L
	return l.enum()
}

// Options are the list's words.
func (execWord[L]) Options(command.Source) []string {
	var l L
	return l.words()
}

// The lists /execute uses, by BDS's names.
type (
	// optAs is Option_As: "as".
	optAs struct{}
	// optAt is Option_At: "at".
	optAt struct{}
	// optIn is Option_In: "in".
	optIn struct{}
	// optPositioned is Option_Positioned: "positioned".
	optPositioned struct{}
	// optRotated is Option_Rotated: "rotated".
	optRotated struct{}
	// optFacing is Option_Facing: "facing".
	optFacing struct{}
	// optEntity is Option_Entity: "entity", after facing.
	optEntity struct{}
	// optAlign is Option_Align: "align".
	optAlign struct{}
	// optAnchored is Option_Anchored: "anchored".
	optAnchored struct{}
	// optIfUnless is Option_If_Unless: "if" and "unless".
	optIfUnless struct{}
	// optBlock is Option_Condition_Block: "block".
	optBlock struct{}
	// optBlocks is Option_Condition_Blocks: "blocks".
	optBlocks struct{}
	// optCondEntity is Option_Condition_Entity: "entity", after if or unless.
	optCondEntity struct{}
	// optRun is Option_Run: "run".
	optRun struct{}
	// actorLocation is ActorLocation: "eyes" and "feet".
	actorLocation struct{}
	// scanMode is BlocksScanMode: "masked" and "all".
	scanMode struct{}
)

// enum is BDS's name of the list.
func (optAs) enum() string { return "Option_As" }

// words are the list's words.
func (optAs) words() []string { return []string{"as"} }

// enum is BDS's name of the list.
func (optAt) enum() string { return "Option_At" }

// words are the list's words.
func (optAt) words() []string { return []string{"at"} }

// enum is BDS's name of the list.
func (optIn) enum() string { return "Option_In" }

// words are the list's words.
func (optIn) words() []string { return []string{"in"} }

// enum is BDS's name of the list.
func (optPositioned) enum() string { return "Option_Positioned" }

// words are the list's words.
func (optPositioned) words() []string { return []string{"positioned"} }

// enum is BDS's name of the list.
func (optRotated) enum() string { return "Option_Rotated" }

// words are the list's words.
func (optRotated) words() []string { return []string{"rotated"} }

// enum is BDS's name of the list.
func (optFacing) enum() string { return "Option_Facing" }

// words are the list's words.
func (optFacing) words() []string { return []string{"facing"} }

// enum is BDS's name of the list.
func (optEntity) enum() string { return "Option_Entity" }

// words are the list's words.
func (optEntity) words() []string { return []string{"entity"} }

// enum is BDS's name of the list.
func (optAlign) enum() string { return "Option_Align" }

// words are the list's words.
func (optAlign) words() []string { return []string{"align"} }

// enum is BDS's name of the list.
func (optAnchored) enum() string { return "Option_Anchored" }

// words are the list's words.
func (optAnchored) words() []string { return []string{"anchored"} }

// enum is BDS's name of the list.
func (optIfUnless) enum() string { return "Option_If_Unless" }

// words are the list's words.
func (optIfUnless) words() []string { return []string{"if", "unless"} }

// enum is BDS's name of the list.
func (optBlock) enum() string { return "Option_Condition_Block" }

// words are the list's words.
func (optBlock) words() []string { return []string{"block"} }

// enum is BDS's name of the list.
func (optBlocks) enum() string { return "Option_Condition_Blocks" }

// words are the list's words.
func (optBlocks) words() []string { return []string{"blocks"} }

// enum is BDS's name of the list.
func (optCondEntity) enum() string { return "Option_Condition_Entity" }

// words are the list's words.
func (optCondEntity) words() []string { return []string{"entity"} }

// enum is BDS's name of the list.
func (optRun) enum() string { return "Option_Run" }

// words are the list's words.
func (optRun) words() []string { return []string{"run"} }

// enum is BDS's name of the list.
func (actorLocation) enum() string { return "ActorLocation" }

// words are the list's words.
func (actorLocation) words() []string { return []string{"eyes", "feet"} }

// enum is BDS's name of the list.
func (scanMode) enum() string { return "BlocksScanMode" }

// words are the list's words.
func (scanMode) words() []string { return []string{"masked", "all"} }

// ExecuteStep is one /execute subcommand: it takes a context and hands what it makes of it to
// the rest of the chain.
type ExecuteStep interface {
	command.Runnable
	// Step runs the subcommand for one context.
	Step(x *ExecuteRun, c *player.ContextSource)
}

// ExecuteRun is one run of /execute: where its lines go.
type ExecuteRun struct {
	// Out is the output of the whole /execute.
	Out *command.Output
	// origin is the player who typed it, told the lines of commands run on another region;
	// nil for another source, which gets none.
	origin *player.Player
}

// StartExecute runs a chain from the source's own context.
func StartExecute(s ExecuteStep, src command.Source, out *command.Output) {
	x := &ExecuteRun{Out: out}
	if p, ok := player.SourcePlayer(src); ok {
		x.origin = p
	}
	s.Step(x, player.NewContextSource(src))
}

// next hands a context to the rest of the chain.
func (x *ExecuteRun) next(ch command.Chain, c *player.ContextSource) {
	if s, ok := ch.Next.(ExecuteStep); ok {
		s.Step(x, c)
	}
}

// eachTarget resolves a selector from the context and calls fn for each target in the
// selector's order, failing as BDS does when nothing matches.
func (x *ExecuteRun) eachTarget(c *player.ContextSource, t command.Targets, fn func(t command.Target)) {
	list := c.Targets(t.Selector)
	if len(list) == 0 {
		if t.Selector.Kind == "" {
			x.Out.Fail("commands.generic.player.notFound")
			return
		}
		x.Out.Fail("commands.generic.noTargetMatch")
		return
	}
	for _, target := range list {
		fn(target)
	}
}

// executeAs is /execute as <origin> <chain>: run as each target.
type executeAs struct {
	Subcommand     execWord[optAs]
	Origin         command.Targets
	ChainedCommand command.Chain
}

// Run starts the chain.
func (e executeAs) Run(src command.Source, out *command.Output) { StartExecute(e, src, out) }

// Step runs the rest as each target, the place and rotation kept.
func (e executeAs) Step(x *ExecuteRun, c *player.ContextSource) {
	x.eachTarget(c, e.Origin, func(t command.Target) { x.next(e.ChainedCommand, c.WithExecutor(t)) })
}

// executeAt is /execute at <origin> <chain>: run at each target's position, rotation and
// dimension.
type executeAt struct {
	Subcommand     execWord[optAt]
	Origin         command.Targets
	ChainedCommand command.Chain
}

// Run starts the chain.
func (e executeAt) Run(src command.Source, out *command.Output) { StartExecute(e, src, out) }

// Step runs the rest at each target.
func (e executeAt) Step(x *ExecuteRun, c *player.ContextSource) {
	x.eachTarget(c, e.Origin, func(t command.Target) {
		feet, rot, dim, ok := player.TargetPosition(t)
		if !ok {
			return
		}
		at := c
		if dim != nil {
			at = at.WithDimension(dim, feet)
		}
		x.next(e.ChainedCommand, at.WithPosition(feet, t).WithRotation(rot.Yaw, rot.Pitch))
	})
}

// executeIn is /execute in <dimension> <chain>: run in another dimension.
type executeIn struct {
	Subcommand     execWord[optIn]
	Dimension      command.Dimension
	ChainedCommand command.Chain
}

// Run starts the chain.
func (e executeIn) Run(src command.Source, out *command.Output) { StartExecute(e, src, out) }

// netherScale is how many blocks of the other dimensions one nether block stands for, which
// /execute in scales x and z by going in or out of the nether, as BDS does.
const netherScale = 8

// Step runs the rest in the dimension, x and z scaled in or out of the nether.
func (e executeIn) Step(x *ExecuteRun, c *player.ContextSource) {
	h, ok := player.SourceHost(c)
	from := c.Dimension()
	if !ok || from == nil {
		x.Out.Fail("commands.schedule.invalidOrigin")
		return
	}
	to := h.DimensionNamed(string(e.Dimension))
	if to == nil {
		x.Out.Fail("commands.generic.exception")
		return
	}
	pos := c.Position()
	switch {
	case from.ID() != mcdb.Nether && to.ID() == mcdb.Nether:
		pos[0], pos[2] = pos[0]/netherScale, pos[2]/netherScale
	case from.ID() == mcdb.Nether && to.ID() != mcdb.Nether:
		pos[0], pos[2] = pos[0]*netherScale, pos[2]*netherScale
	}
	x.next(e.ChainedCommand, c.WithDimension(to, pos))
}

// ExecutePositioned is /execute positioned <position> <chain>.
type ExecutePositioned struct {
	Subcommand     execWord[optPositioned]
	Position       command.Position
	ChainedCommand command.Chain
}

// Run starts the chain.
func (e ExecutePositioned) Run(src command.Source, out *command.Output) { StartExecute(e, src, out) }

// Step runs the rest at the position, read from the context.
func (e ExecutePositioned) Step(x *ExecuteRun, c *player.ContextSource) {
	x.next(e.ChainedCommand, c.WithPosition(e.Position.Resolve(c), nil))
}

// executePositionedAs is /execute positioned as <origin> <chain>: at each target's
// position only.
type executePositionedAs struct {
	Subcommand          execWord[optPositioned]
	SecondarySubcommand execWord[optAs] `cmd:"secondary subcommand"`
	Origin              command.Targets
	ChainedCommand      command.Chain
}

// Run starts the chain.
func (e executePositionedAs) Run(src command.Source, out *command.Output) {
	StartExecute(e, src, out)
}

// Step runs the rest at each target's feet.
func (e executePositionedAs) Step(x *ExecuteRun, c *player.ContextSource) {
	x.eachTarget(c, e.Origin, func(t command.Target) {
		if feet, _, _, ok := player.TargetPosition(t); ok {
			x.next(e.ChainedCommand, c.WithPosition(feet, t))
		}
	})
}

// ExecuteRotated is /execute rotated <yaw> <pitch> <chain>; ~ is from the context's own.
type ExecuteRotated struct {
	Subcommand     execWord[optRotated]
	Yaw            command.RelativeFloat
	Pitch          command.RelativeFloat
	ChainedCommand command.Chain
}

// Run starts the chain.
func (e ExecuteRotated) Run(src command.Source, out *command.Output) { StartExecute(e, src, out) }

// Step runs the rest turned.
func (e ExecuteRotated) Step(x *ExecuteRun, c *player.ContextSource) {
	yaw, pitch := c.Rotation()
	x.next(e.ChainedCommand, c.WithRotation(e.Yaw.Resolve(yaw), e.Pitch.Resolve(pitch)))
}

// executeRotatedAs is /execute rotated as <origin> <chain>: with each target's rotation.
type executeRotatedAs struct {
	Subcommand          execWord[optRotated]
	SecondarySubcommand execWord[optAs] `cmd:"secondary subcommand"`
	Origin              command.Targets
	ChainedCommand      command.Chain
}

// Run starts the chain.
func (e executeRotatedAs) Run(src command.Source, out *command.Output) { StartExecute(e, src, out) }

// Step runs the rest with each target's rotation.
func (e executeRotatedAs) Step(x *ExecuteRun, c *player.ContextSource) {
	x.eachTarget(c, e.Origin, func(t command.Target) {
		if _, rot, _, ok := player.TargetPosition(t); ok {
			x.next(e.ChainedCommand, c.WithRotation(rot.Yaw, rot.Pitch))
		}
	})
}

// ExecuteFacing is /execute facing <position> <chain>: turned towards a point.
type ExecuteFacing struct {
	Subcommand     execWord[optFacing]
	Position       command.Position
	ChainedCommand command.Chain
}

// Run starts the chain.
func (e ExecuteFacing) Run(src command.Source, out *command.Output) { StartExecute(e, src, out) }

// Step runs the rest facing the point.
func (e ExecuteFacing) Step(x *ExecuteRun, c *player.ContextSource) {
	yaw, pitch := FacingAngles(c.Position(), e.Position.Resolve(c))
	x.next(e.ChainedCommand, c.WithRotation(yaw, pitch))
}

// executeFacingEntity is /execute facing entity <origin> <eyes|feet> <chain>.
type executeFacingEntity struct {
	Subcommand          execWord[optFacing]
	SecondarySubcommand execWord[optEntity] `cmd:"secondary subcommand"`
	Origin              command.Targets
	Anchor              execWord[actorLocation]
	ChainedCommand      command.Chain
}

// Run starts the chain.
func (e executeFacingEntity) Run(src command.Source, out *command.Output) {
	StartExecute(e, src, out)
}

// Step runs the rest facing each target's eyes or feet.
func (e executeFacingEntity) Step(x *ExecuteRun, c *player.ContextSource) {
	x.eachTarget(c, e.Origin, func(t command.Target) {
		feet, _, _, ok := player.TargetPosition(t)
		if !ok {
			return
		}
		if e.Anchor == "eyes" {
			feet[1] += player.TargetEyeHeight(t)
		}
		yaw, pitch := FacingAngles(c.Position(), feet)
		x.next(e.ChainedCommand, c.WithRotation(yaw, pitch))
	})
}

// FacingAngles are the yaw and pitch, in degrees, of looking from one point at another, as
// BDS works them out: a point nearer than 0.0001 gives yaw -90 and pitch 0.
func FacingAngles(from, to mgl32.Vec3) (yaw, pitch float32) {
	d := to.Sub(from)
	if d.Len() < 0.0001 {
		return -90, 0
	}
	yaw = float32(math.Atan2(float64(d[2]), float64(d[0]))*180/math.Pi) - 90
	pitch = float32(-math.Atan2(float64(d[1]), math.Hypot(float64(d[0]), float64(d[2]))) * 180 / math.Pi)
	return yaw, pitch
}

// ExecuteAlign is /execute align <axes> <chain>: the position floored on the axes named.
type ExecuteAlign struct {
	Subcommand     execWord[optAlign]
	Axes           string
	ChainedCommand command.Chain
}

// Run starts the chain.
func (e ExecuteAlign) Run(src command.Source, out *command.Output) { StartExecute(e, src, out) }

// Step runs the rest at the aligned position. Axes are x, y and z in any order, each once;
// anything else is BDS's invalid swizzle error.
func (e ExecuteAlign) Step(x *ExecuteRun, c *player.ContextSource) {
	var axis [3]bool
	found := 0
	for _, r := range e.Axes {
		if i := int(r - 'x'); i >= 0 && i < 3 && !axis[i] {
			axis[i] = true
			found++
		}
	}
	if len(e.Axes) > found {
		x.Out.Fail("commands.execute.align.invalidInput")
		return
	}
	pos := c.Position()
	for i, on := range axis {
		if on {
			pos[i] = float32(math.Floor(float64(pos[i])))
		}
	}
	x.next(e.ChainedCommand, c.WithPosition(pos, nil))
}

// ExecuteAnchored is /execute anchored <eyes|feet> <chain>.
type ExecuteAnchored struct {
	Subcommand     execWord[optAnchored]
	Anchored       execWord[actorLocation]
	ChainedCommand command.Chain
}

// Run starts the chain.
func (e ExecuteAnchored) Run(src command.Source, out *command.Output) { StartExecute(e, src, out) }

// Step runs the rest from the eyes or feet of the entity the position was taken from, so
// both ~ and ^ start there; a position not taken from an entity stays.
func (e ExecuteAnchored) Step(x *ExecuteRun, c *player.ContextSource) {
	t := c.PositionEntity()
	if t == nil {
		x.next(e.ChainedCommand, c)
		return
	}
	feet, _, _, ok := player.TargetPosition(t)
	if !ok {
		x.next(e.ChainedCommand, c)
		return
	}
	if e.Anchored == "eyes" {
		feet[1] += player.TargetEyeHeight(t)
	}
	x.next(e.ChainedCommand, c.WithPosition(feet, t))
}

// Condition ends an if or unless test for one context: when it passes the rest of the chain
// runs, or the last subcommand reports the pass; when it fails the context is dropped with
// BDS's failed-test line, wherever the test stands in the chain. count is given for the line
// of a pass (withCount) and of a failed unless.
func (x *ExecuteRun) Condition(c *player.ContextSource, word, kind string, pass bool, count int, withCount bool, ch command.Optional[command.Chain]) {
	if word == "unless" {
		pass = !pass
	}
	switch {
	case pass && ch.Set:
		x.next(ch.Value, c)
	case pass && withCount:
		x.Out.Success("commands.execute.trueConditionWithCount", strconv.Itoa(count))
	case pass:
		x.Out.Success("commands.execute.trueCondition")
	case withCount:
		x.Out.Fail("commands.execute.falseConditionWithCount", word, kind, strconv.Itoa(count))
	default:
		x.Out.Fail("commands.execute.falseCondition", word, kind)
	}
}

// conditionError is a test that could not look: BDS's error for why, then its failed-test
// line, for if and unless alike.
func (x *ExecuteRun) conditionError(word, kind, key string, params ...string) {
	x.Out.Fail(key, params...)
	x.Out.Fail("commands.execute.falseCondition", word, kind)
}

// executeIfBlock is /execute if|unless block <position> <block> [chain].
type executeIfBlock struct {
	Subcommand          execWord[optIfUnless]
	SecondarySubcommand execWord[optBlock] `cmd:"secondary subcommand"`
	Position            command.BlockPosition
	Block               command.Block
	ChainedCommand      command.Optional[command.Chain]
}

// executeIfBlockStates is /execute if|unless block <position> <block> <blockStates> [chain].
type executeIfBlockStates struct {
	Subcommand          execWord[optIfUnless]
	SecondarySubcommand execWord[optBlock] `cmd:"secondary subcommand"`
	Position            command.BlockPosition
	Block               command.Block
	BlockStates         command.BlockStates
	ChainedCommand      command.Optional[command.Chain]
}

// Run starts the chain.
func (e executeIfBlockStates) Run(src command.Source, out *command.Output) {
	StartExecute(e, src, out)
}

// Run starts the chain.
func (e executeIfBlock) Run(src command.Source, out *command.Output) { StartExecute(e, src, out) }

// Step tests the block without states, which match any.
func (e executeIfBlock) Step(x *ExecuteRun, c *player.ContextSource) {
	executeIfBlockStates{Subcommand: e.Subcommand, Position: e.Position, Block: e.Block, ChainedCommand: e.ChainedCommand}.Step(x, c)
}

// Step tests whether the block there is of the type named, with the states given.
func (e executeIfBlockStates) Step(x *ExecuteRun, c *player.ContextSource) {
	at := cube.Pos(e.Position.Resolve(c))
	if x.atBlock(e, c, at) {
		return
	}
	_, id, ok := player.BlockAt(c, c.Dimension(), at)
	if !ok || !inHeight(c, at[1]) || !inArea(c, at) {
		x.conditionError(string(e.Subcommand), "block", "commands.execute.outRangedDetectPosition",
			strconv.Itoa(at[0]), strconv.Itoa(at[1]), strconv.Itoa(at[2]))
		return
	}
	h, ok := player.SourceHost(c)
	if !ok {
		return
	}
	want, key, params := h.ParseCommandBlock(blockID(string(e.Block)), e.BlockStates)
	if key != "" {
		x.conditionError(string(e.Subcommand), "block", key, params...)
		return
	}
	x.Condition(c, string(e.Subcommand), "block", want.Matches(h, id), 0, false, e.ChainedCommand)
}

// atBlock takes a step the console typed to the region that holds the block at pos, as
// player.RunAtBlock; false when the step is to go on where it is.
func (x *ExecuteRun) atBlock(s ExecuteStep, c *player.ContextSource, pos cube.Pos) bool {
	return player.RunAtBlock(c, x.Out, pos, func(src command.Source, out *command.Output) {
		s.Step(&ExecuteRun{Out: out, origin: x.origin}, player.NewContextSource(src))
	})
}

// inHeight reports whether a y is inside the context dimension's build height.
func inHeight(c *player.ContextSource, y int) bool {
	d := c.Dimension()
	return d != nil && y >= d.Range()[0] && y <= d.Range()[1]
}

// blockID is a block name with the minecraft namespace when none is typed.
func blockID(name string) string {
	for i := range len(name) {
		if name[i] == ':' {
			return name
		}
	}
	return "minecraft:" + name
}

// executeIfBlocks is /execute if|unless blocks <begin> <end> <destination> <scan mode> [chain].
type executeIfBlocks struct {
	Subcommand          execWord[optIfUnless]
	SecondarySubcommand execWord[optBlocks] `cmd:"secondary subcommand"`
	Begin               command.BlockPosition
	End                 command.BlockPosition
	Destination         command.BlockPosition
	ScanMode            execWord[scanMode] `cmd:"scan mode"`
	ChainedCommand      command.Optional[command.Chain]
}

// Run starts the chain.
func (e executeIfBlocks) Run(src command.Source, out *command.Output) { StartExecute(e, src, out) }

// maxBlocksScan is the most blocks an if|unless blocks test compares.
const maxBlocksScan = 32768

// Step compares the area from begin to end with the same-sized area at destination, block by
// block, both layers (the liquid one too); masked leaves out the air of the source area. The
// count is the positions compared, on a full match.
func (e executeIfBlocks) Step(x *ExecuteRun, c *player.ContextSource) {
	word := string(e.Subcommand)
	b, en, d := e.Begin.Resolve(c), e.End.Resolve(c), e.Destination.Resolve(c)
	lo := cube.Pos{min(b[0], en[0]), min(b[1], en[1]), min(b[2], en[2])}
	hi := cube.Pos{max(b[0], en[0]), max(b[1], en[1]), max(b[2], en[2])}
	size := (hi[0] - lo[0] + 1) * (hi[1] - lo[1] + 1) * (hi[2] - lo[2] + 1)
	if size > maxBlocksScan {
		x.conditionError(word, "blocks", "commands.execute.ifUnlessBLocks.tooManyBlocks", strconv.Itoa(maxBlocksScan), strconv.Itoa(size))
		return
	}
	top := cube.Pos{d[0] + hi[0] - lo[0], d[1] + hi[1] - lo[1], d[2] + hi[2] - lo[2]}
	if !inHeight(c, lo[1]) || !inHeight(c, hi[1]) || !inHeight(c, d[1]) || !inHeight(c, top[1]) {
		x.conditionError(word, "blocks", "commands.generic.outOfWorld")
		return
	}
	if x.atBlock(e, c, lo) {
		return
	}
	dim := c.Dimension()
	count, same := 0, true
	for px := lo[0]; px <= hi[0] && same; px++ {
		for py := lo[1]; py <= hi[1] && same; py++ {
			for pz := lo[2]; pz <= hi[2] && same; pz++ {
				from := cube.Pos{px, py, pz}
				to := cube.Pos{d[0] + px - lo[0], d[1] + py - lo[1], d[2] + pz - lo[2]}
				name, fromID, ok := player.BlockAt(c, dim, from)
				if !ok || !inArea(c, from) {
					x.conditionError(word, "blocks", "commands.generic.sourceNotLoaded")
					return
				}
				_, toID, ok := player.BlockAt(c, dim, to)
				if !ok || !inArea(c, to) {
					x.conditionError(word, "blocks", "commands.generic.destinationNotLoaded")
					return
				}
				if e.ScanMode == "masked" && name == "minecraft:air" {
					continue
				}
				fromLiquid, _ := player.LiquidAt(c, dim, from)
				toLiquid, _ := player.LiquidAt(c, dim, to)
				if fromID != toID || fromLiquid != toLiquid {
					same = false
					break
				}
				count++
			}
		}
	}
	pass := same
	if word == "unless" {
		pass = !same
	}
	switch {
	case !pass && same:
		// A full match fails unless, with the count.
		x.Condition(c, word, "blocks", same, count, true, e.ChainedCommand)
	case !pass:
		x.Condition(c, word, "blocks", same, 0, false, e.ChainedCommand)
	default:
		x.Condition(c, word, "blocks", same, count, word == "if", e.ChainedCommand)
	}
}

// executeIfEntity is /execute if|unless entity <target> [chain].
type executeIfEntity struct {
	Subcommand          execWord[optIfUnless]
	SecondarySubcommand execWord[optCondEntity] `cmd:"secondary subcommand"`
	Target              command.Targets
	ChainedCommand      command.Optional[command.Chain]
}

// Run starts the chain.
func (e executeIfEntity) Run(src command.Source, out *command.Output) { StartExecute(e, src, out) }

// Step tests whether the selector, seen from the context, finds anything.
func (e executeIfEntity) Step(x *ExecuteRun, c *player.ContextSource) {
	found := len(c.Targets(e.Target.Selector)) > 0
	x.Condition(c, string(e.Subcommand), "entity", found, 0, false, e.ChainedCommand)
}

// executeRun is /execute run <command>: the command, run for the context.
type executeRun struct {
	Subcommand execWord[optRun]
	Command    command.CommandLine
}

// Run runs the command for the source as it is.
func (e executeRun) Run(src command.Source, out *command.Output) { StartExecute(e, src, out) }

// Step runs the command as the context's executor. Its lines are /execute's; one whose
// executor is on another region runs there at its next tick, and the player who typed /execute
// is told its lines then. It counts as a success at once, as in runLater.
func (e executeRun) Step(x *ExecuteRun, c *player.ContextSource) {
	here := player.SourceRegion(c)
	now := c.RunOnExecutor(func(c *player.ContextSource) {
		out := e.Command.Run(c)
		if player.SourceRegion(c) == here {
			x.Out.Append(out)
			return
		}
		if x.origin == nil {
			return
		}
		for _, m := range out.Messages() {
			x.origin.Run(func(p *player.Player) {
				if m.Translate {
					p.MessageTranslated(m.Text, m.Params...)
				} else {
					p.Message(m.Text)
				}
			})
		}
	})
	if !now {
		x.Out.Succeed()
	}
}
