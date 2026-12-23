package mob

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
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
// it: is_using_item 0 (mobs use no items yet), player_level 0.

// playerHitTicks is how long after a player hurt a mob query.last_hit_by_player holds: BDS's
// lastHurtByPlayerTime of 100 ticks.
const playerHitTicks = 100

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

// molangCalls are the functions by lower-case name, with their argument counts (max -1: any).
var molangCalls = map[string]struct {
	id       molangCallID
	min, max int
}{
	"math.random": {callMathRandom, 2, 2}, "math.random_integer": {callMathRandomInt, 2, 2},
	"math.die_roll": {callMathDieRoll, 3, 3}, "math.die_roll_integer": {callMathDieRollInt, 3, 3},
	"math.clamp": {callMathClamp, 3, 3}, "math.min": {callMathMin, 2, 2}, "math.max": {callMathMax, 2, 2},
	"math.abs": {callMathAbs, 1, 1}, "math.floor": {callMathFloor, 1, 1}, "math.ceil": {callMathCeil, 1, 1},
	"math.round": {callMathRound, 1, 1}, "math.trunc": {callMathTrunc, 1, 1}, "math.sqrt": {callMathSqrt, 1, 1},
	"math.mod": {callMathMod, 2, 2}, "math.pow": {callMathPow, 2, 2}, "math.lerp": {callMathLerp, 3, 3},
	"math.pi": {callMathPi, 0, 0}, "math.sin": {callMathSin, 1, 1}, "math.cos": {callMathCos, 1, 1},
	"math.asin": {callMathAsin, 1, 1}, "math.acos": {callMathAcos, 1, 1}, "math.atan": {callMathAtan, 1, 1},
	"math.atan2": {callMathAtan2, 2, 2}, "math.exp": {callMathExp, 1, 1}, "math.ln": {callMathLn, 1, 1},
	"math.sign": {callMathSign, 1, 1}, "math.copy_sign": {callMathCopySign, 2, 2},
	"math.min_angle": {callMathMinAngle, 1, 1}, "math.hermite_blend": {callMathHermiteBlend, 1, 1},
	"math.lerprotate": {callMathLerpRotate, 3, 3}, "math.inverse_lerp": {callMathInverseLerp, 3, 3},

	"query.last_hit_by_player":  {callLastHitByPlayer, 0, 0},
	"query.equipment_count":     {callEquipmentCount, 0, 0},
	"query.is_baby":             {callIsBaby, 0, 0},
	"query.has_any_family":      {callHasAnyFamily, 1, -1},
	"query.head_is_in_water":    {callHeadInWater, 0, 0},
	"query.is_in_water":         {callIsInWater, 0, 0},
	"query.is_using_item":       {callIsUsingItem, 0, 0},
	"query.had_component_group": {callHadComponentGroup, 1, 1},
	"query.is_on_ground":        {callIsOnGround, 0, 0},
	"query.is_on_fire":          {callIsOnFire, 0, 0},
	"query.property":            {callProperty, 1, 1},
	"query.player_level":        {callPlayerLevel, 0, 0},
	"query.variant":             {callVariant, 0, 0},
	"query.mark_variant":        {callMarkVariant, 0, 0},
	"query.skin_id":             {callSkinID, 0, 0},
	"query.anger_level":         {callAngerLevel, 0, 1},
	"query.health":              {callHealth, 0, 0},
	"query.max_health":          {callMaxHealth, 0, 0},
	"query.scoreboard":          {callScoreboard, 1, 1},
}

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

// ParseMolang parses a Molang expression, or statements ending in a return. Runs: anywhere.
func ParseMolang(src string) (*MolangExpr, error) {
	p := molangParser{src: src}
	e, err := p.statements(false)
	if err != nil {
		return nil, err
	}
	p.space()
	if p.i < len(p.src) {
		return nil, fmt.Errorf("molang: unexpected %q at %d", p.src[p.i:], p.i)
	}
	return e, nil
}

type molangParser struct {
	src string
	i   int
}

var errMolangEnd = errors.New("molang: unexpected end")

func (p *molangParser) space() {
	for p.i < len(p.src) && strings.IndexByte(" \t\r\n", p.src[p.i]) >= 0 {
		p.i++
	}
}

// eat consumes tok when it comes next.
func (p *molangParser) eat(tok string) bool {
	p.space()
	if strings.HasPrefix(p.src[p.i:], tok) {
		p.i += len(tok)
		return true
	}
	return false
}

// statements parses statements up to the end, or to the } that closes braces. One expression
// without ; or = gives itself; with either the text is a list, and has to end with a ;.
func (p *molangParser) statements(braces bool) (*MolangExpr, error) {
	var list []*MolangExpr
	closed, complete := true, braces
	for {
		p.space()
		if p.i >= len(p.src) || braces && p.src[p.i] == '}' {
			break
		}
		if p.eat(";") {
			closed, complete = true, true
			continue
		}
		if !closed {
			return nil, fmt.Errorf("molang: missing ; at %d", p.i)
		}
		if len(list) > 0 && list[len(list)-1].kind == molangReturn {
			return nil, fmt.Errorf("molang: unreachable statement after return at %d", p.i)
		}
		e, err := p.statement()
		if err != nil {
			return nil, err
		}
		list, closed = append(list, e), false
		complete = complete || e.kind == molangAssign
	}
	switch {
	case len(list) == 0:
		return nil, errMolangEnd
	case !complete:
		return list[0], nil
	case !closed:
		return nil, fmt.Errorf("molang: missing ; at %d", p.i)
	}
	return &MolangExpr{kind: molangBlock, args: list}, nil
}

// statement parses one statement: return, an assignment or an expression.
func (p *molangParser) statement() (*MolangExpr, error) {
	p.space()
	const word = "return"
	if end := p.i + len(word); end < len(p.src) && strings.EqualFold(p.src[p.i:end], word) &&
		!isMolangName(p.src[end]) && p.src[end] != '.' {
		p.i = end
		v, err := p.expression()
		if err != nil {
			return nil, err
		}
		return &MolangExpr{kind: molangReturn, args: []*MolangExpr{v}}, nil
	}
	l, err := p.expression()
	if err != nil || !p.eat("=") {
		return l, err
	}
	if l.kind != molangVar {
		return nil, fmt.Errorf("molang: only a variable can be set, at %d", p.i)
	}
	v, err := p.expression()
	if err != nil {
		return nil, err
	}
	return &MolangExpr{kind: molangAssign, args: []*MolangExpr{l, v}}, nil
}

// expression parses a value: ?: parts joined by ??, the loosest operator.
func (p *molangParser) expression() (*MolangExpr, error) {
	l, err := p.ternary()
	if err != nil {
		return nil, err
	}
	for p.eat("??") {
		r, err := p.ternary()
		if err != nil {
			return nil, err
		}
		l = &MolangExpr{kind: molangCoalesce, args: []*MolangExpr{l, r}}
	}
	return l, nil
}

func (p *molangParser) ternary() (*MolangExpr, error) {
	c, err := p.binary(0)
	if err != nil {
		return nil, err
	}
	p.space()
	if !strings.HasPrefix(p.src[p.i:], "?") || strings.HasPrefix(p.src[p.i:], "??") {
		return c, nil
	}
	p.i++
	a, err := p.ternary()
	if err != nil {
		return nil, err
	}
	b := &MolangExpr{kind: molangNumber}
	if p.eat(":") {
		if b, err = p.ternary(); err != nil {
			return nil, err
		}
	}
	return &MolangExpr{kind: molangCond, args: []*MolangExpr{c, a, b}}, nil
}

// molangEpsilon is the size of the smallest divisor: dividing by less gives 0, as in BDS.
const molangEpsilon = 1.0 / (1 << 23)

// molangLevels are the binary operators by precedence, loosest first. Longer operators come
// first in a level so <= is not read as <. Division binds tighter than multiplication, as in
// BDS: a * b / c is a * (b / c), which rounds differently.
var molangLevels = [][]string{
	{"||"}, {"&&"}, {"==", "!="}, {"<=", ">=", "<", ">"}, {"+", "-"}, {"*"}, {"/"},
}

func (p *molangParser) binary(level int) (*MolangExpr, error) {
	if level == len(molangLevels) {
		return p.unary()
	}
	l, err := p.binary(level + 1)
	if err != nil {
		return nil, err
	}
	for {
		op := ""
		for _, o := range molangLevels[level] {
			if p.eat(o) {
				op = o
				break
			}
		}
		if op == "" {
			return l, nil
		}
		r, err := p.binary(level + 1)
		if err != nil {
			return nil, err
		}
		if op == "/" && !l.constant() && r.constant() {
			// BDS multiplies by the inverse of a fixed divisor, which can round differently.
			op, r = "*", &MolangExpr{kind: molangNumber, num: molangDivide(1, r.number(&molangRun{}))}
		}
		l = &MolangExpr{kind: molangBinary, op: op, args: []*MolangExpr{l, r}}
	}
}

// constant reports whether e is made of numbers only, so it has the same value every time.
func (e *MolangExpr) constant() bool {
	switch e.kind {
	case molangNumber:
		return true
	case molangNeg, molangNot, molangBinary:
	case molangCall:
		if e.call <= callMathDieRollInt || e.call > callMathInverseLerp {
			return false
		}
	default:
		return false
	}
	return !slices.ContainsFunc(e.args, func(a *MolangExpr) bool { return !a.constant() })
}

func (p *molangParser) unary() (*MolangExpr, error) {
	switch {
	case p.eat("!"):
		e, err := p.unary()
		if err != nil {
			return nil, err
		}
		return &MolangExpr{kind: molangNot, args: []*MolangExpr{e}}, nil
	case p.eat("-"):
		e, err := p.unary()
		if err != nil {
			return nil, err
		}
		return &MolangExpr{kind: molangNeg, args: []*MolangExpr{e}}, nil
	}
	return p.primary()
}

func (p *molangParser) primary() (*MolangExpr, error) {
	p.space()
	if p.i >= len(p.src) {
		return nil, errMolangEnd
	}
	c := p.src[p.i]
	switch {
	case c == '(':
		p.i++
		e, err := p.expression()
		if err != nil {
			return nil, err
		}
		if !p.eat(")") {
			return nil, fmt.Errorf("molang: missing ) at %d", p.i)
		}
		return e, nil
	case c == '{':
		p.i++
		e, err := p.statements(true)
		if err != nil {
			return nil, err
		}
		if !p.eat("}") {
			return nil, errMolangEnd
		}
		return e, nil
	case c == '\'':
		end := strings.IndexByte(p.src[p.i+1:], '\'')
		if end < 0 {
			return nil, errMolangEnd
		}
		s := p.src[p.i+1 : p.i+1+end]
		p.i += end + 2
		return &MolangExpr{kind: molangString, str: s}, nil
	case c >= '0' && c <= '9' || c == '.':
		j := p.i
		for j < len(p.src) && (p.src[j] >= '0' && p.src[j] <= '9' || p.src[j] == '.') {
			j++
		}
		v, err := strconv.ParseFloat(p.src[p.i:j], 32)
		if err != nil {
			return nil, fmt.Errorf("molang: number %q: %w", p.src[p.i:j], err)
		}
		p.i = j
		if j < len(p.src) && (p.src[j] == 'f' || p.src[j] == 'F') {
			p.i++
		}
		return &MolangExpr{kind: molangNumber, num: float32(v)}, nil
	case isMolangName(c):
		return p.name()
	}
	return nil, fmt.Errorf("molang: unexpected %q at %d", c, p.i)
}

func isMolangName(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// What the names in an expression start with, before the dot.
const (
	// molangVariable stays with the mob, molangTemp for one evaluation; molangQuery asks about the
	// mob; molangContext is not supported.
	molangVariable = "variable"
	molangTemp     = "temp"
	molangQuery    = "query"
	molangContext  = "context"
)

// molangPrefixes are BDS's short forms.
var molangPrefixes = map[string]string{"q": molangQuery, "v": molangVariable, "t": molangTemp, "c": molangContext}

func (p *molangParser) name() (*MolangExpr, error) {
	j := p.i
	for j < len(p.src) && (isMolangName(p.src[j]) || p.src[j] == '.' || p.src[j] >= '0' && p.src[j] <= '9') {
		j++
	}
	name := strings.ToLower(p.src[p.i:j])
	p.i = j
	switch name {
	case "true":
		return &MolangExpr{kind: molangNumber, num: 1}, nil
	case "false":
		return &MolangExpr{kind: molangNumber, num: 0}, nil
	case "this":
		// The current value in BDS; in the data it is only query.anger_level(this).
		return &MolangExpr{kind: molangNumber}, nil
	}
	if head, rest, ok := strings.Cut(name, "."); ok {
		if long, ok := molangPrefixes[head]; ok {
			name = long + "." + rest
		}
	}
	if head, rest, _ := strings.Cut(name, "."); (head == molangVariable || head == molangTemp) && rest != "" {
		return &MolangExpr{kind: molangVar, str: name}, nil
	}
	fn, ok := molangCalls[name]
	if !ok {
		return nil, fmt.Errorf("molang: %s not supported", name)
	}
	e := &MolangExpr{kind: molangCall, call: fn.id}
	if p.eat("(") && !p.eat(")") {
		for {
			a, err := p.expression()
			if err != nil {
				return nil, err
			}
			e.args = append(e.args, a)
			if p.eat(")") {
				break
			}
			if !p.eat(",") {
				return nil, fmt.Errorf("molang: %s: missing , or )", name)
			}
		}
	}
	if len(e.args) < fn.min || fn.max >= 0 && len(e.args) > fn.max {
		return nil, fmt.Errorf("molang: %s takes %d to %d arguments, not %d", name, fn.min, fn.max, len(e.args))
	}
	return e, nil
}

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
	// is_using_item, player_level: nothing a mob has yet.
	return 0
}
