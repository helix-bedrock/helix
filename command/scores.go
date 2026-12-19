package command

import (
	"strconv"
	"strings"
)

// scoresSyntax checks a selector's scores value, {objective=range,...}, against BDS's
// grammar: a brace, then entries of a name (bare or quoted), "=", an optional "!" and a
// range (N, N.., ..N or N..M), split by commas, then a closing brace. It returns where the
// first token that does not fit starts and ends in v, the token BDS's syntax error points
// at, or -1, -1 when v fits. A range whose low end is above its high end fits; it matches
// no one.
func scoresSyntax(v string) (from, to int) {
	i := 0
	skip := func() {
		for i < len(v) && v[i] == ' ' {
			i++
		}
	}
	fail := func() (int, int) { return i, scoresToken(v, i) }
	skip()
	if i >= len(v) || v[i] != '{' {
		return fail()
	}
	i++
	skip()
	if i < len(v) && v[i] == '}' {
		i++
		skip()
		if i < len(v) {
			return fail()
		}
		return -1, -1
	}
	for {
		skip()
		if i < len(v) && v[i] == '"' {
			end := strings.IndexByte(v[i+1:], '"')
			if end < 0 {
				return fail()
			}
			i += end + 2
		} else {
			nameAt := i
			for i < len(v) && scoresNameChar(v[i]) {
				i++
			}
			if i == nameAt {
				return fail()
			}
		}
		skip()
		if i >= len(v) || v[i] != '=' {
			return fail()
		}
		i++
		skip()
		if i < len(v) && v[i] == '!' {
			i++
			skip()
		}
		low, ok := scoresInt(v, &i)
		if !ok {
			return fail()
		}
		dots := strings.HasPrefix(v[i:], "..")
		if dots {
			i += 2
		}
		high := false
		if dots {
			if high, ok = scoresInt(v, &i); !ok {
				return fail()
			}
		}
		if !low && !high {
			return fail()
		}
		skip()
		if i >= len(v) {
			return fail()
		}
		switch v[i] {
		case ',':
			i++
			continue
		case '}':
			i++
			skip()
			if i < len(v) {
				return fail()
			}
			return -1, -1
		}
		return fail()
	}
}

// scoresInt reads an optional whole number at *i: found says one was there, ok is false
// for one that does not fit 32 bits.
func scoresInt(v string, i *int) (found, ok bool) {
	j := *i
	if j < len(v) && v[j] == '-' {
		j++
	}
	digits := j
	for j < len(v) && v[j] >= '0' && v[j] <= '9' {
		j++
	}
	if j == digits {
		return false, true
	}
	if _, err := strconv.ParseInt(v[*i:j], 10, 32); err != nil {
		return true, false
	}
	*i = j
	return true, true
}

// scoresNameChar reports whether c may be in an unquoted objective name in scores.
func scoresNameChar(c byte) bool {
	return c != ' ' && strings.IndexByte(`{}[],=!"`, c) < 0
}

// scoresToken is where the token starting at i in v ends: a number, "..", a run of name
// characters, or one other character.
func scoresToken(v string, i int) int {
	if i >= len(v) {
		return i
	}
	j := i
	switch c := v[i]; {
	case strings.HasPrefix(v[i:], ".."):
		return i + 2
	case c == '-' || c >= '0' && c <= '9':
		j++
		for j < len(v) && v[j] >= '0' && v[j] <= '9' {
			j++
		}
		return j
	case scoresNameChar(c):
		for j < len(v) && scoresNameChar(v[j]) && !strings.HasPrefix(v[j:], "..") {
			j++
		}
		return j
	}
	return i + 1
}
