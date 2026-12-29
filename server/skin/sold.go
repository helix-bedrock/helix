package skin

import (
	"bytes"
	"crypto/sha512"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// known gives the text of a sold model for the one a client sent of it, in the form its sum is taken over
// (GameText), and whether the game sells it.
func (p *Policy) known(model []byte) (text []byte, ok bool) {
	if p.Sold == nil {
		return nil, false
	}
	text, ok = GameText(model, p.Limits.GeometryBytes)
	return text, ok && p.Sold(sha512.Sum512(text))
}

// GameText writes JSON as the game does before it takes a model's sum, in the styled form of the JsonCpp library: every
// object's keys in order, each on a line of its own, and a list on one line if it is short. False if raw is no JSON or the text gets longer than most bytes.
func GameText(raw []byte, most int) (text []byte, ok bool) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, false
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, false
	}
	w := gameWriter{most: most}
	w.value(v, 0)
	w.text = append(w.text, '\n')
	return w.text, !w.bad && len(w.text) <= most
}

// The form of the game's JSON.
const (
	// jsonNull is no value.
	jsonNull = "null"
	// gameIndent is put before a line for each object or list it is in.
	gameIndent = "   "
	// gameWidth is the length from which a list has a line for each value.
	gameWidth = 74
	// gameValueWidth is what each value of a list counts for at least against gameWidth.
	gameValueWidth = 3
)

// gameWriter writes JSON in the game's form.
type gameWriter struct {
	// text is what is written so far.
	text []byte
	// most is the length text may have; the writer stops soon after it.
	most int
	// bad is set when a value cannot be written.
	bad bool
}

// line starts a new line inside depth objects and lists.
func (w *gameWriter) line(depth int) {
	w.text = append(w.text, '\n')
	for range depth {
		w.text = append(w.text, gameIndent...)
	}
}

// value writes v, which is inside depth objects and lists.
func (w *gameWriter) value(v any, depth int) {
	if w.bad = w.bad || len(w.text) > w.most; w.bad {
		return
	}
	switch v := v.(type) {
	case map[string]any:
		w.object(v, depth)
	case []any:
		w.list(v, depth)
	case string:
		w.quote(v)
	case json.Number:
		w.number(string(v))
	case bool:
		w.text = strconv.AppendBool(w.text, v)
	default:
		w.text = append(w.text, jsonNull...)
	}
}

func (w *gameWriter) object(v map[string]any, depth int) {
	if len(v) == 0 {
		w.text = append(w.text, "{}"...)
		return
	}
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	w.text = append(w.text, '{')
	for i, k := range keys {
		if w.bad {
			return
		}
		if i > 0 {
			w.text = append(w.text, ',')
		}
		w.line(depth + 1)
		w.quote(k)
		w.text = append(w.text, " : "...)
		w.value(v[k], depth+1)
	}
	w.line(depth)
	w.text = append(w.text, '}')
}

func (w *gameWriter) list(v []any, depth int) {
	if len(v) == 0 {
		w.text = append(w.text, "[]"...)
		return
	}
	if w.short(v, depth) {
		return
	}
	w.text = append(w.text, '[')
	for i, e := range v {
		if w.bad {
			return
		}
		if i > 0 {
			w.text = append(w.text, ',')
		}
		w.line(depth + 1)
		w.value(e, depth+1)
	}
	w.line(depth)
	w.text = append(w.text, ']')
}

// short writes a list on one line, or nothing and false if it is too long or holds more than plain values.
func (w *gameWriter) short(v []any, depth int) bool {
	if len(v)*gameValueWidth >= gameWidth || slices.ContainsFunc(v, holds) {
		return false
	}
	start := len(w.text)
	w.text = append(w.text, "[ "...)
	for i, e := range v {
		if i > 0 {
			w.text = append(w.text, ", "...)
		}
		w.value(e, depth)
	}
	w.text = append(w.text, " ]"...)
	if len(w.text)-start >= gameWidth {
		w.text = w.text[:start]
		return false
	}
	return true
}

// holds reports whether v is a list or object with anything in it.
func holds(v any) bool {
	switch v := v.(type) {
	case []any:
		return len(v) > 0
	case map[string]any:
		return len(v) > 0
	}
	return false
}

// number writes a whole number as it is and any other with 16 digits, without the zeros at its end but for one after
// the last other digit, or after the point.
func (w *gameWriter) number(s string) {
	if !strings.ContainsAny(s, ".eE") {
		if i, err := strconv.ParseInt(s, 10, 64); err == nil {
			w.text = strconv.AppendInt(w.text, i, 10)
			return
		}
		if u, err := strconv.ParseUint(s, 10, 64); err == nil {
			w.text = strconv.AppendUint(w.text, u, 10)
			return
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		w.bad = true
		return
	}
	n := fmt.Sprintf("%#.16g", f)
	if cut := strings.TrimRight(n, "0"); cut != n && strings.Contains(cut, ".") && !strings.Contains(cut, "e") {
		n = n[:len(cut)+1]
	}
	w.text = append(w.text, n...)
}

// quote writes a string, with only what JSON cannot hold as it is escaped.
func (w *gameWriter) quote(s string) {
	w.text = append(w.text, '"')
	for i := range len(s) {
		switch c := s[i]; c {
		case '"', '\\':
			w.text = append(w.text, '\\', c)
		case '\b':
			w.text = append(w.text, `\b`...)
		case '\f':
			w.text = append(w.text, `\f`...)
		case '\n':
			w.text = append(w.text, `\n`...)
		case '\r':
			w.text = append(w.text, `\r`...)
		case '\t':
			w.text = append(w.text, `\t`...)
		default:
			if c < ' ' {
				w.text = fmt.Appendf(w.text, `\u%04X`, c)
				continue
			}
			w.text = append(w.text, c)
		}
	}
	w.text = append(w.text, '"')
}
