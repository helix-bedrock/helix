package main

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	uiform "github.com/helix-bedrock/helix/server/form"
	"github.com/helix-bedrock/protocol/nbt"
)

// /nbt shows saved NBT in chat, like /data get: what the player looks at, holds or is, as the
// world saves it (player.SavedNBT), printed as coloured SNBT, or a part of it picked by a path.

// nbtCommand is the command's name.
const nbtCommand = "nbt"

const (
	// nbtMaxLines and nbtMaxChars are how much SNBT chat gets before the rest is cut with a
	// "... (N more lines, use a path)" line.
	nbtMaxLines = 50
	nbtMaxChars = 6000
	// nbtIndent is one level of indentation.
	nbtIndent = "  "
	// nbtCopy is the last word that shows the whole SNBT in a form instead of chat.
	nbtCopy = "copy"
)

// The § colours of the SNBT: keys aqua, strings green, numbers gold, the rest white.
const (
	nbtKeyColour    = "§b"
	nbtStringColour = "§a"
	nbtNumberColour = "§6"
	nbtPlainColour  = "§f"
)

// nbtTarget reports whether word picks what /nbt reads (player.SavedNBT's targets besides
// looking).
func nbtTarget(word string) bool {
	return word == player.NBTHand || word == player.NBTBlock || word == player.NBTSelf
}

// nbtForms are /nbt's forms: a target, then a path and copy; or just a path and copy.
func nbtForms() []testForm {
	return []testForm{
		form(command.Choice("target", player.NBTHand, player.NBTBlock, player.NBTSelf, nbtCopy), command.Opt("path", "")),
		form(command.Opt("path", "")),
	}
}

// nbtRun is /nbt [hand|block|self] [path] [copy]: it reads the saved data on the player's
// region and prints it, or the part at path, in chat, cut at nbtMaxLines lines or
// nbtMaxChars characters; with copy, it shows the whole SNBT uncoloured in a form.
func nbtRun(p *player.Player, args []string) string {
	words := strings.Fields(strings.Join(args, " "))
	target, path, copyOut := player.NBTLook, "", false
	if n := len(words); n > 0 && words[n-1] == nbtCopy {
		copyOut, words = true, words[:n-1]
	}
	if len(words) > 0 && nbtTarget(words[0]) {
		target, words = words[0], words[1:]
	}
	if len(words) > 1 {
		return "Use: /nbt [hand|block|self] [path] [copy]; a path has no spaces, such as Items[0].Name"
	}
	if len(words) == 1 {
		path = words[0]
	}
	run := func(p *player.Player) {
		raw, label, err := p.SavedNBT(target)
		if err != nil {
			p.Message("§c" + upperFirst(err.Error()) + ".")
			return
		}
		data, err := nbt.DecodeWithout(raw, nbt.LittleEndian, nil)
		if err != nil {
			p.Message("§cCould not read the save back: " + err.Error())
			return
		}
		v, err := nbtPath(data, path)
		if err != nil {
			p.Message("§c" + err.Error())
			return
		}
		title := label
		if path != "" {
			title += " " + path
		}
		if copyOut {
			nbtForm(p, title, snbt(v, false))
			return
		}
		p.Message(nbtKeyColour + title + nbtPlainColour + ":\n" + nbtCut(snbt(v, true), nbtMaxLines, nbtMaxChars))
	}
	if !p.Run(run) {
		return "Could not reach your region."
	}
	return ""
}

// nbtForm shows the whole uncoloured SNBT in a form: in a text field, to copy it, and in a
// label, to read it.
func nbtForm(p *player.Player, title, text string) {
	f := uiform.CustomForm{Title: title, Elements: []uiform.Element{
		uiform.Input{Text: "SNBT", Default: text},
		uiform.Label{Text: text},
	}}
	if !p.SendForm(f, func(*player.Player, uiform.Response) {}) {
		p.Message("§cCould not open the form.")
	}
}

// upperFirst is s with its first letter in upper case.
func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// nbtPath is the part of v at path: names split by dots and list indexes in brackets, such as
// "Attributes", "Items[0]" or "Items[0].tag.ench[1].id"; v itself for "".
func nbtPath(v any, path string) (any, error) {
	if path == "" {
		return v, nil
	}
	for _, part := range strings.Split(path, ".") {
		name, rest, _ := strings.Cut(part, "[")
		if name != "" {
			m, ok := v.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%s: not a compound", name)
			}
			if v, ok = m[name]; !ok {
				return nil, fmt.Errorf("no tag %s", name)
			}
		} else if rest == "" {
			return nil, errors.New("empty name in the path")
		}
		for rest != "" {
			idx, after, ok := strings.Cut(rest, "]")
			if !ok {
				return nil, fmt.Errorf("%s: missing ]", part)
			}
			i, err := strconv.Atoi(idx)
			if err != nil {
				return nil, fmt.Errorf("%s: %q is not an index", part, idx)
			}
			rv := reflect.ValueOf(v)
			if k := rv.Kind(); k != reflect.Slice && k != reflect.Array {
				return nil, fmt.Errorf("%s: not a list", part)
			}
			if i < 0 || i >= rv.Len() {
				return nil, fmt.Errorf("%s: index %d out of 0..%d", part, i, rv.Len()-1)
			}
			v = rv.Index(i).Interface()
			rest = strings.TrimPrefix(after, "[")
		}
	}
	return v, nil
}

// snbt is v as pretty SNBT: compounds one tag a line with sorted keys, nested lists and
// compounds indented, lists of plain values on one line, numbers with their type's suffix (b
// byte, s short, L long, f float, d double, none for int), strings quoted. With colour, keys
// are aqua, strings green and numbers gold (§ codes); without, it is plain SNBT to copy.
func snbt(v any, colour bool) string {
	w := snbtWriter{colour: colour}
	w.value(v, 0)
	return w.b.String()
}

// snbtWriter builds one SNBT text.
type snbtWriter struct {
	// b is the text so far.
	b strings.Builder
	// colour says whether § colour codes are written.
	colour bool
}

// paint writes a § colour code when colouring.
func (w *snbtWriter) paint(code string) {
	if w.colour {
		w.b.WriteString(code)
	}
}

// indent starts a new line at depth levels of indentation.
func (w *snbtWriter) indent(depth int) {
	w.b.WriteByte('\n')
	for range depth {
		w.b.WriteString(nbtIndent)
	}
}

// value writes v at depth levels of nesting.
func (w *snbtWriter) value(v any, depth int) {
	switch t := v.(type) {
	case map[string]any:
		w.compound(t, depth)
		return
	case string:
		w.paint(nbtStringColour)
		w.b.WriteString(strconv.Quote(t))
		w.paint(nbtPlainColour)
		return
	}
	if s, ok := snbtNumber(v); ok {
		w.paint(nbtNumberColour)
		w.b.WriteString(s)
		w.paint(nbtPlainColour)
		return
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Array:
		w.array(rv)
	case reflect.Slice:
		w.list(rv, depth)
	default:
		fmt.Fprintf(&w.b, "%v", v)
	}
}

// compound writes a compound: "{}" when empty, else one "key: value" a line.
func (w *snbtWriter) compound(m map[string]any, depth int) {
	if len(m) == 0 {
		w.b.WriteString("{}")
		return
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	w.b.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			w.b.WriteByte(',')
		}
		w.indent(depth + 1)
		w.paint(nbtKeyColour)
		w.b.WriteString(snbtKey(k))
		w.paint(nbtPlainColour)
		w.b.WriteString(": ")
		w.value(m[k], depth+1)
	}
	w.indent(depth)
	w.b.WriteByte('}')
}

// list writes a list: on one line when it holds only plain values, else one element a line.
func (w *snbtWriter) list(rv reflect.Value, depth int) {
	n := rv.Len()
	if n == 0 {
		w.b.WriteString("[]")
		return
	}
	flat := true
	for i := range n {
		switch k := reflect.ValueOf(rv.Index(i).Interface()).Kind(); k {
		case reflect.Map, reflect.Slice, reflect.Array:
			flat = false
		}
	}
	w.b.WriteByte('[')
	for i := range n {
		if i > 0 {
			w.b.WriteByte(',')
			if flat {
				w.b.WriteByte(' ')
			}
		}
		if !flat {
			w.indent(depth + 1)
		}
		w.value(rv.Index(i).Interface(), depth+1)
	}
	if !flat {
		w.indent(depth)
	}
	w.b.WriteByte(']')
}

// array writes a byte, int or long array: "[B; 1b, 2b]", "[I; 1, 2]" or "[L; 1L, 2L]".
func (w *snbtWriter) array(rv reflect.Value) {
	prefix := "I"
	switch rv.Type().Elem().Kind() {
	case reflect.Uint8:
		prefix = "B"
	case reflect.Int64:
		prefix = "L"
	}
	w.b.WriteString("[" + prefix + ";")
	for i := range rv.Len() {
		if i > 0 {
			w.b.WriteByte(',')
		}
		w.b.WriteByte(' ')
		w.value(rv.Index(i).Interface(), 0)
	}
	w.b.WriteByte(']')
}

// snbtNumber is a number with its type's suffix; false for a value that is not one.
func snbtNumber(v any) (string, bool) {
	switch n := v.(type) {
	case uint8:
		return strconv.Itoa(int(n)) + "b", true
	case int8:
		return strconv.Itoa(int(n)) + "b", true
	case int16:
		return strconv.Itoa(int(n)) + "s", true
	case int32:
		return strconv.Itoa(int(n)), true
	case int64:
		return strconv.FormatInt(n, 10) + "L", true
	case float32:
		return snbtFloat(float64(n), 32) + "f", true
	case float64:
		return snbtFloat(n, 64) + "d", true
	}
	return "", false
}

// snbtFloat is a float in its shortest form at bits precision, always with a point or an
// exponent so it reads as a float: "20.0", "0.1", "3.4028235e+38".
func snbtFloat(f float64, bits int) string {
	s := strconv.FormatFloat(f, 'g', -1, bits)
	if !strings.ContainsAny(s, ".eIN") {
		s += ".0"
	}
	return s
}

// snbtKey is a compound key as SNBT writes it: bare when it is only letters, digits and
// _-.+, else quoted.
func snbtKey(k string) string {
	if k == "" {
		return `""`
	}
	for _, c := range k {
		bare := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("_-.+", c)
		if !bare {
			return strconv.Quote(k)
		}
	}
	return k
}

// nbtCut is text cut to at most maxLines lines and about maxChars characters, whole lines
// only, with a last "... (N more lines, use a path)" line when anything was cut.
func nbtCut(text string, maxLines, maxChars int) string {
	lines := strings.Split(text, "\n")
	keep, size := 0, 0
	for keep < len(lines) && keep < maxLines && size+len(lines[keep])+1 <= maxChars {
		size += len(lines[keep]) + 1
		keep++
	}
	if keep == len(lines) {
		return text
	}
	return strings.Join(lines[:keep], "\n") + "\n" + nbtPlainColour + "... (" + strconv.Itoa(len(lines)-keep) + " more lines, use a path)"
}
