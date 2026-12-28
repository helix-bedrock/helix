// Package testwait has the one time limit of the tests' waits.
//
// API: internal (tests only).
package testwait

import "time"

// Limit is how long a test waits for something that must come before it calls it a failure. It only has to end a
// wait that would never end, so it is longer than a busy CI machine has been seen to stand still (about 3 minutes).
const Limit = 5 * time.Minute
