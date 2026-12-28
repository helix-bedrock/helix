// Package molang reads and evaluates Molang as the behaviour data uses it.
//
// It stands in the expressions vanilla entities write in experience_reward,
// ambient_sound_interval, heartbeat, eat_block, property defaults and set_property. Numbers,
// strings, ! - * / + -, comparisons, && ||, ?: (and ? without an else, which is 0), and the
// math functions and queries below. Names are case-insensitive and q./v. are short for
// query./variable. as in BDS. Statements work too: variables (variable. stays with the mob,
// temp. ends with the evaluation), ??, braces and return. Loops, arrays, context. and arrow
// access are not supported: an expression using them does not compile and the component keeps
// its default.
//
// A query about something the engine does not have yet answers as BDS does for a mob without
// it: player_level 0.
//
// API: internal (what component files write; actor/mob is the way to a mob).
package molang

import (
	"math"
	"strings"

	"github.com/helix-bedrock/helix/game/direction"
)

// Subject is the mob an expression is about.
type Subject interface {
	// NextFloat is the mob's next random number, 0 to 1.
	NextFloat() float32
	// Property is the value of one of the mob's properties, the zero Value for one it does not have.
	Property(name string) Value
	// Query answers a query about the mob.
	Query(q Call, args Args) float32
	// Variables are the variable. ones the mob keeps.
	Variables() *Variables
}

// Variables are variables by their full name.
type Variables map[string]Value

// Args are the arguments of a query.
type Args []*Expr

// Text is argument i as the text it was written as.
func (a Args) Text(i int) string { return a[i].str }

// kind is a node of a parsed expression.
type kind uint8

const (
	kindNumber kind = iota
	kindString
	kindNeg
	kindNot
	kindBinary
	kindCond
	kindCall
	// kindVar reads a variable (variable. or temp.), str is its full name.
	kindVar
	// kindAssign stores args[1] in the variable args[0].
	kindAssign
	// kindCoalesce is ??: args[0], or args[1] when args[0] is a variable never set.
	kindCoalesce
	// kindBlock runs its args in order: a text with statements, or braces.
	kindBlock
	// kindReturn ends the expression with the value of args[0].
	kindReturn
)

// Call is a query or math function.
type Call uint8

const (
	callMathRandom Call = iota
	callMathRandomInt
	callMathDieRoll
	callMathDieRollInt
	callMathClamp
	callMathMin
	callMathMax
	callMathAbs
	callMathFloor
	callMathCeil
	callMathRound
	callMathTrunc
	callMathSqrt
	callMathMod
	callMathPow
	callMathLerp
	callMathPi
	// callMathSin to callMathInverseLerp are the functions that follow math.pi in molangMath.
	callMathSin
	callMathCos
	callMathAsin
	callMathAcos
	callMathAtan
	callMathAtan2
	callMathExp
	callMathLn
	callMathSign
	callMathCopySign
	callMathMinAngle
	callMathHermiteBlend
	callMathLerpRotate
	callMathInverseLerp
	// QueryLastHitByPlayer is query.last_hit_by_player: whether a player hurt the mob last.
	QueryLastHitByPlayer
	// QueryEquipmentCount is query.equipment_count: how many armour pieces the mob wears.
	QueryEquipmentCount
	// QueryIsBaby is query.is_baby: whether the mob is a baby.
	QueryIsBaby
	// QueryHasAnyFamily is query.has_any_family('name', ...): whether the mob is of one of the families.
	QueryHasAnyFamily
	// QueryHeadInWater is query.head_is_in_water: whether the mob's head is in water.
	QueryHeadInWater
	// QueryIsInWater is query.is_in_water: whether the mob touches water.
	QueryIsInWater
	// QueryIsUsingItem is query.is_using_item: whether the mob uses the item in its hand.
	QueryIsUsingItem
	// QueryHadComponentGroup is query.had_component_group('name'): whether the mob has that component group.
	QueryHadComponentGroup
	// QueryIsOnGround is query.is_on_ground: whether the mob stands on the ground.
	QueryIsOnGround
	// QueryIsOnFire is query.is_on_fire: whether the mob burns.
	QueryIsOnFire
	// QueryProperty is query.property('name'): the value of the mob's property.
	QueryProperty
	// QueryPlayerLevel is query.player_level: the player's experience level.
	QueryPlayerLevel
	// QueryVariant is query.variant: the mob's variant.
	QueryVariant
	// QueryMarkVariant is query.mark_variant: the mob's mark variant.
	QueryMarkVariant
	// QuerySkinID is query.skin_id: the mob's skin.
	QuerySkinID
	// QueryAngerLevel is query.anger_level: how angry a warden is.
	QueryAngerLevel
	// QueryHealth is query.health: the mob's health.
	QueryHealth
	// QueryMaxHealth is query.max_health: the most health the mob can have.
	QueryMaxHealth
	// QueryScoreboard is query.scoreboard('objective'): the mob's score in that objective.
	QueryScoreboard
)

// Expr is a parsed Molang expression (Parse), for any number of mobs (Eval).
type Expr struct {
	kind kind
	num  float32
	str  string
	op   string
	call Call
	args []*Expr
}

// Bool is a truth value as Molang has it: 1 or 0.
func Bool(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

// Value is what an expression gives: a number or a text.
type Value struct {
	// Number is the number, 0 for a text.
	Number float32
	// String is the text.
	String string
	// Text says the value is String.
	Text bool
}

// run is one evaluation of an expression.
type run struct {
	// m is the mob the expression is about; nil outside a mob (tests), where nothing asks for it.
	m Subject
	// temps are the temp. variables, gone after the evaluation (and the variable. ones without
	// a mob).
	temps Variables
	// returned says a return ended the expression, and result is what it gave.
	returned bool
	result   Value
}

// Eval evaluates the expression for m as a number. A text is 0, and so are statements without
// a return. A nil m is no mob: queries about one must not be asked then. Runs: the mob's region.
func (e *Expr) Eval(m Subject) float32 {
	r := run{m: m}
	v := e.value(&r)
	if r.returned {
		v = r.result
	}
	return v.Number
}

// vars is where the variable name lives, nil when none was set there yet.
func (r *run) vars(name string) Variables {
	if r.m != nil && strings.HasPrefix(name, prefixVariable+".") {
		return *r.m.Variables()
	}
	return r.temps
}

// set stores v in the variable name.
func (r *run) set(name string, v Value) {
	vars := r.vars(name)
	if vars == nil {
		vars = make(Variables)
		if r.m != nil && strings.HasPrefix(name, prefixVariable+".") {
			*r.m.Variables() = vars
		} else {
			r.temps = vars
		}
	}
	vars[name] = v
}

// assign runs a kindAssign. A variable set to another one takes its members too: after
// v.a.x = 1; v.b = v.a; v.b.x is 1.
func (e *Expr) assign(r *run) {
	to, from := e.args[0].str, e.args[1]
	v := from.value(r)
	if from.kind == kindVar {
		members := make(Variables)
		for name, member := range r.vars(from.str) {
			if rest, ok := strings.CutPrefix(name, from.str+"."); ok {
				members[to+"."+rest] = member
			}
		}
		for name, member := range members {
			r.set(name, member)
		}
	}
	r.set(to, v)
}

// value evaluates the expression, which may give a text.
func (e *Expr) value(r *run) Value {
	switch {
	case e.kind == kindString:
		return Value{String: e.str, Text: true}
	case e.kind == kindCond:
		if e.args[0].number(r) != 0 {
			return e.args[1].value(r)
		}
		return e.args[2].value(r)
	case e.kind == kindCall && e.call == QueryProperty:
		return r.m.Property(e.args[0].str)
	case e.kind == kindVar:
		return r.vars(e.str)[e.str]
	case e.kind == kindCoalesce:
		if l := e.args[0]; l.kind == kindVar {
			if _, ok := r.vars(l.str)[l.str]; !ok {
				return e.args[1].value(r)
			}
		}
		return e.args[0].value(r)
	case e.kind == kindAssign:
		e.assign(r)
		return Value{}
	case e.kind == kindReturn:
		r.result = e.args[0].value(r)
		r.returned = true
		return Value{}
	case e.kind == kindBlock:
		for _, s := range e.args {
			if s.value(r); r.returned {
				break
			}
		}
		return Value{}
	}
	return Value{Number: e.number(r)}
}

// number evaluates the expression as a number, 0 for a text.
func (e *Expr) number(r *run) float32 {
	switch e.kind {
	case kindNumber:
		return e.num
	case kindNeg:
		return -e.args[0].number(r)
	case kindNot:
		return Bool(e.args[0].number(r) == 0)
	case kindBinary:
		return e.binary(r)
	case kindCall:
		if e.call != QueryProperty {
			return e.callEval(r)
		}
	}
	return e.value(r).Number
}

func (e *Expr) binary(r *run) float32 {
	if e.op == "==" || e.op == "!=" {
		// Two texts are compared as texts; a text never equals a number.
		return Bool((e.args[0].value(r) == e.args[1].value(r)) == (e.op == "=="))
	}
	l := e.args[0].number(r)
	switch e.op {
	case "&&":
		return Bool(l != 0 && e.args[1].number(r) != 0)
	case "||":
		return Bool(l != 0 || e.args[1].number(r) != 0)
	}
	d := e.args[1].number(r)
	switch e.op {
	case "<":
		return Bool(l < d)
	case "<=":
		return Bool(l <= d)
	case ">":
		return Bool(l > d)
	case ">=":
		return Bool(l >= d)
	case "+":
		return l + d
	case "-":
		return l - d
	case "*":
		return l * d
	case "/":
		return divide(l, d)
	}
	return 0
}

// divide is the / operator: 0 for a divisor smaller than epsilon.
func divide(v, d float32) float32 {
	if d > -epsilon && d < epsilon {
		return 0
	}
	return v / d
}

// arg evaluates argument i as a number.
func (e *Expr) arg(r *run, i int) float32 { return e.args[i].number(r) }

// unit is the argument of math.asin and math.acos: a value just outside -1 to 1 counts as
// the end it is next to, one further out has no angle (the result is not a number).
func unit(v float32) float64 {
	if v >= -1.0005 && v <= 1.0005 {
		return float64(max(min(v, 1), -1))
	}
	return float64(v)
}

// minAngle is math.min_angle: the same angle from -180 up to 180 degrees.
func minAngle(v float32) float32 {
	a := float32(math.Mod(float64(v+180), 360))
	if a < 0 {
		a += 360
	}
	return a - 180
}

// clamp is math.clamp. The high bound only lowers a value above it, so with the bounds the
// wrong way round a value below both still becomes lo, as in BDS.
func clamp(v, lo, hi float32) float32 {
	switch {
	case v > hi:
		return hi
	case v > lo:
		return v
	}
	return lo
}

// floor rounds v down to a whole number.
func floor(v float32) float32 { return float32(math.Floor(float64(v))) }

// Random is Molang's math.random: a float from lo to hi, the bounds in either order. f
// is the draw, 0 to 1, blended as BDS does; the conversions keep each product rounded on its own.
func Random(f, lo, hi float32) float32 {
	lo, hi = min(lo, hi), max(lo, hi)
	return float32((1-f)*lo) + float32(hi*f)
}

// RandomInt is math.random_integer: a whole number from lo to hi, both included, the bounds
// in either order. Fractional bounds are not rounded: from 0.5 to 2.5 gives 0.5, 1 or 2.
func RandomInt(f, lo, hi float32) float32 {
	lo, hi = min(lo, hi), max(lo, hi)
	top := 1 - float32(hi*epsilon) + hi
	v := float32(math.Floor(float64(float32(top*f) + float32((1-f)*lo))))
	return max(min(v, hi), lo)
}

func (e *Expr) callEval(r *run) float32 {
	switch e.call {
	case callMathRandom:
		return Random(r.m.NextFloat(), e.arg(r, 0), e.arg(r, 1))
	case callMathRandomInt:
		return RandomInt(r.m.NextFloat(), e.arg(r, 0), e.arg(r, 1))
	case callMathDieRoll, callMathDieRollInt:
		// Both kinds roll between whole numbers: the bounds are rounded down first.
		n, lo, hi := int(e.arg(r, 0)), floor(e.arg(r, 1)), floor(e.arg(r, 2))
		var sum float32
		for range max(n, 0) {
			if e.call == callMathDieRoll {
				sum += Random(r.m.NextFloat(), lo, hi)
			} else {
				sum += RandomInt(r.m.NextFloat(), lo, hi)
			}
		}
		return sum
	case callMathClamp:
		return clamp(e.arg(r, 0), e.arg(r, 1), e.arg(r, 2))
	case callMathMin:
		return min(e.arg(r, 0), e.arg(r, 1))
	case callMathMax:
		return max(e.arg(r, 0), e.arg(r, 1))
	case callMathAbs:
		return float32(math.Abs(float64(e.arg(r, 0))))
	case callMathFloor:
		return floor(e.arg(r, 0))
	case callMathCeil:
		return float32(math.Ceil(float64(e.arg(r, 0))))
	case callMathRound:
		return float32(math.Round(float64(e.arg(r, 0))))
	case callMathTrunc:
		return float32(math.Trunc(float64(e.arg(r, 0))))
	case callMathSqrt:
		return float32(math.Sqrt(float64(e.arg(r, 0))))
	case callMathMod:
		v, d := e.arg(r, 0), e.arg(r, 1)
		if d == 0 {
			return 0
		}
		return float32(math.Mod(float64(v), float64(d)))
	case callMathPow:
		return float32(math.Pow(float64(e.arg(r, 0)), float64(e.arg(r, 1))))
	case callMathLerp:
		a, b, t := e.arg(r, 0), e.arg(r, 1), e.arg(r, 2)
		return a + (b-a)*t
	case callMathPi:
		return math.Pi
	case callMathSin:
		return float32(math.Sin(float64(e.arg(r, 0) * direction.DegToRad)))
	case callMathCos:
		return float32(math.Cos(float64(e.arg(r, 0) * direction.DegToRad)))
	case callMathAsin:
		return float32(math.Asin(unit(e.arg(r, 0)))) * direction.RadToDeg
	case callMathAcos:
		return float32(math.Acos(unit(e.arg(r, 0)))) * direction.RadToDeg
	case callMathAtan:
		return float32(math.Atan(float64(e.arg(r, 0)))) * direction.RadToDeg
	case callMathAtan2:
		return float32(math.Atan2(float64(e.arg(r, 0)), float64(e.arg(r, 1)))) * direction.RadToDeg
	case callMathExp:
		return float32(math.Exp(float64(e.arg(r, 0))))
	case callMathLn:
		return float32(math.Log(float64(e.arg(r, 0))))
	case callMathSign:
		if e.arg(r, 0) < 0 {
			return -1
		}
		return 1
	case callMathCopySign:
		return float32(math.Copysign(float64(e.arg(r, 0)), float64(e.arg(r, 1))))
	case callMathMinAngle:
		return minAngle(e.arg(r, 0))
	case callMathHermiteBlend:
		t := e.arg(r, 0)
		return float32(3*t*t) - float32((t+t)*t*t)
	case callMathLerpRotate:
		a, b, t := e.arg(r, 0), e.arg(r, 1), e.arg(r, 2)
		return a + float32(minAngle(b-a)*t)
	case callMathInverseLerp:
		a, b, v := e.arg(r, 0), e.arg(r, 1), e.arg(r, 2)
		return (v - a) / (b - a)
	}
	return r.m.Query(e.call, e.args)
}

// epsilon is the size of the smallest divisor: dividing by less gives 0, as in BDS.
const epsilon = 1.0 / (1 << 23)
