package mob

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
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
