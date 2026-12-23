package player

import (
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Sidebar is a list of lines at the side of a player's screen under a title, shown as a
// scoreboard objective. The client shows each line's number beside it: Lines[0] is 1, and
// so on.
type Sidebar struct {
	Title string
	Lines []string
}

// sidebarObjective is the objective a player's sidebar is shown as, its own name so the
// vanilla scoreboard's never clash with it.
const sidebarObjective = "helix:sidebar"

// sidebarIDBase is the scoreboard identity number of a sidebar's first line. Clients keep
// one identity per number across all objectives, so the lines use numbers far above any
// the world's scoreboard gives, which count up from 1.
const sidebarIDBase = 1 << 62

// ShowSidebar shows the player a sidebar of its own, or changes the one shown. Runs: the
// player's region.
func (p *Player) ShowSidebar(s Sidebar) {
	if p.sidebar {
		p.send(&packet.RemoveObjective{ObjectiveName: sidebarObjective})
	}
	p.sidebar = true
	p.send(&packet.SetDisplayObjective{
		DisplaySlot: packet.ScoreboardSlotSidebar, ObjectiveName: sidebarObjective, DisplayName: s.Title, CriteriaName: commandword.Dummy,
	})
	if len(s.Lines) > 0 {
		entries := make([]protocol.ScoreboardEntry, 0, len(s.Lines))
		for i, line := range s.Lines {
			entries = append(entries, protocol.ScoreboardEntry{
				EntryID: sidebarIDBase + int64(i), ObjectiveName: sidebarObjective, Score: int32(i + 1),
				IdentityType: protocol.ScoreboardIdentityFakePlayer, DisplayName: line,
			})
		}
		p.send(&packet.SetScore{Entries: entries})
	}
	p.flush()
}

// HideSidebar takes the player's own sidebar away. Runs: the player's region.
func (p *Player) HideSidebar() {
	if !p.sidebar {
		return
	}
	p.sidebar = false
	p.send(&packet.RemoveObjective{ObjectiveName: sidebarObjective})
	p.flush()
}

// BossBar is a bar across the top of a player's screen with a title above it, as a boss shows.
type BossBar struct {
	Title string
	// Progress is how full the bar is, from 0 to 1.
	Progress float32
	// Colour is the bar's colour, one of the BossBar colours (BossBarPink to BossBarWhite).
	Colour uint8
}

// The colours a boss bar can be.
const (
	BossBarPink uint8 = iota
	BossBarBlue
	BossBarRed
	BossBarGreen
	BossBarYellow
	BossBarPurple
	BossBarRebeccaPurple
	BossBarWhite
)

// ShowBossBar shows the player a boss bar of its own, or changes the one shown: a player has
// one bar from plugins, which bosses' bars and a raid's show beside. Runs: the player's region.
func (p *Player) ShowBossBar(b BossBar) {
	b.Progress = min(max(b.Progress, 0), 1)
	p.bossBar.bar, p.bossBar.shown = b, true
	p.sendBossBar()
	p.flush()
}

// HideBossBar takes the player's own boss bar away. Runs: the player's region.
func (p *Player) HideBossBar() {
	if !p.bossBar.shown {
		return
	}
	p.takeBossBar()
	p.bossBar.shown = false
	p.flush()
}

// ownBossBar is the player's own boss bar, from plugins. A client keeps one bar per boss, and
// takes any title and fill for the bar whose boss is the player itself. That one is the
// raid's while it shows, as in BDS; until then the own bar has it, and beside a raid it has a
// stand-in: an unseen actor only this client knows, named and as healthy as the bar says.
type ownBossBar struct {
	// bar is what is shown, once shown is set.
	bar   BossBar
	shown bool
	// standIn is the stand-in's unique ID, 0 while the player itself is the boss.
	standIn int64
}

// bossBarBoss is the unique ID the own bar goes by.
func (p *Player) bossBarBoss() int64 {
	if p.bossBar.standIn != 0 {
		return p.bossBar.standIn
	}
	return p.uniqueID
}

// sendBossBar sends the own bar as it is.
func (p *Player) sendBossBar() {
	b := p.bossBar.bar
	p.send(&packet.BossEvent{
		BossEntityUniqueID: p.bossBarBoss(), EventType: packet.BossEventShow, BossBarTitle: b.Title,
		HealthPercentage: b.Progress, Colour: b.Colour,
	})
}

// takeBossBar takes the own bar and its stand-in off the client.
func (p *Player) takeBossBar() {
	p.send(&packet.BossEvent{BossEntityUniqueID: p.bossBarBoss(), EventType: packet.BossEventHide})
	if p.bossBar.standIn != 0 {
		p.send(&packet.RemoveActor{EntityUniqueID: p.bossBar.standIn})
		p.bossBar.standIn = 0
	}
}

// yieldBossBar moves a shown own bar to a stand-in, since a raid's bar is about to show.
func (p *Player) yieldBossBar() {
	if !p.bossBar.shown || p.bossBar.standIn != 0 {
		return
	}
	p.takeBossBar()
	p.standInBoss()
	p.sendBossBar()
}

// reclaimBossBar moves a shown own bar back to the player, since the raid's is gone.
func (p *Player) reclaimBossBar() {
	if !p.bossBar.shown {
		return
	}
	p.takeBossBar()
	p.sendBossBar()
}

// standInBoss gives the client the actor the own bar goes by beside a raid's.
func (p *Player) standInBoss() {
	b := p.bossBar.bar
	p.bossBar.standIn = p.s.newUniqueID()
	m := actorDefaults()
	m[protocol.EntityDataKeyFlags] = int64(1<<protocol.EntityDataFlagInvisible | 1<<protocol.EntityDataFlagNoAI)
	m[protocol.EntityDataKeyName] = b.Title
	m[protocol.EntityDataKeyScale], m[protocol.EntityDataKeyWidth], m[protocol.EntityDataKeyHeight] = float32(0), float32(0), float32(0)
	p.send(&packet.AddActor{
		EntityUniqueID: p.bossBar.standIn, EntityRuntimeID: p.s.runtimeIDs.Add(1), EntityType: entityname.ArmorStand,
		Position: p.feet(), EntityMetadata: m,
		Attributes: []protocol.AttributeValue{{Name: attrHealthName, Value: b.Progress, Max: 1}},
	})
}
