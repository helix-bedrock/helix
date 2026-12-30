package banlist

import (
	"cmp"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/helix-bedrock/helix/server/playerlist"
)

// PlayersFileName is the banned players' file name in the server folder.
const PlayersFileName = "banned-players.json"

// Player is one banned player, as the file writes it.
type Player struct {
	// Name is the player's name. Without an XUID it is what the ban holds by, in any case; with
	// one it is only a label, kept as the player last joined with it.
	Name string `json:"name"`
	// XUID is the player's Xbox user ID, from a login Xbox Live vouched for; left out until known.
	XUID string `json:"xuid,omitempty"`
	Terms
}

// who is who the ban is for.
func (p Player) who() playerlist.Player { return playerlist.Player{Name: p.Name, XUID: p.XUID} }

// Players is the list of banned players.
//
// A ban holds by the XUID of the login, so a player who changes its name stays banned. A ban by
// name only, of a player never seen, is bound to the first account Xbox Live vouches for with that
// name, and holds by its XUID from then on.
//
// With online mode off (Trusted false) any client may claim any name and XUID: a ban then holds by
// name, or by an XUID it already has, and is never bound to a claimed XUID. A player kept out so
// can join under another name: ban its address too.
type Players struct {
	book[Player]
	// trusted is PlayersConfig.Trusted.
	trusted bool
}

// PlayersConfig configures Players.
type PlayersConfig struct {
	Config
	// Trusted says logins are checked with Xbox Live (online mode).
	Trusted bool
}

// NewPlayers opens the list at c.Path. A missing file is an empty list and is written; one that
// cannot be read is logged and bans nobody until it reads.
func NewPlayers(c PlayersConfig) *Players {
	l := &Players{trusted: c.Trusted}
	l.book = book[Player]{
		store: playerlist.Store[Player]{
			Path: c.Path, Name: "list of banned players", Log: cmp.Or(c.Log, slog.Default()), Decode: decodePlayer,
			Encode: func(p Player) any { return p },
			Same:   func(a, b Player) bool { return a.who().Same(b.who()) },
		},
		terms: func(p *Player) *Terms { return &p.Terms }, now: c.now(), changed: func() {},
	}
	l.open()
	return l
}

// decodePlayer reads one entry of the file.
func decodePlayer(r json.RawMessage) (Player, error) {
	var p Player
	if err := json.Unmarshal(r, &p); err != nil {
		return Player{}, fmt.Errorf("not an entry: %w", err)
	}
	who := playerlist.PlayerOf(p.Name, p.XUID)
	p.Name, p.XUID = who.Name, who.XUID
	return p, who.Check()
}

// Ban bans a player, from an identity of a player online or a name, and saves the list. A
// player banned already gets the new terms (replaced). An XUID is kept only when Xbox Live
// vouched for it.
func (l *Players) Ban(id playerlist.Identity, t Terms) (replaced bool, err error) {
	p := Player{Name: strings.TrimSpace(id.Name()), Terms: t}
	if xuid, ok := playerlist.TrustedXUID(id); ok && l.trusted {
		p.XUID = xuid
	}
	if err := p.who().Check(); err != nil {
		return false, err
	}
	return l.put(p, func(e Player) bool { return l.same(e, p) })
}

// same says entry e is the ban of the player of p: the same XUID, or a name entry of p's name.
func (l *Players) same(e, p Player) bool {
	if p.XUID != "" && e.XUID == p.XUID {
		return true
	}
	return (e.XUID == "" || p.XUID == "") && strings.EqualFold(e.Name, p.Name)
}

// Unban lifts the ban of the player with that name, in any case, or that XUID, and saves the list.
// ErrNotBanned when there is none.
func (l *Players) Unban(nameOrXUID string) (Player, error) {
	s := strings.TrimSpace(nameOrXUID)
	return l.remove(func(e Player) bool { return strings.EqualFold(e.Name, s) || e.XUID != "" && e.XUID == s })
}

// List is a copy of the bans that hold, in the file's order.
func (l *Players) List() []Player { return l.list() }

// Find is the ban of a player joining, if one holds. With Xbox Live's word for the player, a ban
// by name only is bound to its XUID, and a ban by XUID gets its name of now, and the list is saved.
func (l *Players) Find(id playerlist.Identity) (Player, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneAndSave()
	entries := l.store.Entries
	xuid, trusted := playerlist.TrustedXUID(id)
	if !trusted || !l.trusted {
		for _, e := range entries {
			if strings.EqualFold(e.Name, id.Name()) || e.XUID != "" && e.XUID == id.XUID() {
				return e, true
			}
		}
		return Player{}, false
	}
	i, who, changed := playerlist.Bind(entries, Player.who, id.Name(), xuid)
	if i < 0 {
		return Player{}, false
	}
	if changed {
		entries[i].Name, entries[i].XUID = who.Name, who.XUID
		l.store.SaveLogged()
	}
	return entries[i], true
}
