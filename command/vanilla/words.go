package vanilla

// Lines that no text of the vanilla client goes with: it shows the key itself.
const (
	// keyConsoleAndChat refuses /msg to a source that is no player.
	keyConsoleAndChat = "commands.generic.runsFromConsoleAndChat"
	// keyTooManyBlocks refuses an /execute if blocks over too large an area (params: the most
	// blocks it takes, the blocks asked for). BDS writes it so, with the capital L the client's
	// text does not have.
	keyTooManyBlocks = "commands.execute.ifUnlessBLocks.tooManyBlocks"
)

// clientText before a key in a parameter has the client show the key's text in its own language.
const clientText = "%"
