package player

import "github.com/helix-bedrock/protocol/packet"

// InputLock is an input the server can take from a player's client. Locks add up: a set of
// them is their sum.
type InputLock uint32

// The inputs that can be locked. LockMovement stops every movement by itself, and leaves the
// other locks as they are.
const (
	LockCamera          InputLock = packet.ClientInputLockCamera
	LockMovement        InputLock = packet.ClientInputLockMovement
	LockLateralMovement InputLock = packet.ClientInputLockLateralMovement
	LockSneak           InputLock = packet.ClientInputLockSneak
	LockJump            InputLock = packet.ClientInputLockJump
	LockMount           InputLock = packet.ClientInputLockMount
	LockDismount        InputLock = packet.ClientInputLockDismount
	LockMoveForward     InputLock = packet.ClientInputLockMoveForward
	LockMoveBackward    InputLock = packet.ClientInputLockMoveBackward
	LockMoveLeft        InputLock = packet.ClientInputLockMoveLeft
	LockMoveRight       InputLock = packet.ClientInputLockMoveRight
)

// InputLocks are the inputs locked for the player. They are not saved: a player who joins again
// has none. Runs: anywhere.
func (p *Player) InputLocks() InputLock { return InputLock(p.inputLocks.Load()) }

// LockInput locks the inputs in l, or gives them back, and tells the client if that changed
// anything. Its client is what keeps to them. Runs: anywhere.
func (p *Player) LockInput(l InputLock, locked bool) {
	var before, after uint32
	if locked {
		before = p.inputLocks.Or(uint32(l))
		after = before | uint32(l)
	} else {
		before = p.inputLocks.And(^uint32(l))
		after = before &^ uint32(l)
	}
	if after != before {
		p.sendNow(&packet.UpdateClientInputLocks{Locks: after})
	}
}
