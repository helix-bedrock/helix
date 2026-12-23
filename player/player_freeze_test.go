package player

import "testing"

// TestFreezeRises checks the order BDS 1.26.70's freezing tick decides in for a player: dead or
// spectating and leather armour thaw, fire stops the effect and powder snow, and powder snow is
// only looked for without the effect.
func TestFreezeRises(t *testing.T) {
	cases := []struct {
		name                              string
		out, effect, immune, onFire, snow bool
		want, looked                      bool
	}{
		{"effect", false, true, false, false, false, true, false},
		{"snow", false, false, false, false, true, true, true},
		{"nothing", false, false, false, false, false, false, true},
		{"dead with effect", true, true, false, false, true, false, false},
		{"leather with effect", false, true, true, false, false, false, false},
		{"leather in snow", false, false, true, false, true, false, false},
		{"on fire with effect", false, true, false, true, false, false, false},
		{"on fire in snow", false, false, false, true, true, false, true},
	}
	for _, c := range cases {
		looked := false
		got := freezeRises(c.out, c.effect, c.immune, c.onFire, func() bool { looked = true; return c.snow })
		if got != c.want || looked != c.looked {
			t.Errorf("%s: rises %v looked %v, want %v %v", c.name, got, looked, c.want, c.looked)
		}
	}
}
