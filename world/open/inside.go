package open

import (
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/world/hxdb"
)

// Inside gives the engine's own tests the world folder's database, whose level.dat the server
// writes. A Key that is not valid gets nil.
func (w *World) Inside(k inside.Key) *hxdb.DB {
	if !k.Valid() {
		return nil
	}
	return w.db
}
