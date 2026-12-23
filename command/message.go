package command

import (
	"slices"
	"strings"
)

// ReadMessage checks the message that starts at the scanner, as BDS reads one. It cannot start
// with a bracket. Each selector in it must be whole, and no bracket may follow its
// arguments. A bracket anywhere else is plain text, and so is an @ that starts no selector.
func (sc *Scanner) ReadMessage() *ParseError {
	at := *sc
	at.skipSpace()
	if at.mark('[') {
		return at.tokenError(at.i - 1)
	}
	for {
		next := strings.IndexByte(at.Line[at.i:], '@')
		if next < 0 {
			return nil
		}
		at.i += next
		kind := at.Line[at.i+1:]
		if !slices.Contains(selectorKinds, kind[:wordLen(kind)]) {
			at.i++
			continue
		}
		if _, _, err := at.ReadSelector(); err != nil {
			return err
		}
		end := at
		end.skipSpace()
		if end.mark('[') {
			return end.tokenError(end.i - 1)
		}
	}
}
