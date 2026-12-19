package scoreboard

import (
	"errors"
	"math"
)

// ErrOverflow is a result outside a 32-bit score: BDS leaves the score as it was.
var ErrOverflow = errors.New("scoreboard: integer overflow")

// Add is a + b, or ErrOverflow when it does not fit a score, as BDS checks add and remove
// instead of wrapping.
func Add(a, b int32) (int32, error) { return fit(int64(a) + int64(b)) }

// fit is a 64-bit result as a score, or ErrOverflow.
func fit(v int64) (int32, error) {
	if v < math.MinInt32 || v > math.MaxInt32 {
		return 0, ErrOverflow
	}
	return int32(v), nil
}

// Operate is /scoreboard players operation's arithmetic, matching BDS: the new target
// and source scores for an operator (+=, -=, *=, /=, %=, =, <, >, ><). /= and %= round
// toward zero and leave the target as it was for a source of 0; +=, -=, *= and the
// division of the lowest score by -1 give ErrOverflow. Only >< changes the source.
func Operate(op string, target, source int32) (newTarget, newSource int32, err error) {
	t, s := int64(target), int64(source)
	switch op {
	case "=":
		return source, source, nil
	case "+=":
		v, err := fit(t + s)
		return v, source, err
	case "-=":
		v, err := fit(t - s)
		return v, source, err
	case "*=":
		v, err := fit(t * s)
		return v, source, err
	case "/=":
		if s == 0 {
			return target, source, nil
		}
		v, err := fit(t / s)
		return v, source, err
	case "%=":
		if s == 0 {
			return target, source, nil
		}
		if target == math.MinInt32 && source == -1 {
			return target, source, ErrOverflow
		}
		return int32(t % s), source, nil
	case "<":
		return min(target, source), source, nil
	case ">":
		return max(target, source), source, nil
	case "><":
		return source, target, nil
	}
	return target, source, errors.New("scoreboard: unknown operator " + op)
}
