package command

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/world/cube"
)

// Text is the rest of the line, spaces and all: a chat message, say.
type Text string

// JSON is a JSON value taking the rest of the line, such as /give's components.
type JSON string

// TimeMarker is the name of a moment of a clock's day, such as noon, with or without its
// namespace. Clients offer the markers of the clocks they know.
type TimeMarker string

// Literal is a fixed word, such as "set" in /time set. Its word is the field's cmd tag.
type Literal struct{}

// Chain is the rest of a chained command such as /execute: the next subcommand, read
// against the same command's struct overloads. A command with a Chain argument is sent to
// clients as BDS sends /execute, and its Targets are not resolved while the line is read:
// their List is empty, and the command resolves Selector itself from the source each
// subcommand gives. Chain comes last; Optional[Chain] lets a subcommand end the line.
type Chain struct {
	// Next is the next subcommand: the overload struct it matched, filled with its values.
	Next Runnable
}

// CommandLine is a whole command typed as the last argument, as /execute run takes it,
// with or without the slash. Its syntax is checked when the line is read; Run runs it.
type CommandLine struct {
	// line is the command as typed.
	line string
	// name is the command's own name, whichever alias was typed.
	name string
	// m is the manager that runs it.
	m *Manager
}

// String is the command as typed.
func (l CommandLine) String() string { return l.line }

// Command is the name of the command, its own one whichever alias was typed.
func (l CommandLine) Command() string { return l.name }

// Run runs the command for a source, through the same manager, middleware included, and
// returns what the source is told.
func (l CommandLine) Run(src Source) *Output {
	if l.m == nil {
		return &Output{}
	}
	return l.m.Execute(src, l.line)
}

// Coord is one coordinate as typed: a number, ~ (from the source) or ^ (along where the
// source looks), with an offset.
type Coord struct {
	Value float64
	// Relative is ~, Local is ^.
	Relative, Local bool
}

// Position is three coordinates, such as "~ ~1 ~" or "10 64 -3". When one is read from a
// command line, an x or z typed as a whole number is the middle of that block, as in BDS:
// "10 64 -3" is 10.5 64 -2.5, and "10.0 64 -3.0" is exactly that point.
type Position struct{ X, Y, Z Coord }

// MaxCoord is how far from the middle of the world a place can be, in every direction.
const MaxCoord = 30_000_000

// Resolve is the position as seen from a source, no farther out than MaxCoord in any direction,
// as BDS holds every place a command names.
func (p Position) Resolve(src Source) mgl32.Vec3 {
	at := src.Position()
	if p.X.Local {
		yaw, pitch := src.Rotation()
		at = LocalOffset(at, yaw, pitch, p.X.Value, p.Y.Value, p.Z.Value)
	} else {
		at = mgl32.Vec3{coordAt(p.X, at[0]), coordAt(p.Y, at[1]), coordAt(p.Z, at[2])}
	}
	for i, v := range at {
		at[i] = mgl32.Clamp(v, -MaxCoord, MaxCoord)
	}
	return at
}

// coordAt is one coordinate from where the source is.
func coordAt(c Coord, from float32) float32 {
	if c.Relative {
		return from + float32(c.Value)
	}
	return float32(c.Value)
}

// LocalOffset moves left, up and forward from a point by where it looks, as ^ does.
func LocalOffset(at mgl32.Vec3, yaw, pitch float32, left, up, forward float64) mgl32.Vec3 {
	y, p := float64(yaw)*math.Pi/180, float64(pitch)*math.Pi/180
	fwd := mgl32.Vec3{float32(-math.Sin(y) * math.Cos(p)), float32(-math.Sin(p)), float32(math.Cos(y) * math.Cos(p))}
	upv := mgl32.Vec3{float32(-math.Sin(y) * math.Sin(p)), float32(math.Cos(p)), float32(math.Cos(y) * math.Sin(p))}
	lft := upv.Cross(fwd)
	return at.Add(lft.Mul(float32(left))).Add(upv.Mul(float32(up))).Add(fwd.Mul(float32(forward)))
}

// RelativeFloat is one number that may be relative with ~, such as a rotation: BDS's
// RelativeFloat, sent as its "value" argument type.
type RelativeFloat struct {
	Value    float64
	Relative bool
}

// Resolve is the number from a starting value: itself, or from plus it for ~.
func (f RelativeFloat) Resolve(from float32) float32 {
	if f.Relative {
		return from + float32(f.Value)
	}
	return float32(f.Value)
}

// BlockPosition is three coordinates naming a block. They are read as a Position's are, so
// a whole x or z holds the block's middle; Resolve gives the block itself.
type BlockPosition struct{ X, Y, Z Coord }

// blockNudge is what BDS adds to each coordinate of a command's position before it takes
// the block, so a position a hair under a block's edge, such as a relative one off by float
// error, names the block above it.
const blockNudge = 0.001

// Resolve is the block as seen from a source, by cube.PosAt: a coordinate past the world's
// 32-bit block coordinates names a block no chunk holds, never one near 0.
func (p BlockPosition) Resolve(src Source) [3]int {
	v := Position(p).Resolve(src)
	return cube.PosAt(float64(v[0]+blockNudge), float64(v[1]+blockNudge), float64(v[2]+blockNudge))
}

// Targets are what a selector (@a, @p[r=5]) or a name found. The engine resolves them, so
// List holds its players and entities.
type Targets struct {
	Selector Selector
	List     []Target
}

// TargetsOrNone are Targets that may be nobody: the command itself says so, as /kick does with
// a line of its own.
type TargetsOrNone Targets

// ServerTargets are Targets for what concerns the whole server, such as /op: a name finds a player in
// any of its worlds (Selector.AnyWorld).
type ServerTargets Targets

// ServerTargetsOrNone are ServerTargets that may be nobody, as TargetsOrNone.
type ServerTargetsOrNone Targets

// ScoreHolders are who a scoreboard argument is about, as BDS's wildcard target reads it:
// "*" (Wildcard), a selector (its List found when the line is read, never empty), or a
// name, which is the online player with it (List) or else a fake player (List empty,
// Selector.Name the name).
type ScoreHolders struct {
	// Selector is what was typed; for a name, Selector.Name is the name.
	Selector Selector
	// Wildcard is "*": every identity the objective tracks, or the source itself where
	// BDS reads it so.
	Wildcard bool
	// List are the players and entities found.
	List []Target
}

// wildcard is the "*" that stands for all score holders or any number. Everywhere else it is
// a name like any other, which nobody has.
const wildcard = "*"

// WildcardInt is a whole number or "*" for any: BDS's wildcard int, as /scoreboard players
// test takes its bounds.
type WildcardInt struct {
	// Value is the number typed.
	Value int32
	// Any is "*".
	Any bool
}

// Or is the number, or def for "*".
func (w WildcardInt) Or(def int32) int32 {
	if w.Any {
		return def
	}
	return w.Value
}

// Operator is a /scoreboard players operation operator: +=, -=, *=, /=, %=, =, <, > or ><.
type Operator string

// Operators are the operators an Operator may be, as BDS accepts them.
var Operators = []string{"+=", "-=", "*=", "/=", "%=", "=", "<", ">", "><"}

// CompareOperator is a comparison, as /execute if score takes it: <, <=, =, >= or >.
type CompareOperator string

// CompareOperators are the comparisons a CompareOperator may be.
var CompareOperators = []string{"<", "<=", "=", ">=", ">"}

// BlockState is one state of a BlockStates argument.
type BlockState struct {
	// Name is the state's name, as typed.
	Name string
	// Value is a string, an int32 or a bool.
	Value any
}

// BlockStates is the block states argument, ["name"=value,...]. Its values are not checked
// against any block; the command does that.
type BlockStates []BlockState

// Suffixed is a whole number type written with a letter right after it, small or capital, such as
// the 5L of /xp or the 10s of /schedule.
type Suffixed interface{ Suffix() string }

// Levels is a whole number written with an l right after it, as /xp takes levels.
type Levels int32

// Suffix is what follows the number.
func (Levels) Suffix() string { return "l" }

// Range is a range of whole numbers as typed: 5, 1.., ..5 or 1..5, with a ! before it for
// everything else. The command reads it.
type Range string

// Enum is a string type whose values come from a list, shown as suggestions. Type names
// the list in the packet; types with the same name share it.
type Enum interface {
	Type() string
}

// EnumOptions is an Enum that gives its own options, per source if it wants: only a
// player's own homes, say. Without it the options are those set on the Manager.
type EnumOptions interface {
	Enum
	Options(src Source) []string
}

// DynamicEnum is an Enum whose options change while running (players online, warps): it
// is sent as BDS's soft enum, and Manager.RefreshEnum sends new options at once. As in
// BDS, any word a string argument takes is read for it, exactly as typed: the options are
// only suggestions, and the command checks the word. A number is no word without quotes.
type DynamicEnum interface {
	Enum
	Dynamic()
}

// PrefixedEnum is a DynamicEnum whose words all start with the same characters, as the # of a
// group's name. A word without them is a syntax error.
type PrefixedEnum interface {
	DynamicEnum
	Prefix() string
}

// PathEnum is a DynamicEnum of paths, such as functions' names: a word may have / inside.
type PathEnum interface {
	DynamicEnum
	Path()
}

// TypedEnum is an Enum whose value is the word as it was typed, whatever its case, instead of
// the option it matched.
type TypedEnum interface {
	Enum
	AsTyped()
}

// isDynamic reports whether an enum is a soft one.
func isDynamic(e Enum) bool {
	_, ok := e.(DynamicEnum)
	return ok
}

// Item is an item's name, from the game's Item list, which clients show with icons.
type Item string

// Type is BDS's name of the item list.
func (Item) Type() string { return EnumItem }

// Block is a block's name, from the game's Block list.
type Block string

// Type is BDS's name of the block list.
func (Block) Type() string { return EnumBlock }

// Optional is an argument that may be left out; Set says whether it was typed. Optional
// arguments come after all the others.
type Optional[T any] struct {
	Value T
	Set   bool
}

// optionalValue lets the reader find Optional's value type.
func (Optional[T]) optionalValue() reflect.Type { return reflect.TypeFor[T]() }

// optionalField is what Optional has.
type optionalField interface{ optionalValue() reflect.Type }

// kind is what an argument is, which decides how it is typed and sent.
type kind uint8

const (
	kindInt kind = iota
	kindFloat
	kindBool
	kindString
	kindText
	kindJSON
	kindPosition
	kindBlockPosition
	kindRelativeFloat
	kindTargets
	kindLiteral
	kindEnum
	kindChain
	kindCommandLine
	// kindScoreHolders is ScoreHolders, kindOperator Operator and kindCompare
	// CompareOperator.
	kindScoreHolders
	kindOperator
	kindCompare
	// kindWildcardInt is WildcardInt.
	kindWildcardInt
	// kindBlockStates is BlockStates.
	kindBlockStates
	// kindSuffixed is a Suffixed number.
	kindSuffixed
	// kindRange is Range.
	kindRange
	// kindTimeMarker is TimeMarker.
	kindTimeMarker
)

// param is one argument of an overload.
type param struct {
	name     string
	kind     kind
	optional bool
	// skipped is an optional argument with required ones after it: one that does not read is
	// taken as left out.
	skipped bool
	// none lets a target argument find nobody.
	none bool
	// anyWorld is Selector.AnyWorld for a kindTargets.
	anyWorld bool
	literal  string
	// suffix is what follows a Suffixed number.
	suffix string
	// list is the name of the list a literal is sent as.
	list string
	enum Enum
	// typ is the value's Go type.
	typ reflect.Type
}

// overload is one way to call a command.
type overload struct {
	params []param
	// run is called with the parsed values, in params order; a left out optional is the
	// zero reflect.Value.
	run func(src Source, values []reflect.Value, out *Output)
	// build fills the overload's struct with the parsed values, for a Chain; nil for a
	// Builder overload, which has no struct.
	build func(values []reflect.Value) Runnable
}

var (
	typeText                = reflect.TypeFor[Text]()
	typeJSON                = reflect.TypeFor[JSON]()
	typeLiteral             = reflect.TypeFor[Literal]()
	typePosition            = reflect.TypeFor[Position]()
	typeBlockPosition       = reflect.TypeFor[BlockPosition]()
	typeTargets             = reflect.TypeFor[Targets]()
	typeRelativeFloat       = reflect.TypeFor[RelativeFloat]()
	typeChain               = reflect.TypeFor[Chain]()
	typeCommandLine         = reflect.TypeFor[CommandLine]()
	typeEnum                = reflect.TypeFor[Enum]()
	typeTargetsOrNone       = reflect.TypeFor[TargetsOrNone]()
	typeServerTargets       = reflect.TypeFor[ServerTargets]()
	typeServerTargetsOrNone = reflect.TypeFor[ServerTargetsOrNone]()
	typeScoreHolders        = reflect.TypeFor[ScoreHolders]()
	typeOperator            = reflect.TypeFor[Operator]()
	typeCompare             = reflect.TypeFor[CompareOperator]()
	typeWildcardInt         = reflect.TypeFor[WildcardInt]()
	typeBlockStates         = reflect.TypeFor[BlockStates]()
	typeSuffixed            = reflect.TypeFor[Suffixed]()
	typeRange               = reflect.TypeFor[Range]()
	typeTimeMarker          = reflect.TypeFor[TimeMarker]()
	typeOptional            = reflect.TypeFor[optionalField]()
)

// paramOf works out the argument a Go type is.
func paramOf(name string, t reflect.Type, literal string) (param, error) {
	p := param{name: name, typ: t}
	if t.Implements(typeOptional) {
		inner, _ := reflect.Zero(t).Interface().(optionalField)
		v, err := paramOf(name, inner.optionalValue(), literal)
		if err != nil {
			return param{}, err
		}
		v.optional, v.typ = true, inner.optionalValue()
		return v, nil
	}
	switch {
	case t == typeText:
		p.kind = kindText
	case t == typeJSON:
		p.kind = kindJSON
	case t == typeLiteral:
		if literal == "" {
			return param{}, fmt.Errorf("argument %s: a Literal needs its word in the cmd tag", name)
		}
		word := strings.ToLower(literal)
		p.kind, p.literal, p.list = kindLiteral, word, word
	case t == typePosition:
		p.kind = kindPosition
	case t == typeBlockPosition:
		p.kind = kindBlockPosition
	case t == typeTargets:
		p.kind = kindTargets
	case t == typeTargetsOrNone:
		p.kind, p.none = kindTargets, true
	case t == typeServerTargets:
		p.kind, p.anyWorld = kindTargets, true
	case t == typeServerTargetsOrNone:
		p.kind, p.none, p.anyWorld = kindTargets, true, true
	case t == typeRelativeFloat:
		p.kind = kindRelativeFloat
	case t == typeChain:
		p.kind = kindChain
	case t == typeCommandLine:
		p.kind = kindCommandLine
	case t == typeScoreHolders:
		p.kind = kindScoreHolders
	case t == typeOperator:
		p.kind = kindOperator
	case t == typeCompare:
		p.kind = kindCompare
	case t == typeWildcardInt:
		p.kind = kindWildcardInt
	case t == typeBlockStates:
		p.kind = kindBlockStates
	case t.Implements(typeSuffixed) && t.Kind() == reflect.Int32:
		s, _ := reflect.Zero(t).Interface().(Suffixed)
		p.kind, p.suffix = kindSuffixed, s.Suffix()
	case t == typeRange:
		p.kind = kindRange
	case t == typeTimeMarker:
		p.kind = kindTimeMarker
	case t.Kind() == reflect.String && t.Implements(typeEnum):
		e, _ := reflect.Zero(t).Interface().(Enum)
		if e.Type() == "" {
			return param{}, fmt.Errorf("argument %s: enum %s has no type name", name, t)
		}
		p.kind, p.enum = kindEnum, e
	default:
		switch t.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			p.kind = kindInt
		case reflect.Float32, reflect.Float64:
			p.kind = kindFloat
		case reflect.Bool:
			p.kind = kindBool
		case reflect.String:
			p.kind = kindString
		default:
			return param{}, fmt.Errorf("argument %s: %s is not an argument type", name, t)
		}
	}
	return p, nil
}

// checkParams checks an overload's arguments, Text at the end, and marks the optional ones that
// others must follow.
func checkParams(params []param) error {
	required := false
	for i := len(params) - 1; i >= 0; i-- {
		p := &params[i]
		p.skipped = p.optional && required
		required = required || !p.optional
		if (p.kind == kindText || p.kind == kindJSON || p.kind == kindChain || p.kind == kindCommandLine) && i != len(params)-1 {
			return fmt.Errorf("argument %s: takes the rest of the line, so it comes last", p.name)
		}
	}
	return nil
}

// inlineTag marks a struct field whose own fields are arguments in its place, so overloads can
// share a run of them.
const inlineTag = ",inline"

// tagName is the struct tag that gives an argument another name than its field's.
const tagName = "cmd"

// The fields of an Optional.
const (
	// optionalValue is the value given.
	optionalValue = "Value"
	// optionalSet is whether one was given.
	optionalSet = "Set"
)

// argFields are a struct's exported fields in order, those of inline ones in their place, each
// with its index from the outermost struct, at.
func argFields(t reflect.Type, at []int) []reflect.StructField {
	var out []reflect.StructField
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		f.Index = append(slices.Clone(at), i)
		if f.Tag.Get(tagName) == inlineTag && f.Type.Kind() == reflect.Struct {
			out = append(out, argFields(f.Type, f.Index)...)
			continue
		}
		out = append(out, f)
	}
	return out
}

// structOverload reads a Runnable's fields as an overload.
func structOverload(r Runnable) (overload, error) {
	t := reflect.TypeOf(r)
	ptr := t.Kind() == reflect.Pointer
	if ptr {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return overload{}, fmt.Errorf("%s is not a struct", t)
	}
	var params []param
	var fields [][]int
	for _, f := range argFields(t, nil) {
		name, tag := argName(f.Name), f.Tag.Get(tagName)
		literal := ""
		if f.Type == typeLiteral {
			literal, name = tag, tag
		} else if tag != "" {
			name = tag
		}
		p, err := paramOf(name, f.Type, literal)
		if err != nil {
			return overload{}, err
		}
		params = append(params, p)
		fields = append(fields, f.Index)
	}
	if err := checkParams(params); err != nil {
		return overload{}, err
	}
	fill := func(values []reflect.Value) Runnable {
		v := reflect.New(t).Elem()
		for i, idx := range fields {
			if !values[i].IsValid() {
				continue
			}
			f := v.FieldByIndex(idx)
			if params[i].optional {
				f.FieldByName(optionalValue).Set(values[i].Convert(params[i].typ))
				f.FieldByName(optionalSet).SetBool(true)
				continue
			}
			f.Set(values[i].Convert(f.Type()))
		}
		run := v.Interface()
		if ptr {
			run = v.Addr().Interface()
		}
		r, _ := run.(Runnable)
		return r
	}
	return overload{params: params, build: fill, run: func(src Source, values []reflect.Value, out *Output) {
		if r := fill(values); r != nil {
			r.Run(src, out)
		}
	}}, nil
}

// argName is a field's name starting lower case.
func argName(field string) string {
	r, size := utf8.DecodeRuneInString(field)
	return string(unicode.ToLower(r)) + field[size:]
}
