package vanilla

import (
	"github.com/helix-bedrock/helix-data/commandname"
)

// msgName is Helix's name of the command BDS lists as /tell.
const msgName = "msg"

// sameAs is BDS's name of the commands Helix lists under another one.
var sameAs = map[string]string{msgName: commandname.Tell}

// Lines that no text of the vanilla client goes with: it shows the key itself.
const (
	// descriptionMsg describes /msg.
	descriptionMsg = "commands.msg.description"
	// descriptionDownfall describes /toggledownfall.
	descriptionDownfall = "commands.downfall.description"
	// keyConsoleAndChat refuses /msg to a source that is no player.
	keyConsoleAndChat = "commands.generic.runsFromConsoleAndChat"
	// keyNoMessage refuses a /msg without a message.
	keyNoMessage = "commands.msg.noMessage"
	// keyTooManyBlocks refuses an /execute if blocks over too large an area (params: the most
	// blocks it takes, the blocks asked for).
	keyTooManyBlocks = "commands.execute.ifUnlessBLocks.tooManyBlocks"
)

// clientText before a key in a parameter has the client show the key's text in its own language.
const clientText = "%"
