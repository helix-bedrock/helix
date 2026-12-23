// Package nbtnum reads whole numbers out of NBT that was decoded without a type, whatever
// kind of number it was saved as.
//
// API: internal (a small helper of the engine).
package nbtnum

// Int reads any NBT whole number.
func Int(v any) int32 {
	switch n := v.(type) {
	case uint8:
		return int32(n)
	case int16:
		return int32(n)
	case int32:
		return n
	case int64:
		return int32(n) //nolint:gosec // item data values are small
	}
	return 0
}

// Ints reads an NBT list of whole numbers: one read from a save is a []int32, one built in memory
// may be a []any. The result may be v itself.
func Ints(v any) []int32 {
	switch l := v.(type) {
	case []int32:
		return l
	case []any:
		out := make([]int32, 0, len(l))
		for _, x := range l {
			out = append(out, Int(x))
		}
		return out
	}
	return nil
}
