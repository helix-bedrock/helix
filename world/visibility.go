package world

// Besides range and EntityConfig.VisibleTo, whether a player may see an entity is decided by
// the entity's default and the player's own exceptions: every entity is visible or hidden by
// default, and each player's entity keeps, by unique ID, the entities it sees the other way.

// SetVisibleByDefault sets whether players see the entity unless their own exceptions say
// otherwise (InvertVisibility). A change shows by the end of the next tick of each player's
// region: those who may no longer see it are told it is gone, those who now may are shown
// it. Runs: anywhere.
func (e *Entity) SetVisibleByDefault(visible bool) { e.hidden.Store(!visible) }

// VisibleByDefault reports whether players see the entity unless their own exceptions say
// otherwise. Runs: anywhere.
func (e *Entity) VisibleByDefault() bool { return !e.hidden.Load() }

// InvertVisibility makes the player whose entity e is see the entity with the unique ID id
// the other way from that entity's default (on), or by its default again (off). It holds for
// any entity with that ID, one added later too, such as a player who comes back. A change
// shows by the end of the tick. Runs: owner.
func (e *Entity) InvertVisibility(id int64, on bool) {
	if !on {
		delete(e.inverted, id)
		return
	}
	if e.inverted == nil {
		e.inverted = map[int64]struct{}{}
	}
	e.inverted[id] = struct{}{}
}

// VisibilityInverted reports whether the player whose entity e is sees the entity with the
// unique ID id the other way from its default. Runs: owner.
func (e *Entity) VisibilityInverted(id int64) bool {
	_, ok := e.inverted[id]
	return ok
}

// MaySee reports whether the player whose entity e is may see o, by o's default and e's
// exceptions. Range and o's VisibleTo still decide whether it does. Runs: owner.
func (e *Entity) MaySee(o *Entity) bool {
	_, flip := e.inverted[o.conf.UniqueID]
	return o.hidden.Load() == flip
}
