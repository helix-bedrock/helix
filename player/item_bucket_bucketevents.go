package player

import "github.com/helix-bedrock/world/cube"

// BucketFillEvent is a player about to fill an empty bucket with the water, lava or powder
// snow at Pos, which then goes. Cancel it and the block and the bucket stay as they are.
// Runs: the player's region.
type BucketFillEvent struct {
	Cancellable
	Player *Player
	Pos    cube.Pos
	// Block is what the bucket takes, Bucket the name of the bucket it becomes.
	Block  uint32
	Bucket string
}

// OnBucketFill listens to players filling buckets.
func OnBucketFill(s *Setup, fn func(e *BucketFillEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.bucketFillEv, fn, p, opts...)
}

// BucketEmptyEvent is a player about to empty the bucket called Bucket at Pos: water (boiling
// away in the Nether), lava or powder snow, or the mob a bucket holds, with its water. Cancel
// it and nothing comes out; the bucket stays full. Runs: the player's region.
type BucketEmptyEvent struct {
	Cancellable
	Player *Player
	Pos    cube.Pos
	Bucket string
}

// OnBucketEmpty listens to players emptying buckets.
func OnBucketEmpty(s *Setup, fn func(e *BucketEmptyEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.bucketEmptyEv, fn, p, opts...)
}

// BucketEntityEvent is a player about to catch Mob in a bucket (a fish, an axolotl or a
// tadpole in a water bucket), which becomes the bucket called Bucket. Cancel it and the mob
// stays. Runs: the player's region.
type BucketEntityEvent struct {
	Cancellable
	Player *Player
	Mob    *Mob
	Bucket string
}

// OnBucketEntity listens to players catching mobs in buckets.
func OnBucketEntity(s *Setup, fn func(e *BucketEntityEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.bucketEntityEv, fn, p, opts...)
}

// bucketFillAllowed fires the BucketFillEvent of the player taking b at pos into the bucket
// called bucket: false if a listener refused it.
func (p *Player) bucketFillAllowed(pos cube.Pos, b uint32, bucket string) bool {
	ev := &p.s.game.bucketFillEv
	if !ev.Has() {
		return true
	}
	e := BucketFillEvent{Player: p, Pos: pos, Block: b, Bucket: bucket}
	ev.fire(&e)
	return !e.Cancelled()
}

// bucketEmptyAllowed fires the BucketEmptyEvent of the player emptying the bucket called
// bucket at pos: false if a listener refused it.
func (p *Player) bucketEmptyAllowed(pos cube.Pos, bucket string) bool {
	ev := &p.s.game.bucketEmptyEv
	if !ev.Has() {
		return true
	}
	e := BucketEmptyEvent{Player: p, Pos: pos, Bucket: bucket}
	ev.fire(&e)
	return !e.Cancelled()
}

// bucketEntityAllowed fires the BucketEntityEvent of the player catching o in the bucket
// called bucket: false if a listener refused it.
func (p *Player) bucketEntityAllowed(o *Mob, bucket string) bool {
	ev := &p.s.game.bucketEntityEv
	if !ev.Has() {
		return true
	}
	e := BucketEntityEvent{Player: p, Mob: o, Bucket: bucket}
	ev.fire(&e)
	return !e.Cancelled()
}
