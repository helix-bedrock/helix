package molang

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// calls are the functions by lower-case name, with their argument counts (max -1: any).
var calls = map[string]struct {
	id       Call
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

	"query.last_hit_by_player":  {QueryLastHitByPlayer, 0, 0},
	"query.equipment_count":     {QueryEquipmentCount, 0, 0},
	"query.is_baby":             {QueryIsBaby, 0, 0},
	"query.has_any_family":      {QueryHasAnyFamily, 1, -1},
	"query.head_is_in_water":    {QueryHeadInWater, 0, 0},
	"query.is_in_water":         {QueryIsInWater, 0, 0},
	"query.is_using_item":       {QueryIsUsingItem, 0, 0},
	"query.had_component_group": {QueryHadComponentGroup, 1, 1},
	"query.is_on_ground":        {QueryIsOnGround, 0, 0},
	"query.is_on_fire":          {QueryIsOnFire, 0, 0},
	"query.property":            {QueryProperty, 1, 1},
	"query.player_level":        {QueryPlayerLevel, 0, 0},
	"query.variant":             {QueryVariant, 0, 0},
	"query.mark_variant":        {QueryMarkVariant, 0, 0},
	"query.skin_id":             {QuerySkinID, 0, 0},
	"query.anger_level":         {QueryAngerLevel, 0, 1},
	"query.health":              {QueryHealth, 0, 0},
	"query.max_health":          {QueryMaxHealth, 0, 0},
	"query.scoreboard":          {QueryScoreboard, 1, 1},
}

// Parse parses a Molang expression, or statements ending in a return. Runs: anywhere.
func Parse(src string) (*Expr, error) {
	p := parser{src: src}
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

type parser struct {
	src string
	i   int
}

var errEnd = errors.New("molang: unexpected end")

func (p *parser) space() {
	for p.i < len(p.src) && strings.IndexByte(" \t\r\n", p.src[p.i]) >= 0 {
		p.i++
	}
}

// eat consumes tok when it comes next.
func (p *parser) eat(tok string) bool {
	p.space()
	if strings.HasPrefix(p.src[p.i:], tok) {
		p.i += len(tok)
		return true
	}
	return false
}

// statements parses statements up to the end, or to the } that closes braces. One expression
// without ; or = gives itself; with either the text is a list, and has to end with a ;.
func (p *parser) statements(braces bool) (*Expr, error) {
	var list []*Expr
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
		if len(list) > 0 && list[len(list)-1].kind == kindReturn {
			return nil, fmt.Errorf("molang: unreachable statement after return at %d", p.i)
		}
		e, err := p.statement()
		if err != nil {
			return nil, err
		}
		list, closed = append(list, e), false
		complete = complete || e.kind == kindAssign
	}
	switch {
	case len(list) == 0:
		return nil, errEnd
	case !complete:
		return list[0], nil
	case !closed:
		return nil, fmt.Errorf("molang: missing ; at %d", p.i)
	}
	return &Expr{kind: kindBlock, args: list}, nil
}

// statement parses one statement: return, an assignment or an expression.
func (p *parser) statement() (*Expr, error) {
	p.space()
	const word = "return"
	if end := p.i + len(word); end < len(p.src) && strings.EqualFold(p.src[p.i:end], word) &&
		!isName(p.src[end]) && p.src[end] != '.' {
		p.i = end
		v, err := p.expression()
		if err != nil {
			return nil, err
		}
		return &Expr{kind: kindReturn, args: []*Expr{v}}, nil
	}
	l, err := p.expression()
	if err != nil || !p.eat("=") {
		return l, err
	}
	if l.kind != kindVar {
		return nil, fmt.Errorf("molang: only a variable can be set, at %d", p.i)
	}
	v, err := p.expression()
	if err != nil {
		return nil, err
	}
	return &Expr{kind: kindAssign, args: []*Expr{l, v}}, nil
}

// expression parses a value: ?: parts joined by ??, the loosest operator.
func (p *parser) expression() (*Expr, error) {
	l, err := p.ternary()
	if err != nil {
		return nil, err
	}
	for p.eat("??") {
		r, err := p.ternary()
		if err != nil {
			return nil, err
		}
		l = &Expr{kind: kindCoalesce, args: []*Expr{l, r}}
	}
	return l, nil
}

func (p *parser) ternary() (*Expr, error) {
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
	b := &Expr{kind: kindNumber}
	if p.eat(":") {
		if b, err = p.ternary(); err != nil {
			return nil, err
		}
	}
	return &Expr{kind: kindCond, args: []*Expr{c, a, b}}, nil
}

// levels are the binary operators by precedence, loosest first. Longer operators come
// first in a level so <= is not read as <. Division binds tighter than multiplication, as in
// BDS: a * b / c is a * (b / c), which rounds differently.
var levels = [][]string{
	{"||"}, {"&&"}, {"==", "!="}, {"<=", ">=", "<", ">"}, {"+", "-"}, {"*"}, {"/"},
}

func (p *parser) binary(level int) (*Expr, error) {
	if level == len(levels) {
		return p.unary()
	}
	l, err := p.binary(level + 1)
	if err != nil {
		return nil, err
	}
	for {
		op := ""
		for _, o := range levels[level] {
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
			op, r = "*", &Expr{kind: kindNumber, num: divide(1, r.number(&run{}))}
		}
		l = &Expr{kind: kindBinary, op: op, args: []*Expr{l, r}}
	}
}

// constant reports whether e is made of numbers only, so it has the same value every time.
func (e *Expr) constant() bool {
	switch e.kind {
	case kindNumber:
		return true
	case kindNeg, kindNot, kindBinary:
	case kindCall:
		if e.call <= callMathDieRollInt || e.call > callMathInverseLerp {
			return false
		}
	default:
		return false
	}
	return !slices.ContainsFunc(e.args, func(a *Expr) bool { return !a.constant() })
}

func (p *parser) unary() (*Expr, error) {
	switch {
	case p.eat("!"):
		e, err := p.unary()
		if err != nil {
			return nil, err
		}
		return &Expr{kind: kindNot, args: []*Expr{e}}, nil
	case p.eat("-"):
		e, err := p.unary()
		if err != nil {
			return nil, err
		}
		return &Expr{kind: kindNeg, args: []*Expr{e}}, nil
	}
	return p.primary()
}

func (p *parser) primary() (*Expr, error) {
	p.space()
	if p.i >= len(p.src) {
		return nil, errEnd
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
			return nil, errEnd
		}
		return e, nil
	case c == '\'':
		end := strings.IndexByte(p.src[p.i+1:], '\'')
		if end < 0 {
			return nil, errEnd
		}
		s := p.src[p.i+1 : p.i+1+end]
		p.i += end + 2
		return &Expr{kind: kindString, str: s}, nil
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
		return &Expr{kind: kindNumber, num: float32(v)}, nil
	case isName(c):
		return p.name()
	}
	return nil, fmt.Errorf("molang: unexpected %q at %d", c, p.i)
}

func isName(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// What the names in an expression start with, before the dot.
const (
	// prefixVariable stays with the mob, prefixTemp for one evaluation; prefixQuery asks about the
	// mob; prefixContext is not supported.
	prefixVariable = "variable"
	prefixTemp     = "temp"
	prefixQuery    = "query"
	prefixContext  = "context"
)

// prefixes are BDS's short forms.
var prefixes = map[string]string{"q": prefixQuery, "v": prefixVariable, "t": prefixTemp, "c": prefixContext}

func (p *parser) name() (*Expr, error) {
	j := p.i
	for j < len(p.src) && (isName(p.src[j]) || p.src[j] == '.' || p.src[j] >= '0' && p.src[j] <= '9') {
		j++
	}
	name := strings.ToLower(p.src[p.i:j])
	p.i = j
	switch name {
	case "true":
		return &Expr{kind: kindNumber, num: 1}, nil
	case "false":
		return &Expr{kind: kindNumber, num: 0}, nil
	case "this":
		// The current value in BDS; in the data it is only query.anger_level(this).
		return &Expr{kind: kindNumber}, nil
	}
	if head, rest, ok := strings.Cut(name, "."); ok {
		if long, ok := prefixes[head]; ok {
			name = long + "." + rest
		}
	}
	if head, rest, _ := strings.Cut(name, "."); (head == prefixVariable || head == prefixTemp) && rest != "" {
		return &Expr{kind: kindVar, str: name}, nil
	}
	fn, ok := calls[name]
	if !ok {
		return nil, fmt.Errorf("molang: %s not supported", name)
	}
	e := &Expr{kind: kindCall, call: fn.id}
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
