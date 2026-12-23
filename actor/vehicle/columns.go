package vehicle

const (
	// SinkTicks is above_bubble_column_down's timer: 3 seconds.
	SinkTicks = 60
	// BoatDragDown is the column groups' drag_down_on_buoyancy_removed: taken off the
	// boat's up speed once when sinking takes the buoyancy away.
	BoatDragDown = 0.7
)

// Columns are the boat's component groups the bubble columns change. The zero value is
// a new boat's: floating and rideable.
type Columns struct {
	// inDown and inUp are the two inside_block_notifier entries: whether the box touched a
	// down or an up column on the last tick.
	inDown, inUp bool
	// Down and Up are whether above_bubble_column_down or _up is on.
	Down, Up bool
	// SinkIn counts the down group's timer to sink, in ticks; 0 when not running.
	SinkIn int32
	// NoFloat is whether the floating group (buoyant with waves) is off.
	NoFloat bool
	// NoRide is whether sinking took the rideable away; leaving the column gives it back.
	NoRide bool
}

// OutOfControl reports whether a column group is on: the boat's out_of_control flag.
func (c *Columns) OutOfControl() bool { return c.Down || c.Up }

// Buoyant reports whether the boat has a buoyant component, and whether it is the waves one.
func (c *Columns) Buoyant() (has, waves bool) {
	if c.OutOfControl() {
		return true, false
	}
	return !c.NoFloat, !c.NoFloat
}

// Touch is the boat's notifier: which kinds of column its box is in this tick. The entries
// go in boat.json's order: down, then up.
func (c *Columns) Touch(inDown, inUp bool) {
	if inDown != c.inDown {
		c.inDown = inDown
		c.event(inDown, true)
	}
	if inUp != c.inUp {
		c.inUp = inUp
		c.event(inUp, false)
	}
}

// event is entered_bubble_column_down or _up when entered, else exited_bubble_column.
func (c *Columns) event(entered, down bool) {
	if !entered {
		c.Down, c.Up, c.SinkIn = false, false, 0
		c.NoFloat, c.NoRide = false, false
		return
	}
	c.NoFloat = true
	if !down {
		c.Up = true
		return
	}
	if !c.Down {
		c.Down, c.SinkIn = true, SinkTicks
	}
}

// SinkDue counts the down group's timer a tick and reports whether it ran out: time to sink.
func (c *Columns) SinkDue() bool {
	if c.SinkIn <= 0 {
		return false
	}
	c.SinkIn--
	return c.SinkIn == 0
}

// Sink is the sink event: floating, rideable and both column groups go, and the buoyancy's
// drag pulls the boat down once.
func (b *Boat) Sink() {
	c := &b.Columns
	c.Down, c.Up, c.SinkIn = false, false, 0
	c.NoFloat, c.NoRide = true, true
	b.Vel[1] -= BoatDragDown
}
