package vanilla

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/server/banlist"
	"github.com/helix-bedrock/helix/server/iprange"
	"github.com/helix-bedrock/helix/server/playerlist"
)

// Helix's own bans (package banlist); BDS has none. The game's words for them are left from older
// editions and still in every client's language files.
const (
	banName     = "ban"
	unbanName   = "unban"
	banListName = "banlist"
	ipBanName   = "ipban"
	unbanIPName = "unbanip"
)

// The bans are for game directors, as /kick, and the console.
var (
	banSpec = command.Spec{
		Name: banName, Description: messagekey.CommandsBanDescription, Permission: command.GameDirectors,
		Overloads: []command.Runnable{banPlayer{}},
	}
	unbanSpec = command.Spec{
		Name: unbanName, Description: "Lifts the ban of a player.", Permission: command.GameDirectors,
		Overloads: []command.Runnable{unbanPlayer{}},
	}
	banListSpec = command.Spec{
		Name: banListName, Description: "Lists the banned players or addresses, or reads the ban files again.",
		Permission: command.GameDirectors,
		Overloads:  []command.Runnable{banListPlayers{}, banListPlayersNamed{}, banListAddresses{}, banListReload{}},
	}
	ipBanSpec = command.Spec{
		Name: ipBanName, Description: messagekey.CommandsBanipDescription, Permission: command.GameDirectors,
		Overloads: []command.Runnable{ipBanAccounts{}, ipBan{}},
	}
	unbanIPSpec = command.Spec{
		Name: unbanIPName, Description: "Lifts the ban of an address or a range of addresses.", Permission: command.GameDirectors,
		Overloads: []command.Runnable{unbanIP{}},
	}
)

// banPlayer is /ban <player or name> [duration] [reason]: players online, or a name of one who is
// not.
type banPlayer struct {
	Player   command.ServerTargetsOrNone `cmd:"player"`
	Duration command.Optional[string]    `cmd:"duration"`
	Reason   command.Text                `cmd:"reason"`
}

// unbanPlayer is /unban <name>: a name or an XUID.
type unbanPlayer struct {
	Name string `cmd:"name"`
}

// banListPlayers is /banlist.
type banListPlayers struct{}

// banListPlayersNamed is /banlist players, the same.
type banListPlayersNamed struct {
	Players command.Literal `cmd:"players"`
}

// banListAddresses is /banlist ips.
type banListAddresses struct {
	IPs command.Literal `cmd:"ips"`
}

// banListReload is /banlist reload.
type banListReload struct {
	Reload command.Literal `cmd:"reload"`
}

// ipBan is /ipban <player or address> [duration] [reason]: an online player's address, an
// address, or a range in CIDR form.
type ipBan struct {
	Target   addressArg               `cmd:"target"`
	Duration command.Optional[string] `cmd:"duration"`
	Reason   command.Text             `cmd:"reason"`
}

// ipBanAccounts is /ipban <player or address> account [duration] [reason]: the address, and the
// accounts of the players online from it too.
type ipBanAccounts struct {
	Target   addressArg               `cmd:"target"`
	Account  command.Literal          `cmd:"account"`
	Duration command.Optional[string] `cmd:"duration"`
	Reason   command.Text             `cmd:"reason"`
}

// unbanIP is /unbanip <address>: an address or a range in CIDR form, as it was banned.
type unbanIP struct {
	Address addressArg `cmd:"address"`
}

// addressArg is an address, a range in CIDR form or a player's name: a word that may have / and
// : inside (an IPv6 address that starts with : is written in quotes).
type addressArg string

// Type is the list's name in the command list.
func (addressArg) Type() string { return addressList }

// addressList is the name of addressArg's list, which suggests nothing.
const addressList = "BanAddress"

// Dynamic makes the list a soft one: any word is read.
func (addressArg) Dynamic() {}

// Path lets / and : be inside the word.
func (addressArg) Path() {}

// bansOf is the runner's server's ban lists.
func bansOf(src command.Source, out *command.Output) (*player.Host, *banlist.Lists, bool) {
	h, ok := hostOf(src, out)
	if !ok {
		return nil, nil, false
	}
	if h.Bans() == nil {
		out.Error("This server has no ban lists.")
		return nil, nil, false
	}
	return h, h.Bans(), true
}

// termsOf are the terms of a ban made now by src. A duration that does not read as a length is
// the first word of the reason.
func termsOf(src command.Source, duration command.Optional[string], reason command.Text) banlist.Terms {
	now := time.Now().UTC().Truncate(time.Second)
	t := banlist.Terms{Created: now, Source: src.Name(), Reason: strings.TrimSpace(string(reason))}
	if duration.Set {
		if d, err := banlist.ParseDuration(duration.Value); err == nil {
			t.Expires = now.Add(d)
		} else {
			t.Reason = strings.TrimSpace(duration.Value + " " + t.Reason)
		}
	}
	return t
}

// tellTerms adds the lines of a ban's terms below an answer.
func tellTerms(out *command.Output, m banlist.Messages, t banlist.Terms) {
	for _, line := range m.Lines(t) {
		out.Also(line)
	}
}

// offlineName is a player who is not online, by the name typed.
type offlineName string

// Name implements playerlist.Identity.
func (n offlineName) Name() string { return string(n) }

// XUID implements playerlist.Identity: not known.
func (offlineName) XUID() string { return "" }

// Authenticated implements playerlist.Identity: nobody vouched for a name typed.
func (offlineName) Authenticated() bool { return false }

// Run bans the players and kicks those online.
func (c banPlayer) Run(src command.Source, out *command.Output) {
	_, bans, ok := bansOf(src, out)
	if !ok {
		return
	}
	var online []*player.Player
	var who []playerlist.Identity
	switch {
	case len(c.Player.List) > 0:
		if online, ok = onlyPlayers(out, c.Player.List); !ok {
			return
		}
		for _, p := range online {
			who = append(who, p)
		}
	case c.Player.Selector.Kind == "" && c.Player.Selector.Name != "":
		who = []playerlist.Identity{offlineName(c.Player.Selector.Name)}
	default:
		out.Fail(command.KeyNoTarget)
		return
	}
	self, _ := player.SourcePlayer(src)
	t := termsOf(src, c.Duration, c.Reason)
	var banned []string
	for _, id := range who {
		if self != nil && strings.EqualFold(id.Name(), self.Name()) {
			out.Fail(messagekey.CommandsBanFailed, id.Name()) // Never oneself by mistake.
			continue
		}
		if _, err := bans.Players.Ban(id, t); err != nil {
			out.Fail(messagekey.CommandsBanFailed, id.Name())
			out.Also(err.Error())
			continue
		}
		banned = append(banned, id.Name())
		out.Success(messagekey.CommandsBanSuccess, id.Name())
	}
	if len(banned) == 0 {
		return
	}
	tellTerms(out, bans.Messages, t)
	message := bans.Messages.Text(bans.Messages.Player, t)
	for _, p := range online {
		if self == nil || p != self {
			p.Kick(message)
		}
	}
}

// Run lifts a player's ban.
func (c unbanPlayer) Run(src command.Source, out *command.Output) {
	_, bans, ok := bansOf(src, out)
	if !ok {
		return
	}
	e, err := bans.Players.Unban(c.Name)
	if err != nil {
		out.Fail(messagekey.CommandsUnbanFailed, c.Name)
		return
	}
	out.Success(messagekey.CommandsUnbanSuccess, e.Name)
}

// Run lists the banned players.
func (banListPlayers) Run(src command.Source, out *command.Output) {
	_, bans, ok := bansOf(src, out)
	if !ok {
		return
	}
	list := bans.Players.List()
	out.Answer(messagekey.CommandsBanlistPlayers, strconv.Itoa(len(list)))
	for _, e := range list {
		who := e.Name
		if e.XUID != "" {
			who = fmt.Sprintf("%s (%s)", e.Name, e.XUID)
		}
		out.Also(listLine(bans.Messages, who, e.Terms))
	}
}

// Run lists the banned players.
func (banListPlayersNamed) Run(src command.Source, out *command.Output) {
	banListPlayers{}.Run(src, out)
}

// Run lists the banned addresses. Only game directors and the console run it: addresses are
// shown to nobody else.
func (banListAddresses) Run(src command.Source, out *command.Output) {
	_, bans, ok := bansOf(src, out)
	if !ok {
		return
	}
	list := bans.Addresses.List()
	out.Answer(messagekey.CommandsBanlistIps, strconv.Itoa(len(list)))
	for _, e := range list {
		out.Also(listLine(bans.Messages, e.IP, e.Terms))
	}
}

// listLine is one ban of /banlist: who, then its terms and who made it.
func listLine(m banlist.Messages, who string, t banlist.Terms) string {
	parts := append([]string{who}, m.Lines(t)...)
	if t.Source != "" {
		parts = append(parts, fmt.Sprintf(bannedBy, t.Source))
	}
	return strings.Join(parts, listSeparator)
}

// How /banlist writes a ban on its line.
const (
	listSeparator = " | "
	bannedBy      = "by %s"
)

// Run reads the ban files again.
func (banListReload) Run(src command.Source, out *command.Output) {
	_, bans, ok := bansOf(src, out)
	if !ok {
		return
	}
	if err := bans.Reload(); err != nil {
		out.Errorf("Cannot read the ban files: %v", err)
		return
	}
	out.Printf("Read the ban files again: %d players, %d addresses, %d VPN ranges.",
		len(bans.Players.List()), len(bans.Addresses.List()), bans.VPN.Len())
}

// Run bans the address.
func (c ipBan) Run(src command.Source, out *command.Output) {
	banAddress(src, out, string(c.Target), termsOf(src, c.Duration, c.Reason), false)
}

// Run bans the address and the accounts of the players online from it.
func (c ipBanAccounts) Run(src command.Source, out *command.Output) {
	banAddress(src, out, string(c.Target), termsOf(src, c.Duration, c.Reason), true)
}

// banAddress bans target, an online player's address or an address or range, kicks the players
// online from it, and with accounts bans their accounts too.
func banAddress(src command.Source, out *command.Output, target string, t banlist.Terms, accounts bool) {
	h, bans, ok := bansOf(src, out)
	if !ok {
		return
	}
	p, ok := addressOf(h, out, target)
	if !ok {
		return
	}
	if self, ok := player.SourcePlayer(src); ok {
		if a, ok := self.IP(); ok && iprange.Holds(p, a) {
			out.Error("The range holds your own address; it is not banned.")
			return
		}
	}
	switch _, err := bans.Addresses.Ban(p, t); {
	case errors.Is(err, banlist.ErrProtected):
		out.Error("The range holds this machine's own (loopback) address; it is not banned.")
		return
	case err != nil:
		out.Errorf("Cannot ban the address: %v", err)
		return
	}
	shown := banlist.AddressOf(p, t).IP
	var from []*player.Player
	for _, o := range h.Online() {
		if a, ok := o.IP(); ok && iprange.Holds(p, a) {
			from = append(from, o)
		}
	}
	if len(from) == 0 {
		out.Success(messagekey.CommandsBanipSuccess, shown)
	} else {
		out.Success(messagekey.CommandsBanipSuccessPlayers, shown, playerNames(from))
	}
	tellTerms(out, bans.Messages, t)
	message := bans.Messages.Text(bans.Messages.Address, t)
	for _, o := range from {
		if accounts {
			if _, err := bans.Players.Ban(o, t); err == nil {
				out.Also(messagekey.CommandsBanSuccess, o.Name())
			}
		}
		o.Kick(message)
	}
}

// addressOf is the range target names: an address or a CIDR range, else the address of the
// online player with that name.
func addressOf(h *player.Host, out *command.Output, target string) (netip.Prefix, bool) {
	if p, err := iprange.Parse(target); err == nil {
		return p, true
	}
	for _, o := range h.Online() {
		if strings.EqualFold(o.Name(), target) {
			a, ok := o.IP()
			if !ok {
				out.Errorf("%s has no address of its own (relayed); ban its account instead.", o.Name())
				return netip.Prefix{}, false
			}
			return iprange.Single(a), true
		}
	}
	out.Fail(messagekey.CommandsBanipInvalid)
	return netip.Prefix{}, false
}

// Run lifts an address's ban.
func (c unbanIP) Run(src command.Source, out *command.Output) {
	_, bans, ok := bansOf(src, out)
	if !ok {
		return
	}
	p, err := iprange.Parse(string(c.Address))
	if err != nil {
		out.Fail(messagekey.CommandsUnbanipInvalid)
		return
	}
	e, err := bans.Addresses.Unban(p)
	if err != nil {
		out.Errorf("%s is not banned.", banlist.AddressOf(p, banlist.Terms{}).IP)
		return
	}
	out.Success(messagekey.CommandsUnbanipSuccess, e.IP)
}
