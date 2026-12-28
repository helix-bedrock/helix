package mob

import (
	"math"
	"slices"
	"strings"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/helix/game/direction"
)

// Molang in the behaviour data: the expressions vanilla entities write in experience_reward,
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

// playerHitTicks is how long after a player hurt a mob query.last_hit_by_player holds, as
// measured on BDS: a mob a player hit gives experience if its body goes within this time.
const playerHitTicks = 400

// molangKind is a node of a parsed expression.
type molangKind uint8

const (
	molangNumber molangKind = iota
	molangString
	molangNeg
	molangNot
	molangBinary
	molangCond
	molangCall
	// molangVar reads a variable (variable. or temp.), str is its full name.
	molangVar
	// molangAssign stores args[1] in the variable args[0].
	molangAssign
	// molangCoalesce is ??: args[0], or args[1] when args[0] is a variable never set.
	molangCoalesce
	// molangBlock runs its args in order: a text with statements, or braces.
	molangBlock
	// molangReturn ends the expression with the value of args[0].
	molangReturn
)

// molangCallID is a query or math function.
type molangCallID uint8

const (
	callMathRandom molangCallID = iota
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
	callLastHitByPlayer
	callEquipmentCount
	callIsBaby
	callHasAnyFamily
	callHeadInWater
	callIsInWater
	callIsUsingItem
	callHadComponentGroup
	callIsOnGround
	callIsOnFire
	callProperty
	callPlayerLevel
	callVariant
	callMarkVariant
	callSkinID
	callAngerLevel
	callHealth
	callMaxHealth
	// callScoreboard is query.scoreboard('objective'): the mob's score in that objective.
	callScoreboard
)

// MolangExpr is a parsed Molang expression (ParseMolang), for any number of mobs (Eval).
type MolangExpr struct {
	kind molangKind
	num  float32
	str  string
	op   string
	call molangCallID
	args []*MolangExpr
}

// molangFunc evaluates an expression for one mob, as a component's compiled Molang.
type molangFunc struct {
	e *MolangExpr
	m *Mob
}

func (f molangFunc) eval(behavior.Mob) float32 { return f.e.Eval(f.m) }

func molangBool(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

// molangValue is what an expression gives: a number or a text.
type molangValue struct {
	// num is the number, 0 for a text.
	num float32
	// str is the text.
	str string
	// text says the value is str.
	text bool
}

// molangRun is one evaluation of an expression.
type molangRun struct {
	// m is the mob the expression is about; nil outside a mob (tests), where nothing asks for it.
	m *Mob
	// temps are the temp. variables, gone after the evaluation (and the variable. ones without
	// a mob).
	temps map[string]molangValue
	// returned says a return ended the expression, and result is what it gave.
	returned bool
	result   molangValue
}

// Eval evaluates the expression for m as a number. A text is 0, and so are statements without
// a return. A nil m is no mob: queries about one must not be asked then. Runs: the mob's region.
func (e *MolangExpr) Eval(m *Mob) float32 {
	r := molangRun{m: m}
	v := e.value(&r)
	if r.returned {
		v = r.result
	}
	return v.num
}

// vars is where the variable name lives, nil when none was set there yet.
func (r *molangRun) vars(name string) map[string]molangValue {
	if r.m != nil && strings.HasPrefix(name, molangVariable+".") {
		return r.m.molangVars
	}
	return r.temps
}

// set stores v in the variable name.
func (r *molangRun) set(name string, v molangValue) {
	vars := r.vars(name)
	if vars == nil {
		vars = make(map[string]molangValue)
		if r.m != nil && strings.HasPrefix(name, molangVariable+".") {
			r.m.molangVars = vars
		} else {
			r.temps = vars
		}
	}
	vars[name] = v
}

// assign runs a molangAssign. A variable set to another one takes its members too: after
// v.a.x = 1; v.b = v.a; v.b.x is 1.
func (e *MolangExpr) assign(r *molangRun) {
	to, from := e.args[0].str, e.args[1]
	v := from.value(r)
	if from.kind == molangVar {
		members := make(map[string]molangValue)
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
func (e *MolangExpr) value(r *molangRun) molangValue {
	switch {
	case e.kind == molangString:
		return molangValue{str: e.str, text: true}
	case e.kind == molangCond:
		if e.args[0].number(r) != 0 {
			return e.args[1].value(r)
		}
		return e.args[2].value(r)
	case e.kind == molangCall && e.call == callProperty:
		if v, ok := r.m.inst.Property(e.args[0].str); ok {
			return molangValue{num: v.Number, str: v.String, text: v.IsString}
		}
		return molangValue{}
	case e.kind == molangVar:
		return r.vars(e.str)[e.str]
	case e.kind == molangCoalesce:
		if l := e.args[0]; l.kind == molangVar {
			if _, ok := r.vars(l.str)[l.str]; !ok {
				return e.args[1].value(r)
			}
		}
		return e.args[0].value(r)
	case e.kind == molangAssign:
		e.assign(r)
		return molangValue{}
	case e.kind == molangReturn:
		r.result = e.args[0].value(r)
		r.returned = true
		return molangValue{}
	case e.kind == molangBlock:
		for _, s := range e.args {
			if s.value(r); r.returned {
				break
			}
		}
		return molangValue{}
	}
	return molangValue{num: e.number(r)}
}

// number evaluates the expression as a number, 0 for a text.
func (e *MolangExpr) number(r *molangRun) float32 {
	switch e.kind {
	case molangNumber:
		return e.num
	case molangNeg:
		return -e.args[0].number(r)
	case molangNot:
		return molangBool(e.args[0].number(r) == 0)
	case molangBinary:
		return e.binary(r)
	case molangCall:
		if e.call != callProperty {
			return e.callEval(r)
		}
	}
	return e.value(r).num
}

func (e *MolangExpr) binary(r *molangRun) float32 {
	if e.op == "==" || e.op == "!=" {
		// Two texts are compared as texts; a text never equals a number.
		return molangBool((e.args[0].value(r) == e.args[1].value(r)) == (e.op == "=="))
	}
	l := e.args[0].number(r)
	switch e.op {
	case "&&":
		return molangBool(l != 0 && e.args[1].number(r) != 0)
	case "||":
		return molangBool(l != 0 || e.args[1].number(r) != 0)
	}
	d := e.args[1].number(r)
	switch e.op {
	case "<":
		return molangBool(l < d)
	case "<=":
		return molangBool(l <= d)
	case ">":
		return molangBool(l > d)
	case ">=":
		return molangBool(l >= d)
	case "+":
		return l + d
	case "-":
		return l - d
	case "*":
		return l * d
	case "/":
		return molangDivide(l, d)
	}
	return 0
}

// molangDivide is the / operator: 0 for a divisor smaller than molangEpsilon.
func molangDivide(v, d float32) float32 {
	if d > -molangEpsilon && d < molangEpsilon {
		return 0
	}
	return v / d
}

// arg evaluates argument i as a number.
func (e *MolangExpr) arg(r *molangRun, i int) float32 { return e.args[i].number(r) }

// molangUnit is the argument of math.asin and math.acos: a value just outside -1 to 1 counts as
// the end it is next to, one further out has no angle (the result is not a number).
func molangUnit(v float32) float64 {
	if v >= -1.0005 && v <= 1.0005 {
		return float64(max(min(v, 1), -1))
	}
	return float64(v)
}

// molangMinAngle is math.min_angle: the same angle from -180 up to 180 degrees.
func molangMinAngle(v float32) float32 {
	a := float32(math.Mod(float64(v+180), 360))
	if a < 0 {
		a += 360
	}
	return a - 180
}

// molangClamp is math.clamp. The high bound only lowers a value above it, so with the bounds the
// wrong way round a value below both still becomes lo, as in BDS.
func molangClamp(v, lo, hi float32) float32 {
	switch {
	case v > hi:
		return hi
	case v > lo:
		return v
	}
	return lo
}

// molangFloor rounds v down to a whole number.
func molangFloor(v float32) float32 { return float32(math.Floor(float64(v))) }

// MolangRandom is Molang's math.random: a float from lo to hi, the bounds in either order. f
// is the draw, 0 to 1, blended as BDS does; the conversions keep each product rounded on its own.
func MolangRandom(f, lo, hi float32) float32 {
	lo, hi = min(lo, hi), max(lo, hi)
	return float32((1-f)*lo) + float32(hi*f)
}

// MolangRandomInt is math.random_integer: a whole number from lo to hi, both included, the bounds
// in either order. Fractional bounds are not rounded: from 0.5 to 2.5 gives 0.5, 1 or 2.
func MolangRandomInt(f, lo, hi float32) float32 {
	lo, hi = min(lo, hi), max(lo, hi)
	top := 1 - float32(hi*molangEpsilon) + hi
	v := float32(math.Floor(float64(float32(top*f) + float32((1-f)*lo))))
	return max(min(v, hi), lo)
}

func (e *MolangExpr) callEval(r *molangRun) float32 {
	switch e.call {
	case callMathRandom:
		return MolangRandom(r.m.NextFloat(), e.arg(r, 0), e.arg(r, 1))
	case callMathRandomInt:
		return MolangRandomInt(r.m.NextFloat(), e.arg(r, 0), e.arg(r, 1))
	case callMathDieRoll, callMathDieRollInt:
		// Both kinds roll between whole numbers: the bounds are rounded down first.
		n, lo, hi := int(e.arg(r, 0)), molangFloor(e.arg(r, 1)), molangFloor(e.arg(r, 2))
		var sum float32
		for range max(n, 0) {
			if e.call == callMathDieRoll {
				sum += MolangRandom(r.m.NextFloat(), lo, hi)
			} else {
				sum += MolangRandomInt(r.m.NextFloat(), lo, hi)
			}
		}
		return sum
	case callMathClamp:
		return molangClamp(e.arg(r, 0), e.arg(r, 1), e.arg(r, 2))
	case callMathMin:
		return min(e.arg(r, 0), e.arg(r, 1))
	case callMathMax:
		return max(e.arg(r, 0), e.arg(r, 1))
	case callMathAbs:
		return float32(math.Abs(float64(e.arg(r, 0))))
	case callMathFloor:
		return molangFloor(e.arg(r, 0))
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
		return float32(math.Asin(molangUnit(e.arg(r, 0)))) * direction.RadToDeg
	case callMathAcos:
		return float32(math.Acos(molangUnit(e.arg(r, 0)))) * direction.RadToDeg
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
		return molangMinAngle(e.arg(r, 0))
	case callMathHermiteBlend:
		t := e.arg(r, 0)
		return float32(3*t*t) - float32((t+t)*t*t)
	case callMathLerpRotate:
		a, b, t := e.arg(r, 0), e.arg(r, 1), e.arg(r, 2)
		return a + float32(molangMinAngle(b-a)*t)
	case callMathInverseLerp:
		a, b, v := e.arg(r, 0), e.arg(r, 1), e.arg(r, 2)
		return (v - a) / (b - a)
	}
	return e.query(r.m)
}

func (e *MolangExpr) query(m *Mob) float32 {
	switch e.call {
	case callLastHitByPlayer:
		return molangBool(m.playerHitTime > 0)
	case callIsBaby:
		return molangBool(m.Flag(behavior.FlagBaby))
	case callHasAnyFamily:
		for _, a := range e.args {
			if slices.Contains(m.families, a.str) {
				return 1
			}
		}
		return 0
	case callHeadInWater:
		return molangBool(m.UnderWater())
	case callIsInWater:
		return molangBool(m.InWater())
	case callHadComponentGroup:
		return molangBool(m.hasGroup(e.args[0].str))
	case callIsOnGround:
		return molangBool(m.OnGround())
	case callIsOnFire:
		return molangBool(m.Flag(flagOnFire))
	case callIsUsingItem:
		return molangBool(m.Flag(behavior.FlagUsingItem))
	case callVariant:
		return m.componentValue(componentname.Variant)
	case callMarkVariant:
		return m.componentValue(componentname.MarkVariant)
	case callSkinID:
		return m.componentValue(componentname.SkinID)
	case callAngerLevel:
		// With or without an actor (the data passes this), the anger at the most annoying
		// nuisance; not checked against BDS's query.
		if m.states != nil && m.states.AngerLevel != nil {
			return float32(m.states.AngerLevel.Anger())
		}
		return 0
	case callHealth:
		return m.hp.Value()
	case callMaxHealth:
		return m.hp.Max()
	case callEquipmentCount:
		return float32(m.equipmentCount())
	case callScoreboard:
		// The mob's score in the named objective, 0 with no such objective, no score or no
		// scoreboard, as BDS answers.
		if m.rt.Scores != nil {
			if v, ok := m.rt.Scores(e.args[0].str, int64(m.id)); ok {
				return float32(v)
			}
		}
		return 0
	}
	// player_level: nothing a mob has.
	return 0
}

// molangEpsilon is the size of the smallest divisor: dividing by less gives 0, as in BDS.
const molangEpsilon = 1.0 / (1 << 23)
