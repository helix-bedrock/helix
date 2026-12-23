package command

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/identifier"
)

// EnumSelectorType is the list of the entity types a selector's type may name, set with
// Manager.SetEnumOptions. Clients are not sent it. Without it, EnumEntityType's list counts.
const EnumSelectorType = "SelectorType"

// EnumEntityProperty is the list of the entity properties a selector's has_property may
// name. No command takes it as an argument.
const EnumEntityProperty = "EntityProperty"

// AnyData is the item data a selector's data=-1 asks for, which only data 0 has.
const AnyData = -1

// Span is a range of whole numbers in a selector's filter: 3, 1..5, 1.., ..5, or any of
// them after "!", which asks for a number outside it.
type Span struct {
	// Min and Max are the ends, both in the range.
	Min, Max int32
	// Not is whether it was written after "!".
	Not bool
	// Set is whether the filter gave one.
	Set bool
}

// Has reports whether n is a number the span asks for.
func (s Span) Has(n int32) bool { return (n >= s.Min && n <= s.Max) != s.Not }

// ItemFilter is one {item=...} of a selector's hasitem.
type ItemFilter struct {
	// Item is the item's name with its namespace.
	Item string
	// Data is the data the item must have, when HasData; AnyData is 0.
	Data    int32
	HasData bool
	// Location is the kind of slot to look in, such as "slot.hotbar"; "" looks everywhere
	// but in the hand and an ender chest.
	Location string
	// Slot is which slots of Location to look in, all of them when not set.
	Slot Span
	// Quantity is how many there must be in all, at least one when not set.
	Quantity Span
}

// Takes reports whether an item of a name and data is one the filter counts.
func (f ItemFilter) Takes(name string, data int32) bool {
	return name == f.Item && (!f.HasData || data == f.Data || f.Data == AnyData && data == 0)
}

// Enough reports whether n such items are as many as the filter asks for.
func (f ItemFilter) Enough(n int32) bool {
	if !f.Quantity.Set {
		return n > 0
	}
	return f.Quantity.Has(n)
}

// PropertyTest is what a PropertyFilter asks of its property.
type PropertyTest uint8

// The tests of a PropertyFilter.
const (
	// PropertyNever is a filter no entity passes: BDS reads "Property=" in another letter
	// case than its own and then finds nobody by it.
	PropertyNever PropertyTest = iota
	// PropertyExists asks for an entity with the property.
	PropertyExists
	// PropertyBool, PropertyNumber and PropertyText ask for a value.
	PropertyBool
	PropertyNumber
	PropertyText
)

// PropertyFilter is one entry of a selector's has_property.
type PropertyFilter struct {
	// Name is the property's name, letter case as typed.
	Name string
	Test PropertyTest
	// Not is whether the value was written after "!".
	Not bool
	// On is the value PropertyBool asks for.
	On bool
	// Min and Max are the ends of what PropertyNumber asks for, the same for one number.
	Min, Max float64
	// Fraction is whether either end was written with a point, which a whole-number
	// property never matches.
	Fraction bool
	// Text is the value PropertyText asks for.
	Text string
}

// PermissionFilter is one entry of a selector's haspermission: an input permission, and
// whether the player must have it.
type PermissionFilter struct {
	Name    string
	Enabled bool
}

// The words of haspermission's two states.
const (
	permissionEnabled  = commandword.Enabled
	permissionDisabled = commandword.Disabled
)

// What an {item=...} may say.
const (
	// filterItem is the item's name.
	filterItem = "item"
	// filterData is its data value.
	filterData = "data"
	// filterQuantity is how many there are.
	filterQuantity = "quantity"
	// filterLocation is the kind of slot they are in.
	filterLocation = "location"
	// filterSlot is the slot's number.
	filterSlot = "slot"
)

// itemFilterKeys are what an {item=...} may say.
var itemFilterKeys = []string{filterItem, filterData, filterQuantity, filterLocation, filterSlot}

// propertyKey is the has_property key that asks for a property and not its value.
const propertyKey = "property"

// nested reads the value of a selector argument in braces into sel. When it does not fit,
// the scanner is left at the token that is wrong. fault is the first error about the
// values, reported once the whole selector is read.
func (sc *Scanner) nested(key string, sel *Selector, fault *string) bool {
	switch key {
	case SelectorHasItem:
		if !sc.mark('[') {
			return sc.itemFilter(sel, fault)
		}
		for {
			sc.skipSpace()
			if !sc.itemFilter(sel, fault) {
				return false
			}
			sc.skipSpace()
			if sc.mark(']') {
				return true
			}
			if !sc.mark(',') {
				return false
			}
		}
	case SelectorHasProperty:
		return sc.entries(func() bool { return sc.propertyFilter(sel) })
	default:
		return sc.entries(func() bool { return sc.permissionFilter(sel, fault) })
	}
}

// entries reads {one,two,...}, calling entry at the start of each.
func (sc *Scanner) entries(entry func() bool) bool {
	if !sc.mark('{') {
		return false
	}
	for {
		sc.skipSpace()
		if !entry() {
			return false
		}
		sc.skipSpace()
		if sc.mark('}') {
			return true
		}
		if !sc.mark(',') {
			return false
		}
	}
}

// listed reads one word if ok takes it.
func (sc *Scanner) listed(ok func(string) bool) (string, bool) {
	w := sc.Line[sc.i : sc.i+wordLen(sc.Line[sc.i:])]
	if w == "" || !ok(w) {
		return "", false
	}
	sc.i += len(w)
	return w, true
}

// InFold is a test for the words of list in any letter case.
func InFold(list []string) func(string) bool {
	return func(w string) bool {
		return slices.ContainsFunc(list, func(s string) bool { return strings.EqualFold(s, w) })
	}
}

// equals reads the "=" after a key.
func (sc *Scanner) equals() bool {
	sc.skipSpace()
	if !sc.mark('=') {
		return false
	}
	sc.skipSpace()
	return true
}

// not reads a "!".
func (sc *Scanner) not() bool {
	if !sc.mark('!') {
		return false
	}
	sc.skipSpace()
	return true
}

// blame keeps the first error about a selector's values.
func blame(fault *string, key string) {
	if *fault == "" {
		*fault = key
	}
}

// itemFilter reads one {item=...}. A key in another letter case than its own is read and
// then not used, as BDS does.
func (sc *Scanner) itemFilter(sel *Selector, fault *string) bool {
	var f ItemFilter
	ok := sc.entries(func() bool {
		key, ok := sc.listed(InFold(itemFilterKeys))
		if !ok || !sc.equals() {
			return false
		}
		var into ItemFilter
		if slices.Contains(itemFilterKeys, key) {
			into = f
		}
		problem := ""
		switch strings.ToLower(key) {
		case filterItem:
			into.Item, ok = sc.listed(func(w string) bool { return isWord(w) && (sc.IsItem == nil || sc.IsItem(strings.ToLower(w))) })
			into.Item = identifier.Full(strings.ToLower(into.Item))
		case filterLocation:
			into.Location, ok = sc.listed(InFold(EnumWords(EnumEquipmentSlot)))
			into.Location = strings.ToLower(into.Location)
		case filterData:
			var text string
			var fits bool
			text, ok = sc.wholeNumber()
			into.HasData = true
			if into.Data, fits = selectorInt(text); !fits {
				problem = KeyItemData
			}
		case filterQuantity:
			into.Quantity, problem, ok = sc.span(KeyItemQuantity)
		case filterSlot:
			into.Slot, problem, ok = sc.span(keyItemSlot)
		}
		if ok && slices.Contains(itemFilterKeys, key) {
			f = into
			if problem != "" {
				blame(fault, problem)
			}
		}
		return ok
	})
	switch {
	case !ok:
		return false
	case f.Item == "":
		blame(fault, KeyItemMissing)
	case f.Slot.Set && f.Location == "":
		blame(fault, KeyItemNoLocation)
	}
	sel.Items = append(sel.Items, f)
	return true
}

// wholeNumber reads a whole number, which ".." may follow.
func (sc *Scanner) wholeNumber() (string, bool) {
	rest := sc.Line[sc.i:]
	n := digitsLen(rest)
	if n == 0 || wordLen(rest[n:]) > 0 && !strings.HasPrefix(rest[n:], "..") {
		return "", false
	}
	sc.i += n
	return rest[:n], true
}

// digitsLen is how long the whole number s starts with is, its sign included.
func digitsLen(s string) int {
	n := 0
	if s != "" && (s[0] == '-' || s[0] == '+') {
		n++
	}
	sign := n
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	if n == sign {
		return 0
	}
	return n
}

// selectorInt is a whole number as BDS reads it: no plus sign, and it must fit 32 bits.
func selectorInt(s string) (int32, bool) {
	v, err := strconv.ParseInt(s, 10, 32)
	return int32(v), err == nil && s[0] != '+' //nolint:gosec // parsed as 32 bits
}

// dots reads a "..".
func (sc *Scanner) dots() bool {
	sc.skipSpace()
	if !strings.HasPrefix(sc.Line[sc.i:], "..") {
		return false
	}
	sc.i += len("..")
	sc.skipSpace()
	return true
}

// atEntryEnd reports whether the scanner is at the end of an entry in braces.
func (sc *Scanner) atEntryEnd() bool {
	return sc.i < len(sc.Line) && (sc.Line[sc.i] == '}' || sc.Line[sc.i] == ',')
}

// span reads a range of whole numbers. problem is invalid when a number is none BDS takes.
func (sc *Scanner) span(invalid string) (s Span, problem string, ok bool) {
	s = Span{Min: math.MinInt32, Max: math.MaxInt32, Not: sc.not(), Set: true}
	end := func(into *int32) bool {
		text, ok := sc.wholeNumber()
		if !ok {
			return false
		}
		v, fits := selectorInt(text)
		if !fits {
			problem = invalid
		}
		*into = v
		return true
	}
	if sc.dots() {
		return s, problem, end(&s.Max)
	}
	if !end(&s.Min) {
		return s, problem, false
	}
	switch {
	case !sc.dots():
		s.Max = s.Min
	case !sc.atEntryEnd():
		return s, problem, end(&s.Max)
	}
	return s, problem, true
}

// propertyFilter reads one entry of has_property.
func (sc *Scanner) propertyFilter(sel *Selector) bool {
	known := func(w string) bool { return isWord(w) && (sc.IsProperty == nil || sc.IsProperty(w)) }
	name, ok := sc.listed(func(w string) bool { return strings.EqualFold(w, propertyKey) || known(w) })
	if !ok || !sc.equals() {
		return false
	}
	f := PropertyFilter{Name: name, Not: sc.not()}
	if strings.EqualFold(name, propertyKey) {
		if f.Name, ok = sc.listed(known); !ok {
			return false
		}
		if name == propertyKey {
			f.Test = PropertyExists
		}
	} else if !sc.propertyValue(&f) {
		return false
	}
	sel.Properties = append(sel.Properties, f)
	return true
}

// propertyValue reads the value a property must have: a quoted text, true or false, a
// number or a range.
func (sc *Scanner) propertyValue(f *PropertyFilter) bool {
	rest := sc.Line[sc.i:]
	if rest != "" && rest[0] == '"' {
		f.Test = PropertyText
		var ok bool
		f.Text, _, ok = sc.word()
		return ok
	}
	if w, ok := sc.listed(InFold([]string{commandword.True, commandword.False})); ok {
		// In another letter case it is read, but no property has it.
		f.Test, f.On = PropertyBool, w == commandword.True
		if w != commandword.True && w != commandword.False {
			f.Test, f.Min, f.Max = PropertyNumber, 1, 0
		}
		return true
	}
	f.Test, f.Min, f.Max = PropertyNumber, math.Inf(-1), math.Inf(1)
	if sc.dots() {
		return sc.propertyNumber(f, &f.Max)
	}
	if !sc.propertyNumber(f, &f.Min) {
		return false
	}
	if !sc.dots() {
		if !math.IsInf(f.Min, 0) {
			f.Max = f.Min
		}
		return true
	}
	return sc.atEntryEnd() || sc.propertyNumber(f, &f.Max)
}

// propertyNumber reads one end of a number range. A whole number too big for 32 bits leaves
// the end open, as BDS does. Right after a number with a point, ".." is no range.
func (sc *Scanner) propertyNumber(f *PropertyFilter, into *float64) bool {
	if text, ok := sc.wholeNumber(); ok {
		if v, err := strconv.ParseInt(text, 10, 32); err == nil {
			*into = float64(v)
		}
		return true
	}
	rest := sc.Line[sc.i:]
	n := digitsLen(rest)
	if n == 0 || numberLen(rest) != wordLen(rest) {
		return false
	}
	n = numberLen(rest)
	v, err := strconv.ParseFloat(rest[:n], 32)
	if err != nil {
		return false
	}
	sc.i += n
	*into, f.Fraction = v, true
	return true
}

// permissionFilter reads one entry of haspermission.
func (sc *Scanner) permissionFilter(sel *Selector, fault *string) bool {
	name, ok := sc.listed(InFold(EnumWords(commandenum.Permission)))
	if !ok || !sc.equals() {
		return false
	}
	state, ok := sc.listed(InFold([]string{permissionEnabled, permissionDisabled}))
	if !ok {
		return false
	}
	if !slices.Contains(EnumWords(commandenum.Permission), name) || state != permissionEnabled && state != permissionDisabled {
		blame(fault, KeyInvalidPermission)
	}
	sel.Permissions = append(sel.Permissions, PermissionFilter{Name: name, Enabled: state == permissionEnabled})
	return true
}

// nestedTokenError is a syntax error at the token in braces starting at i, where a quoted
// text is one token and so is "..".
func (sc *Scanner) nestedTokenError(i int) *ParseError {
	e := sc.tokenError(i)
	switch rest := sc.Line[min(i, len(sc.Line)):]; {
	case strings.HasPrefix(rest, ".."):
		e.End = sc.Base + i + len("..")
	case strings.HasPrefix(rest, `"`):
		if end := strings.IndexByte(rest[1:], '"'); end >= 0 {
			e.End = sc.Base + i + end + 2
		}
	}
	return e
}
