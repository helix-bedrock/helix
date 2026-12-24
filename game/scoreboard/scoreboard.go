// Package scoreboard is the world's scoreboard as BDS 1.26.70 keeps it: objectives with
// their scores, the identities that hold scores (players by their unique ID, kept while
// they are offline, entities by their unique ID, and fake players by name), and the
// sidebar, list and belowname display slots. It saves to and loads from the world's
// "scoreboard" level key in BDS's layout, so a BDS world keeps its scores and back.
//
// A Board is safe for use by many goroutines at once. What changes is told to the
// watchers (Watch) in the order it happened, which the engine turns into packets.
//
// API: advanced (may change with Minecraft versions).
package scoreboard

import (
	"cmp"
	"errors"
	"math"
	"slices"
	"strings"
	"sync"
)

// IdentityType is what kind of thing holds scores, BDS's numbers, which are also the ones
// the network and the world use.
type IdentityType uint8

// The kinds of identity.
const (
	// Player is a player, known by the unique ID it keeps between sessions.
	Player IdentityType = 1
	// Entity is an entity that is not a player, known by its unique ID.
	Entity IdentityType = 2
	// FakePlayer is a plain name typed in a command, such as "#counter".
	FakePlayer IdentityType = 3
)

// ID is a scoreboard identity's number, BDS's ScoreboardId: given once, never reused.
type ID int64

// Key says which thing an identity is: a player or entity by unique ID, or a fake player
// by name.
type Key struct {
	// Type is what kind of thing it is.
	Type IdentityType
	// UniqueID is the player's or entity's unique ID; 0 for a fake player.
	UniqueID int64
	// Name is a fake player's name; "" for a player or entity.
	Name string
}

// PlayerKey is the key of a player by its unique ID.
func PlayerKey(uniqueID int64) Key { return Key{Type: Player, UniqueID: uniqueID} }

// EntityKey is the key of an entity by its unique ID.
func EntityKey(uniqueID int64) Key { return Key{Type: Entity, UniqueID: uniqueID} }

// FakeKey is the key of a fake player with a name.
func FakeKey(name string) Key { return Key{Type: FakePlayer, Name: name} }

// Hidden reports whether the identity is left out of the sidebar and list slots: a fake
// player whose name starts with "#", as BDS decides when the name is first used. Commands
// and selectors still see it.
func (k Key) Hidden() bool { return k.Type == FakePlayer && strings.HasPrefix(k.Name, "#") }

// Identity is something that holds scores, with its number.
type Identity struct {
	// ID is its number.
	ID ID
	// Key says what it is.
	Key Key
}

// Criteria is the only objective criteria Bedrock has.
const Criteria = "dummy"

// Criterion is an objective criteria other than dummy, as a world file may hold one: BDS
// keeps them, and an objective of a read-only one cannot be changed by commands.
type Criterion struct {
	// Name is what objectives name it by.
	Name string
	// ReadOnly says commands may not change the scores of its objectives.
	ReadOnly bool
	// RenderType is how clients draw its scores, BDS's number (0 integer).
	RenderType uint8
}

// Slot is a place on screen an objective may be shown.
type Slot string

// The display slots, by the names commands and the network use.
const (
	// Sidebar is the list at the side of the screen.
	Sidebar Slot = "sidebar"
	// List is the player list, scores beside the names.
	List Slot = "list"
	// BelowName is the line under each player's name tag.
	BelowName Slot = "belowname"
)

// Slots are the display slots, in the order BDS keeps them. A world may also hold slots
// of other names, which are kept and saved but show nothing.
var Slots = [...]Slot{List, Sidebar, BelowName}

// Shows reports whether the slot shows the scores of an identity, as BDS filters what it
// sends for a slot: the sidebar shows all but hidden fake players, the list players and
// fake players that are not hidden, belowname players only. A slot with an empty name
// shows everyone and any other name no one.
func (s Slot) Shows(k Key) bool {
	switch s {
	case Sidebar:
		return !k.Hidden()
	case List:
		return k.Type == Player || k.Type == FakePlayer && !k.Hidden()
	case BelowName:
		return k.Type == Player
	case "":
		return true
	}
	return false
}

// slotsLocked are the slots in use in BDS's order: the built-in ones, then any other
// slot a world file held, by name. Runs under mu.
func (b *Board) slotsLocked() []Slot {
	out := make([]Slot, 0, len(b.display))
	for _, s := range Slots {
		if _, ok := b.display[s]; ok {
			out = append(out, s)
		}
	}
	var extra []Slot
	for s := range b.display {
		if !slices.Contains(Slots[:], s) {
			extra = append(extra, s)
		}
	}
	slices.Sort(extra)
	return append(out, extra...)
}

// SortOrder is how a display slot orders its scores.
type SortOrder uint8

// The sort orders, BDS's numbers.
const (
	// Ascending shows the lowest score first.
	Ascending SortOrder = 0
	// Descending shows the highest score first.
	Descending SortOrder = 1
)

// Display is what a slot shows.
type Display struct {
	// Objective is the objective's name.
	Objective string
	// Order is how its scores are sorted.
	Order SortOrder
}

// Errors the Board's changes give.
var (
	// ErrExists is an objective name already used.
	ErrExists = errors.New("scoreboard: objective already exists")
	// ErrNoObjective is an objective name not used.
	ErrNoObjective = errors.New("scoreboard: no such objective")
	// ErrCriteria is a criteria the board does not know: not dummy, nor one a world file
	// brought.
	ErrCriteria = errors.New("scoreboard: unknown criteria")
	// ErrNoScore is an identity without a score for the objective.
	ErrNoScore = errors.New("scoreboard: no score")
	// ErrName is an empty objective or fake player name.
	ErrName = errors.New("scoreboard: invalid name")
)

// Objective is one objective as it is now.
type Objective struct {
	// Name is what commands call it.
	Name string
	// DisplayName is what screens show.
	DisplayName string
	// Criteria is "dummy".
	Criteria string
}

// objective is an objective and its scores.
type objective struct {
	Objective
	// scores are the scores by identity.
	scores map[ID]int32
	// order is the identities in the order they got a score, for listing and saving.
	order []ID
}

// Score is one identity's score for an objective.
type Score struct {
	// Objective is the objective's name.
	Objective string
	// Identity is who holds it.
	Identity Identity
	// Value is the score.
	Value int32
}

// Board is a world's scoreboard. The zero value is not usable; use New or Load.
type Board struct {
	mu sync.Mutex
	// objectives are the objectives in the order they were added.
	objectives []*objective
	byName     map[string]*objective
	// identities are every identity by number, and by key.
	identities map[ID]Key
	byKey      map[Key]ID
	// lastID is the last identity number given.
	lastID int64
	// display is what each slot shows; an empty objective shows nothing.
	display map[Slot]Display
	// watchers are told of each change, under mu, in order.
	watchers []*watcher
	// dirty says the board changed since it was last saved.
	dirty bool
	// criteria are the criteria other than dummy a world file brought, kept for saving.
	criteria []Criterion
}

// criterionLocked is the criteria with a name: dummy, or one a world file brought. Runs
// under mu.
func (b *Board) criterionLocked(name string) (Criterion, bool) {
	if name == Criteria {
		return Criterion{Name: Criteria}, true
	}
	for _, c := range b.criteria {
		if c.Name == name {
			return c, true
		}
	}
	return Criterion{}, false
}

// ReadOnly reports whether an objective's criteria is read-only, so commands may not
// change its scores (BDS's objectiveReadOnly); false for dummy and for no objective.
func (b *Board) ReadOnly(name string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	o, ok := b.byName[name]
	if !ok {
		return false
	}
	c, _ := b.criterionLocked(o.Criteria)
	return c.ReadOnly
}

// New is an empty board.
func New() *Board {
	return &Board{byName: map[string]*objective{}, identities: map[ID]Key{}, byKey: map[Key]ID{}, display: map[Slot]Display{}}
}

// AddObjective adds an objective. Its criteria must be dummy or one the world file brought
// (ErrCriteria), its name not used yet (ErrExists) and not empty (ErrName), checked in that
// order, as BDS does. An empty display name is the name.
func (b *Board) AddObjective(name, displayName, criteria string) error {
	if displayName == "" {
		displayName = name
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.criterionLocked(criteria); !ok {
		return ErrCriteria
	}
	if _, ok := b.byName[name]; ok {
		return ErrExists
	}
	if name == "" {
		return ErrName
	}
	o := &objective{Objective: Objective{Name: name, DisplayName: displayName, Criteria: criteria}, scores: map[ID]int32{}}
	b.objectives = append(b.objectives, o)
	b.byName[name] = o
	b.changed(Change{Kind: ObjectiveAdded, Objective: o.Objective})
	return nil
}

// RemoveObjective takes an objective away, as BDS does: each score is reset in turn
// (ScoreReset, told to clients while the objective is still shown), then the objective
// goes (ObjectiveRemoved), and any slot showing it is emptied without a change of its own.
func (b *Board) RemoveObjective(name string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	o, ok := b.byName[name]
	if !ok {
		return ErrNoObjective
	}
	ids := slices.Clone(o.order)
	for _, id := range ids {
		b.resetLocked(o, id)
	}
	for s, d := range b.display {
		if d.Objective == name {
			delete(b.display, s)
		}
	}
	delete(b.byName, name)
	b.objectives = slices.DeleteFunc(b.objectives, func(x *objective) bool { return x == o })
	b.changed(Change{Kind: ObjectiveRemoved, Objective: o.Objective})
	b.dropUnusedLocked(ids)
	return nil
}

// Objective is the objective with a name.
func (b *Board) Objective(name string) (Objective, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	o, ok := b.byName[name]
	if !ok {
		return Objective{}, false
	}
	return o.Objective, true
}

// Objectives are all objectives, in the order they were added.
func (b *Board) Objectives() []Objective {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Objective, len(b.objectives))
	for i, o := range b.objectives {
		out[i] = o.Objective
	}
	return out
}

// SetDisplay shows an objective in a slot with a sort order, instead of what it showed.
// Showing what the slot already shows, in the same order, changes nothing, as in BDS;
// anything else first clears the slot, even for the same objective in another order.
func (b *Board) SetDisplay(slot Slot, name string, order SortOrder) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	o, ok := b.byName[name]
	if !ok {
		return ErrNoObjective
	}
	old, had := b.display[slot]
	if had && old == (Display{Objective: name, Order: order}) {
		return nil
	}
	if had {
		delete(b.display, slot)
		b.changed(Change{Kind: DisplayCleared, Slot: slot, Objective: b.byName[old.Objective].Objective})
	}
	b.display[slot] = Display{Objective: name, Order: order}
	b.changed(Change{Kind: DisplaySet, Slot: slot, Objective: o.Objective, Order: order, Scores: b.scoresLocked(o)})
	return nil
}

// ClearDisplay shows nothing in a slot. It reports whether the slot showed something.
func (b *Board) ClearDisplay(slot Slot) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	old, ok := b.display[slot]
	if !ok {
		return false
	}
	delete(b.display, slot)
	b.changed(Change{Kind: DisplayCleared, Slot: slot, Objective: b.byName[old.Objective].Objective})
	return true
}

// Display is what a slot shows; ok is false for nothing.
func (b *Board) Display(slot Slot) (d Display, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	d, ok = b.display[slot]
	return d, ok
}

// Displayed reports whether an objective is shown in any slot.
func (b *Board) Displayed(name string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.displayedLocked(name)
}

// displayedLocked is Displayed under mu.
func (b *Board) displayedLocked(name string) bool {
	for _, d := range b.display {
		if d.Objective == name {
			return true
		}
	}
	return false
}

// Identity is the identity with a key, if it has one.
func (b *Board) Identity(k Key) (Identity, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	id, ok := b.byKey[k]
	return Identity{ID: id, Key: k}, ok
}

// IdentityByID is the identity with a number.
func (b *Board) IdentityByID(id ID) (Identity, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	k, ok := b.identities[id]
	return Identity{ID: id, Key: k}, ok
}

// Identities are every identity that holds a score, lowest number first.
func (b *Board) Identities() []Identity {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Identity, 0, len(b.identities))
	for id, k := range b.identities {
		out = append(out, Identity{ID: id, Key: k})
	}
	slices.SortFunc(out, func(a, b Identity) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// Score is a key's score for an objective. ok is false when the objective does not exist
// or the key holds no score for it.
func (b *Board) Score(name string, k Key) (score int32, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	o, found := b.byName[name]
	if !found {
		return 0, false
	}
	id, found := b.byKey[k]
	if !found {
		return 0, false
	}
	score, ok = o.scores[id]
	return score, ok
}

// Scores are every score of an objective, in the order the identities got them.
func (b *Board) Scores(name string) []Score {
	b.mu.Lock()
	defer b.mu.Unlock()
	o, ok := b.byName[name]
	if !ok {
		return nil
	}
	return b.scoresLocked(o)
}

// scoresLocked is Scores under mu.
func (b *Board) scoresLocked(o *objective) []Score {
	out := make([]Score, 0, len(o.order))
	for _, id := range o.order {
		out = append(out, Score{Objective: o.Name, Identity: Identity{ID: id, Key: b.identities[id]}, Value: o.scores[id]})
	}
	return out
}

// Tracked are the identities as commands list them: the last to join first.
func (b *Board) Tracked() []Identity {
	ids := b.Identities()
	slices.Reverse(ids)
	return ids
}

// ScoresOf are a key's scores, that of the newest objective first.
func (b *Board) ScoresOf(k Key) []Score {
	b.mu.Lock()
	defer b.mu.Unlock()
	id, ok := b.byKey[k]
	if !ok {
		return nil
	}
	var out []Score
	for _, o := range slices.Backward(b.objectives) {
		if v, ok := o.scores[id]; ok {
			out = append(out, Score{Objective: o.Name, Identity: Identity{ID: id, Key: k}, Value: v})
		}
	}
	return out
}

// SetScore sets a key's score for an objective, giving the key an identity if it has none.
func (b *Board) SetScore(name string, k Key, value int32) error {
	_, err := b.Modify(name, k, func(int32, bool) (int32, bool) { return value, true })
	return err
}

// AddScore adds to a key's score for an objective, from 0 when it had none. A result
// that does not fit a score gives ErrOverflow and leaves the score as it was, as BDS does.
// It returns the score after.
func (b *Board) AddScore(name string, k Key, delta int32) (int32, error) {
	return b.shiftScore(name, k, int64(delta))
}

// RemoveScore takes from a key's score for an objective, from 0 when it had none, with
// AddScore's rules for a result that does not fit. A negative amount adds.
func (b *Board) RemoveScore(name string, k Key, amount int32) (int32, error) {
	return b.shiftScore(name, k, -int64(amount))
}

// shiftScore is AddScore with a wider number, which holds the opposite of any score.
func (b *Board) shiftScore(name string, k Key, delta int64) (int32, error) {
	var overflow error
	v, err := b.Modify(name, k, func(old int32, _ bool) (int32, bool) {
		n, err := fit(int64(old) + delta)
		if err != nil {
			overflow = err
			return old, false
		}
		return n, true
	})
	if err == nil {
		err = overflow
	}
	return v, err
}

// Modify changes a key's score for an objective: fn gets the score (0 and false when there
// is none) and returns the new one, or false to change nothing. It returns the score after.
func (b *Board) Modify(name string, k Key, fn func(old int32, had bool) (int32, bool)) (int32, error) {
	if !validKey(k) {
		return 0, ErrName
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	o, ok := b.byName[name]
	if !ok {
		return 0, ErrNoObjective
	}
	id, known := b.byKey[k]
	old, had := int32(0), false
	if known {
		old, had = o.scores[id]
	}
	v, change := fn(old, had)
	if !change {
		return old, nil
	}
	if !known {
		id = b.newIdentityLocked(k)
	}
	b.setLocked(o, id, v)
	return v, nil
}

// validKey reports whether a key can hold scores.
func validKey(k Key) bool {
	switch k.Type {
	case Player, Entity:
		return true
	case FakePlayer:
		return k.Name != ""
	}
	return false
}

// newIdentityLocked gives a key the next identity number.
func (b *Board) newIdentityLocked(k Key) ID {
	b.lastID++
	id := ID(b.lastID)
	b.identities[id] = k
	b.byKey[k] = id
	b.changed(Change{Kind: IdentityAdded, Identity: Identity{ID: id, Key: k}})
	return id
}

// setLocked sets an identity's score.
func (b *Board) setLocked(o *objective, id ID, v int32) {
	if _, ok := o.scores[id]; !ok {
		o.order = append(o.order, id)
	}
	o.scores[id] = v
	b.changed(Change{Kind: ScoreSet, Objective: o.Objective, Scores: []Score{{Objective: o.Name, Identity: Identity{ID: id, Key: b.identities[id]}, Value: v}}})
}

// ResetScore takes a key's score for one objective away. It returns ErrNoScore when the
// key had none.
func (b *Board) ResetScore(name string, k Key) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	o, ok := b.byName[name]
	if !ok {
		return ErrNoObjective
	}
	id, ok := b.byKey[k]
	if !ok {
		return ErrNoScore
	}
	if _, ok := o.scores[id]; !ok {
		return ErrNoScore
	}
	b.resetLocked(o, id)
	b.dropUnusedLocked([]ID{id})
	return nil
}

// ResetScores takes all of a key's scores away. It reports whether it had any.
func (b *Board) ResetScores(k Key) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	id, ok := b.byKey[k]
	if !ok {
		return false
	}
	any := false
	for _, o := range b.objectives {
		if _, ok := o.scores[id]; ok {
			b.resetLocked(o, id)
			any = true
		}
	}
	b.dropUnusedLocked([]ID{id})
	return any
}

// resetLocked takes one score away.
func (b *Board) resetLocked(o *objective, id ID) {
	delete(o.scores, id)
	o.order = slices.DeleteFunc(o.order, func(x ID) bool { return x == id })
	b.changed(Change{Kind: ScoreReset, Objective: o.Objective, Identity: Identity{ID: id, Key: b.identities[id]}})
}

// RemoveIdentity forgets a key and all its scores, as when an entity is gone for good.
// It reports whether the key had an identity.
func (b *Board) RemoveIdentity(k Key) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	id, ok := b.byKey[k]
	if !ok {
		return false
	}
	for _, o := range b.objectives {
		if _, ok := o.scores[id]; ok {
			b.resetLocked(o, id)
		}
	}
	b.forgetLocked(id)
	return true
}

// dropUnusedLocked forgets the identities among ids that hold no score any more.
func (b *Board) dropUnusedLocked(ids []ID) {
	for _, id := range ids {
		if _, ok := b.identities[id]; !ok || b.holdsAnyLocked(id) {
			continue
		}
		b.forgetLocked(id)
	}
}

// holdsAnyLocked reports whether an identity has a score for any objective.
func (b *Board) holdsAnyLocked(id ID) bool {
	for _, o := range b.objectives {
		if _, ok := o.scores[id]; ok {
			return true
		}
	}
	return false
}

// forgetLocked forgets an identity.
func (b *Board) forgetLocked(id ID) {
	k := b.identities[id]
	delete(b.identities, id)
	delete(b.byKey, k)
	b.changed(Change{Kind: IdentityRemoved, Identity: Identity{ID: id, Key: k}})
}

// ClaimFake turns the fake player named name into the player with the key, keeping its
// number and scores, as BDS does when a player joins whose name a fake player has. It does
// nothing when there is no such fake player, its name is hidden (starts with "#") or the
// player already has an identity, and reports whether it turned one.
func (b *Board) ClaimFake(name string, player Key) bool {
	if player.Type != Player || FakeKey(name).Hidden() {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	id, ok := b.byKey[FakeKey(name)]
	if !ok {
		return false
	}
	if _, taken := b.byKey[player]; taken {
		return false
	}
	delete(b.byKey, FakeKey(name))
	b.identities[id] = player
	b.byKey[player] = id
	b.changed(Change{Kind: IdentityClaimed, Identity: Identity{ID: id, Key: player}, Displayed: b.shownWithScoreLocked(id)})
	return true
}

// shownWithScoreLocked reports whether an identity has a score in an objective some slot
// shows.
func (b *Board) shownWithScoreLocked(id ID) bool {
	for _, d := range b.display {
		if o := b.byName[d.Objective]; o != nil {
			if _, ok := o.scores[id]; ok {
				return true
			}
		}
	}
	return false
}

// FakePlayers are the names of the fake players with scores.
func (b *Board) FakePlayers() []string {
	var out []string
	for _, id := range b.Identities() {
		if id.Key.Type == FakePlayer {
			out = append(out, id.Key.Name)
		}
	}
	return out
}

// HasObjective reports whether an objective exists, ignoring nothing: names are case
// sensitive, as in BDS.
func (b *Board) HasObjective(name string) bool {
	_, ok := b.Objective(name)
	return ok
}

// ErrOverflow is a result outside a 32-bit score: BDS leaves the score as it was.
var ErrOverflow = errors.New("scoreboard: integer overflow")

// fit is a 64-bit result as a score, or ErrOverflow when it does not fit one, as BDS checks
// add and remove instead of wrapping.
func fit(v int64) (int32, error) {
	if v < math.MinInt32 || v > math.MaxInt32 {
		return 0, ErrOverflow
	}
	return int32(v), nil
}

// Operate is /scoreboard players operation's arithmetic, matching BDS: the new target
// and source scores for an operator (+=, -=, *=, /=, %=, =, <, >, ><). /= and %= round
// toward zero and leave the target as it was for a source of 0; +=, -=, *= and the
// division of the lowest score by -1 give ErrOverflow. Only >< changes the source.
func Operate(op string, target, source int32) (newTarget, newSource int32, err error) {
	t, s := int64(target), int64(source)
	switch op {
	case "=":
		return source, source, nil
	case "+=":
		v, err := fit(t + s)
		return v, source, err
	case "-=":
		v, err := fit(t - s)
		return v, source, err
	case "*=":
		v, err := fit(t * s)
		return v, source, err
	case "/=":
		if s == 0 {
			return target, source, nil
		}
		v, err := fit(t / s)
		return v, source, err
	case "%=":
		if s == 0 {
			return target, source, nil
		}
		if target == math.MinInt32 && source == -1 {
			return target, source, ErrOverflow
		}
		return int32(t % s), source, nil
	case "<":
		return min(target, source), source, nil
	case ">":
		return max(target, source), source, nil
	case "><":
		return source, target, nil
	}
	return target, source, errors.New("scoreboard: unknown operator " + op)
}
