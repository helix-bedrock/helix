package player

import (
	"strconv"

	"github.com/go-gl/mathgl/mgl32"
)

// The size of the mob info view's text.
const (
	// mobInfoLines is how many lines a tab shows under its header at most; the rest are
	// counted in a last "+N more" line.
	mobInfoLines = 12
	// mobInfoLineWidth is how many bytes of flag names one line of the flags tab holds
	// before the next starts.
	mobInfoLineWidth = 40
)

// mobInfoText is a panel's text being built: a reused buffer and its line count.
type mobInfoText struct {
	// b is the text, with § colour codes and '\n' between lines.
	b []byte
	// lines is how many lines b has, the header included; over how many did not fit.
	lines, over int
}

// reset starts an empty text, keeping the buffer.
func (t *mobInfoText) reset() { t.b, t.lines, t.over = t.b[:0], 0, 0 }

// line starts a new line and reports true, or counts it in over and reports false when the
// header and mobInfoLines lines are already there.
func (t *mobInfoText) line() bool {
	if t.lines > mobInfoLines {
		t.over++
		return false
	}
	if t.lines > 0 {
		t.b = append(t.b, '\n')
	}
	t.lines++
	return true
}

// finish adds the "+N more" line when lines did not fit.
func (t *mobInfoText) finish() {
	if t.over == 0 {
		return
	}
	t.b = append(t.b, '\n')
	t.b = append(t.b, mobInfoSub+"+"...)
	t.b = strconv.AppendInt(t.b, int64(t.over), 10)
	t.b = append(t.b, " more"...)
	t.lines++
}

// label starts a line with a label, false when it does not fit.
func (t *mobInfoText) label(name string) bool {
	if !t.line() {
		return false
	}
	t.b = append(t.b, mobInfoLabel...)
	t.b = append(t.b, name...)
	t.b = append(t.b, ' ')
	t.b = append(t.b, mobInfoValue...)
	return true
}

// num appends a number with prec decimals (-1 for the fewest that read back the same).
func (t *mobInfoText) num(v float32, prec int) {
	t.b = strconv.AppendFloat(t.b, float64(v), 'f', prec, 32)
}

// vec appends a vector with prec decimals, its parts split by ", ".
func (t *mobInfoText) vec(v mgl32.Vec3, prec int) {
	for i := range 3 {
		if i > 0 {
			t.b = append(t.b, ", "...)
		}
		t.num(v[i], prec)
	}
}

// yesNo appends yes in green or no in red.
func (t *mobInfoText) yesNo(on bool) {
	if on {
		t.b = append(t.b, mobInfoYes+"yes"...)
	} else {
		t.b = append(t.b, mobInfoNo+"no"...)
	}
}

// ticks appends a tick count with its seconds: "600 t (30.0 s)".
func (t *mobInfoText) ticks(n int64) {
	t.b = strconv.AppendInt(t.b, n, 10)
	t.b = append(t.b, " t ("...)
	t.b = strconv.AppendInt(t.b, n/20, 10)
	t.b = append(t.b, '.')
	t.b = strconv.AppendInt(t.b, (n%20)/2, 10)
	t.b = append(t.b, " s)"...)
}

// words packs names onto lines of at most mobInfoLineWidth bytes, split by ", ", each line
// in colour; "none" when there are none. Names past the last line are counted one by one in
// over.
func (t *mobInfoText) words(names []string, colour string) {
	if len(names) == 0 {
		if t.line() {
			t.b = append(t.b, mobInfoValue+"none"...)
		}
		return
	}
	width := mobInfoLineWidth
	for _, n := range names {
		if t.over > 0 {
			// Past the last line: the rest are only counted.
			t.over++
			continue
		}
		if width+len(n)+2 > mobInfoLineWidth {
			if !t.line() {
				continue
			}
			t.b = append(t.b, colour...)
			width = 0
		} else {
			t.b = append(t.b, ", "...)
			width += 2
		}
		t.b = append(t.b, n...)
		width += len(n)
	}
}
