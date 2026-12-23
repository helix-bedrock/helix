package player

import (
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
		DisplaySlot: "sidebar", ObjectiveName: sidebarObjective, DisplayName: s.Title, CriteriaName: "dummy",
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
// one bar from plugins, which bosses' bars show beside. Runs: the player's region.
func (p *Player) ShowBossBar(b BossBar) {
	p.send(&packet.BossEvent{
		BossEntityUniqueID: p.uniqueID, EventType: packet.BossEventShow, BossBarTitle: b.Title,
		HealthPercentage: min(max(b.Progress, 0), 1), Colour: b.Colour,
	})
	p.bossBar = true
	p.flush()
}

// HideBossBar takes the player's own boss bar away. Runs: the player's region.
func (p *Player) HideBossBar() {
	if !p.bossBar {
		return
	}
	p.bossBar = false
	p.send(&packet.BossEvent{BossEntityUniqueID: p.uniqueID, EventType: packet.BossEventHide})
	p.flush()
}
