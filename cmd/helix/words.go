package main

// Words of the test commands that are typed in one place and acted on in another. The words BDS has
// too are in package commandword.
const (
	// wordArrow hits a target block with an arrow.
	wordArrow = "arrow"
	// wordColour chooses the colour of a view.
	wordColour = "colour"
	// wordDump writes what is listed to the log.
	wordDump = "dump"
	// wordEdge hits a target block near its corner.
	wordEdge = "edge"
	// wordFix repairs the item held.
	wordFix = "fix"
	// wordForever has a dropped item stay for good.
	wordForever = "forever"
	// wordFreeze stops the ticks of the world.
	wordFreeze = "freeze"
	// wordGm is the test command that sets the game mode of whoever runs it.
	wordGm = "gm"
	// wordHideall hides every recipe.
	wordHideall = "hideall"
	// wordHoney fills a hive with honey.
	wordHoney = "honey"
	// wordLevel chooses a component group's or a hive's level.
	wordLevel = "level"
	// wordLevels gives the player levels.
	wordLevels = "levels"
	// wordLife sets how long private things stay.
	wordLife = "life"
	// wordLive keeps the numbers on the screen.
	wordLive = "live"
	// wordMax goes to the highest value there is.
	wordMax = "max"
	// wordMode chooses which light the light view shows.
	wordMode = "mode"
	// wordName renames the item a trade or an anvil gives.
	wordName = "name"
	// wordNear lists what is close to the player.
	wordNear = "near"
	// wordNobang stops explosions.
	wordNobang = "nobang"
	// wordNoopen stops containers from opening.
	wordNoopen = "noopen"
	// wordOdds sets the chance of lightning.
	wordOdds = "odds"
	// wordPin keeps a view where it is.
	wordPin = "pin"
	// wordPins lists the views that are kept.
	wordPins = "pins"
	// wordPistons builds the chest bomb with pistons.
	wordPistons = "pistons"
	// wordPlayersonly lets only players through.
	wordPlayersonly = "playersonly"
	// wordPrice changes what an anvil asks for.
	wordPrice = "price"
	// wordPrivate makes things only one player sees.
	wordPrivate = "private"
	// wordRate sets how many ticks a second has.
	wordRate = "rate"
	// wordRecord, wordRewind, wordBackwards and wordForward start a recording of the world and play it.
	wordRecord    = "record"
	wordRewind    = "rewind"
	wordBackwards = "backwards"
	wordForward   = "forward"
	// wordSave, wordReplay, wordLoad and wordDelete keep a recording, show it, leave its end in the world and delete it.
	wordSave   = "save"
	wordReplay = "replay"
	wordLoad   = "load"
	wordDelete = "delete"
	// wordRefuse refuses what the player does.
	wordRefuse = "refuse"
	// wordRewrite changes what the player does.
	wordRewrite = "rewrite"
	// wordRush has the bees of a hive work at once.
	wordRush = "rush"
	// wordServerclear takes the server's own changes away.
	wordServerclear = "serverclear"
	// wordShow shows a hidden recipe again.
	wordShow = "show"
	// wordSky is the light of the sky.
	wordSky = "sky"
	// wordSprint runs ticks as fast as they go.
	wordSprint = "sprint"
	// wordStats tells what the views cost.
	wordStats = "stats"
	// wordStep runs a number of ticks while the world is stopped.
	wordStep = "step"
	// wordTab shows a view in the player list.
	wordTab = "tab"
	// wordTable is about a crafting table's recipes.
	wordTable = "table"
	// wordTexttest shows every kind of text.
	wordTexttest = "texttest"
	// wordTimer counts down.
	wordTimer = "timer"
	// wordType chooses mobs of one type.
	wordType = "type"
	// wordUnfreeze lets the ticks go on.
	wordUnfreeze = "unfreeze"
	// wordUnpin lets a kept view go.
	wordUnpin = "unpin"
	// wordColor is the other spelling of wordColour.
	wordColor = "color"
)

// What /tick says the world's ticks are doing.
const (
	// ticksRunning says they go on.
	ticksRunning = "running"
	// ticksFrozen says they are stopped.
	ticksFrozen = "frozen"
)

// Images of the buttons of the menus, from the client's own resource pack.
const (
	// imageCancel is a cross.
	imageCancel = "textures/ui/cancel"
	// imageClock is the clock item.
	imageClock = "textures/items/clock_item"
	// imageBook is the book and quill.
	imageBook = "textures/items/book_writable"
	// imageTimer is a small clock.
	imageTimer = "textures/ui/timer"
)
