package main

import (
	"fmt"
	"strconv"

	"github.com/helix-bedrock/helix/player"
)

// hitboxesCommand is the test command that turns the hitbox view on and off.
const hitboxesCommand = "hitboxes"

// hitboxes turns p's hitbox view on (within the radius given, else player.HitboxRange) or
// off: with off, or when it is on and no radius is given. The view draws every nearby
// entity's box in white, its eye height in red and where it looks as a blue arrow.
func hitboxes(p *player.Player, args []string) string {
	radius := float32(0)
	switch {
	case len(args) > 0 && args[0] == "off":
	case len(args) > 0:
		r, err := strconv.ParseFloat(args[0], 32)
		if err != nil || r < 0 {
			return "Use: /hitboxes [radius] or /hitboxes off"
		}
		radius = float32(r)
	}
	if radius == 0 && len(args) == 0 {
		radius = player.HitboxRange
	}
	msg := "Hitboxes off."
	if radius > 0 {
		msg = fmt.Sprintf("Hitboxes on within %.0f blocks; /hitboxes off turns them off.", radius)
	}
	if !p.Run(func(p *player.Player) {
		if radius > 0 && p.ShowingHitboxes() && len(args) == 0 {
			p.ShowHitboxes(0)
			p.Message("Hitboxes off.")
			return
		}
		p.ShowHitboxes(radius)
		p.Message(msg)
	}) {
		return "Could not reach your region."
	}
	return ""
}
