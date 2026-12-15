// Package test holds whole-server tests: each starts a real helix.Server through its exported
// API (helix.New, Server.Run) and checks what happens in the world, such as plugins being set
// up and turned off and on, and redstone builds giving the same result as in BDS. It has no
// code of its own outside the tests.
package test
