package playerlist

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits on what an entry may hold.
const (
	// maxXUIDLength is the most digits an XUID has: it is a 64-bit number.
	maxXUIDLength = 20
	// maxNameLength is the most characters a name may have, far above a gamertag's.
	maxNameLength = 64
)

// Identity is a player as a list sees it. *player.Player implements it.
type Identity interface {
	// Name is the player's name.
	Name() string
	// XUID is the player's Xbox user ID.
	XUID() string
	// Authenticated says Xbox Live vouched for the name and XUID.
	Authenticated() bool
}

// Player is who an entry is for.
type Player struct {
	// Name is the player's name. Without an XUID it is what the entry is bound by; with one it
	// is only a label.
	Name string
	// XUID is the player's Xbox user ID, the only thing an entry that has it matches.
	XUID string
}

// PlayerOf is a player as the file writes it, spaces around the name and XUID left out.
func PlayerOf(name, xuid string) Player {
	return Player{Name: strings.TrimSpace(name), XUID: strings.TrimSpace(xuid)}
}

// Check says what is wrong with who an entry is for: it needs a valid name or XUID.
func (p Player) Check() error {
	switch {
	case p.Name == "" && p.XUID == "":
		return errors.New("needs a name or an xuid")
	case p.XUID != "" && !validXUID(p.XUID):
		return fmt.Errorf("xuid %q is not a number of up to %d digits", p.XUID, maxXUIDLength)
	case p.Name != "" && !validName(p.Name):
		return fmt.Errorf("name %q is not a player name", p.Name)
	}
	return nil
}

// Same reports whether two entries are for the same player: the same XUID, or no XUID and the same
// name in any case.
func (p Player) Same(o Player) bool {
	return p.XUID == o.XUID && (p.XUID != "" || strings.EqualFold(p.Name, o.Name))
}

// TrustedXUID is id's XUID when a list may trust it: Xbox Live vouched for it, and it is a valid
// XUID.
func TrustedXUID(id Identity) (string, bool) {
	if id == nil || !id.Authenticated() {
		return "", false
	}
	xuid := id.XUID()
	return xuid, validXUID(xuid)
}

// Bind finds the entry for a trusted player joining, or returns -1: the one with the XUID, else the
// first with only the name. It is to be saved with who when changed: a name entry gets the XUID, and
// one with the XUID the player's name of now as its label. player is who an entry is for.
func Bind[E any](entries []E, player func(E) Player, name, xuid string) (i int, who Player, changed bool) {
	named := validName(name)
	who = Player{Name: name, XUID: xuid}
	if i = slices.IndexFunc(entries, func(e E) bool { return player(e).XUID == xuid }); i >= 0 {
		return i, who, named && player(entries[i]) != who
	}
	if !named {
		return -1, who, false
	}
	i = slices.IndexFunc(entries, func(e E) bool { return player(e).Same(Player{Name: name}) })
	return i, who, i >= 0
}

// validXUID says s is an XUID: 1 to 20 digits, not all zero.
func validXUID(s string) bool {
	if s == "" || len(s) > maxXUIDLength {
		return false
	}
	zero := true
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
		zero = zero && s[i] == '0'
	}
	return !zero
}

// validName says s may be a player's name: 1 to 64 characters of valid UTF-8, no control
// characters, no space at either end.
func validName(s string) bool {
	if s == "" || s != strings.TrimSpace(s) || !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxNameLength {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
